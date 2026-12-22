// Package fake — отладочный адаптер без сети: одна «игра» в лобби,
// после входа — синтетический мир с ботом и хозяином, тики, движение
// хозяина по маршруту, приём MoveTo своего юнита и сообщение «пинг».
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
	pingDelay    = 300 * time.Millisecond
	tickInterval = 200 * time.Millisecond

	gameID   = "fake-1"
	gameName = "Тестовая игра"

	botID      game.EntityID = 1
	masterID   game.EntityID = 2
	masterName               = "Хозяин"
)

var (
	botStart    = game.Position{X: 2, Y: 2}
	masterStart = game.Position{X: 10, Y: 2}
	masterEnd   = game.Position{X: 16, Y: 2}
)

type Client struct {
	cfg game.Config
	log *slog.Logger

	mu     sync.Mutex
	events chan game.Event
	ctx    context.Context
	cancel context.CancelFunc
	joined bool

	botPos      game.Position
	masterPos   game.Position
	masterRight bool
	hasTarget   bool
	target      game.Position
}

func New(cfg game.Config, log *slog.Logger) (game.Client, error) {
	return &Client{
		cfg:         cfg,
		log:         log,
		events:      make(chan game.Event, 64),
		botPos:      botStart,
		masterPos:   masterStart,
		masterRight: true,
	}, nil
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
	c.mu.Lock()
	snapshot := game.WorldUpdated{
		Self: botID,
		Entities: []game.Entity{
			{ID: botID, Name: c.cfg.Player, Kind: "герой", Pos: c.botPos},
			{ID: masterID, Name: masterName, Kind: "герой", Pos: c.masterPos},
		},
	}
	c.mu.Unlock()
	if !emit(snapshot) {
		return
	}

	timer := time.NewTimer(pingDelay)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		return
	}
	if !emit(game.ChatMessage{Sender: "Tester", Text: "пинг"}) {
		return
	}

	ticker := time.NewTicker(tickInterval)
	defer ticker.Stop()
	var tick uint64
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		tick++
		events := c.stepWorld(tick)
		for _, ev := range events {
			if !emit(ev) {
				return
			}
		}
	}
}

// stepWorld двигает хозяина по маршруту и бота к цели за один тик.
func (c *Client) stepWorld(tick uint64) []game.Event {
	c.mu.Lock()
	defer c.mu.Unlock()
	events := make([]game.Event, 0, 4)
	events = append(events, game.Tick{Value: tick})

	if c.masterRight {
		c.masterPos.X++
		if c.masterPos.X >= masterEnd.X {
			c.masterRight = false
		}
	} else {
		c.masterPos.X--
		if c.masterPos.X <= masterStart.X {
			c.masterRight = true
		}
	}
	events = append(events, game.EntityMoved{ID: masterID, Pos: c.masterPos})

	if c.hasTarget && c.botPos != c.target {
		if c.botPos.X < c.target.X {
			c.botPos.X++
		} else if c.botPos.X > c.target.X {
			c.botPos.X--
		}
		if c.botPos.Y < c.target.Y {
			c.botPos.Y++
		} else if c.botPos.Y > c.target.Y {
			c.botPos.Y--
		}
		events = append(events, game.EntityMoved{ID: botID, Pos: c.botPos})
	}
	return events
}

func (c *Client) Send(_ context.Context, a game.Action) error {
	switch a := a.(type) {
	case game.Say:
		c.log.Debug("fake: действие say", "текст", a.Text)
		return nil
	case game.MoveTo:
		if a.Unit != botID {
			return fmt.Errorf("fake: MoveTo юнита %d не поддерживается (известен только свой юнит %d)", a.Unit, botID)
		}
		c.mu.Lock()
		c.target = a.To
		c.hasTarget = true
		c.mu.Unlock()
		c.log.Debug("fake: приказ движения", "клетка", a.To)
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
