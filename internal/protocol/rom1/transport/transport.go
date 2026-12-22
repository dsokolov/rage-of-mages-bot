// Package transport реализует TCP-транспорт протокола ROM.EXE:
// dial и кадрирование с 8-байтовым заголовком (u32 LE длина + b4..b7).
package transport

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
)

const (
	// HeaderSize — размер заголовка кадра.
	HeaderSize = 8
	// MaxPayload — максимальная длина payload кадра (0x7e8).
	MaxPayload = 0x7e8
	// OutgoingB7 — значение b7 в исходящих кадрах клиента.
	OutgoingB7 = 1
)

// InvalidLengthError — длина кадра вне диапазона 1..MaxPayload.
type InvalidLengthError struct {
	Length uint32
}

func (e *InvalidLengthError) Error() string {
	return fmt.Sprintf("некорректная длина кадра: %d (0x%x), допустимо 1..%d (0x%x)", e.Length, e.Length, MaxPayload, MaxPayload)
}

// CompressedFrameError — кадр со сжатием (b4 != 0) не поддерживается.
type CompressedFrameError struct {
	Code byte
}

func (e *CompressedFrameError) Error() string {
	return fmt.Sprintf("неподдерживаемое сжатие кадра: b4=0x%02x", e.Code)
}

// InvalidB7Error — b7 вне допустимых значений {0,1,2}.
type InvalidB7Error struct {
	B7 byte
}

func (e *InvalidB7Error) Error() string {
	return fmt.Sprintf("некорректный b7 кадра: 0x%02x (допустимо 0, 1, 2)", e.B7)
}

// Frame — прочитанный кадр.
type Frame struct {
	B4, B5, B6, B7 byte
	Payload        []byte
}

// ReadFrame читает один кадр из r и проверяет заголовок.
func ReadFrame(r io.Reader) (Frame, error) {
	var hdr [HeaderSize]byte
	if n, err := io.ReadFull(r, hdr[:]); err != nil {
		if n == 0 && errors.Is(err, io.EOF) {
			return Frame{}, io.EOF
		}
		return Frame{}, fmt.Errorf("транспорт: чтение заголовка кадра (прочитано %d из %d байт): %w", n, HeaderSize, err)
	}
	length := binary.LittleEndian.Uint32(hdr[:4])
	if length == 0 || length > MaxPayload {
		return Frame{}, &InvalidLengthError{Length: length}
	}
	if hdr[4] != 0 {
		return Frame{}, &CompressedFrameError{Code: hdr[4]}
	}
	if hdr[7] > 2 {
		return Frame{}, &InvalidB7Error{B7: hdr[7]}
	}
	payload := make([]byte, length)
	if n, err := io.ReadFull(r, payload); err != nil {
		return Frame{}, fmt.Errorf("транспорт: чтение payload кадра (прочитано %d из %d байт): %w", n, length, err)
	}
	return Frame{B4: hdr[4], B5: hdr[5], B6: hdr[6], B7: hdr[7], Payload: payload}, nil
}

// WriteFrame записывает кадр с b4=0 и b7=OutgoingB7.
func WriteFrame(w io.Writer, payload []byte) error {
	if len(payload) == 0 || len(payload) > MaxPayload {
		return &InvalidLengthError{Length: uint32(len(payload))}
	}
	var hdr [HeaderSize]byte
	binary.LittleEndian.PutUint32(hdr[:4], uint32(len(payload)))
	hdr[4] = 0
	hdr[5] = 0
	hdr[6] = 0
	hdr[7] = OutgoingB7
	if err := writeFull(w, hdr[:]); err != nil {
		return fmt.Errorf("транспорт: запись заголовка кадра: %w", err)
	}
	if err := writeFull(w, payload); err != nil {
		return fmt.Errorf("транспорт: запись payload кадра: %w", err)
	}
	return nil
}

func writeFull(w io.Writer, b []byte) error {
	for len(b) > 0 {
		n, err := w.Write(b)
		if n > 0 {
			b = b[n:]
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
	}
	return nil
}

// Conn — TCP-соединение с кадрированием протокола.
type Conn struct {
	net.Conn
}

// Dial устанавливает TCP-соединение с адресом сервера.
func Dial(ctx context.Context, addr string) (*Conn, error) {
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("транспорт: подключение к %s: %w", addr, err)
	}
	return &Conn{Conn: c}, nil
}

// ReadFrame читает следующий кадр.
func (c *Conn) ReadFrame() (Frame, error) {
	return ReadFrame(c.Conn)
}

// WriteFrame записывает кадр с payload.
func (c *Conn) WriteFrame(payload []byte) error {
	return WriteFrame(c.Conn, payload)
}
