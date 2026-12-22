// Package pingpong — сценарий v2: отвечает «понг»/«pong» на «пинг»/«ping» в чате.
package pingpong

import (
	"strings"

	"rom-bot/internal/game"
	"rom-bot/internal/scenario"
)

const name = "ping-pong"

func init() { scenario.Register(name, New) }

type Scenario struct {
	botName string
}

func New(d scenario.Deps) scenario.Behavior {
	return &Scenario{botName: d.BotName}
}

func (s *Scenario) Name() string { return name }

var replies = map[string]string{
	"пинг": "понг",
	"ping": "pong",
}

func (s *Scenario) OnEvent(_ game.WorldView, ev game.Event) []game.Order {
	msg, ok := ev.(game.ChatMessage)
	if !ok || msg.Sender == s.botName {
		return nil
	}
	reply, ok := replies[strings.ToLower(strings.TrimSpace(msg.Text))]
	if !ok {
		return nil
	}
	return []game.Order{game.Say{Text: reply}}
}
