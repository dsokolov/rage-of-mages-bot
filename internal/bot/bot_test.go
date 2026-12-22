package bot_test

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"rom-bot/internal/bot"
	"rom-bot/internal/config"
	"rom-bot/internal/game"
	"rom-bot/internal/protocol/fake"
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

func newTestBot(t *testing.T, scenarioName string) (*bot.Bot, *recorder) {
	t.Helper()
	cfg := config.Config{
		Bot:    config.Bot{Name: "helper-bot", Scenario: scenarioName, DataDir: "data"},
		Server: config.Server{Protocol: "fake", Address: "127.0.0.1:0"},
	}
	log := slog.New(slog.DiscardHandler)
	fc, err := fake.New(game.Config{}, log)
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

func TestBotGreeter(t *testing.T) {
	b, rec := newTestBot(t, "greeter")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- b.Run(ctx) }()

	waitAction(t, rec.sent, "Привет, бот helper-bot 1.2.3 подключился")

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

func TestBotPingPong(t *testing.T) {
	b, rec := newTestBot(t, "ping-pong")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- b.Run(ctx) }()

	// fake после входа присылает «пинг» от Tester — ждём ответ «понг».
	waitAction(t, rec.sent, "понг")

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
