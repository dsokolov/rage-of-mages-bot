package codec

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"rom-bot/internal/protocol/rom1/transport"
)

type fixtureFrame struct {
	payload []byte
}

func readFixtureFrames(t *testing.T, path string) []fixtureFrame {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("открытие фикстуры: %v", err)
	}
	defer f.Close()
	var frames []fixtureFrame
	for {
		fr, err := transport.ReadFrame(f)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("чтение кадра из %s: %v", path, err)
		}
		frames = append(frames, fixtureFrame{payload: fr.Payload})
	}
	return frames
}

func joinPayloads(frames []fixtureFrame) []byte {
	var b bytes.Buffer
	for _, fr := range frames {
		b.Write(fr.payload)
	}
	return b.Bytes()
}

func TestDecodeFixtureStreams(t *testing.T) {
	for _, tc := range []struct {
		name string
		file string
	}{
		{"s2c", filepath.Join("..", "testdata", "session", "s2c.bin")},
		{"c2s", filepath.Join("..", "testdata", "session", "c2s.bin")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frames := readFixtureFrames(t, tc.file)
			stream := joinPayloads(frames)
			dec := NewDecoder()
			var packets []Packet
			for _, fr := range frames {
				pkts, err := dec.Feed(fr.payload)
				if err != nil {
					t.Fatalf("Feed: %v", err)
				}
				packets = append(packets, pkts...)
			}
			if dec.Buffered() != 0 {
				t.Fatalf("осталось %d неразобранных байт", dec.Buffered())
			}
			if err := dec.End(); err != nil {
				t.Fatalf("End: %v", err)
			}
			if len(packets) == 0 {
				t.Fatal("пакеты не разобраны")
			}
			covered := 0
			for _, p := range packets {
				covered += 1 + len(p.Payload)
			}
			if covered != len(stream) || dec.Offset() != int64(len(stream)) {
				t.Fatalf("покрытие %d != %d, offset %d", covered, len(stream), dec.Offset())
			}
			t.Logf("%s: кадров %d, payload %d байт, пакетов %d", tc.name, len(frames), len(stream), len(packets))
		})
	}
}

func TestDecodeFrameBoundaries(t *testing.T) {
	path := filepath.Join("..", "testdata", "session", "s2c.bin")
	frames := readFixtureFrames(t, path)
	stream := joinPayloads(frames)

	// Границы кадров в склеенном потоке (конец каждого кадра, кроме последнего).
	var boundaries []int
	off := 0
	for i, fr := range frames {
		off += len(fr.payload)
		if i < len(frames)-1 {
			boundaries = append(boundaries, off)
		}
	}
	if len(boundaries) == 0 {
		t.Fatal("в фикстуре нет границ кадров")
	}

	dec := NewDecoder()
	consumed := 0
	spanned := 0
	packets := 0
	for _, fr := range frames {
		pkts, err := dec.Feed(fr.payload)
		if err != nil {
			t.Fatalf("Feed: %v", err)
		}
		for _, p := range pkts {
			size := 1 + len(p.Payload)
			// Ищем первую границу кадра строго после начала пакета.
			idx := sort.SearchInts(boundaries, consumed+1)
			if idx < len(boundaries) && boundaries[idx] < consumed+size {
				spanned++
				if stream[consumed] != p.Type || !bytes.Equal(stream[consumed+1:consumed+size], p.Payload) {
					t.Fatalf("пакет на смещении %d разобран неверно", consumed)
				}
			}
			consumed += size
			packets++
		}
	}
	if dec.Buffered() != 0 {
		t.Fatalf("осталось %d байт", dec.Buffered())
	}
	if spanned == 0 {
		t.Fatal("ни один пакет не пересёк границу кадра")
	}
	t.Logf("пакетов %d, пересекли границу кадров %d", packets, spanned)
}

