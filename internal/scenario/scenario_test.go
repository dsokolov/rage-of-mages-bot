package scenario_test

import (
	"slices"
	"strings"
	"testing"

	"rom-bot/internal/scenario"
	_ "rom-bot/internal/scenario/follow"
	_ "rom-bot/internal/scenario/greeter"
	_ "rom-bot/internal/scenario/pingpong"
)

func TestRegistry(t *testing.T) {
	names := scenario.Names()
	for _, want := range []string{"follow", "greeter", "ping-pong"} {
		if !slices.Contains(names, want) {
			t.Fatalf("в реестре нет сценария %q: %v", want, names)
		}
	}

	sc, err := scenario.New("greeter", scenario.Deps{BotName: "b", Version: "v"})
	if err != nil {
		t.Fatalf("New(greeter): %v", err)
	}
	if sc.Name() != "greeter" {
		t.Fatalf("имя = %q", sc.Name())
	}

	_, err = scenario.New("nope", scenario.Deps{})
	if err == nil || !strings.Contains(err.Error(), "greeter") {
		t.Fatalf("ожидалась ошибка со списком сценариев, получено: %v", err)
	}
}
