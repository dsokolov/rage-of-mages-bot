// Package logic — синхронное детерминированное ядро логики бота:
// владеет моделью мира, применяет события и опрашивает поведение.
package logic

import (
	"rom-bot/internal/game"
	"rom-bot/internal/scenario"
)

// World — модель мира: счётчик тиков, свой юнит и известные сущности.
type World struct {
	tick     uint64
	selfID   game.EntityID
	entities map[game.EntityID]game.Entity
}

func newWorld() *World {
	return &World{entities: make(map[game.EntityID]game.Entity)}
}

func (w *World) Tick() uint64 { return w.tick }

func (w *World) Self() (game.Entity, bool) {
	e, ok := w.entities[w.selfID]
	return e, ok
}

func (w *World) Entity(id game.EntityID) (game.Entity, bool) {
	e, ok := w.entities[id]
	return e, ok
}

func (w *World) FindByName(name string) (game.Entity, bool) {
	for _, e := range w.entities {
		if e.Name == name {
			return e, true
		}
	}
	return game.Entity{}, false
}

func (w *World) Entities() []game.Entity {
	out := make([]game.Entity, 0, len(w.entities))
	for _, e := range w.entities {
		out = append(out, e)
	}
	return out
}

// Logic — ядро логики: мир и текущее поведение.
type Logic struct {
	world    *World
	behavior scenario.Behavior
}

// New создаёт логику с пустым миром и заданным поведением.
func New(b scenario.Behavior) *Logic {
	return &Logic{world: newWorld(), behavior: b}
}

// SetBehavior заменяет поведение, сохраняя мир.
func (l *Logic) SetBehavior(b scenario.Behavior) {
	l.behavior = b
}

// World возвращает мир только для чтения.
func (l *Logic) World() game.WorldView {
	return l.world
}

// Step синхронно применяет факты события к миру и опрашивает поведение.
func (l *Logic) Step(ev game.Event) []game.Order {
	l.apply(ev)
	if l.behavior == nil {
		return nil
	}
	return l.behavior.OnEvent(l.world, ev)
}

func (l *Logic) apply(ev game.Event) {
	switch e := ev.(type) {
	case game.WorldUpdated:
		l.world.selfID = e.Self
		l.world.entities = make(map[game.EntityID]game.Entity, len(e.Entities))
		for _, ent := range e.Entities {
			l.world.entities[ent.ID] = ent
		}
	case game.EntityMoved:
		if ent, ok := l.world.entities[e.ID]; ok {
			ent.Pos = e.Pos
			l.world.entities[e.ID] = ent
		}
	case game.Tick:
		l.world.tick = e.Value
	}
}
