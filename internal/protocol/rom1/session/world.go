package session

import (
	"encoding/binary"
	"sort"

	"rom-bot/internal/game"
	"rom-bot/internal/protocol/rom1/codec"
)

// Координаты мира ROM.EXE. Позиции юнитов и построек в пакетах снимка
// (0x6c/0x6f/0x7a/0x82) передаются в wire-единицах: 512 единиц на клетку.
// Пакет приказа движения 0x16 хранит координату словом полклеточной сетки:
// wire = word*256 + 128 (центр полуклетки), см. docs/reverse-engineering.md.
const (
	wirePerCell   = 512
	wireWordStep  = 256
	wireWordShift = 128
)

// wireToCell переводит wire-координату в клетку карты.
func wireToCell(wire int) int {
	if wire < 0 {
		return -((-wire + wirePerCell - 1) / wirePerCell)
	}
	return wire / wirePerCell
}

// cellToWire возвращает каноническую точку клетки в wire-единицах,
// представимую словом пакета 0x16 (чётное слово: смещение 128).
func cellToWire(cell int) int {
	return cell*wirePerCell + wireWordShift
}

func wireCoordToWord(wire int) (uint16, bool) {
	if wire < wireWordShift || (wire-wireWordShift)%wireWordStep != 0 {
		return 0, false
	}
	v := (wire - wireWordShift) / wireWordStep
	if v < 0 || v > 0xffff {
		return 0, false
	}
	return uint16(v), true
}

func wordToWireCoord(word uint16) int {
	return int(word)*wireWordStep + wireWordShift
}

var compactFieldSizes = [32]int{
	2, 2, 4, 1, 1, 4, 1, 0, 2, 2, 2, 1, 4, 2, 2, 2,
	1, 1, 1, 1, 1, 1, 4, 0, 1, 1, 1, 1, 1, 4, 3, 12,
}

var compactMaskLen = map[byte]int{0x6c: 4, 0x6e: 1, 0x6f: 2, 0x70: 3}

var dirDX = [16]int{0, 0, 1, 0, 1, 0, 1, 0, 0, 0, -1, 0, -1, 0, -1, 0}
var dirDY = [16]int{-1, 0, -1, 0, 0, 0, 1, 0, 1, 0, 1, 0, 0, 0, -1, 0}

type moveState struct {
	rem int
	dx  int
	dy  int
}

type worldEntity struct {
	id    game.EntityID
	kind  game.EntityKind
	owner uint16
	name  string
	wire  game.Position
	move  *moveState
}

func (e *worldEntity) cell() game.Position {
	return game.Position{X: wireToCell(e.wire.X), Y: wireToCell(e.wire.Y)}
}

func (e *worldEntity) view() game.Entity {
	return game.Entity{ID: e.id, Name: e.name, Kind: e.kind, Pos: e.cell()}
}

// worldState — проекция мира из пакетов rom1 в доменные сущности и события.
type worldState struct {
	nameOf   func(uint16) string
	player   string
	entities map[game.EntityID]*worldEntity
	self     game.EntityID
	mapW     int
	mapH     int
}

func newWorldState(nameOf func(uint16) string, player string) *worldState {
	if nameOf == nil {
		nameOf = func(uint16) string { return "" }
	}
	return &worldState{nameOf: nameOf, player: player, entities: make(map[game.EntityID]*worldEntity)}
}

func (w *worldState) resolveName(owner uint16) string {
	if owner == 0 {
		return ""
	}
	return w.nameOf(owner)
}

func (w *worldState) put(id uint16, kind game.EntityKind, owner uint16, wire game.Position) *worldEntity {
	e := &worldEntity{
		id:    game.EntityID(id),
		kind:  kind,
		owner: owner,
		name:  w.resolveName(owner),
		wire:  wire,
	}
	w.entities[e.id] = e
	return e
}

