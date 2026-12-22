package charset

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestDecodeName(t *testing.T) {
	got := Decode([]byte{0x90, 0xA5, 0xAD, 0xA8, 0xA5, 0xE1, 0xE2, 0xA0})
	if want := "Рениеста"; got != want {
		t.Fatalf("Decode = %q, хочу %q", got, want)
	}
}

func TestEncodeDecodeCyrillic(t *testing.T) {
	cases := []struct {
		text string
		want []byte
	}{
		{"пинг", []byte{0xAF, 0xA8, 0xAD, 0xA3}},
		{"понг", []byte{0xAF, 0xAE, 0xAD, 0xA3}},
		{"Привет, бот!", []byte{0x8F, 0xE0, 0xA8, 0xA2, 0xA5, 0xE2, 0x2C, 0x20, 0xA1, 0xAE, 0xE2, 0x21}},
		{"hello bot", []byte("hello bot")},
		{"", []byte{}},
	}
	for _, tc := range cases {
		got, err := Encode(tc.text)
		if err != nil {
			t.Fatalf("Encode(%q): %v", tc.text, err)
		}
		if !bytes.Equal(got, tc.want) {
			t.Errorf("Encode(%q) = % x, хочу % x", tc.text, got, tc.want)
		}
		if back := Decode(got); back != tc.text {
			t.Errorf("Decode(Encode(%q)) = %q", tc.text, back)
		}
	}
}

func TestEncodeUnsupportedRune(t *testing.T) {
	for _, s := range []string{"привет…", "бот 😀", "中文"} {
		got, err := Encode(s)
		if err == nil {
			t.Errorf("Encode(%q) = % x, ожидалась ошибка", s, got)
			continue
		}
		if got != nil {
			t.Errorf("Encode(%q) вернул данные вместе с ошибкой: % x", s, got)
		}
		var ue *UnsupportedRuneError
		if !errors.As(err, &ue) {
			t.Errorf("Encode(%q): ошибка %T, ожидался *UnsupportedRuneError", s, err)
		}
	}
}

func TestEncodeUnsupportedRuneDetails(t *testing.T) {
	_, err := Encode("да…")
	var ue *UnsupportedRuneError
	if !errors.As(err, &ue) {
		t.Fatalf("ошибка %v, ожидался *UnsupportedRuneError", err)
	}
	if ue.Rune != '…' {
		t.Errorf("Rune = %q, хочу '…'", ue.Rune)
	}
	if ue.Offset != len("да") {
		t.Errorf("Offset = %d, хочу %d", ue.Offset, len("да"))
	}
}

func TestEncodeMaxNameBytes(t *testing.T) {
	// 31 байт в cp866 — граница имени в профиле 0x02.
	name := strings.Repeat("а", 30) + "a"
	enc, err := Encode(name)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if len(enc) != MaxNameBytes {
		t.Fatalf("длина = %d, хочу %d", len(enc), MaxNameBytes)
	}
}
