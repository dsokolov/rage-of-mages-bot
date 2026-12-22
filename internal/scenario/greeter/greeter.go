// Package greeter — сценарий v1: приветствие в чате после входа в игру.
package greeter

import (
	"fmt"

	"rom-bot/internal/game"
	"rom-bot/internal/scenario"
)

const name = "greeter"

func init() { scenario.Register(name, New) }

type Scenario struct {
	botName string
	version string
}

func New(d scenario.Deps) scenario.Scenario {
	return &Scenario{botName: d.BotName, version: d.Version}
}

func (s *Scenario) Name() string { return name }

func (s *Scenario) Handle(ev game.Event) []game.Action {
	if _, ok := ev.(game.Joined); !ok {
		return nil
	}
	text := fmt.Sprintf("Привет, бот %s %s подключился", s.botName, s.version)
	return []game.Action{game.Say{Text: text}}
}