func (w *worldState) list() []game.Entity {
	out := make([]game.Entity, 0, len(w.entities))
	for _, e := range w.entities {
		out = append(out, e.view())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (w *worldState) snapshotEvent() game.WorldUpdated {
	return game.WorldUpdated{Self: w.self, Entities: w.list()}
}

// cellInBounds проверяет клетку по размеру карты 0xab; без размера —
// только неотрицательность.
func (w *worldState) cellInBounds(p game.Position) bool {
	if p.X < 0 || p.Y < 0 {
		return false
	}
	if w.mapW > 0 && p.X >= w.mapW {
		return false
	}
	if w.mapH > 0 && p.Y >= w.mapH {
		return false
	}
	return true
}

// applySnapshot заменяет мир содержимым буфера снимка и возвращает своего
// героя и все сущности. Дубли записей сводятся по id.
func (w *worldState) applySnapshot(pkts []codec.Packet) (game.EntityID, []game.Entity) {
	w.entities = make(map[game.EntityID]*worldEntity)
	w.self = 0
	w.mapW, w.mapH = 0, 0
	for _, pkt := range pkts {
		switch pkt.Type {
		case 0x6c, 0x6e, 0x6f, 0x70:
			w.applyCompact(pkt)
		case 0x82:
			w.applyBuilding(pkt)
		case 0x7a:
			w.applySpawn(pkt)
		case 0xab:
			w.applyMapSize(pkt)
		}
	}
	w.self = w.identifySelf()
	return w.self, w.list()
}

// identifySelf ищет своего героя по имени профиля среди имён владельцев 0x96;
// при совпадении нескольких предпочитает запись героя (0x6c).
func (w *worldState) identifySelf() game.EntityID {
	if w.player == "" {
		return 0
	}
	ids := make([]game.EntityID, 0, len(w.entities))
	for id := range w.entities {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, heroOnly := range []bool{true, false} {
		for _, id := range ids {
			e := w.entities[id]
			if heroOnly && e.kind != "hero" {
				continue
			}
			if e.owner != 0 && w.resolveName(e.owner) == w.player {
				return e.id
			}
		}
	}
	return 0
}

func (w *worldState) applyCompact(pkt codec.Packet) {
	eLen, ok := compactMaskLen[pkt.Type]
	if !ok || len(pkt.Payload) < 2+eLen {
		return
	}
	payload := pkt.Payload
	id := binary.LittleEndian.Uint16(payload[0:2])
	var mask uint32
	for i := 0; i < eLen; i++ {
		mask |= uint32(payload[2+i]) << (8 * i)
	}
	pos := 2 + eLen
	fields := make(map[int][]byte, 8)
	for bit := 0; bit < 32; bit++ {
		if mask&(1<<bit) == 0 {
			continue
		}
		size := compactFieldSizes[bit]
		if pos+size > len(payload) {
			return
		}
		fields[bit] = payload[pos : pos+size]
		pos += size
	}
	xy, ok := fields[5]
	if !ok || len(xy) != 4 {
		return
	}
	var owner uint16
	if b, ok := fields[6]; ok && len(b) > 0 {
		owner = uint16(b[0])
	}
	kind := game.EntityKind("unit")
	if pkt.Type == 0x6c {
		kind = "hero"
	}
	wire := game.Position{
		X: int(binary.LittleEndian.Uint16(xy[0:2])),
		Y: int(binary.LittleEndian.Uint16(xy[2:4])),
	}
	w.put(id, kind, owner, wire)
}

func (w *worldState) applyBuilding(pkt codec.Packet) {
	if len(pkt.Payload) < 5 {
		return
	}
	p := pkt.Payload
	id := binary.LittleEndian.Uint16(p[0:2])
	owner := uint16(p[2])
	wire := game.Position{
		X: int(p[3])<<8 + wireWordShift,
		Y: int(p[4])<<8 + wireWordShift,
	}
	w.put(id, "building", owner, wire)
}

func (w *worldState) applySpawn(pkt codec.Packet) {
	if len(pkt.Payload) < 8 {
		return
	}
	p := pkt.Payload
	id := binary.LittleEndian.Uint16(p[0:2])
	if _, exists := w.entities[game.EntityID(id)]; exists {
		return
	}
	wire := game.Position{
		X: int(binary.LittleEndian.Uint16(p[4:6])),
		Y: int(binary.LittleEndian.Uint16(p[6:8])),
	}
	w.put(id, "unit", 0, wire)
}

func (w *worldState) applyMapSize(pkt codec.Packet) {
	if len(pkt.Payload) < 8 {
		return
	}
	w.mapW = int(binary.LittleEndian.Uint32(pkt.Payload[0:4]))
	w.mapH = int(binary.LittleEndian.Uint32(pkt.Payload[4:8]))
}

// update обрабатывает один пакет потока InGame и возвращает порождённые им
// доменные события.
func (w *worldState) update(pkt codec.Packet) []game.Event {
	switch pkt.Type {
	case 0x64:
		if len(pkt.Payload) < 4 {
			return nil
		}
		value := uint64(binary.LittleEndian.Uint32(pkt.Payload[0:4]))
		evs := []game.Event{game.Tick{Value: value}}
		return append(evs, w.advanceMoves()...)
	case 0x6b:
		if len(pkt.Payload) < 4 {
			return nil
		}
		id := game.EntityID(binary.LittleEndian.Uint16(pkt.Payload[0:2]))
		e, ok := w.entities[id]
		if !ok {
			return nil
		}
		dir := int(pkt.Payload[2])
		segments := int(pkt.Payload[3])
		if dir >= len(dirDX) || segments <= 0 {
			e.move = nil
			return nil
		}
		dx := dirDX[dir] * wireWordStep
		dy := dirDY[dir] * wireWordStep
		if dx == 0 && dy == 0 {
			e.move = nil
			return nil
		}
		e.move = &moveState{rem: segments, dx: dx, dy: dy}
		return nil
	case 0x6d:
		if len(pkt.Payload) < 4 {
			return nil
		}
		id := game.EntityID(binary.LittleEndian.Uint16(pkt.Payload[0:2]))
		if e, ok := w.entities[id]; ok {
			e.move = nil
		}
		return nil
	case 0x7a:
		return w.updateSpawn(pkt)
	case 0x96:
		return w.updateName(pkt)
	}
	return nil
}

func (w *worldState) updateSpawn(pkt codec.Packet) []game.Event {
	if len(pkt.Payload) < 8 {
		return nil
	}
	p := pkt.Payload
	id := binary.LittleEndian.Uint16(p[0:2])
	if _, exists := w.entities[game.EntityID(id)]; exists {
		return nil
	}
	wire := game.Position{
		X: int(binary.LittleEndian.Uint16(p[4:6])),
		Y: int(binary.LittleEndian.Uint16(p[6:8])),
	}
	w.put(id, "unit", 0, wire)
	return []game.Event{w.snapshotEvent()}
}

func (w *worldState) updateName(pkt codec.Packet) []game.Event {
	id, _ := parseStringPacket(pkt)
	changed := false
	for _, e := range w.entities {
		if e.owner == 0 || e.owner != id {
			continue
		}
		name := w.resolveName(e.owner)
		if name != e.name {
			e.name = name
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return []game.Event{w.snapshotEvent()}
}

func (w *worldState) advanceMoves() []game.Event {
	ids := make([]game.EntityID, 0)
	for id, e := range w.entities {
		if e.move != nil {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	var evs []game.Event
	for _, id := range ids {
		e := w.entities[id]
		m := e.move
		if m == nil || m.rem <= 0 {
			e.move = nil
			continue
		}
		sx := m.dx / m.rem
		sy := m.dy / m.rem
		m.dx -= sx
		m.dy -= sy
		m.rem--
		old := e.cell()
		e.wire.X += sx
		e.wire.Y += sy
		if m.rem == 0 {
			e.move = nil
		}
		pos := e.cell()
		if pos != old {
			evs = append(evs, game.EntityMoved{ID: id, Pos: pos})
		}
	}
	return evs
}
