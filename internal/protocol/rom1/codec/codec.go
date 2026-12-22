// Package codec разбирает и собирает непрерывный поток пакетов протокола ROM.EXE
// по таблице классов из docs/reverse-engineering.md.
package codec

import (
	"encoding/binary"
	"fmt"
)

// Packet — пакет протокола: тип и байты после байта типа.
type Packet struct {
	Type    byte
	Payload []byte
}

// UnknownTypeError — тип пакета вне таблицы классов.
type UnknownTypeError struct {
	Type   byte
	Offset int64
}

func (e *UnknownTypeError) Error() string {
	return fmt.Sprintf("кодек: неизвестный тип пакета 0x%02x по смещению %d", e.Type, e.Offset)
}

// TruncatedError — поток закончился посреди пакета.
type TruncatedError struct {
	Type   byte
	Offset int64
	Need   int
	Have   int
}

func (e *TruncatedError) Error() string {
	if e.Need > 0 {
		return fmt.Sprintf("кодек: обрезанный пакет типа 0x%02x по смещению %d: нужно %d байт, есть %d", e.Type, e.Offset, e.Need, e.Have)
	}
	return fmt.Sprintf("кодек: обрезанный пакет типа 0x%02x по смещению %d: есть %d байт", e.Type, e.Offset, e.Have)
}

// InvalidLengthError — попытка собрать пакет с длиной, не соответствующей классу.
type InvalidLengthError struct {
	Type byte
	Put  int
	Want int
}

func (e *InvalidLengthError) Error() string {
	return fmt.Sprintf("кодек: пакет типа 0x%02x имеет длину %d, а класс требует %d", e.Type, e.Put, e.Want)
}

type shapeKind uint8

const (
	kindUnknown shapeKind = iota
	kindFixed
	kindDyn2N   // 10 + 2N, N = payload[8] (десятый байт пакета)
	kindString  // 7 + L, L = payload[4] (шестой байт пакета)
	kindArrayW  // 5 + 2C, C = dword payload[0..3]
	kindV76     // 10 + W: word payload[3..4] — счётчик (0 → без данных), word payload[7..8] = W
	kindCompact // 3 + E + DSZ по маске
)

type shape struct {
	kind    shapeKind
	size    int // для kindFixed
	maskLen int // E для kindCompact
}

// compactFieldSizes — размеры полей компакт-записей (таблица 0x59bb78).
var compactFieldSizes = [32]int{
	2, 2, 4, 1, 1, 4, 1, 0, 2, 2, 2, 1, 4, 2, 2, 2,
	1, 1, 1, 1, 1, 1, 4, 0, 1, 1, 1, 1, 1, 4, 3, 12,
}

// shapes — таблица классов пакетов по байту типа.
var shapes = buildShapes()

func buildShapes() [256]shape {
	var s [256]shape
	fixed := func(size int, types ...byte) {
		for _, t := range types {
			s[t] = shape{kind: kindFixed, size: size}
		}
	}
	rng := func(size int, from, to byte) {
		for t := int(from); t <= int(to); t++ {
			s[t] = shape{kind: kindFixed, size: size}
		}
	}

	fixed(1, 0x03, 0x05, 0x09, 0x0a, 0x4a, 0x83, 0xaf, 0xb7, 0xb8)
	rng(3, 0x32, 0x36)
	for _, t := range []byte{0x14, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f, 0x21, 0x24, 0x25, 0x26} {
		s[t] = shape{kind: kindDyn2N}
	}
	fixed(10, 0x22)
	fixed(45, 0x02)
	fixed(9, 0x04, 0x0b, 0x23, 0x37, 0x3d, 0x3e, 0x3f, 0x40, 0x46, 0x48, 0x65, 0x67, 0x74, 0x84, 0x92, 0x97,
		0xaa, 0xab, 0xac, 0xad, 0xb4, 0xb5, 0xb6, 0x6a, 0x7a, 0x72)
	fixed(5, 0x0e, 0x64, 0x6b, 0x6d, 0x71, 0x73)
	for _, t := range []byte{0x06, 0x07, 0x08, 0x0c, 0x49, 0x91, 0x96, 0xae} {
		s[t] = shape{kind: kindString}
	}
	fixed(8, 0x86, 0x8b)
	fixed(4, 0x88, 0x89)
	fixed(19, 0x87)
	for _, t := range []byte{0x38, 0x45, 0x8a, 0x8c, 0x9b, 0xb9, 0xba, 0xbe} {
		s[t] = shape{kind: kindArrayW}
	}
	fixed(11, 0x82)
	fixed(27, 0x9c)
	for _, t := range []byte{0x76, 0x77, 0x78} {
		s[t] = shape{kind: kindV76}
	}
	s[0x6c] = shape{kind: kindCompact, maskLen: 4}
	s[0x6e] = shape{kind: kindCompact, maskLen: 1}
	s[0x6f] = shape{kind: kindCompact, maskLen: 2}
	s[0x70] = shape{kind: kindCompact, maskLen: 3}
	return s
}

