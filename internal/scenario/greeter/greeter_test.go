package greeter

import (
	"testing"

	"rom-bot/internal/game"
	"rom-bot/internal/scenario"
)

func TestGreeterSaysHelloOnJoin(t *testing.T) {
	sc := New(scenario.Deps{BotName: "helper-bot", Version: "1.2.3"})
	if sc.Name() != "greeter" {
		t.Fatalf("имя сценария = %q", sc.Name())
	}
	acts := sc.OnEvent(nil, game.Joined{Game: game.GameInfo{Name: "Игра"}})
	if len(acts) != 1 {
		t.Fatalf("действий = %d, ожидалось 1", len(acts))
	}
	say, ok := acts[0].(game.Say)
	if !ok {
		t.Fatalf("действие = %T, ожидалось game.Say", acts[0])
	}
	if say.Text != "Привет, бот helper-bot 1.2.3 подключился" {
		t.Fatalf("текст = %q", say.Text)
	}
	if acts := sc.OnEvent(nil, game.ChatMessage{Sender: "Tester", Text: "привет"}); len(acts) != 0 {
		t.Fatalf("на чат действий = %d, ожидалось 0", len(acts))
	}
}
