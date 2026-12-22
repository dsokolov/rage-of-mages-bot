package codec

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

func leDword(v uint32) []byte {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], v)
	return b[:]
}

func leWord(v uint16) []byte {
	var b [2]byte
	binary.LittleEndian.PutUint16(b[:], v)
	return b[:]
}

func roundTripPackets(t *testing.T) []Packet {
	t.Helper()
	profile := make([]byte, 44)
	copy(profile, []byte{0xf3, 0x93, 0xeb, 0xb5, 0x1f, 0, 0, 0, 1, 0, 0, 0, 0x90, 0xa5, 0xad, 0xa8, 0xa5, 0xe1, 0xe2, 0xa0, 0})

	strPayload := append(leDword(0), 0x09)
	strPayload = append(strPayload, []byte("hello bot")...)
	strPayload = append(strPayload, 0)

	v76Data := []byte{0x85, 0x06, 0x01, 0x0c, 0x00, 0x6d, 0x00, 0x03, 0x00, 0x0d, 0x81, 0x01}

	compact6c := append(leWord(0x0685), 0x01, 0x00, 0x00, 0x00)
	compact6c = append(compact6c, 0xaa, 0xbb)

	compact6e := append(leWord(0x0685), 0x03)
	compact6e = append(compact6e, 1, 2, 3, 4)

	compact6f := append(leWord(0x0685), 0x0c, 0x00)
	compact6f = append(compact6f, 1, 2, 3, 4, 5)

	compact70 := append(leWord(0x0685), 0x11, 0x00, 0x01)
	compact70 = append(compact70, 1, 2, 3, 4)

	return []Packet{
		{Type: 0x03},                        // fixed 1
		{Type: 0x32, Payload: []byte{1, 2}}, // fixed 3
		{Type: 0x16, Payload: []byte{0x86, 0x00, 0x7b, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01, 0x85, 0x06}}, // 10+2N, N=1
		{Type: 0x22, Payload: []byte{1, 2, 3, 4, 5, 6, 7, 8, 9}},                                        // fixed 10
		{Type: 0x02, Payload: profile},                                                                  // профиль 45
		{Type: 0x48, Payload: []byte{0x15, 0x19, 0x21, 0x29, 0x02, 0xc1, 0, 0}},                         // fixed 9
		{Type: 0x6a, Payload: []byte{1, 2, 3, 4, 5, 6, 7, 8}},                                           // fixed 9
		{Type: 0x72, Payload: []byte{1, 2, 3, 4, 5, 6, 7, 8}},                                           // fixed 9
		{Type: 0x64, Payload: leDword(1)},                                                               // 5+dword
		{Type: 0x91, Payload: strPayload},                                                               // строка 7+L
		{Type: 0x86, Payload: []byte{1, 2, 3, 4, 5, 6, 7}},                                              // fixed 8
		{Type: 0x88, Payload: []byte{1, 2, 3}},                                                          // fixed 4
		{Type: 0x87, Payload: make([]byte, 18)},                                                         // fixed 19
		{Type: 0x82, Payload: make([]byte, 10)},                                                         // fixed 11
		{Type: 0x9c, Payload: make([]byte, 26)},                                                         // fixed 27
		{Type: 0x38, Payload: []byte{2, 0, 0, 0, 0xaa, 0xbb, 0xcc, 0xdd}},                               // 5+2C, C=2
		{Type: 0x76, Payload: v76Data},                                                                  // 10+W, W=3
		{Type: 0x76, Payload: []byte{1, 2, 3, 0, 0, 0, 0, 0, 0}},                                        // 10+W, счётчик 0
		{Type: 0x6c, Payload: compact6c},                                                                // компакт E=4
		{Type: 0x6e, Payload: compact6e},                                                                // компакт E=1
		{Type: 0x6f, Payload: compact6f},                                                                // компакт E=2
		{Type: 0x70, Payload: compact70},                                                                // компакт E=3
	}
}

func TestEncodeRoundTrip(t *testing.T) {
	packets := roundTripPackets(t)
	var stream []byte
	for _, p := range packets {
		raw, err := Encode(p)
		if err != nil {
			t.Fatalf("Encode(0x%02x): %v", p.Type, err)
		}
		if raw[0] != p.Type || !bytes.Equal(raw[1:], p.Payload) {
			t.Fatalf("Encode(0x%02x) = % x", p.Type, raw)
		}
		stream = append(stream, raw...)
	}

	// Разбор всего потока одним куском.
	dec := NewDecoder()
	got, err := dec.Feed(stream)
	if err != nil {
		t.Fatalf("Feed(all): %v", err)
	}
	if err := dec.End(); err != nil {
		t.Fatalf("End: %v", err)
	}
	if len(got) != len(packets) {
		t.Fatalf("пакетов %d, ожидалось %d", len(got), len(packets))
	}
	for i := range packets {
		if got[i].Type != packets[i].Type || !bytes.Equal(got[i].Payload, packets[i].Payload) {
			t.Errorf("пакет %d: получено %+v, ожидалось %+v", i, got[i], packets[i])
		}
	}

	// Побайтовая подача потока.
	dec = NewDecoder()
	var bytewise []Packet
	for i := 0; i < len(stream); i++ {
		pkts, err := dec.Feed(stream[i : i+1])
		if err != nil {
			t.Fatalf("Feed(byte %d): %v", i, err)
		}
		bytewise = append(bytewise, pkts...)
	}
	if err := dec.End(); err != nil {
		t.Fatalf("End: %v", err)
	}
	if len(bytewise) != len(packets) {
		t.Fatalf("побайтово разобрано %d пакетов, ожидалось %d", len(bytewise), len(packets))
	}
	for i := range packets {
		if bytewise[i].Type != packets[i].Type || !bytes.Equal(bytewise[i].Payload, packets[i].Payload) {
			t.Errorf("побайтово пакет %d: получено %+v, ожидалось %+v", i, bytewise[i], packets[i])
		}
	}
}

func TestEncodeRejectsInvalidLength(t *testing.T) {
	cases := []struct {
		name string
		pkt  Packet
	}{
		{"fixed 9 короткий", Packet{Type: 0x48, Payload: []byte{1, 2, 3}}},
		{"fixed 9 длинный", Packet{Type: 0x48, Payload: make([]byte, 9)}},
		{"профиль 0x02 короткий", Packet{Type: 0x02, Payload: make([]byte, 10)}},
		{"строка L не совпадает", Packet{Type: 0x91, Payload: []byte{0, 0, 0, 0, 5, 'a', 0}}},
		{"5+2C не совпадает", Packet{Type: 0x38, Payload: []byte{3, 0, 0, 0, 1, 2}}},
		{"компакт не совпадает", Packet{Type: 0x6e, Payload: []byte{0, 0, 1, 'a'}}},
	}
	for _, tc := range cases {
		_, err := Encode(tc.pkt)
		var ile *InvalidLengthError
		if !errors.As(err, &ile) {
			t.Errorf("%s: ожидалась InvalidLengthError, получено: %v", tc.name, err)
		}
	}
}

func TestEncodeUnknownType(t *testing.T) {
	_, err := Encode(Packet{Type: 0x01})
	var ute *UnknownTypeError
	if !errors.As(err, &ute) || ute.Type != 0x01 {
		t.Fatalf("ожидалась UnknownTypeError для 0x01, получено: %v", err)
	}
}
