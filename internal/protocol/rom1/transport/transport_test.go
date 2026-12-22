package transport

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func makeHeader(length uint32, b4, b5, b6, b7 byte) []byte {
	hdr := make([]byte, HeaderSize)
	binary.LittleEndian.PutUint32(hdr[:4], length)
	hdr[4], hdr[5], hdr[6], hdr[7] = b4, b5, b6, b7
	return hdr
}

func TestReadFrameValid(t *testing.T) {
	for _, b7 := range []byte{0, 1, 2} {
		payload := []byte{1, 2, 3, 4}
		raw := append(makeHeader(uint32(len(payload)), 0, 0, 0, b7), payload...)
		fr, err := ReadFrame(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("b7=%d: ReadFrame: %v", b7, err)
		}
		if fr.B7 != b7 || !bytes.Equal(fr.Payload, payload) {
			t.Fatalf("b7=%d: frame = %+v", b7, fr)
		}
	}
}

func TestReadFrameRejectsCompression(t *testing.T) {
	raw := append(makeHeader(3, 1, 0, 0, 1), 1, 2, 3)
	_, err := ReadFrame(bytes.NewReader(raw))
	var comp *CompressedFrameError
	if !errors.As(err, &comp) {
		t.Fatalf("ожидалась CompressedFrameError, получено: %v", err)
	}
	if !strings.Contains(err.Error(), "сжат") {
		t.Fatalf("ошибка не говорит о сжатии: %v", err)
	}
}

func TestReadFrameRejectsInvalidLength(t *testing.T) {
	for _, length := range []uint32{0, MaxPayload + 1} {
		raw := makeHeader(length, 0, 0, 0, 1)
		_, err := ReadFrame(bytes.NewReader(raw))
		var le *InvalidLengthError
		if !errors.As(err, &le) {
			t.Fatalf("длина %d: ожидалась InvalidLengthError, получено: %v", length, err)
		}
		if !strings.Contains(err.Error(), "0x") {
			t.Fatalf("длина %d: в ошибке нет значения: %v", length, err)
		}
	}
}

func TestReadFrameRejectsInvalidB7(t *testing.T) {
	raw := append(makeHeader(1, 0, 0, 0, 3), 0)
	_, err := ReadFrame(bytes.NewReader(raw))
	var b7 *InvalidB7Error
	if !errors.As(err, &b7) {
		t.Fatalf("ожидалась InvalidB7Error, получено: %v", err)
	}
}

func TestReadFrameDisconnect(t *testing.T) {
	if _, err := ReadFrame(bytes.NewReader(nil)); !errors.Is(err, io.EOF) {
		t.Fatalf("пустой поток: ожидался EOF, получено: %v", err)
	}
	// Обрыв посреди заголовка.
	raw := makeHeader(3, 0, 0, 0, 1)[:5]
	if _, err := ReadFrame(bytes.NewReader(raw)); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("обрыв заголовка: ожидался ErrUnexpectedEOF, получено: %v", err)
	}
	// Обрыв посреди payload.
	raw = append(makeHeader(4, 0, 0, 0, 1), 1, 2)
	if _, err := ReadFrame(bytes.NewReader(raw)); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("обрыв payload: ожидался ErrUnexpectedEOF, получено: %v", err)
	}
}

func TestWriteFrameReadFrame(t *testing.T) {
	payload := []byte{0x0c, 1, 2, 3, 4, 5}
	var buf bytes.Buffer
	if err := WriteFrame(&buf, payload); err != nil {
		t.Fatalf("WriteFrame: %v", err)
	}
	raw := buf.Bytes()
	if len(raw) != HeaderSize+len(payload) {
		t.Fatalf("длина кадра = %d", len(raw))
	}
	if raw[4] != 0 || raw[7] != OutgoingB7 {
		t.Fatalf("заголовок = % x", raw[:HeaderSize])
	}
	fr, err := ReadFrame(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("ReadFrame: %v", err)
	}
	if !bytes.Equal(fr.Payload, payload) || fr.B7 != OutgoingB7 {
		t.Fatalf("frame = %+v", fr)
	}
}

func TestWriteFrameRejectsInvalidLength(t *testing.T) {
	for _, payload := range [][]byte{nil, make([]byte, MaxPayload+1)} {
		if err := WriteFrame(io.Discard, payload); !errors.As(err, new(*InvalidLengthError)) {
			t.Fatalf("len=%d: ожидалась InvalidLengthError, получено: %v", len(payload), err)
		}
	}
}

func TestWriteFrameHandlesPartialWrites(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteFrame(&oneByteWriter{w: &buf}, []byte{1, 2, 3, 4, 5}); err != nil {
		t.Fatalf("WriteFrame: %v", err)
	}
	fr, err := ReadFrame(bytes.NewReader(buf.Bytes()))
	if err != nil || !bytes.Equal(fr.Payload, []byte{1, 2, 3, 4, 5}) {
		t.Fatalf("frame=%+v err=%v", fr, err)
	}
}

type oneByteWriter struct{ w io.Writer }

func (o *oneByteWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	return o.w.Write(p[:1])
}

func TestDial(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	accepted := make(chan *Conn, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		accepted <- &Conn{Conn: c}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := Dial(ctx, ln.Addr().String())
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer c.Close()
	var srv *Conn
	select {
	case srv = <-accepted:
	case <-ctx.Done():
		t.Fatal("accept не выполнен")
	}
	defer srv.Close()

	if err := c.WriteFrame([]byte{0x64, 1, 0, 0, 0}); err != nil {
		t.Fatalf("WriteFrame: %v", err)
	}
	fr, err := srv.ReadFrame()
	if err != nil {
		t.Fatalf("ReadFrame: %v", err)
	}
	if !bytes.Equal(fr.Payload, []byte{0x64, 1, 0, 0, 0}) {
		t.Fatalf("payload = % x", fr.Payload)
	}
}