// packetSize вычисляет полный размер пакета (включая тип) по началу buf.
// Если для вычисления размера не хватает байт заголовка, возвращает need > 0.
func packetSize(t byte, buf []byte) (size, need int) {
	sh := shapes[t]
	switch sh.kind {
	case kindFixed:
		return sh.size, 0
	case kindDyn2N:
		if len(buf) < 10 {
			return 0, 10
		}
		return 10 + 2*int(buf[9]), 0
	case kindString:
		if len(buf) < 6 {
			return 0, 6
		}
		return 7 + int(buf[5]), 0
	case kindArrayW:
		if len(buf) < 5 {
			return 0, 5
		}
		c := binary.LittleEndian.Uint32(buf[1:5])
		return 5 + 2*int(c), 0
	case kindV76:
		if len(buf) < 10 {
			return 0, 10
		}
		if binary.LittleEndian.Uint16(buf[4:6]) == 0 {
			return 10, 0
		}
		w := binary.LittleEndian.Uint16(buf[8:10])
		return 10 + int(w), 0
	case kindCompact:
		if len(buf) < 3+sh.maskLen {
			return 0, 3 + sh.maskLen
		}
		var flags uint32
		for i := 0; i < sh.maskLen; i++ {
			flags |= uint32(buf[3+i]) << (8 * i)
		}
		dsz := 0
		for bit := 0; bit < 32; bit++ {
			if flags&(1<<bit) != 0 {
				dsz += compactFieldSizes[bit]
			}
		}
		return 3 + sh.maskLen + dsz, 0
	default:
		return 0, 0
	}
}

// Decoder разбирает непрерывный поток пакетов, склеивая фрагменты (payload кадров).
type Decoder struct {
	buf    []byte
	offset int64
}

// NewDecoder создаёт декодер потока.
func NewDecoder() *Decoder {
	return &Decoder{}
}

// Feed добавляет очередной фрагмент потока и возвращает все полностью
// разобранные пакеты. При ошибке возвращает уже разобранные пакеты вместе с ошибкой.
func (d *Decoder) Feed(chunk []byte) ([]Packet, error) {
	d.buf = append(d.buf, chunk...)
	var pkts []Packet
	for len(d.buf) > 0 {
		t := d.buf[0]
		if shapes[t].kind == kindUnknown {
			return pkts, &UnknownTypeError{Type: t, Offset: d.offset}
		}
		size, _ := packetSize(t, d.buf)
		if size == 0 || len(d.buf) < size {
			break
		}
		payload := make([]byte, size-1)
		copy(payload, d.buf[1:size])
		pkts = append(pkts, Packet{Type: t, Payload: payload})
		d.buf = d.buf[size:]
		d.offset += int64(size)
	}
	if len(d.buf) == 0 {
		d.buf = nil
	}
	return pkts, nil
}

// Buffered возвращает число байт незавершённого пакета в буфере.
func (d *Decoder) Buffered() int {
	return len(d.buf)
}

// Offset возвращает смещение в потоке начала данных в буфере (или конца потока).
func (d *Decoder) Offset() int64 {
	return d.offset
}

// End проверяет, что поток не оборвался посреди пакета.
func (d *Decoder) End() error {
	if len(d.buf) == 0 {
		return nil
	}
	t := d.buf[0]
	if shapes[t].kind == kindUnknown {
		return &UnknownTypeError{Type: t, Offset: d.offset}
	}
	size, need := packetSize(t, d.buf)
	if size == 0 {
		return &TruncatedError{Type: t, Offset: d.offset, Need: need, Have: len(d.buf)}
	}
	if len(d.buf) < size {
		return &TruncatedError{Type: t, Offset: d.offset, Need: size, Have: len(d.buf)}
	}
	return nil
}

// Encode собирает пакет в байты провода и проверяет соответствие класса.
func Encode(p Packet) ([]byte, error) {
	if shapes[p.Type].kind == kindUnknown {
		return nil, &UnknownTypeError{Type: p.Type, Offset: 0}
	}
	raw := make([]byte, 1+len(p.Payload))
	raw[0] = p.Type
	copy(raw[1:], p.Payload)
	size, need := packetSize(p.Type, raw)
	if size == 0 {
		return nil, fmt.Errorf("кодек: пакет типа 0x%02x: недостаточно байт заголовка (нужно %d, есть %d)", p.Type, need, len(raw))
	}
	if len(raw) != size {
		return nil, &InvalidLengthError{Type: p.Type, Put: len(raw), Want: size}
	}
	return raw, nil
}
