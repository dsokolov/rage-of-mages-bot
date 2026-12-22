package session

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rom-bot/internal/game"
	"rom-bot/internal/protocol/rom1/charset"
	"rom-bot/internal/protocol/rom1/codec"
	"rom-bot/internal/protocol/rom1/transport"
)

func concatBytes(parts ...[]byte) []byte {
	var out []byte
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func pkt6c(t *testing.T, id, owner uint16, x, y int) []byte {
	t.Helper()
	payload := make([]byte, 0, 11)
	payload = append(payload, byte(id), byte(id>>8))
	payload = append(payload, 0x60, 0, 0, 0)
	var xy [4]byte
	binary.LittleEndian.PutUint16(xy[0:2], uint16(x))
	binary.LittleEndian.PutUint16(xy[2:4], uint16(y))
	payload = append(payload, xy[:]...)
	payload = append(payload, byte(owner))
	return encodeTestPacket(t, 0x6c, payload)
}

func pkt6f(t *testing.T, id, owner uint16, x, y int) []byte {
	t.Helper()
	payload := make([]byte, 0, 11)
	payload = append(payload, byte(id), byte(id>>8))
	payload = append(payload, 0x61, 0)
	payload = append(payload, 0, 0)
	var xy [4]byte
	binary.LittleEndian.PutUint16(xy[0:2], uint16(x))
	binary.LittleEndian.PutUint16(xy[2:4], uint16(y))
	payload = append(payload, xy[:]...)
	payload = append(payload, byte(owner))
	return encodeTestPacket(t, 0x6f, payload)
}

func pktSpawn(t *testing.T, id uint16, x, y int) []byte {
	t.Helper()
	payload := make([]byte, 8)
	binary.LittleEndian.PutUint16(payload[0:2], id)
	payload[3] = 1
	binary.LittleEndian.PutUint16(payload[4:6], uint16(x))
	binary.LittleEndian.PutUint16(payload[6:8], uint16(y))
	return encodeTestPacket(t, 0x7a, payload)
}

func pktMove(t *testing.T, id uint16, dir, segments byte) []byte {
	t.Helper()
	payload := make([]byte, 4)
	binary.LittleEndian.PutUint16(payload[0:2], id)
	payload[2] = dir
	payload[3] = segments
	return encodeTestPacket(t, 0x6b, payload)
}

func pktTurn(t *testing.T, id uint16, dir, segments byte) []byte {
	t.Helper()
	payload := make([]byte, 4)
	binary.LittleEndian.PutUint16(payload[0:2], id)
	payload[2] = dir
	payload[3] = segments
	return encodeTestPacket(t, 0x6d, payload)
}

func pktTickVal(t *testing.T, value uint32) []byte {
	t.Helper()
	payload := make([]byte, 4)
	binary.LittleEndian.PutUint32(payload, value)
	return encodeTestPacket(t, 0x64, payload)
}

func pktMap(t *testing.T, w, h uint32) []byte {
	t.Helper()
	payload := make([]byte, 8)
	binary.LittleEndian.PutUint32(payload[0:4], w)
	binary.LittleEndian.PutUint32(payload[4:8], h)
	return encodeTestPacket(t, 0xab, payload)
}

func pktName(t *testing.T, id uint32, text string) []byte {
	t.Helper()
	raw, err := charset.Encode(text)
	if err != nil {
		t.Fatal(err)
	}
	return encodeTestPacket(t, 0x96, stringPayload(id, raw))
}

func snapshotSession(t *testing.T, player string, snap []byte, live ...[]byte) *Session {
	t.Helper()
	c2s, s2c := sessionFixtures(t)
	s := newPipeSession(t, game.Config{Player: player, Login: "test", Password: "test2"}, func(c net.Conn) error {
		if err := joinBase(c, c2s, s2c); err != nil {
			return err
		}
		if len(snap) > 0 {
			if err := transport.WriteFrame(c, snap); err != nil {
				return err
			}
		}
		if err := transport.WriteFrame(c, encodeTestPacket(t, 0x03, nil)); err != nil {
			return err
		}
		for _, f := range live {
			if err := transport.WriteFrame(c, f); err != nil {
				return err
			}
		}
		return nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if err := s.Join(ctx, "rom1"); err != nil {
		t.Fatalf("Join: %v", err)
	}
	return s
}

func syntheticSnapshot(t *testing.T) []byte {
	t.Helper()
	return concatBytes(
		pktName(t, 0x10, "Рениеста"),
		pkt6c(t, 0x0685, 0x10, 33920, 31872),
		pkt6f(t, 0x0100, 7, 5504, 10368),
		pktMap(t, 132, 124),
	)
}

func readWorld(t *testing.T, events <-chan game.Event) game.WorldUpdated {
	t.Helper()
	if _, ok := readEvent(t, events).(game.Joined); !ok {
		t.Fatal("ожидалось Joined")
	}
	wu, ok := readEvent(t, events).(game.WorldUpdated)
	if !ok {
		t.Fatal("ожидалось WorldUpdated")
	}
	return wu
}

func TestJoinSnapshotDump4(t *testing.T) {
	c2s, s2c := sessionFixtures(t)
	marker := markerFrameIndex(t, s2c)
	s := newPipeSession(t, game.Config{Player: "Рениеста", Login: "test", Password: "test2"}, func(c net.Conn) error {
		if err := joinBase(c, c2s, s2c); err != nil {
			return err
		}
		for i := 1; i <= marker; i++ {
			if err := writeAll(c, s2c[i]); err != nil {
				return err
			}
		}
		return nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if err := s.Join(ctx, "rom1"); err != nil {
		t.Fatalf("Join: %v", err)
	}

	events := s.Events()
	wu := readWorld(t, events)
	if wu.Self != 0x0685 {
		t.Fatalf("Self = 0x%x, ожидалось 0x0685", wu.Self)
	}
	if len(wu.Entities) != 945 {
		t.Fatalf("сущностей %d, ожидалось 945", len(wu.Entities))
	}
	seen := make(map[game.EntityID]bool, len(wu.Entities))
	named := map[string]int{}
	unnamed := 0
	for _, e := range wu.Entities {
		if seen[e.ID] {
			t.Fatalf("дубль id 0x%x", e.ID)
		}
		seen[e.ID] = true
		if e.Pos.X < 0 || e.Pos.X >= 132 || e.Pos.Y < 0 || e.Pos.Y >= 124 {
			t.Fatalf("сущность 0x%x вне карты: %+v", e.ID, e.Pos)
		}
		if e.Name == "" {
			unnamed++
		} else {
			named[e.Name]++
		}
	}
	hero, ok := findEntity(wu.Entities, 0x0685)
	if !ok || hero.Name != "Рениеста" || hero.Kind != "hero" || hero.Pos != (game.Position{X: 66, Y: 62}) {
		t.Fatalf("свой герой: %+v, %v", hero, ok)
	}
	for _, want := range []string{"Enemy", "HumanFriends", "Neutral"} {
		if named[want] == 0 {
			t.Errorf("нет сущностей с именем %q", want)
		}
	}
	if unnamed != 65 {
		t.Fatalf("сущностей без имени %d, ожидалось 65", unnamed)
	}

	s.mu.Lock()
	mw, mh, self := s.world.mapW, s.world.mapH, s.world.self
	s.mu.Unlock()
	if mw != 132 || mh != 124 || self != 0x0685 {
		t.Fatalf("мир: карта %dx%d, self 0x%x", mw, mh, self)
	}
}

func findEntity(list []game.Entity, id game.EntityID) (game.Entity, bool) {
	for _, e := range list {
		if e.ID == id {
			return e, true
		}
	}
	return game.Entity{}, false
}

func TestJoinWithoutSnapshot(t *testing.T) {
	s := snapshotSession(t, "Рениеста", nil)
	wu := readWorld(t, s.Events())
	if wu.Self != 0 || len(wu.Entities) != 0 {
		t.Fatalf("пустой снимок: %+v", wu)
	}
}

func TestJoinSnapshotWithOwnHeroAndUnnamed(t *testing.T) {
	s := snapshotSession(t, "Рениеста", syntheticSnapshot(t))
	wu := readWorld(t, s.Events())
	if wu.Self != 0x0685 || len(wu.Entities) != 2 {
		t.Fatalf("снимок: Self=0x%x, сущностей %d", wu.Self, len(wu.Entities))
	}
	hero, _ := findEntity(wu.Entities, 0x0685)
	if hero.Name != "Рениеста" || hero.Pos != (game.Position{X: 66, Y: 62}) {
		t.Fatalf("герой: %+v", hero)
	}
	unit, ok := findEntity(wu.Entities, 0x0100)
	if !ok || unit.Name != "" || unit.Pos != (game.Position{X: 10, Y: 20}) {
		t.Fatalf("сущность без имени: %+v, %v", unit, ok)
	}
}

func TestSnapshotBufferCleared(t *testing.T) {
	t.Run("отказ", func(t *testing.T) {
		c2s, s2c := sessionFixtures(t)
		refusal := concatBytes(
			encodeTestPacket(t, 0x91, stringPayload(0, []byte("denied"))),
			encodeTestPacket(t, 0x0b, make([]byte, 8)),
		)
		s := newPipeSession(t, game.Config{Player: "Рениеста", Login: "test", Password: "test2"}, func(c net.Conn) error {
			if err := joinBase(c, c2s, s2c); err != nil {
				return err
			}
			if err := transport.WriteFrame(c, pkt6f(t, 1, 2, 512, 512)); err != nil {
				return err
			}
			return transport.WriteFrame(c, refusal)
		})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.Connect(ctx); err != nil {
			t.Fatalf("Connect: %v", err)
		}
		if err := s.Join(ctx, "rom1"); err == nil || !strings.Contains(err.Error(), "denied") {
			t.Fatalf("Join: %v", err)
		}
		s.mu.Lock()
		n, w := len(s.snapshot), s.world
		s.mu.Unlock()
		if n != 0 || w != nil {
			t.Fatalf("после отказа буфер %d, мир %v", n, w)
		}
	})
	t.Run("обрыв", func(t *testing.T) {
		c2s, s2c := sessionFixtures(t)
		s := newPipeSession(t, game.Config{Player: "Рениеста", Login: "test", Password: "test2"}, func(c net.Conn) error {
			if err := joinBase(c, c2s, s2c); err != nil {
				return err
			}
			if err := transport.WriteFrame(c, pkt6f(t, 1, 2, 512, 512)); err != nil {
				return err
			}
			return c.Close()
		})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.Connect(ctx); err != nil {
			t.Fatalf("Connect: %v", err)
		}
		if err := s.Join(ctx, "rom1"); err == nil || !strings.Contains(err.Error(), "прервано") {
			t.Fatalf("Join: %v", err)
		}
		s.mu.Lock()
		n, w := len(s.snapshot), s.world
		s.mu.Unlock()
		if n != 0 || w != nil {
			t.Fatalf("после обрыва буфер %d, мир %v", n, w)
		}
	})
	t.Run("таймаут", func(t *testing.T) {
		c2s, s2c := sessionFixtures(t)
		s := newPipeSession(t, game.Config{Player: "Рениеста", Login: "test", Password: "test2"}, func(c net.Conn) error {
			if err := joinBase(c, c2s, s2c); err != nil {
				return err
			}
			return transport.WriteFrame(c, pkt6f(t, 1, 2, 512, 512))
		})
		s.joinTimeout = 100 * time.Millisecond
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.Connect(ctx); err != nil {
			t.Fatalf("Connect: %v", err)
		}
		if err := s.Join(ctx, "rom1"); err == nil || !strings.Contains(err.Error(), "таймаут") {
			t.Fatalf("Join: %v", err)
		}
		s.mu.Lock()
		n, w := len(s.snapshot), s.world
		s.mu.Unlock()
		if n != 0 || w != nil {
			t.Fatalf("после таймаута буфер %d, мир %v", n, w)
		}
	})
	t.Run("начало Join", func(t *testing.T) {
		c2s, s2c := sessionFixtures(t)
		s := newPipeSession(t, game.Config{Player: "Рениеста", Login: "test", Password: "test2"}, func(c net.Conn) error {
			got, err := readRawFrame(c)
			if err != nil {
				return err
			}
			if !bytes.Equal(got, c2s[0]) {
				return fmt.Errorf("кадр f0 не совпал")
			}
			if err := writeAll(c, s2c[0]); err != nil {
				return err
			}
			for i := 1; i <= 6; i++ {
				got, err := readRawFrame(c)
				if err != nil {
					return err
				}
				if !bytes.Equal(got, c2s[i]) {
					return fmt.Errorf("кадр f%d не совпал", i)
				}
			}
			return transport.WriteFrame(c, encodeTestPacket(t, 0x03, nil))
		})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.Connect(ctx); err != nil {
			t.Fatalf("Connect: %v", err)
		}
		s.mu.Lock()
		s.snapshot = []codec.Packet{{Type: 0x6f, Payload: make([]byte, 4)}}
		s.mu.Unlock()
		if err := s.Join(ctx, "rom1"); err != nil {
			t.Fatalf("Join: %v", err)
		}
		wu := readWorld(t, s.Events())
		if len(wu.Entities) != 0 || wu.Self != 0 {
			t.Fatalf("буфер не очищен в начале Join: %+v", wu)
		}
	})
}

func TestCoordinateRoundTripAndClickPath(t *testing.T) {
	for _, c := range []int{0, 1, 5, 61, 66, 67, 123, 131} {
		wire := cellToWire(c)
		if got := wireToCell(wire); got != c {
			t.Fatalf("round-trip клетки %d: wire %d -> клетка %d", c, wire, got)
		}
		word, ok := wireCoordToWord(wire)
		if !ok {
			t.Fatalf("клетка %d: wire %d не кодируется словом", c, wire)
		}
		if got := wordToWireCoord(word); got != wire {
			t.Fatalf("слово %d -> wire %d, ожидалось %d", word, got, wire)
		}
	}

	// Кадр клика из дампа 4: слова 134,123 указывают в клетку (67,61).
	click := []byte{0x16, 0x86, 0x00, 0x7b, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01, 0x85, 0x06}
	xw := binary.LittleEndian.Uint16(click[1:3])
	yw := binary.LittleEndian.Uint16(click[3:5])
	clickCell := game.Position{
		X: wireToCell(wordToWireCoord(xw)),
		Y: wireToCell(wordToWireCoord(yw)),
	}
	if clickCell != (game.Position{X: 67, Y: 61}) {
		t.Fatalf("клетка клика: %+v", clickCell)
	}
	pkt, err := encodeMoveOrder(0x0685, clickCell)
	if err != nil {
		t.Fatalf("encodeMoveOrder: %v", err)
	}
	gotX := binary.LittleEndian.Uint16(pkt[1:3])
	gotY := binary.LittleEndian.Uint16(pkt[3:5])
	gotCell := game.Position{
		X: wireToCell(wordToWireCoord(gotX)),
		Y: wireToCell(wordToWireCoord(gotY)),
	}
	if gotCell != clickCell {
		t.Fatalf("клетка команды %+v != клетка клика %+v", gotCell, clickCell)
	}

	// Позиция своего героя со снимка: wire 33920,31872 -> клетка (66,62).
	heroCell := game.Position{X: wireToCell(33920), Y: wireToCell(31872)}
	if heroCell != (game.Position{X: 66, Y: 62}) {
		t.Fatalf("клетка героя: %+v", heroCell)
	}
}

func TestMapBoundsFromSnapshot(t *testing.T) {
	w := newWorldState(nil, "")
	w.applySnapshot([]codec.Packet{{Type: 0xab, Payload: []byte{0x84, 0, 0, 0, 0x7c, 0, 0, 0}}})
	cases := []struct {
		p    game.Position
		want bool
	}{
		{game.Position{X: 0, Y: 0}, true},
		{game.Position{X: 131, Y: 123}, true},
		{game.Position{X: 132, Y: 0}, false},
		{game.Position{X: 0, Y: 124}, false},
		{game.Position{X: -1, Y: 0}, false},
	}
	for _, tc := range cases {
		if got := w.cellInBounds(tc.p); got != tc.want {
			t.Errorf("cellInBounds(%+v) = %v, ожидалось %v", tc.p, got, tc.want)
		}
	}
	noSize := newWorldState(nil, "")
	if !noSize.cellInBounds(game.Position{X: 1000, Y: 1000}) {
		t.Error("без размера карты положительная клетка должна быть допустима")
	}
	if noSize.cellInBounds(game.Position{X: -1, Y: 0}) {
		t.Error("отрицательная клетка должна быть недопустима")
	}
}

func TestInGameTicksAndNoopSilence(t *testing.T) {
	snap := syntheticSnapshot(t)
	live := concatBytes(
		pktTickVal(t, 10),
		pktTickVal(t, 11),
		pktTurn(t, 0x0100, 4, 2),
		pktTickVal(t, 12),
	)
	s := snapshotSession(t, "Рениеста", snap, live)
	events := s.Events()
	wu := readWorld(t, events)
	if len(wu.Entities) != 2 {
		t.Fatalf("сущностей %d", len(wu.Entities))
	}
	for _, want := range []uint64{10, 11} {
		ev := readEvent(t, events)
		tick, ok := ev.(game.Tick)
		if !ok || tick.Value != want {
			t.Fatalf("событие %#v, ожидался Tick{%d}", ev, want)
		}
	}
	// Turn без движения и тик: только Tick.
	ev := readEvent(t, events)
	if tick, ok := ev.(game.Tick); !ok || tick.Value != 12 {
		t.Fatalf("после Turn получено %#v, ожидался Tick{12}", ev)
	}
}

func TestInGameEntityMovedKnownAndUnknownIgnored(t *testing.T) {
	snap := concatBytes(syntheticSnapshot(t), pktName(t, 0x10, "Рениеста"))
	live := concatBytes(
		pktMove(t, 0x0999, 4, 4),
		pktMove(t, 0x0100, 4, 4),
		pktTickVal(t, 20),
		pktTickVal(t, 21),
		pktTickVal(t, 22),
		pktTickVal(t, 23),
	)
	s := snapshotSession(t, "Рениеста", snap, live)
	events := s.Events()
	readWorld(t, events)

	var ticks []uint64
	var moved []game.EntityMoved
	for len(ticks) < 4 {
		ev := readEvent(t, events)
		switch e := ev.(type) {
		case game.Tick:
			ticks = append(ticks, e.Value)
		case game.EntityMoved:
			moved = append(moved, e)
		default:
			t.Fatalf("неожиданное событие %#v", ev)
		}
	}
	wantTicks := []uint64{20, 21, 22, 23}
	for i, want := range wantTicks {
		if ticks[i] != want {
			t.Fatalf("тики %v, ожидалось %v", ticks, wantTicks)
		}
	}
	if len(moved) != 1 || moved[0].ID != 0x0100 || moved[0].Pos != (game.Position{X: 11, Y: 20}) {
		t.Fatalf("EntityMoved: %+v", moved)
	}
	s.mu.Lock()
	_, unknownExists := s.world.entities[0x0999]
	n := len(s.world.entities)
	s.mu.Unlock()
	if unknownExists || n != 2 {
		t.Fatalf("неизвестный id создан дельтой: exists=%v, сущностей %d", unknownExists, n)
	}
}

func TestInGameRenameAndSpawn(t *testing.T) {
	snap := syntheticSnapshot(t)
	live := concatBytes(
		pktName(t, 7, "Новое"),
		pktTickVal(t, 30),
		pktName(t, 7, "Новое"),
		pktTickVal(t, 31),
		pktSpawn(t, 0x0200, 15488, 20544),
		pktTickVal(t, 32),
		pktSpawn(t, 0x0200, 16000, 21056),
		pktTickVal(t, 33),
	)
	s := snapshotSession(t, "Рениеста", snap, live)
	events := s.Events()
	readWorld(t, events)

	ev := readEvent(t, events)
	wu, ok := ev.(game.WorldUpdated)
	if !ok {
		t.Fatalf("после 0x96 получено %#v, ожидалось WorldUpdated", ev)
	}
	unit, _ := findEntity(wu.Entities, 0x0100)
	if unit.Name != "Новое" {
		t.Fatalf("имя сущности после 0x96: %q", unit.Name)
	}
	if tick, ok := readEvent(t, events).(game.Tick); !ok || tick.Value != 30 {
		t.Fatalf("ожидался Tick{30}")
	}
	if tick, ok := readEvent(t, events).(game.Tick); !ok || tick.Value != 31 {
		t.Fatalf("повтор 0x96 с тем же именем не должен давать WorldUpdated, ожидался Tick{31}")
	}
	ev = readEvent(t, events)
	wu, ok = ev.(game.WorldUpdated)
	if !ok {
		t.Fatalf("после появления 0x7a получено %#v, ожидалось WorldUpdated", ev)
	}
	if len(wu.Entities) != 3 {
		t.Fatalf("сущностей после появления %d, ожидалось 3", len(wu.Entities))
	}
	spawned, ok := findEntity(wu.Entities, 0x0200)
	if !ok || spawned.Name != "" || spawned.Pos != (game.Position{X: 30, Y: 40}) {
		t.Fatalf("появившаяся сущность: %+v, %v", spawned, ok)
	}
	if tick, ok := readEvent(t, events).(game.Tick); !ok || tick.Value != 32 {
		t.Fatalf("ожидался Tick{32}")
	}
	if tick, ok := readEvent(t, events).(game.Tick); !ok || tick.Value != 33 {
		t.Fatalf("повтор 0x7a существующего id не должен давать WorldUpdated, ожидался Tick{33}")
	}
}

func TestReplayDump4InGame(t *testing.T) {
	c2s, s2c := sessionFixtures(t)
	var total int64
	for _, f := range s2c {
		total += int64(len(framePayload(f)))
	}
	s := newPipeSession(t, game.Config{Player: "Рениеста", Login: "test", Password: "test2"}, func(c net.Conn) error {
		if err := joinBase(c, c2s, s2c); err != nil {
			return err
		}
		for i := 1; i < len(s2c); i++ {
			if err := writeAll(c, s2c[i]); err != nil {
				return err
			}
		}
		return nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := s.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if err := s.Join(ctx, "rom1"); err != nil {
		t.Fatalf("Join: %v", err)
	}

	events := s.Events()
	wu := readWorld(t, events)
	if wu.Self != 0x0685 || len(wu.Entities) != 945 {
		t.Fatalf("снимок: Self=0x%x, сущностей %d", wu.Self, len(wu.Entities))
	}

	const totalTicks = 18442
	var ticks, prev uint64
	worldUpdates := 0
	lastPos := map[game.EntityID]game.Position{}
	for ticks < totalTicks {
		ev := readEvent(t, events)
		switch e := ev.(type) {
		case game.Tick:
			if ticks > 0 && e.Value <= prev {
				t.Fatalf("тик %d не больше предыдущего %d", e.Value, prev)
			}
			prev = e.Value
			ticks++
		case game.EntityMoved:
			lastPos[e.ID] = e.Pos
		case game.WorldUpdated:
			worldUpdates++
		case game.ChatMessage:
		default:
			t.Fatalf("неожиданное событие %T", ev)
		}
	}
	if first := prev - totalTicks + 1; first != 4260 {
		t.Fatalf("первый тик %d, ожидалось 4260", first)
	}
	if prev != 22701 {
		t.Fatalf("последний тик %d, ожидалось 22701", prev)
	}
	if worldUpdates != 79 {
		t.Fatalf("WorldUpdated появлений %d, ожидалось 79", worldUpdates)
	}
	if pos, ok := lastPos[0x0685]; !ok || pos != (game.Position{X: 67, Y: 61}) {
		t.Fatalf("EntityMoved своего героя: %+v (есть=%v)", pos, ok)
	}

	waitStreamOffset(t, s, total)
	s.mu.Lock()
	n := len(s.world.entities)
	self := s.world.self
	hero := s.world.entities[0x0685].cell()
	lost := s.lostErr
	s.mu.Unlock()
	if lost != nil {
		t.Fatalf("ошибка разбора потока: %v", lost)
	}
	if n != 1024 || self != 0x0685 || hero != (game.Position{X: 67, Y: 61}) {
		t.Fatalf("итоговый мир: сущностей %d, self 0x%x, герой %+v", n, self, hero)
	}
}

func TestClicksDump6(t *testing.T) {
	c2s := readFrames(t, filepath.Join("..", "testdata", "clicks", "c2s.bin"))
	s2c := readFrames(t, filepath.Join("..", "testdata", "clicks", "s2c.bin"))
	if len(c2s) != 14 {
		t.Fatalf("кадров c2s %d, ожидалось 14", len(c2s))
	}
	const hero game.EntityID = 0x068c
	wantClicks := []struct {
		cell game.Position
		raw  []byte
	}{
		{game.Position{X: 67, Y: 64}, []byte{0x16, 0x86, 0x00, 0x81, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01, 0x8c, 0x06}},
		{game.Position{X: 63, Y: 65}, []byte{0x16, 0x7e, 0x00, 0x83, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01, 0x8c, 0x06}},
		{game.Position{X: 69, Y: 61}, []byte{0x16, 0x8a, 0x00, 0x7a, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01, 0x8c, 0x06}},
		{game.Position{X: 7, Y: 8}, []byte{0x16, 0x0e, 0x00, 0x10, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01, 0x8c, 0x06}},
		{game.Position{X: 119, Y: 8}, []byte{0x16, 0xef, 0x00, 0x10, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01, 0x8c, 0x06}},
		{game.Position{X: 7, Y: 121}, []byte{0x16, 0x0e, 0x00, 0xf2, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01, 0x8c, 0x06}},
	}
	for i, w := range wantClicks {
		payload := framePayload(c2s[8+i])
		if len(payload) != 17 {
			t.Fatalf("клик #%d: длина %d, ожидалось 17", i+1, len(payload))
		}
		if !bytes.Equal(payload[:12], w.raw) {
			t.Fatalf("клик #%d: %x, ожидалось %x", i+1, payload[:12], w.raw)
		}
		if !bytes.Equal(payload[12:], tickPacket()) {
			t.Fatalf("клик #%d: тик в том же кадре %x", i+1, payload[12:])
		}
		pkts, err := codec.NewDecoder().Feed(payload)
		if err != nil || len(pkts) != 2 || pkts[0].Type != 0x16 || pkts[1].Type != 0x64 {
			t.Fatalf("клик #%d: пакеты %+v, ошибка %v", i+1, pkts, err)
		}
		p := pkts[0].Payload
		if len(p) != 11 || !bytes.Equal(p[4:8], []byte{0, 0, 0, 0}) || p[8] != 1 {
			t.Fatalf("клик #%d: хвост 0x16 %x", i+1, p)
		}
		if id := game.EntityID(binary.LittleEndian.Uint16(p[9:11])); id != hero {
			t.Fatalf("клик #%d: юнит 0x%x, ожидалось 0x%x", i+1, id, hero)
		}
		cell := game.Position{
			X: wireToCell(wordToWireCoord(binary.LittleEndian.Uint16(p[0:2]))),
			Y: wireToCell(wordToWireCoord(binary.LittleEndian.Uint16(p[2:4]))),
		}
		if cell != w.cell {
			t.Fatalf("клик #%d: клетка %+v, ожидалось %+v", i+1, cell, w.cell)
		}
		enc, err := encodeMoveOrder(hero, w.cell)
		if err != nil {
			t.Fatalf("encodeMoveOrder(%+v): %v", w.cell, err)
		}
		if !bytes.Equal(enc[5:], w.raw[5:]) {
			t.Fatalf("хвост команды клетки %+v: %x, клик клиента %x", w.cell, enc[5:], w.raw[5:])
		}
		ex := binary.LittleEndian.Uint16(enc[1:3])
		ey := binary.LittleEndian.Uint16(enc[3:5])
		if ex%2 != 0 || ey%2 != 0 {
			t.Fatalf("канонические слова клетки %+v нечётные: %d,%d", w.cell, ex, ey)
		}
		if wireToCell(wordToWireCoord(ex)) != w.cell.X || wireToCell(wordToWireCoord(ey)) != w.cell.Y {
			t.Fatalf("канонические слова %d,%d не в клетке %+v", ex, ey, w.cell)
		}
	}

	marker := markerFrameIndex(t, s2c)
	var total int64
	ticksInDump := 0
	marks := 0
	dec := codec.NewDecoder()
	for i, raw := range s2c {
		fp := framePayload(raw)
		total += int64(len(fp))
		pkts, err := dec.Feed(fp)
		if err != nil {
			t.Fatalf("разбор s2c: %v", err)
		}
		if i < marker {
			continue
		}
		for _, p := range pkts {
			if p.Type == 0x64 {
				ticksInDump++
			}
			if p.Type == 0x6b || p.Type == 0x6d {
				if game.EntityID(binary.LittleEndian.Uint16(p.Payload[0:2])) == hero {
					marks++
				}
			}
		}
	}

	s := newPipeSession(t, game.Config{Player: "Данас", Login: "test", Password: "test2"}, func(c net.Conn) error {
		got, err := readRawFrame(c)
		if err != nil {
			return err
		}
		if !bytes.Equal(got, c2s[0]) {
			return fmt.Errorf("кадр логина не совпал с c2s.bin")
		}
		if err := writeAll(c, s2c[0]); err != nil {
			return err
		}
		for i := 0; i < 6; i++ {
			if _, err := readRawFrame(c); err != nil {
				return fmt.Errorf("чтение шага входа %d: %w", i+1, err)
			}
		}
		for i := 1; i < len(s2c); i++ {
			if err := writeAll(c, s2c[i]); err != nil {
				return err
			}
		}
		return nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := s.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if err := s.Join(ctx, "rom1"); err != nil {
		t.Fatalf("Join: %v", err)
	}

	events := s.Events()
	wu := readWorld(t, events)
	if wu.Self != hero {
		t.Fatalf("Self = 0x%x, ожидалось 0x%x", wu.Self, hero)
	}
	heroEnt, ok := findEntity(wu.Entities, hero)
	if !ok {
		t.Fatalf("в снимке нет своего героя 0x%x", hero)
	}
	if len(wu.Entities) != 952 || heroEnt.Pos != (game.Position{X: 66, Y: 62}) {
		t.Fatalf("снимок: сущностей %d, герой %+v", len(wu.Entities), heroEnt.Pos)
	}
	if ticksInDump != 8725 || marks != 77 || marker != 12 {
		t.Fatalf("поток: тиков %d, движений героя %d, маркер %d", ticksInDump, marks, marker)
	}

	var ticks, prev uint64
	movedHero := 0
	var lastHero game.Position
	for ticks < uint64(ticksInDump) {
		ev := readEvent(t, events)
		switch e := ev.(type) {
		case game.Tick:
			if ticks > 0 && e.Value <= prev {
				t.Fatalf("тик %d не больше предыдущего %d", e.Value, prev)
			}
			prev = e.Value
			ticks++
		case game.EntityMoved:
			if e.ID == hero {
				movedHero++
				lastHero = e.Pos
			}
		case game.WorldUpdated:
		case game.ChatMessage:
		default:
			t.Fatalf("неожиданное событие %T", ev)
		}
	}
	if first := prev - ticks + 1; first != 7923 || prev != 16647 {
		t.Fatalf("тики %d..%d, ожидалось 7923..16647", first, prev)
	}
	if movedHero != 25 || lastHero != (game.Position{X: 69, Y: 47}) {
		t.Fatalf("EntityMoved героя: %d, последняя позиция %+v", movedHero, lastHero)
	}

	waitStreamOffset(t, s, total)
	s.mu.Lock()
	heroCell := s.world.entities[hero].cell()
	lost := s.lostErr
	s.mu.Unlock()
	if lost != nil {
		t.Fatalf("ошибка разбора потока: %v", lost)
	}
	if heroCell != (game.Position{X: 69, Y: 47}) {
		t.Fatalf("итоговая клетка героя %+v", heroCell)
	}
}

func TestSendMoveToFrameAndSay(t *testing.T) {
	c2s, s2c := sessionFixtures(t)
	marker := markerFrameIndex(t, s2c)
	got := make(chan []byte, 4)
	s := newPipeSession(t, game.Config{Player: "Рениеста", Login: "test", Password: "test2"}, func(c net.Conn) error {
		if err := joinBase(c, c2s, s2c); err != nil {
			return err
		}
		for i := 1; i <= marker; i++ {
			if err := writeAll(c, s2c[i]); err != nil {
				return err
			}
		}
		for i := 0; i < 2; i++ {
			raw, err := readRawFrame(c)
			if err != nil {
				return err
			}
			got <- raw
		}
		return nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if err := s.Join(ctx, "rom1"); err != nil {
		t.Fatalf("Join: %v", err)
	}
	events := s.Events()
	readWorld(t, events)
	if tick, ok := readEvent(t, events).(game.Tick); !ok || tick.Value != 4260 {
		t.Fatalf("после снимка ожидался Tick{4260}")
	}

	if err := s.Send(ctx, game.MoveTo{Unit: 0x0685, To: game.Position{X: 67, Y: 61}}); err != nil {
		t.Fatalf("MoveTo: %v", err)
	}
	if err := s.Send(ctx, game.Say{Text: "hello bot"}); err != nil {
		t.Fatalf("Say: %v", err)
	}

	rawMove := <-got
	wantMove := concatBytes(
		[]byte{0x16, 0x86, 0x00, 0x7a, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01, 0x85, 0x06},
		tickPacket(),
	)
	if !bytes.Equal(framePayload(rawMove), wantMove) {
		t.Fatalf("кадр MoveTo:\n got %x\nwant %x", framePayload(rawMove), wantMove)
	}

	// Кадр клика из фикстуры (f9): та же раскладка, единица, тик и клетка;
	// слово y отличается на шаг полуклеточной сетки в пределах клетки (67,61).
	fixtureClick := framePayload(c2s[9])
	fixturePkt := fixtureClick[:12]
	if len(fixtureClick) != 17 || !bytes.Equal(fixtureClick[12:], tickPacket()) {
		t.Fatalf("неожиданный кадр клика фикстуры: %x", fixtureClick)
	}
	movePayload := framePayload(rawMove)
	if fixturePkt[0] != 0x16 || movePayload[0] != 0x16 {
		t.Fatalf("тип пакета: клик %x, команда %x", fixturePkt[:1], movePayload[:1])
	}
	if !bytes.Equal(movePayload[1:3], fixturePkt[1:3]) {
		t.Fatalf("слово x: команда %x, клик %x", movePayload[1:3], fixturePkt[1:3])
	}
	if !bytes.Equal(movePayload[5:12], fixturePkt[5:12]) {
		t.Fatalf("хвост 0x16: команда %x, клик %x", movePayload[5:12], fixturePkt[5:12])
	}
	clickY := wordToWireCoord(binary.LittleEndian.Uint16(fixturePkt[3:5]))
	moveY := wordToWireCoord(binary.LittleEndian.Uint16(movePayload[3:5]))
	if wireToCell(clickY) != wireToCell(moveY) {
		t.Fatalf("слово y: команда %x (клетка %d), клик %x (клетка %d)",
			movePayload[3:5], wireToCell(moveY), fixturePkt[3:5], wireToCell(clickY))
	}

	rawSay := <-got
	if !bytes.Equal(rawSay, c2s[8]) {
		t.Fatalf("кадр Say не совпал с f8 c2s.bin")
	}
}

func TestSendMoveToValidation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	t.Run("до входа в игру", func(t *testing.T) {
		c2s := readFrames(t, filepath.Join("..", "testdata", "login-ok", "c2s.bin"))
		s2c := readFrames(t, filepath.Join("..", "testdata", "login-ok", "s2c.bin"))
		s := newPipeSession(t, game.Config{Login: "test", Password: "test2"}, loginOKScript(c2s, s2c))
		if err := s.Connect(ctx); err != nil {
			t.Fatalf("Connect: %v", err)
		}
		err := s.Send(ctx, game.MoveTo{Unit: 0x0685, To: game.Position{X: 10, Y: 10}})
		if err == nil || !strings.Contains(err.Error(), "приказ движения") {
			t.Fatalf("MoveTo до входа: ожидалась ошибка приказа, получено %v", err)
		}
		if err := s.Send(ctx, game.Say{Text: "hello bot"}); err == nil {
			t.Fatal("Say до входа: ожидалась ошибка")
		}
	})

	t.Run("чужой юнит и границы", func(t *testing.T) {
		c2s, s2c := sessionFixtures(t)
		marker := markerFrameIndex(t, s2c)
		got := make(chan []byte, 2)
		s := newPipeSession(t, game.Config{Player: "Рениеста", Login: "test", Password: "test2"}, func(c net.Conn) error {
			if err := joinBase(c, c2s, s2c); err != nil {
				return err
			}
			for i := 1; i <= marker; i++ {
				if err := writeAll(c, s2c[i]); err != nil {
					return err
				}
			}
			raw, err := readRawFrame(c)
			if err != nil {
				return err
			}
			got <- raw
			return nil
		})
		if err := s.Connect(ctx); err != nil {
			t.Fatalf("Connect: %v", err)
		}
		if err := s.Join(ctx, "rom1"); err != nil {
			t.Fatalf("Join: %v", err)
		}
		readWorld(t, s.Events())

		if err := s.Send(ctx, game.MoveTo{Unit: 0x00d0, To: game.Position{X: 10, Y: 10}}); err == nil || !strings.Contains(err.Error(), "не является своим") {
			t.Fatalf("чужой юнит: %v", err)
		}
		for _, p := range []game.Position{{X: 132, Y: 10}, {X: 0, Y: 124}, {X: -1, Y: 0}} {
			err := s.Send(ctx, game.MoveTo{Unit: 0x0685, To: p})
			if err == nil || !strings.Contains(err.Error(), "вне границ") {
				t.Fatalf("клетка %+v: ожидалась ошибка границ, получено %v", p, err)
			}
		}
		if err := s.Send(ctx, game.Say{Text: "hello bot"}); err != nil {
			t.Fatalf("Say: %v", err)
		}
		raw := <-got
		if !bytes.Equal(raw, c2s[8]) {
			t.Fatal("после отклонённых MoveTo пошёл не Say-кадр")
		}
	})

	t.Run("свой юнит не известен", func(t *testing.T) {
		c2s, s2c := sessionFixtures(t)
		got := make(chan []byte, 2)
		s := newPipeSession(t, game.Config{Player: "Рениеста", Login: "test", Password: "test2"}, func(c net.Conn) error {
			if err := joinBase(c, c2s, s2c); err != nil {
				return err
			}
			if err := transport.WriteFrame(c, encodeTestPacket(t, 0x03, nil)); err != nil {
				return err
			}
			raw, err := readRawFrame(c)
			if err != nil {
				return err
			}
			got <- raw
			return nil
		})
		if err := s.Connect(ctx); err != nil {
			t.Fatalf("Connect: %v", err)
		}
		if err := s.Join(ctx, "rom1"); err != nil {
			t.Fatalf("Join: %v", err)
		}
		readWorld(t, s.Events())
		err := s.Send(ctx, game.MoveTo{Unit: 0x0685, To: game.Position{X: 10, Y: 10}})
		if err == nil || !strings.Contains(err.Error(), "свой юнит") {
			t.Fatalf("без снимка: ожидалась ошибка своего юнита, получено %v", err)
		}
		if err := s.Send(ctx, game.Say{Text: "hello bot"}); err != nil {
			t.Fatalf("Say: %v", err)
		}
		if raw := <-got; !bytes.Equal(raw, c2s[8]) {
			t.Fatal("кадр Say не совпал с f8 c2s.bin")
		}
	})

	t.Run("после разрыва", func(t *testing.T) {
		c2s, s2c := sessionFixtures(t)
		marker := markerFrameIndex(t, s2c)
		s := newPipeSession(t, game.Config{Player: "Рениеста", Login: "test", Password: "test2"}, func(c net.Conn) error {
			if err := joinBase(c, c2s, s2c); err != nil {
				return err
			}
			for i := 1; i <= marker; i++ {
				if err := writeAll(c, s2c[i]); err != nil {
					return err
				}
			}
			return c.Close()
		})
		if err := s.Connect(ctx); err != nil {
			t.Fatalf("Connect: %v", err)
		}
		if err := s.Join(ctx, "rom1"); err != nil {
			t.Fatalf("Join: %v", err)
		}
		events := s.Events()
		readWorld(t, events)
		for {
			ev := readEvent(t, events)
			if _, ok := ev.(game.Disconnected); ok {
				break
			}
		}
		err := s.Send(ctx, game.MoveTo{Unit: 0x0685, To: game.Position{X: 10, Y: 10}})
		if err == nil || !strings.Contains(err.Error(), "соединение потеряно") {
			t.Fatalf("после разрыва: ожидалась ошибка соединения, получено %v", err)
		}
	})
}
