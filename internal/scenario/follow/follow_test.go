package follow_test

import (
	"testing"

	"rom-bot/internal/game"
	"rom-bot/internal/logic"
	"rom-bot/internal/scenario"
	"rom-bot/internal/scenario/follow"
)

const masterName = "Хозяин"

func newFollow(master string, distance, band int) *logic.Logic {
	return logic.New(follow.New(scenario.Deps{Settings: scenario.Settings{
		Master:   master,
		Distance: distance,
		Band:     band,
	}}))
}

func snapshot(self, master game.Position, extra ...game.Entity) game.WorldUpdated {
	entities := []game.Entity{
		{ID: 1, Name: "bot", Kind: "герой", Pos: self},
		{ID: 2, Name: masterName, Kind: "герой", Pos: master},
	}
	entities = append(entities, extra...)
	return game.WorldUpdated{Self: 1, Entities: entities}
}

func wantMoveTo(t *testing.T, orders []game.Order, to game.Position) {
	t.Helper()
	if len(orders) != 1 {
		t.Fatalf("приказов = %d (%v), ожидался один MoveTo в %+v", len(orders), orders, to)
	}
	mv, ok := orders[0].(game.MoveTo)
	if !ok {
		t.Fatalf("приказ = %T, ожидался MoveTo", orders[0])
	}
	if mv.Unit != 1 {
		t.Fatalf("юнит = %d, ожидался 1", mv.Unit)
	}
	if mv.To != to {
		t.Fatalf("цель = %+v, ожидалось %+v", mv.To, to)
	}
}

func wantNoOrders(t *testing.T, orders []game.Order) {
	t.Helper()
	if len(orders) != 0 {
		t.Fatalf("ожидалось 0 приказов, получено %v", orders)
	}
}

func TestRingScenarios(t *testing.T) {
	cases := []struct {
		name      string
		master    game.Position
		self      game.Position
		distance  int
		band      int
		want      *game.Position
	}{
		{name: "слишком далеко", master: game.Position{X: 0, Y: 0}, self: game.Position{X: 10, Y: 0}, distance: 3, band: 1, want: &game.Position{X: 3, Y: 0}},
		{name: "слишком близко", master: game.Position{X: 0, Y: 0}, self: game.Position{X: 1, Y: 0}, distance: 3, band: 1, want: &game.Position{X: 3, Y: 0}},
		{name: "наклонный луч", master: game.Position{X: 0, Y: 0}, self: game.Position{X: 10, Y: 5}, distance: 3, band: 1, want: &game.Position{X: 3, Y: 2}},
		{name: "внутри кольца ниже", master: game.Position{X: 0, Y: 0}, self: game.Position{X: 2, Y: 0}, distance: 3, band: 1},
		{name: "внутри кольца выше", master: game.Position{X: 0, Y: 0}, self: game.Position{X: 4, Y: 0}, distance: 3, band: 1},
		{name: "позиции совпали", master: game.Position{X: 2, Y: 2}, self: game.Position{X: 2, Y: 2}, distance: 3, band: 1},
		{name: "диагональ по большей оси", master: game.Position{X: 0, Y: 0}, self: game.Position{X: 6, Y: 2}, distance: 3, band: 0, want: &game.Position{X: 3, Y: 1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l := newFollow(masterName, tc.distance, tc.band)
			orders := l.Step(snapshot(tc.self, tc.master))
			if tc.want == nil {
				wantNoOrders(t, orders)
				return
			}
			wantMoveTo(t, orders, *tc.want)
		})
	}
}

func TestFindByName(t *testing.T) {
	l := newFollow(masterName, 3, 1)
	orders := l.Step(snapshot(
		game.Position{X: 10, Y: 0},
		game.Position{X: 0, Y: 0},
		game.Entity{ID: 3, Name: "Другой", Kind: "герой", Pos: game.Position{X: 5, Y: 0}},
	))
	wantMoveTo(t, orders, game.Position{X: 3, Y: 0})
}

