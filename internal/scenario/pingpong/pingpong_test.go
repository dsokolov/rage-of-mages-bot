package pingpong

import (
	"testing"

	"rom-bot/internal/game"
	"rom-bot/internal/scenario"
)

func TestPingPong(t *testing.T) {
	sc := New(scenario.Deps{BotName: "helper-bot"})
	cases := []struct {
		name string
		msg  game.ChatMessage
		want string
	}{
		{"рус пинг", game.ChatMessage{Sender: "Игрок", Text: "пинг"}, "понг"},
		{"англ ping", game.ChatMessage{Sender: "Player", Text: "ping"}, "pong"},
		{"регистр и пробелы", game.ChatMessage{Sender: "Игрок", Text: "  ПИНГ "}, "понг"},
		{"своё сообщение", game.ChatMessage{Sender: "helper-bot", Text: "пинг"}, ""},
		{"другое слово", game.ChatMessage{Sender: "Игрок", Text: "привет"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			acts := sc.OnEvent(nil, tc.msg)
			if tc.want == "" {
				if len(acts) != 0 {
					t.Fatalf("ожидалось 0 действий, получено %v", acts)
				}
				return
			}
			if len(acts) != 1 {
				t.Fatalf("действий = %d, ожидалось 1", len(acts))
			}
			say, ok := acts[0].(game.Say)
			if !ok || say.Text != tc.want {
				t.Fatalf("действие = %#v, ожидалось Say{%q}", acts[0], tc.want)
			}
		})
	}
}
