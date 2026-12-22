package bot_test

import (
	"context"

	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"rom-bot/internal/bot"
	"rom-bot/internal/config"
	"rom-bot/internal/game"
	"rom-bot/internal/protocol/fake"
	_ "rom-bot/internal/scenario/follow"
	_ "rom-bot/internal/scenario/greeter"
	_ "rom-bot/internal/scenario/pingpong"
)

// recorder запоминает действия, отправленные ботом через адаптер.
type recorder struct {
	game.Client
	sent chan game.Action
}

func (r *recorder) Send(ctx context.Context, a game.Action) error {
	if err := r.Client.Send(ctx, a); err != nil {
		return err
	}
	r.sent <- a
	return nil
}

func testConfig(scenarioName string) config.Config {
	return config.Config{
		Bot:      config.Bot{Name: "helper-bot", Scenario: scenarioName, DataDir: "data"},
		Server:   config.Server{Protocol: "fake", Address: "127.0.0.1:0"},
		Scenario: config.Scenario{Master: "Хозяин", Distance: 3, Band: 1},
	}
}

func newTestBot(t *testing.T, scenarioName string) (*bot.Bot, *recorder) {
	t.Helper()
	cfg := testConfig(scenarioName)
	log := slog.New(slog.DiscardHandler)
	fc, err := fake.New(game.Config{Player: cfg.Bot.Name}, log)
	if err != nil {
		t.Fatal(err)
	}
	rec := &recorder{Client: fc, sent: make(chan game.Action, 16)}
	b, err := bot.New(cfg, rec, log, "1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	b.Console = strings.NewReader("")
	return b, rec
}

func waitAction(t *testing.T, ch <-chan game.Action, want string) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case a := <-ch:
			if s, ok := a.(game.Say); ok && s.Text == want {
				return
			}
		case <-deadline:
			t.Fatalf("не дождались действия Say{%q}", want)
		}
	}
}

func stopBot(t *testing.T, b *bot.Bot, cancel context.CancelFunc, done <-chan error) {
	t.Helper()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run не остановился")
	}
}

func TestBotGreeter(t *testing.T) {
	b, rec := newTestBot(t, "greeter")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- b.Run(ctx) }()

	waitAction(t, rec.sent, "Привет, бот helper-bot 1.2.3 подключился")
	stopBot(t, b, cancel, done)
}

func TestBotPingPong(t *testing.T) {
	b, rec := newTestBot(t, "ping-pong")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- b.Run(ctx) }()

	// fake после входа присылает «пинг» от Tester — ждём ответ «понг».
	waitAction(t, rec.sent, "понг")
	stopBot(t, b, cancel, done)
}

func TestBotConsoleSayAndQuit(t *testing.T) {
	b, rec := newTestBot(t, "greeter")
	b.Console = strings.NewReader("say тест из консоли\nquit\n")
	done := make(chan error, 1)
	go func() { done <- b.Run(context.Background()) }()

	waitAction(t, rec.sent, "тест из консоли")

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run не остановился по команде quit")
	}
}

// followTap дублирует события мира для проверки и запоминает приказы.
type followTap struct {
	game.Client
	sent      chan game.Action
	botEvents chan game.Event
	tap       chan game.Event
	once      sync.Once
}

func (t *followTap) Events() <-chan game.Event {
	t.once.Do(func() {
		go func() {
			defer close(t.botEvents)
			for ev := range t.Client.Events() {
				t.botEvents <- ev
				select {
				case t.tap <- ev:
				default:
				}
			}
		}()
	})
	return t.botEvents
}

func (t *followTap) Send(ctx context.Context, a game.Action) error {
	if err := t.Client.Send(ctx, a); err != nil {
		return err
	}
	select {
	case t.sent <- a:
	default:
	}
	return nil
}

func TestBotFollow(t *testing.T) {
	cfg := testConfig("follow")
	log := slog.New(slog.DiscardHandler)
	fc, err := fake.New(game.Config{Player: cfg.Bot.Name}, log)
	if err != nil {
		t.Fatal(err)
	}
	tap := &followTap{
		Client:    fc,
		sent:      make(chan game.Action, 64),
		botEvents: make(chan game.Event, 128),
		tap:       make(chan game.Event, 1024),
	}
	b, err := bot.New(cfg, tap, log, "1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	b.Console = strings.NewReader("")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- b.Run(ctx) }()

	listening := false
	var botPos, masterPos game.Position
	var lastTarget game.Position
	var hasLast, resetSince, inRing bool
	deadline := time.After(6 * time.Second)
loop:
	for {
		select {
		case a := <-tap.sent:
			mv, ok := a.(game.MoveTo)
			if !ok {
				continue
			}
			if mv.Unit != 1 {
				t.Fatalf("MoveTo чужого юнита %d", mv.Unit)
			}
			if !hasLast {
				if mv.To != (game.Position{X: 7, Y: 2}) {
					t.Fatalf("первая цель = %+v, ожидалось (7,2)", mv.To)
				}
				listening = true
			}
			if mv.To == lastTarget && !resetSince {
				t.Fatalf("повторный MoveTo в ту же цель %+v без сброса", mv.To)
			}
			lastTarget = mv.To
			hasLast = true
			resetSince = false
		case ev := <-tap.tap:
			switch e := ev.(type) {
			case game.WorldUpdated:
				for _, ent := range e.Entities {
					switch {
					case ent.ID == e.Self:
						botPos = ent.Pos
					case ent.Name == "Хозяин":
						masterPos = ent.Pos
					}
				}
			case game.EntityMoved:
				if e.ID == 1 {
					botPos = e.Pos
				}
				if e.ID == 2 {
					masterPos = e.Pos
				}
			}
			dist := max(absInt(botPos.X-masterPos.X), absInt(botPos.Y-masterPos.Y))
			if dist == 0 || (dist >= cfg.Scenario.Distance-cfg.Scenario.Band && dist <= cfg.Scenario.Distance+cfg.Scenario.Band) {
				resetSince = true
			}
			if listening && dist >= 2 && dist <= 4 {
				inRing = true
				break loop
			}
		case <-deadline:
			break loop
		}
	}
	if !inRing {
		t.Fatal("бот не вошёл в кольцо вокруг хозяина")
	}
	stopBot(t, b, cancel, done)
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