func TestDecodeUnknownType(t *testing.T) {
	dec := NewDecoder()
	tick := []byte{0x64, 1, 0, 0, 0}
	stream := append(append([]byte{}, tick...), 0x01, 0x00)
	pkts, err := dec.Feed(stream)
	if len(pkts) != 1 || pkts[0].Type != 0x64 {
		t.Fatalf("до ошибки разобраны пакеты: %+v", pkts)
	}
	var ute *UnknownTypeError
	if !errors.As(err, &ute) {
		t.Fatalf("ожидалась UnknownTypeError, получено: %v", err)
	}
	if ute.Type != 0x01 || ute.Offset != 5 {
		t.Fatalf("ошибка = %+v", ute)
	}
	for _, want := range []string{"0x01", "5"} {
		if !bytes.Contains([]byte(err.Error()), []byte(want)) {
			t.Errorf("в тексте ошибки нет %q: %v", want, err)
		}
	}
}

func TestDecodeTruncatedPacket(t *testing.T) {
	// Строковый пакет 0x91: 91 00000000 09 "hello bot\0" — 16 байт.
	raw := []byte{0x91, 0, 0, 0, 0, 0x09, 'h', 'e', 'l', 'l', 'o', ' ', 'b', 'o', 't', 0}
	dec := NewDecoder()
	pkts, err := dec.Feed(raw[:10])
	if err != nil || len(pkts) != 0 {
		t.Fatalf("Feed(partial): pkts=%v err=%v", pkts, err)
	}
	var te *TruncatedError
	if err := dec.End(); !errors.As(err, &te) {
		t.Fatalf("ожидалась TruncatedError, получено: %v", err)
	}
	if te.Type != 0x91 || te.Offset != 0 || te.Need != 16 || te.Have != 10 {
		t.Fatalf("ошибка = %+v", te)
	}
	pkts, err = dec.Feed(raw[10:])
	if err != nil || len(pkts) != 1 || pkts[0].Type != 0x91 || len(pkts[0].Payload) != 15 {
		t.Fatalf("Feed(rest): pkts=%+v err=%v", pkts, err)
	}
	if err := dec.End(); err != nil {
		t.Fatalf("End после завершения пакета: %v", err)
	}

	// Обрыв в заголовке пакета 10+2N.
	dec = NewDecoder()
	if _, err := dec.Feed([]byte{0x16, 0x86, 0x00}); err != nil {
		t.Fatalf("Feed: %v", err)
	}
	if err := dec.End(); !errors.As(err, &te) {
		t.Fatalf("ожидалась TruncatedError, получено: %v", err)
	}
	if te.Type != 0x16 || te.Need != 10 || te.Have != 3 {
		t.Fatalf("ошибка = %+v", te)
	}
}

func TestDecodePacket10Plus2N(t *testing.T) {
	raw := []byte{0x16, 0x86, 0x00, 0x7b, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01, 0x85, 0x06}
	dec := NewDecoder()
	pkts, err := dec.Feed(raw)
	if err != nil || len(pkts) != 1 {
		t.Fatalf("pkts=%v err=%v", pkts, err)
	}
	if pkts[0].Type != 0x16 || len(pkts[0].Payload) != 11 {
		t.Fatalf("пакет = %+v, длина %d", pkts[0], 1+len(pkts[0].Payload))
	}
}

func TestDecodeV76CounterZero(t *testing.T) {
	// Счётчик payload[3..4] = 0 → пакет 10 байт, несмотря на слово W.
	raw := []byte{0x76, 1, 2, 3, 0, 0, 4, 5, 6, 7}
	dec := NewDecoder()
	pkts, err := dec.Feed(raw)
	if err != nil || len(pkts) != 1 || len(pkts[0].Payload) != 9 {
		t.Fatalf("pkts=%+v err=%v", pkts, err)
	}

	// Ненулевой счётчик: W = 3 → 13 байт.
	raw = []byte{0x76, 1, 2, 3, 1, 0, 4, 5, 3, 0, 'a', 'b', 'c'}
	dec = NewDecoder()
	pkts, err = dec.Feed(raw)
	if err != nil || len(pkts) != 1 || len(pkts[0].Payload) != 12 {
		t.Fatalf("pkts=%+v err=%v", pkts, err)
	}
	if binary.LittleEndian.Uint16(raw[8:10]) != 3 {
		t.Fatal("тест собран неверно")
	}
}
