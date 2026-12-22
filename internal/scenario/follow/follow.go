// Package follow — поведение «спутник»: бот держит дистанцию distance ± band
// от хозяина с именем scenario.master по метрике Чебышёва.
package follow

import (
	"rom-bot/internal/game"
	"rom-bot/internal/scenario"
)

const name = "follow"

func init() { scenario.Register(name, New) }

type Behavior struct {
	master   string
	distance int
	band     int

	hasTarget bool
	target    game.Position
}

func New(d scenario.Deps) scenario.Behavior {
	return &Behavior{
		master:   d.Settings.Master,
		distance: d.Settings.Distance,
		band:     d.Settings.Band,
	}
}

func (b *Behavior) Name() string { return name }

func (b *Behavior) OnEvent(view game.WorldView, ev game.Event) []game.Order {
	switch ev.(type) {
	case game.Tick, game.WorldUpdated, game.EntityMoved:
	default:
		return nil
	}
	self, ok := view.Self()
	if !ok {
		b.reset()
		return nil
	}
	master, ok := view.FindByName(b.master)
	if !ok {
		b.reset()
		return nil
	}
	dx := self.Pos.X - master.Pos.X
	dy := self.Pos.Y - master.Pos.Y
	dist := chebyshev(dx, dy)
	if dist == 0 || (dist >= b.distance-b.band && dist <= b.distance+b.band) {
		b.reset()
		return nil
	}
	target := game.Position{
		X: master.Pos.X + roundDiv(b.distance*dx, dist),
		Y: master.Pos.Y + roundDiv(b.distance*dy, dist),
	}
	if b.hasTarget && target == b.target {
		return nil
	}
	b.hasTarget = true
	b.target = target
	return []game.Order{game.MoveTo{Unit: self.ID, To: target}}
}

func (b *Behavior) reset() {
	b.hasTarget = false
	b.target = game.Position{}
}

func chebyshev(dx, dy int) int {
	if dx < 0 {
		dx = -dx
	}
	if dy < 0 {
		dy = -dy
	}
	if dx > dy {
		return dx
	}
	return dy
}

// roundDiv делит num на den (den > 0) с округлением половины от нуля.
func roundDiv(num, den int) int {
	if num >= 0 {
		return (num + den/2) / den
	}
	return -((-num + den/2) / den)
}
