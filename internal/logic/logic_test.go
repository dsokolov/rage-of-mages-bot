package logic_test

import (
	"testing"

	"rom-bot/internal/game"
	"rom-bot/internal/logic"
)

type stubBehavior struct {
	orders []game.Order
	seen   []game.Entity
}

func (s *stubBehavior) Name() string { return "stub" }

func (s *stubBehavior) OnEvent(view game.WorldView, _ game.Event) []game.Order {
	self, _ := view.Self()
	s.seen = append(s.seen, self)
	return s.orders
}

func TestEmptyWorld(t *testing.T) {
	l := logic.New(nil)
	w := l.World()
	if w.Tick() != 0 {
		t.Fatalf("тик = %d, ожидалось 0", w.Tick())
	}
	if _, ok := w.Self(); ok {
		t.Fatal("свой юнит задан в пустом мире")
	}
	if len(w.Entities()) != 0 {
		t.Fatalf("сущностей = %d, ожидалось 0", len(w.Entities()))
	}
}

func TestWorldSnapshotAndMove(t *testing.T) {
	l := logic.New(nil)
	l.Step(game.WorldUpdated{
		Self: 1,
		Entities: []game.Entity{
			{ID: 1, Name: "bot", Kind: "герой", Pos: game.Position{X: 1, Y: 2}},
			{ID: 2, Name: "Хозяин", Kind: "герой", Pos: game.Position{X: 5, Y: 6}},
		},
	})
	w := l.World()
	self, ok := w.Self()
	if !ok || self.ID != 1 || self.Name != "bot" || self.Pos != (game.Position{X: 1, Y: 2}) {
		t.Fatalf("свой юнит = %+v, %v", self, ok)
	}
	if len(w.Entities()) != 2 {
		t.Fatalf("сущностей = %d", len(w.Entities()))
	}
	master, ok := w.FindByName("Хозяин")
	if !ok || master.ID != 2 {
		t.Fatalf("хозяин = %+v, %v", master, ok)
	}

	l.Step(game.EntityMoved{ID: 2, Pos: game.Position{X: 7, Y: 8}})
	moved, _ := w.Entity(2)
	if moved.Pos != (game.Position{X: 7, Y: 8}) {
		t.Fatalf("позиция после EntityMoved = %+v", moved.Pos)
	}

	l.Step(game.EntityMoved{ID: 99, Pos: game.Position{X: 0, Y: 0}})
	if _, ok := w.Entity(99); ok {
		t.Fatal("неизвестный id создан дельтой")
	}

	l.Step(game.Tick{Value: 42})
	if w.Tick() != 42 {
		t.Fatalf("тик = %d, ожидалось 42", w.Tick())
	}
}

func TestStepCallsBehaviorWithUpdatedWorld(t *testing.T) {
	b := &stubBehavior{orders: []game.Order{game.Say{Text: "ok"}}}
	l := logic.New(b)
	orders := l.Step(game.WorldUpdated{
		Self:     1,
		Entities: []game.Entity{{ID: 1, Name: "bot", Pos: game.Position{X: 3, Y: 4}}},
	})
	if len(orders) != 1 || orders[0] != (game.Say{Text: "ok"}) {
		t.Fatalf("приказы = %v", orders)
	}
	if len(b.seen) != 1 || b.seen[0].Pos != (game.Position{X: 3, Y: 4}) {
		t.Fatalf("поведение увидело мир до обновления: %+v", b.seen)
	}
}

func TestDeterminism(t *testing.T) {
	events := []game.Event{
		game.WorldUpdated{Self: 1, Entities: []game.Entity{
			{ID: 1, Name: "bot", Pos: game.Position{X: 1, Y: 1}},
			{ID: 2, Name: "Хозяин", Pos: game.Position{X: 5, Y: 1}},
		}},
		game.Tick{Value: 1},
		game.EntityMoved{ID: 2, Pos: game.Position{X: 6, Y: 1}},
		game.EntityMoved{ID: 42, Pos: game.Position{X: 9, Y: 9}},
		game.Tick{Value: 2},
	}
	b1, b2 := &stubBehavior{}, &stubBehavior{}
	l1, l2 := logic.New(b1), logic.New(b2)
	for i, ev := range events {
		o1 := l1.Step(ev)
		o2 := l2.Step(ev)
		if len(o1) != len(o2) {
			t.Fatalf("шаг %d: приказы разной длины", i)
		}
		for j := range o1 {
			if o1[j] != o2[j] {
				t.Fatalf("шаг %d: приказ %d отличается", i, j)
			}
		}
	}
	if l1.World().Tick() != l2.World().Tick() {
		t.Fatal("тики различаются")
	}
	for _, ev := range l1.World().Entities() {
		other, ok := l2.World().Entity(ev.ID)
		if !ok || other != ev {
			t.Fatalf("сущность %d различается", ev.ID)
		}
	}
}

func TestViewIsolation(t *testing.T) {
	l := logic.New(nil)
	l.Step(game.WorldUpdated{
		Self:     1,
		Entities: []game.Entity{{ID: 1, Name: "bot", Pos: game.Position{X: 1, Y: 1}}},
	})
	view := l.World()
	ents := view.Entities()
	ents[0].Pos = game.Position{X: 100, Y: 100}
	got, _ := view.Entity(1)
	if got.Pos != (game.Position{X: 1, Y: 1}) {
		t.Fatalf("изменение представления повлияло на мир: %+v", got.Pos)
	}
}