func TestWaitingWithoutEntities(t *testing.T) {
	l := newFollow(masterName, 3, 1)
	wantNoOrders(t, l.Step(game.Tick{Value: 1}))

	l.Step(game.WorldUpdated{
		Self:     1,
		Entities: []game.Entity{{ID: 1, Name: "bot", Kind: "герой", Pos: game.Position{X: 10, Y: 0}}},
	})
	wantNoOrders(t, l.Step(game.Tick{Value: 2}))

	orders := l.Step(snapshot(game.Position{X: 10, Y: 0}, game.Position{X: 0, Y: 0}))
	wantMoveTo(t, orders, game.Position{X: 3, Y: 0})
}

func TestDeduplication(t *testing.T) {
	l := newFollow(masterName, 3, 1)
	wantMoveTo(t, l.Step(snapshot(game.Position{X: 10, Y: 0}, game.Position{X: 0, Y: 0})), game.Position{X: 3, Y: 0})
	wantNoOrders(t, l.Step(game.Tick{Value: 1}))
	wantNoOrders(t, l.Step(game.Tick{Value: 2}))

	// Хозяин сдвинулся так, что цель изменилась: (0,0) -> (0,2).
	wantMoveTo(t, l.Step(game.EntityMoved{ID: 2, Pos: game.Position{X: 0, Y: 2}}), game.Position{X: 3, Y: 1})
	wantNoOrders(t, l.Step(game.Tick{Value: 3}))
}

func TestResetOnRingEntry(t *testing.T) {
	l := newFollow(masterName, 3, 1)
	wantMoveTo(t, l.Step(snapshot(game.Position{X: 10, Y: 0}, game.Position{X: 0, Y: 0})), game.Position{X: 3, Y: 0})

	// Вошёл в кольцо — цель сбрасывается, приказов нет.
	wantNoOrders(t, l.Step(game.EntityMoved{ID: 1, Pos: game.Position{X: 3, Y: 0}}))
	// Вышел за кольцо — тот же приказ снова допустим.
	wantMoveTo(t, l.Step(game.EntityMoved{ID: 1, Pos: game.Position{X: 6, Y: 0}}), game.Position{X: 3, Y: 0})
}

func TestResetOnCoincide(t *testing.T) {
	l := newFollow(masterName, 3, 1)
	wantMoveTo(t, l.Step(snapshot(game.Position{X: 10, Y: 0}, game.Position{X: 0, Y: 0})), game.Position{X: 3, Y: 0})
	wantNoOrders(t, l.Step(game.EntityMoved{ID: 1, Pos: game.Position{X: 0, Y: 0}}))
	wantMoveTo(t, l.Step(game.EntityMoved{ID: 1, Pos: game.Position{X: 6, Y: 0}}), game.Position{X: 3, Y: 0})
}

func TestResetOnMasterDisappear(t *testing.T) {
	l := newFollow(masterName, 3, 1)
	wantMoveTo(t, l.Step(snapshot(game.Position{X: 10, Y: 0}, game.Position{X: 0, Y: 0})), game.Position{X: 3, Y: 0})
	wantNoOrders(t, l.Step(game.WorldUpdated{
		Self:     1,
		Entities: []game.Entity{{ID: 1, Name: "bot", Kind: "герой", Pos: game.Position{X: 10, Y: 0}}},
	}))
	wantMoveTo(t, l.Step(snapshot(game.Position{X: 10, Y: 0}, game.Position{X: 0, Y: 0})), game.Position{X: 3, Y: 0})
}

func TestNonTargetEventsSilent(t *testing.T) {
	l := newFollow(masterName, 3, 1)
	wantNoOrders(t, l.Step(game.Joined{}))
	wantNoOrders(t, l.Step(game.ChatMessage{Sender: "Игрок", Text: "привет"}))
	wantMoveTo(t, l.Step(snapshot(game.Position{X: 10, Y: 0}, game.Position{X: 0, Y: 0})), game.Position{X: 3, Y: 0})
	wantNoOrders(t, l.Step(game.ChatMessage{Sender: "Игрок", Text: "пинг"}))
	wantNoOrders(t, l.Step(game.Joined{}))
}
