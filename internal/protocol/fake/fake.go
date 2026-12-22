// Package fake — отладочный адаптер без сети: одна «игра» в лобби,
// после входа присылает приветствие и через короткую паузу сообщение «пинг»
// от тестового собеседника. Нужен для демонстрации и тестов сценариев.
package fake

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"rom-bot/internal/game"
	"rom-bot/internal/protocol"
)

const name = "fake"

func init() { protocol.Register(name, New) }

const (
	pingDelay = 300 * time.Millisecond
	gameID    = "fake-1"
	gameName  = "Тестовая игра"
)

type Client struct {
	log *slog.Logger

	mu     sync.Mutex
	events chan game.Event
	ctx    context.Context
	cancel context.CancelFunc
	joined bool
}

func New(_ game.Config, log *slog.Logger) (game.Client, error) {
	return &Client{log: log, events: make(chan game.Event, 16)}, nil
}

func (c *Client) Connect(_ context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx != nil {
		return errors.New("fake: уже подключено")
	}
	c.ctx, c.cancel = context.WithCancel(context.Background())
	return nil
}

func (c *Client) Games(_ context.Context) ([]game.GameInfo, error) {
	return []game.GameInfo{{ID: gameID, Name: gameName, Players: 1, InProgress: true}}, nil
}

func (c *Client) Join(_ context.Context, id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx == nil {
		return errors.New("fake: вход до подключения")
	}
	if c.joined {
		return errors.New("fake: вход уже выполнен")
	}
	c.joined = true
	go c.script(c.ctx, id)
	return nil
}

func (c *Client) script(ctx context.Context, id string) {
	defer close(c.events)
	emit := func(ev game.Event) bool {
		select {
		case c.events <- ev:
			return true
		case <-ctx.Done():
			return false
		}
	}
	if !emit(game.Joined{Game: game.GameInfo{ID: id, Name: gameName, Players: 2, InProgress: true}}) {
		return
	}
	timer := time.NewTimer(pingDelay)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		return
	}
	emit(game.ChatMessage{Sender: "Tester", Text: "пинг"})
	<-ctx.Done()
}

func (c *Client) Send(_ context.Context, a game.Action) error {
	switch a := a.(type) {
	case game.Say:
		c.log.Debug("fake: действие say", "текст", a.Text)
		return nil
	default:
		return fmt.Errorf("fake: действие %T не поддерживается", a)
	}
}

func (c *Client) Events() <-chan game.Event { return c.events }

func (c *Client) Close() error {
	c.mu.Lock()
	cancel := c.cancel
	c.cancel = nil
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}
