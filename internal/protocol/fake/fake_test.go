package fake_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"rom-bot/internal/game"
	"rom-bot/internal/protocol/fake"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newJoinedClient(t *testing.T) game.Client {
	t.Helper()
	c, err := fake.New(game.Config{Player: "helper-bot"}, testLogger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if err := c.Join(ctx, "fake-1"); err != nil {
		t.Fatalf("Join: %v", err)
	}
	return c
}

func nextEvent(t *testing.T, ch <-chan game.Event, timeout time.Duration) game.Event {
	t.Helper()
	select {
	case ev, ok := <-ch:
		if !ok {
			t.Fatal("канал событий закрыт")
		}
		return ev
	case <-time.After(timeout):
		t.Fatal("событие не доставлено")
		return nil
	}
}

func waitSnapshot(t *testing.T, ch <-chan game.Event) game.WorldUpdated {
	t.Helper()
	joined := false
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-ch:
			switch e := ev.(type) {
			case game.Joined:
				joined = true
			case game.WorldUpdated:
				if !joined {
					t.Fatal("WorldUpdated раньше Joined")
				}
				return e
			}
		case <-deadline:
			t.Fatal("снимок мира не доставлен")
		}
	}
}

func TestSnapshotAndPing(t *testing.T) {
	c := newJoinedClient(t)
	ch := c.Events()
	if _, ok := nextEvent(t, ch, time.Second).(game.Joined); !ok {
		t.Fatal("ожидалось Joined")
	}
	snap, ok := nextEvent(t, ch, time.Second).(game.WorldUpdated)
	if !ok {
		t.Fatal("ожидалось WorldUpdated")
	}
	if snap.Self != 1 || len(snap.Entities) != 2 {
		t.Fatalf("снимок = %+v", snap)
	}
	var bot, master *game.Entity
	for i := range snap.Entities {
		switch snap.Entities[i].Name {
		case "helper-bot":
			bot = &snap.Entities[i]
		case "Хозяин":
			master = &snap.Entities[i]
		}
	}
	if bot == nil || master == nil {
		t.Fatalf("в снимке нет бота или хозяина: %+v", snap.Entities)
	}
	if bot.ID != snap.Self {
		t.Fatalf("id бота = %d, Self = %d", bot.ID, snap.Self)
	}

	msg, ok := nextEvent(t, ch, time.Second).(game.ChatMessage)
	if !ok || msg.Sender != "Tester" || msg.Text != "пинг" {
		t.Fatalf("ожидался ChatMessage пинг от Tester, получено %#v", msg)
	}
}

func TestTicksAndMasterMovement(t *testing.T) {
	c := newJoinedClient(t)
	ch := c.Events()
	waitSnapshot(t, ch)

	var ticks int
	var positions []game.Position
	var lastTick uint64
	deadline := time.After(1500 * time.Millisecond)
	for done := false; !done; {
		select {
		case ev := <-ch:
			switch e := ev.(type) {
			case game.Tick:
				if e.Value <= lastTick {
					t.Fatalf("тик %d не больше предыдущего %d", e.Value, lastTick)
				}
				lastTick = e.Value
				ticks++
			case game.EntityMoved:
				if e.ID == 2 {
					positions = append(positions, e.Pos)
				}
			}
		case <-deadline:
			done = true
		}
	}
	if ticks < 2 {
		t.Fatalf("тиков = %d, ожидалось не меньше 2", ticks)
	}
	if len(positions) < 2 {
		t.Fatalf("перемещений хозяина = %d, ожидалось не меньше 2", len(positions))
	}
	prev := game.Position{X: 10, Y: 2}
	for i, p := range positions {
		if abs(p.X-prev.X)+abs(p.Y-prev.Y) != 1 {
			t.Fatalf("перемещение %d: %+v -> %+v не на клетку", i, prev, p)
		}
		prev = p
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func TestMoveTo(t *testing.T) {
	c := newJoinedClient(t)
	ch := c.Events()
	waitSnapshot(t, ch)

	ctx := context.Background()
	target := game.Position{X: 4, Y: 2}
	if err := c.Send(ctx, game.MoveTo{Unit: 1, To: target}); err != nil {
		t.Fatalf("Send(MoveTo): %v", err)
	}
	if err := c.Send(ctx, game.MoveTo{Unit: 2, To: target}); err == nil {
		t.Fatal("MoveTo хозяина: ожидалась ошибка")
	}
	if err := c.Send(ctx, game.MoveTo{Unit: 99, To: target}); err == nil {
		t.Fatal("MoveTo неизвестного юнита: ожидалась ошибка")
	}
	if err := c.Send(ctx, nil); err == nil {
		t.Fatal("неизвестный приказ: ожидалась ошибка")
	}
	if err := c.Send(ctx, game.Say{Text: "привет"}); err != nil {
		t.Fatalf("Send(Say): %v", err)
	}

	var moves []game.Position
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-ch:
			if mv, ok := ev.(game.EntityMoved); ok && mv.ID == 1 {
				moves = append(moves, mv.Pos)
				if mv.Pos == target {
					goto reached
				}
			}
		case <-deadline:
			t.Fatalf("бот не дошёл до цели %+v, позиции: %v", target, moves)
		}
	}
reached:
	want := []game.Position{{X: 3, Y: 2}, {X: 4, Y: 2}}
	if len(moves) != len(want) {
		t.Fatalf("перемещения бота = %v, ожидалось %v", moves, want)
	}
	for i := range want {
		if moves[i] != want[i] {
			t.Fatalf("перемещения бота = %v, ожидалось %v", moves, want)
		}
	}

	// На цели бот останавливается.
	stop := time.After(600 * time.Millisecond)
	for done := false; !done; {
		select {
		case ev := <-ch:
			if mv, ok := ev.(game.EntityMoved); ok && mv.ID == 1 {
				t.Fatalf("бот сдвинулся после цели: %+v", mv.Pos)
			}
		case <-stop:
			done = true
		}
	}
}
