package session

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rom-bot/internal/game"
	"rom-bot/internal/protocol/rom1/charset"
	"rom-bot/internal/protocol/rom1/codec"
	"rom-bot/internal/protocol/rom1/transport"
)

type pipeConn struct{ net.Conn }

func (p pipeConn) ReadFrame() (transport.Frame, error) { return transport.ReadFrame(p.Conn) }
func (p pipeConn) WriteFrame(payload []byte) error     { return transport.WriteFrame(p.Conn, payload) }

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// newPipeSession поднимает сессию поверх net.Pipe; script исполняет роль сервера.
func newPipeSession(t *testing.T, cfg game.Config, script func(net.Conn) error) *Session {
	t.Helper()
	clientNet, serverNet := net.Pipe()
	s := New(cfg, testLogger())
	s.dial = func(ctx context.Context, addr string) (conn, error) {
		return pipeConn{clientNet}, nil
	}
	done := make(chan error, 1)
	go func() { done <- script(serverNet) }()
	t.Cleanup(func() {
		_ = s.Close()
		_ = clientNet.Close()
		_ = serverNet.Close()
		select {
		case err := <-done:
			if err != nil && !t.Failed() {
				t.Errorf("сервер теста: %v", err)
			}
		case <-time.After(2 * time.Second):
			if !t.Failed() {
				t.Error("серверный сценарий не завершился")
			}
		}
	})
	return s
}

func readFrames(t *testing.T, path string) [][]byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var frames [][]byte
	for i := 0; i < len(data); {
		if len(data)-i < transport.HeaderSize {
			t.Fatalf("%s: обрезанный заголовок кадра по смещению %d", path, i)
		}
		n := int(binary.LittleEndian.Uint32(data[i : i+4]))
		end := i + transport.HeaderSize + n
		if end > len(data) {
			t.Fatalf("%s: обрезанный кадр по смещению %d (длина %d)", path, i, n)
		}
		frames = append(frames, data[i:end])
		i = end
	}
	return frames
}

func readRawFrame(r io.Reader) ([]byte, error) {
	var hdr [transport.HeaderSize]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	n := int(binary.LittleEndian.Uint32(hdr[:4]))
	payload := make([]byte, n)
	if _, err := io.ReadFull(r, payload); err != nil {
		return nil, err
	}
	raw := make([]byte, 0, len(hdr)+len(payload))
	raw = append(raw, hdr[:]...)
	raw = append(raw, payload...)
	return raw, nil
}

func writeAll(w io.Writer, b []byte) error {
	for len(b) > 0 {
		n, err := w.Write(b)
		if n > 0 {
			b = b[n:]
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
	}
	return nil
}

func framePayload(raw []byte) []byte {
	return raw[transport.HeaderSize:]
}

func encodeTestPacket(t *testing.T, typ byte, payload []byte) []byte {
	t.Helper()
	pkt, err := codec.Encode(codec.Packet{Type: typ, Payload: payload})
	if err != nil {
		t.Fatal(err)
	}
	return pkt
}

func loginOKScript(c2s, s2c [][]byte) func(net.Conn) error {
	return func(c net.Conn) error {
		got, err := readRawFrame(c)
		if err != nil {
			return err
		}
		if !bytes.Equal(got, c2s[0]) {
			return fmt.Errorf("кадр логина не совпал с c2s.bin")
		}
		for _, f := range s2c {
			if err := writeAll(c, f); err != nil {
				return err
			}
		}
		return nil
	}
}

func sessionFixtures(t *testing.T) (c2s, s2c [][]byte) {
	t.Helper()
	c2s = readFrames(t, filepath.Join("..", "testdata", "session", "c2s.bin"))
	s2c = readFrames(t, filepath.Join("..", "testdata", "session", "s2c.bin"))
	return c2s, s2c
}

func TestConnectLoginOK(t *testing.T) {
	c2s := readFrames(t, filepath.Join("..", "testdata", "login-ok", "c2s.bin"))
	s2c := readFrames(t, filepath.Join("..", "testdata", "login-ok", "s2c.bin"))
	cfg := game.Config{Player: "Рениеста", Login: "test", Password: "test2", Game: "Моя игра"}
	s := newPipeSession(t, cfg, loginOKScript(c2s, s2c))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	games, err := s.Games(ctx)
	if err != nil {
		t.Fatalf("Games: %v", err)
	}
	if len(games) != 1 {
		t.Fatalf("Games: %d игр, ожидалась 1", len(games))
	}
	if games[0].ID != "Моя игра" || games[0].Name != "Моя игра" {
		t.Fatalf("Games: %+v", games[0])
	}
}

func TestGamesSyntheticDefault(t *testing.T) {
	c2s := readFrames(t, filepath.Join("..", "testdata", "login-ok", "c2s.bin"))
	s2c := readFrames(t, filepath.Join("..", "testdata", "login-ok", "s2c.bin"))
	s := newPipeSession(t, game.Config{Login: "test", Password: "test2"}, loginOKScript(c2s, s2c))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	games, err := s.Games(ctx)
	if err != nil {
		t.Fatalf("Games: %v", err)
	}
	if len(games) != 1 || games[0].ID == "" || games[0].Name == "" {
		t.Fatalf("Games: %+v", games)
	}
}

func TestConnectLoginDenied(t *testing.T) {
	for _, name := range []string{"login-deny-1", "login-deny-2"} {
		t.Run(name, func(t *testing.T) {
			c2s := readFrames(t, filepath.Join("..", "testdata", name, "c2s.bin"))
			s2c := readFrames(t, filepath.Join("..", "testdata", name, "s2c.bin"))
			s := newPipeSession(t, game.Config{Login: "test", Password: "test2"}, loginOKScript(c2s, s2c))

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			err := s.Connect(ctx)
			if err == nil {
				t.Fatal("Connect: ожидалась ошибка отказа")
			}
			if !strings.Contains(err.Error(), "Incorrect password") {
				t.Fatalf("Connect: в ошибке нет текста сервера: %v", err)
			}
		})
	}
}

func TestConnectTimeout(t *testing.T) {
	c2s := readFrames(t, filepath.Join("..", "testdata", "login-ok", "c2s.bin"))
	s := newPipeSession(t, game.Config{Login: "test", Password: "test2"}, func(c net.Conn) error {
		got, err := readRawFrame(c)
		if err != nil {
			return err
		}
		if !bytes.Equal(got, c2s[0]) {
			return fmt.Errorf("кадр логина не совпал с c2s.bin")
		}
		return nil
	})
	s.authTimeout = 100 * time.Millisecond

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := s.Connect(ctx)
	if err == nil || !strings.Contains(err.Error(), "таймаут") {
		t.Fatalf("Connect: ожидалась ошибка таймаута, получено %v", err)
	}
}

func TestConnectDisconnect(t *testing.T) {
	c2s := readFrames(t, filepath.Join("..", "testdata", "login-ok", "c2s.bin"))
	s := newPipeSession(t, game.Config{Login: "test", Password: "test2"}, func(c net.Conn) error {
		got, err := readRawFrame(c)
		if err != nil {
			return err
		}
		if !bytes.Equal(got, c2s[0]) {
			return fmt.Errorf("кадр логина не совпал с c2s.bin")
		}
		return c.Close()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := s.Connect(ctx)
	if err == nil || !strings.Contains(err.Error(), "прервано") {
		t.Fatalf("Connect: ожидалась ошибка обрыва, получено %v", err)
	}
}

func TestConnectContextCanceled(t *testing.T) {
	c2s := readFrames(t, filepath.Join("..", "testdata", "login-ok", "c2s.bin"))
	s := newPipeSession(t, game.Config{Login: "test", Password: "test2"}, func(c net.Conn) error {
		got, err := readRawFrame(c)
		if err != nil {
			return err
		}
		if !bytes.Equal(got, c2s[0]) {
			return fmt.Errorf("кадр логина не совпал с c2s.bin")
		}
		return nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	timer := time.AfterFunc(50*time.Millisecond, cancel)
	defer timer.Stop()
	err := s.Connect(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Connect: ожидалась отмена контекста, получено %v", err)
	}
}

func markerFrameIndex(t *testing.T, s2c [][]byte) int {
	t.Helper()
	dec := codec.NewDecoder()
	for idx, raw := range s2c {
		pkts, err := dec.Feed(framePayload(raw))
		if err != nil {
			t.Fatalf("разбор s2c кадра %d: %v", idx, err)
		}
		for _, pkt := range pkts {
			if pkt.Type == 0x03 {
				return idx
			}
		}
	}
	t.Fatal("в потоке s2c не найден пакет 0x03")
	return -1
}

func TestJoinReplaySession(t *testing.T) {
	c2s, s2c := sessionFixtures(t)
	marker := markerFrameIndex(t, s2c)
	var wantOffset int64
	for i := 0; i <= marker; i++ {
		wantOffset += int64(len(framePayload(s2c[i])))
	}

	cfg := game.Config{Player: "Рениеста", Login: "test", Password: "test2"}
	s := newPipeSession(t, cfg, func(c net.Conn) error {
		got, err := readRawFrame(c)
		if err != nil {
			return err
		}
		if !bytes.Equal(got, c2s[0]) {
			return fmt.Errorf("кадр f0 не совпал с c2s.bin")
		}
		if err := writeAll(c, s2c[0]); err != nil {
			return err
		}
		for i := 1; i <= 6; i++ {
			got, err := readRawFrame(c)
			if err != nil {
				return fmt.Errorf("чтение кадра f%d: %w", i, err)
			}
			if !bytes.Equal(got, c2s[i]) {
				return fmt.Errorf("кадр f%d не совпал с c2s.bin", i)
			}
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
	games, err := s.Games(ctx)
	if err != nil {
		t.Fatalf("Games: %v", err)
	}
	if err := s.Join(ctx, games[0].ID); err != nil {
		t.Fatalf("Join: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for {
		s.mu.Lock()
		off, st, lost := s.streamBytes, s.state, s.lostErr
		s.mu.Unlock()
		if lost != nil {
			t.Fatalf("ошибка разбора потока: %v", lost)
		}
		if off == wantOffset {
			if st != stateInGame {
				t.Fatalf("состояние после Join = %v", st)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("снимок мира разобран не полностью: смещение %d, ожидалось %d", off, wantOffset)
		}
		time.Sleep(time.Millisecond)
	}

	events := s.Events()
	select {
	case ev := <-events:
		j, ok := ev.(game.Joined)
		if !ok {
			t.Fatalf("первое событие %T, ожидалось Joined", ev)
		}
		if j.Game != games[0] {
			t.Fatalf("Joined.Game = %+v, Games = %+v", j.Game, games[0])
		}
	case <-time.After(time.Second):
		t.Fatal("событие Joined не доставлено")
	}
	wu, ok := readEvent(t, events).(game.WorldUpdated)
	if !ok {
		t.Fatal("после Joined ожидалось WorldUpdated")
	}
	if wu.Self != 0x0685 || len(wu.Entities) != 945 {
		t.Fatalf("снимок: Self=0x%x, сущностей %d", wu.Self, len(wu.Entities))
	}
}

func TestJoinRefusedAfterProfile(t *testing.T) {
	c2s, s2c := sessionFixtures(t)
	refusal := append(
		encodeTestPacket(t, 0x91, stringPayload(0, []byte("Join refused"))),
		encodeTestPacket(t, 0x0b, make([]byte, 8))...,
	)

	s := newPipeSession(t, game.Config{Player: "Рениеста", Login: "test", Password: "test2"}, func(c net.Conn) error {
		got, err := readRawFrame(c)
		if err != nil {
			return err
		}
		if !bytes.Equal(got, c2s[0]) {
			return fmt.Errorf("кадр f0 не совпал с c2s.bin")
		}
		if err := writeAll(c, s2c[0]); err != nil {
			return err
		}
		got, err = readRawFrame(c)
		if err != nil {
			return err
		}
		if !bytes.Equal(got, c2s[1]) {
			return fmt.Errorf("кадр f1 (профиль) не совпал с c2s.bin")
		}
		return transport.WriteFrame(c, refusal)
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	err := s.Join(ctx, "rom1")
	if err == nil || !strings.Contains(err.Error(), "Join refused") {
		t.Fatalf("Join: ожидалась ошибка с текстом сервера, получено %v", err)
	}
}

func TestSendMoveToRejected(t *testing.T) {
	c2s, s2c := sessionFixtures(t)
	ready := readyPayload(t)

	s := newPipeSession(t, game.Config{Player: "Рениеста", Login: "test", Password: "test2"}, func(c net.Conn) error {
		if err := joinBase(c, c2s, s2c); err != nil {
			return err
		}
		if err := writeAll(c, s2c[1]); err != nil {
			return err
		}
		if err := transport.WriteFrame(c, ready); err != nil {
			return err
		}
		got, err := readRawFrame(c)
		if err != nil {
			return fmt.Errorf("чтение Say: %w", err)
		}
		if !bytes.Equal(got, c2s[8]) {
			return fmt.Errorf("кадр Say не совпал с f8 c2s.bin (MoveTo не должен слать кадры)")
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

	if err := s.Send(ctx, game.MoveTo{Unit: 0x0685, To: game.Position{X: 10, Y: 10}}); err == nil {
		t.Fatal("MoveTo в rom1: ожидалась ошибка")
	}
	if err := s.Send(ctx, game.Say{Text: "hello bot"}); err != nil {
		t.Fatalf("Say: %v", err)
	}
}

func joinBase(c net.Conn, c2s, s2c [][]byte) error {
	got, err := readRawFrame(c)
	if err != nil {
		return err
	}
	if !bytes.Equal(got, c2s[0]) {
		return fmt.Errorf("кадр f0 не совпал с c2s.bin")
	}
	if err := writeAll(c, s2c[0]); err != nil {
		return err
	}
	for i := 1; i <= 6; i++ {
		got, err := readRawFrame(c)
		if err != nil {
			return fmt.Errorf("чтение кадра f%d: %w", i, err)
		}
		if !bytes.Equal(got, c2s[i]) {
			return fmt.Errorf("кадр f%d не совпал с c2s.bin", i)
		}
	}
	return nil
}

func joinScript(t *testing.T, c2s, s2c [][]byte) func(net.Conn) error {
	t.Helper()
	return func(c net.Conn) error { return joinBase(c, c2s, s2c) }
}

func readyPayload(t *testing.T) []byte {
	t.Helper()
	return append(encodeTestPacket(t, 0x03, nil), tickPacket()...)
}

func chatPayload(t *testing.T, id uint32, text string) []byte {
	t.Helper()
	raw, err := charset.Encode(text)
	if err != nil {
		t.Fatal(err)
	}
	return stringPayload(id, raw)
}

func readEvent(t *testing.T, ch <-chan game.Event) game.Event {
	t.Helper()
	select {
	case ev := <-ch:
		return ev
	case <-time.After(2 * time.Second):
		t.Fatal("событие не доставлено")
		return nil
	}
}

func waitStreamOffset(t *testing.T, s *Session, want int64) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		s.mu.Lock()
		off, lost := s.streamBytes, s.lostErr
		s.mu.Unlock()
		if lost != nil {
			t.Fatalf("ошибка разбора потока: %v", lost)
		}
		if off == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("смещение потока %d, ожидалось %d", off, want)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestJoinTimeout(t *testing.T) {
	c2s, s2c := sessionFixtures(t)
	s := newPipeSession(t, game.Config{Player: "Рениеста", Login: "test", Password: "test2"}, joinScript(t, c2s, s2c))
	s.joinTimeout = 100 * time.Millisecond

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	err := s.Join(ctx, "rom1")
	if err == nil || !strings.Contains(err.Error(), "таймаут") {
		t.Fatalf("Join: ожидалась ошибка таймаута, получено %v", err)
	}
}

func TestJoinContextCanceled(t *testing.T) {
	c2s, s2c := sessionFixtures(t)
	s := newPipeSession(t, game.Config{Player: "Рениеста", Login: "test", Password: "test2"}, joinScript(t, c2s, s2c))

	ctx, cancel := context.WithCancel(context.Background())
	if err := s.Connect(ctx); err != nil {
		cancel()
		t.Fatalf("Connect: %v", err)
	}
	timer := time.AfterFunc(50*time.Millisecond, cancel)
	defer timer.Stop()
	err := s.Join(ctx, "rom1")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Join: ожидалась отмена контекста, получено %v", err)
	}
}

func TestJoinDisconnect(t *testing.T) {
	c2s, s2c := sessionFixtures(t)
	s := newPipeSession(t, game.Config{Player: "Рениеста", Login: "test", Password: "test2"}, func(c net.Conn) error {
		got, err := readRawFrame(c)
		if err != nil {
			return err
		}
		if !bytes.Equal(got, c2s[0]) {
			return fmt.Errorf("кадр f0 не совпал с c2s.bin")
		}
		if err := writeAll(c, s2c[0]); err != nil {
			return err
		}
		if _, err := readRawFrame(c); err != nil {
			return err
		}
		return c.Close()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	err := s.Join(ctx, "rom1")
	if err == nil || !strings.Contains(err.Error(), "прервано") {
		t.Fatalf("Join: ожидалась ошибка обрыва, получено %v", err)
	}
}

func TestEventBeforeReading(t *testing.T) {
	c2s, s2c := sessionFixtures(t)
	ready := readyPayload(t)
	chatSystem := encodeTestPacket(t, 0x91, chatPayload(t, 0, "система"))
	chatUnknown := encodeTestPacket(t, 0x91, chatPayload(t, 0x55, "неизвестный"))
	tail1 := append(append([]byte{}, ready...), chatSystem...)
	tail2 := append(chatUnknown, tickPacket()...)

	s := newPipeSession(t, game.Config{Player: "Рениеста", Login: "test", Password: "test2"}, func(c net.Conn) error {
		if err := joinBase(c, c2s, s2c); err != nil {
			return err
		}
		if err := transport.WriteFrame(c, tail1); err != nil {
			return err
		}
		return transport.WriteFrame(c, tail2)
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if err := s.Join(ctx, "rom1"); err != nil {
		t.Fatalf("Join: %v", err)
	}
	wantOffset := int64(len(framePayload(s2c[0])) + len(tail1) + len(tail2))
	waitStreamOffset(t, s, wantOffset)

	events := s.Events()
	if _, ok := readEvent(t, events).(game.Joined); !ok {
		t.Fatal("ожидалось событие Joined")
	}
	if _, ok := readEvent(t, events).(game.WorldUpdated); !ok {
		t.Fatal("после Joined ожидалось WorldUpdated")
	}
	if _, ok := readEvent(t, events).(game.Tick); !ok {
		t.Fatal("после WorldUpdated ожидался Tick метки готовности")
	}
	if ev := readEvent(t, events); ev != (game.ChatMessage{Sender: "", Text: "система"}) {
		t.Fatalf("системное сообщение: %#v", ev)
	}
	if ev := readEvent(t, events); ev != (game.ChatMessage{Sender: "", Text: "неизвестный"}) {
		t.Fatalf("сообщение неизвестного отправителя: %#v", ev)
	}
}

func TestServerCloseDisconnected(t *testing.T) {
	c2s, s2c := sessionFixtures(t)
	ready := readyPayload(t)
	s := newPipeSession(t, game.Config{Player: "Рениеста", Login: "test", Password: "test2"}, func(c net.Conn) error {
		if err := joinBase(c, c2s, s2c); err != nil {
			return err
		}
		if err := transport.WriteFrame(c, ready); err != nil {
			return err
		}
		return c.Close()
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
	if _, ok := readEvent(t, events).(game.Joined); !ok {
		t.Fatal("ожидалось событие Joined")
	}
	if _, ok := readEvent(t, events).(game.WorldUpdated); !ok {
		t.Fatal("после Joined ожидалось WorldUpdated")
	}
	if _, ok := readEvent(t, events).(game.Tick); !ok {
		t.Fatal("после WorldUpdated ожидался Tick метки готовности")
	}
	ev := readEvent(t, events)
	disc, ok := ev.(game.Disconnected)
	if !ok {
		t.Fatalf("ожидалось Disconnected, получено %T", ev)
	}
	if disc.Err == nil {
		t.Fatal("Disconnected без ошибки")
	}
	select {
	case ev, ok := <-events:
		if ok {
			t.Fatalf("после Disconnected пришло событие %T", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("канал событий не закрыт после обрыва")
	}
	if err := s.Send(ctx, game.Say{Text: "x"}); err == nil {
		t.Fatal("Send после обрыва: ожидалась ошибка")
	}
}

func TestCloseIdempotent(t *testing.T) {
	c2s := readFrames(t, filepath.Join("..", "testdata", "login-ok", "c2s.bin"))
	s2c := readFrames(t, filepath.Join("..", "testdata", "login-ok", "s2c.bin"))
	s := newPipeSession(t, game.Config{Login: "test", Password: "test2"}, loginOKScript(c2s, s2c))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("повторный Close: %v", err)
	}
	select {
	case ev, ok := <-s.Events():
		if ok {
			t.Fatalf("после Close пришло событие %T", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("канал событий не закрыт после Close")
	}
	if err := s.Send(ctx, game.Say{Text: "x"}); err == nil {
		t.Fatal("Send после Close: ожидалась ошибка")
	}
}

func TestCloseWithUnreadEvents(t *testing.T) {
	c2s, s2c := sessionFixtures(t)
	ready := readyPayload(t)
	chat := encodeTestPacket(t, 0x91, chatPayload(t, 0, "в очереди"))
	tail := append([]byte{}, ready...)
	tail = append(tail, chat...)
	tail = append(tail, tickPacket()...)

	s := newPipeSession(t, game.Config{Player: "Рениеста", Login: "test", Password: "test2"}, func(c net.Conn) error {
		if err := joinBase(c, c2s, s2c); err != nil {
			return err
		}
		return transport.WriteFrame(c, tail)
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if err := s.Join(ctx, "rom1"); err != nil {
		t.Fatalf("Join: %v", err)
	}
	waitStreamOffset(t, s, int64(len(framePayload(s2c[0]))+len(tail)))

	done := make(chan error, 1)
	go func() { done <- s.Close() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Close: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Close заблокировался при нечитающем получателе")
	}
	if ev, ok := <-s.Events(); ok {
		t.Fatalf("канал не закрыт после Close, пришло %T", ev)
	}
}

func TestNamesAndChat(t *testing.T) {
	c2s, s2c := sessionFixtures(t)
	ready := readyPayload(t)
	echo := append(
		encodeTestPacket(t, 0x91, chatPayload(t, 0x10, "hello bot")),
		tickPacket()...,
	)

	s := newPipeSession(t, game.Config{Player: "Рениеста", Login: "test", Password: "test2"}, func(c net.Conn) error {
		if err := joinBase(c, c2s, s2c); err != nil {
			return err
		}
		if err := writeAll(c, s2c[1]); err != nil {
			return err
		}
		if err := transport.WriteFrame(c, ready); err != nil {
			return err
		}
		got, err := readRawFrame(c)
		if err != nil {
			return fmt.Errorf("чтение Say: %w", err)
		}
		if !bytes.Equal(got, c2s[8]) {
			return fmt.Errorf("кадр Say не совпал с f8 c2s.bin")
		}
		return transport.WriteFrame(c, echo)
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if err := s.Join(ctx, "rom1"); err != nil {
		t.Fatalf("Join: %v", err)
	}

	s.mu.Lock()
	names := make(map[uint16]string, len(s.names))
	for id, name := range s.names {
		names[id] = name
	}
	s.mu.Unlock()
	wantNames := map[uint16]string{
		0x10: "Рениеста",
		1:    "Self",
		2:    "Enemy",
		3:    "HumanFriends",
		4:    "Neutral",
	}
	for id, want := range wantNames {
		if names[id] != want {
			t.Errorf("имя id 0x%x = %q, ожидалось %q", id, names[id], want)
		}
	}

	if err := s.Send(ctx, game.Say{Text: "привет…"}); err == nil {
		t.Fatal("Send невыразимого текста: ожидалась ошибка")
	}
	if err := s.Send(ctx, game.Say{Text: "hello bot"}); err != nil {
		t.Fatalf("Send: %v", err)
	}

	events := s.Events()
	if _, ok := readEvent(t, events).(game.Joined); !ok {
		t.Fatal("ожидалось событие Joined")
	}
	if _, ok := readEvent(t, events).(game.WorldUpdated); !ok {
		t.Fatal("после Joined ожидалось WorldUpdated")
	}
	if _, ok := readEvent(t, events).(game.Tick); !ok {
		t.Fatal("после WorldUpdated ожидался Tick метки готовности")
	}
	ev := readEvent(t, events)
	want := game.ChatMessage{Sender: "Рениеста", Text: "hello bot"}
	if ev != want {
		t.Fatalf("эхо: %#v, ожидалось %#v", ev, want)
	}
}

func TestTransportSelection(t *testing.T) {
	cases := []struct {
		name      string
		transport string
		bridge    string
		host      string
		player    string
		wantErr   string
	}{
		{"directplay без моста", "directplay", filepath.Join(t.TempDir(), "нет.exe"), "127.0.0.1", "Бот", "мост DirectPlay"},
		{"неизвестный транспорт", "ipx", "", "127.0.0.1:16415", "Бот", "неизвестный транспорт"},
		{"tcp по умолчанию", "", "", "127.0.0.1:1", "Бот", "подключение к"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := New(game.Config{
				Address:   tc.host,
				Player:    tc.player,
				Login:     "test",
				Password:  "test",
				Transport: tc.transport,
				Bridge:    tc.bridge,
			}, testLogger())
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			err := s.Connect(ctx)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("ожидалась ошибка %q, получено: %v", tc.wantErr, err)
			}
			_ = s.Close()
		})
	}
}
