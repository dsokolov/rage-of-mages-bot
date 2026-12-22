package dpbridge

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"net"

	"rom-bot/internal/protocol/rom1/transport"
)

func TestSelectSession(t *testing.T) {
	a := SessionInfo{Name: "Игра A", Instance: [16]byte{1}}
	b := SessionInfo{Name: "Игра B", Instance: [16]byte{2}}

	got, err := SelectSession([]SessionInfo{a}, "")
	if err != nil || got.Name != a.Name {
		t.Fatalf("единственная сессия: %+v, %v", got, err)
	}
	got, err = SelectSession([]SessionInfo{a, b}, "Игра B")
	if err != nil || got.Name != b.Name {
		t.Fatalf("выбор по имени: %+v, %v", got, err)
	}
	if _, err := SelectSession([]SessionInfo{a, b}, ""); err == nil || !strings.Contains(err.Error(), "Игра A") || !strings.Contains(err.Error(), "Игра B") {
		t.Fatalf("неоднозначность: ожидался список имён, получено: %v", err)
	}
	if _, err := SelectSession([]SessionInfo{a, b}, "Игра C"); err == nil || !strings.Contains(err.Error(), "Игра A") {
		t.Fatalf("сессия не найдена: %v", err)
	}
	if _, err := SelectSession(nil, ""); err == nil || !strings.Contains(err.Error(), "нет доступных сессий") {
		t.Fatalf("пустой список: %v", err)
	}
}

func TestNormalizeIncoming(t *testing.T) {
	if _, err := NormalizeIncoming(make([]byte, 7)); err == nil || !strings.Contains(err.Error(), "короче") {
		t.Fatalf("короткое сообщение: %v", err)
	}
	if _, err := NormalizeIncoming(make([]byte, 8+transport.MaxPayload+1)); err == nil || !strings.Contains(err.Error(), "длиннее") {
		t.Fatalf("длинное сообщение: %v", err)
	}
	msg := make([]byte, 8+3)
	binary.LittleEndian.PutUint32(msg[:4], 0xdeadbeef)
	msg[4], msg[5], msg[6], msg[7] = 0, 7, 9, 2
	copy(msg[8:], []byte("abc"))
	frame, err := NormalizeIncoming(msg)
	if err != nil {
		t.Fatalf("NormalizeIncoming: %v", err)
	}
	if binary.LittleEndian.Uint32(frame[:4]) != 3 {
		t.Fatalf("длина payload = %d", binary.LittleEndian.Uint32(frame[:4]))
	}
	if !bytes.Equal(frame[4:8], msg[4:8]) || !bytes.Equal(frame[8:], []byte("abc")) {
		t.Fatalf("frame = % x", frame)
	}
}

type fakeAPI struct {
	mu      sync.Mutex
	events  []string
	initErr error
	enumErr error
	openErr error
	playErr error
	capsErr error
	sendErr error

	sessions []SessionInfo
	caps     uint32
	host     string
	opened   SessionInfo
	player   string
	sent     [][]byte
	recvCh   chan []byte
	closed   bool
}

func newFakeAPI(sessions []SessionInfo, caps uint32) *fakeAPI {
	return &fakeAPI{sessions: sessions, caps: caps, recvCh: make(chan []byte, 32)}
}

func (f *fakeAPI) event(name string) {
	f.mu.Lock()
	f.events = append(f.events, name)
	f.mu.Unlock()
}

func (f *fakeAPI) InitializeConnection(host string) error {
	f.event("init")
	f.mu.Lock()
	f.host = host
	f.mu.Unlock()
	return f.initErr
}

func (f *fakeAPI) EnumSessions() ([]SessionInfo, error) {
	f.event("enum")
	return f.sessions, f.enumErr
}

func (f *fakeAPI) Open(s SessionInfo) error {
	f.event("open")
	f.mu.Lock()
	f.opened = s
	f.mu.Unlock()
	return f.openErr
}

func (f *fakeAPI) CreatePlayer(name string) error {
	f.event("player")
	f.mu.Lock()
	f.player = name
	f.mu.Unlock()
	return f.playErr
}

func (f *fakeAPI) Caps() (uint32, error) {
	f.event("caps")
	return f.caps, f.capsErr
}

func (f *fakeAPI) Send(data []byte) error {
	f.event("send")
	cp := append([]byte(nil), data...)
	f.mu.Lock()
	f.sent = append(f.sent, cp)
	err := f.sendErr
	f.mu.Unlock()
	return err
}

func (f *fakeAPI) Receive(timeout time.Duration) ([]byte, error) {
	select {
	case m := <-f.recvCh:
		return append([]byte(nil), m...), nil
	case <-time.After(timeout):
		return nil, nil
	}
}

func (f *fakeAPI) Close() error {
	f.event("close")
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
	return nil
}

func (f *fakeAPI) push(msg []byte) {
	f.recvCh <- append([]byte(nil), msg...)
}

func (f *fakeAPI) sentCopy() [][]byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([][]byte, len(f.sent))
	for i, m := range f.sent {
		out[i] = append([]byte(nil), m...)
	}
	return out
}

func (f *fakeAPI) closedFlag() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed
}

func (f *fakeAPI) eventList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.events...)
}

func startBotListener(t *testing.T) (net.Listener, <-chan net.Conn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	accepted := make(chan net.Conn, 1)
	go func() {
		c, err := ln.Accept()
		if err == nil {
			accepted <- c
		}
	}()
	return ln, accepted
}

func waitConn(t *testing.T, accepted <-chan net.Conn) net.Conn {
	t.Helper()
	select {
	case c := <-accepted:
		t.Cleanup(func() { _ = c.Close() })
		return c
	case <-time.After(3 * time.Second):
		t.Fatal("мост не подключился к loopback")
		return nil
	}
}

func waitFor(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("не дождались: %s", what)
}

func startRun(t *testing.T, api *fakeAPI, opt Options) (context.CancelFunc, <-chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	errCh := make(chan error, 1)
	go func() { errCh <- Run(ctx, api, opt) }()
	return cancel, errCh
}

func waitRun(t *testing.T, cancel context.CancelFunc, errCh <-chan error) error {
	t.Helper()
	cancel()
	select {
	case err := <-errCh:
		return err
	case <-time.After(3 * time.Second):
		t.Fatal("Run не завершился")
		return nil
	}
}

func headerMsg(seqOrLen uint32, b5 byte, payload string) []byte {
	m := make([]byte, 8+len(payload))
	binary.LittleEndian.PutUint32(m[:4], seqOrLen)
	m[5] = b5
	copy(m[8:], payload)
	return m
}

func canonicalBytes(b5 byte, payload string) []byte {
	out := make([]byte, 8+len(payload))
	binary.LittleEndian.PutUint32(out[:4], uint32(len(payload)))
	out[5] = b5
	copy(out[8:], payload)
	return out
}

func ackMsg(seq uint32) []byte {
	out := make([]byte, 8)
	binary.LittleEndian.PutUint32(out[:4], seq)
	return out
}

func readRawRecords(t *testing.T, path string) [][]byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("чтение дампа %s: %v", path, err)
	}
	var out [][]byte
	for len(data) > 0 {
		if len(data) < 4 {
			t.Fatalf("дамп %s: обрезанная длина", path)
		}
		n := int(binary.LittleEndian.Uint32(data[:4]))
		data = data[4:]
		if len(data) < n {
			t.Fatalf("дамп %s: обрезанная запись", path)
		}
		out = append(out, append([]byte(nil), data[:n]...))
		data = data[n:]
	}
	return out
}

func TestRunMode40(t *testing.T) {
	ln, accepted := startBotListener(t)
	api := newFakeAPI([]SessionInfo{{Name: "Игра", Instance: [16]byte{1}}}, 0x40)
	dumpDir := filepath.Join(t.TempDir(), "dump")
	cancel, errCh := startRun(t, api, Options{
		Addr:              ln.Addr().String(),
		Host:              "127.0.0.1",
		Player:            "Бот",
		DumpDir:           dumpDir,
		RetransmitTimeout: 20 * time.Millisecond,
		ReceivePoll:       2 * time.Millisecond,
	})
	bot := waitConn(t, accepted)

	msg := headerMsg(0, 7, "hi")
	api.push(msg)
	if err := bot.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	fr, err := transport.ReadFrame(bot)
	if err != nil {
		t.Fatalf("ReadFrame: %v", err)
	}
	if fr.B5 != 7 || string(fr.Payload) != "hi" {
		t.Fatalf("frame = %+v", fr)
	}

	if err := transport.WriteFrame(bot, []byte("ping")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 2*time.Second, "отправка ботом сообщения в DP", func() bool { return len(api.sentCopy()) == 1 })
	sent := api.sentCopy()[0]
	want := canonicalBytes(0, "ping")
	want[7] = transport.OutgoingB7
	if !bytes.Equal(sent, want) {
		t.Fatalf("исходящее DP-сообщение = % x, ожидалось % x", sent, want)
	}

	if err := waitRun(t, cancel, errCh); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !api.closedFlag() {
		t.Fatal("API не закрыт")
	}
	gotEvents := strings.Join(api.eventList(), ",")
	wantEvents := "init,enum,open,player,caps,send,close"
	if gotEvents != wantEvents {
		t.Fatalf("порядок вызовов = %s, ожидалось %s", gotEvents, wantEvents)
	}

	rawS2C := readRawRecords(t, filepath.Join(dumpDir, "raw-s2c.bin"))
	if len(rawS2C) != 1 || !bytes.Equal(rawS2C[0], msg) {
		t.Fatalf("raw-s2c = % x", rawS2C)
	}
	rawC2S := readRawRecords(t, filepath.Join(dumpDir, "raw-c2s.bin"))
	if len(rawC2S) != 1 || !bytes.Equal(rawC2S[0], want) {
		t.Fatalf("raw-c2s = % x", rawC2S)
	}
	framesS2C, err := os.ReadFile(filepath.Join(dumpDir, "frames-s2c.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if wantFrame := canonicalBytes(7, "hi"); !bytes.Equal(framesS2C, wantFrame) {
		t.Fatalf("frames-s2c = % x, ожидалось % x", framesS2C, wantFrame)
	}
	framesC2S, err := os.ReadFile(filepath.Join(dumpDir, "frames-c2s.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(framesC2S, want) {
		t.Fatalf("frames-c2s = % x, ожидалось % x", framesC2S, want)
	}
}

func TestRunNonMode40SeqAck(t *testing.T) {
	ln, accepted := startBotListener(t)
	api := newFakeAPI([]SessionInfo{{Name: "S"}}, 0)
	cancel, errCh := startRun(t, api, Options{
		Addr:              ln.Addr().String(),
		Host:              "127.0.0.1",
		Player:            "Бот",
		RetransmitTimeout: 40 * time.Millisecond,
		ReceivePoll:       2 * time.Millisecond,
	})
	bot := waitConn(t, accepted)

	if err := transport.WriteFrame(bot, []byte("one")); err != nil {
		t.Fatal(err)
	}
	if err := transport.WriteFrame(bot, []byte("two")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 2*time.Second, "два исходящих сообщения", func() bool { return len(api.sentCopy()) >= 2 })
	sent := api.sentCopy()
	for i, wantPayload := range []string{"one", "two"} {
		m := sent[i]
		if binary.LittleEndian.Uint32(m[:4]) != uint32(i+1) {
			t.Fatalf("сообщение %d: seq = %d", i, binary.LittleEndian.Uint32(m[:4]))
		}
		if !bytes.Equal(m[4:8], []byte{0, 0, 0, transport.OutgoingB7}) {
			t.Fatalf("сообщение %d: b4..b7 = % x", i, m[4:8])
		}
		if string(m[8:]) != wantPayload {
			t.Fatalf("сообщение %d: payload = %q", i, m[8:])
		}
	}

	// Снимаем ACK-ами наши seq 1 и 2, чтобы повторы не мешали проверкам.
	api.push(ackMsg(1))
	api.push(ackMsg(2))
	time.Sleep(20 * time.Millisecond)

	// Сервер -> бот: seq 1, доставка.
	api.push(headerMsg(1, 3, "A"))
	if err := bot.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	fr, err := transport.ReadFrame(bot)
	if err != nil {
		t.Fatalf("ReadFrame: %v", err)
	}
	if fr.B5 != 3 || string(fr.Payload) != "A" {
		t.Fatalf("frame = %+v", fr)
	}
	waitFor(t, 2*time.Second, "ACK seq 1", func() bool {
		for _, m := range api.sentCopy() {
			if bytes.Equal(m, ackMsg(1)) {
				return true
			}
		}
		return false
	})

	// Дубликат seq 1: не доставляется, ACK повторяется.
	before := len(api.sentCopy())
	api.push(headerMsg(1, 3, "A"))
	waitFor(t, 2*time.Second, "повторный ACK seq 1", func() bool { return len(api.sentCopy()) > before })
	_ = bot.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	if _, err := transport.ReadFrame(bot); err == nil {
		t.Fatal("дубликат seq 1 доставлен боту")
	}

	// Разрыв: seq 3 без ACK и без доставки.
	before = len(api.sentCopy())
	api.push(headerMsg(3, 3, "C"))
	time.Sleep(30 * time.Millisecond)
	if len(api.sentCopy()) != before {
		t.Fatal("отправлен ACK на сообщение с разрывом последовательности")
	}

	// seq 2: доставка и ACK.
	api.push(headerMsg(2, 3, "B"))
	_ = bot.SetReadDeadline(time.Now().Add(2 * time.Second))
	fr, err = transport.ReadFrame(bot)
	if err != nil {
		t.Fatalf("ReadFrame: %v", err)
	}
	if string(fr.Payload) != "B" {
		t.Fatalf("payload = %q", fr.Payload)
	}
	waitFor(t, 2*time.Second, "ACK seq 2", func() bool {
		for _, m := range api.sentCopy() {
			if bytes.Equal(m, ackMsg(2)) {
				return true
			}
		}
		return false
	})

	// Повторы после ACK не идут.
	stable := len(api.sentCopy())
	time.Sleep(150 * time.Millisecond)
	if got := len(api.sentCopy()); got != stable {
		t.Fatalf("после ACK продолжаются отправки: %d -> %d", stable, got)
	}

	if err := waitRun(t, cancel, errCh); err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func TestRunNonMode40Retransmit(t *testing.T) {
	ln, accepted := startBotListener(t)
	api := newFakeAPI([]SessionInfo{{Name: "S"}}, 0)
	cancel, errCh := startRun(t, api, Options{
		Addr:              ln.Addr().String(),
		Host:              "127.0.0.1",
		Player:            "Бот",
		RetransmitTimeout: 25 * time.Millisecond,
		ReceivePoll:       2 * time.Millisecond,
	})
	bot := waitConn(t, accepted)

	if err := transport.WriteFrame(bot, []byte("x")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 2*time.Second, "повторная отправка", func() bool { return len(api.sentCopy()) >= 2 })
	sent := api.sentCopy()
	if !bytes.Equal(sent[0], sent[1]) {
		t.Fatalf("повтор отличается: % x vs % x", sent[0], sent[1])
	}
	if binary.LittleEndian.Uint32(sent[0][:4]) != 1 {
		t.Fatalf("seq = %d", binary.LittleEndian.Uint32(sent[0][:4]))
	}
	api.push(ackMsg(1))
	time.Sleep(20 * time.Millisecond)
	stable := len(api.sentCopy())
	time.Sleep(150 * time.Millisecond)
	if got := len(api.sentCopy()); got != stable {
		t.Fatalf("после ACK продолжаются повторы: %d -> %d", stable, got)
	}
	if err := waitRun(t, cancel, errCh); err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func TestRunInvalidIncomingMessage(t *testing.T) {
	ln, accepted := startBotListener(t)
	api := newFakeAPI([]SessionInfo{{Name: "S"}}, 0x40)
	_, errCh := startRun(t, api, Options{
		Addr:        ln.Addr().String(),
		Host:        "127.0.0.1",
		Player:      "Бот",
		ReceivePoll: 2 * time.Millisecond,
	})
	_ = waitConn(t, accepted)
	api.push([]byte{1, 2, 3})
	select {
	case err := <-errCh:
		if err == nil || !strings.Contains(err.Error(), "короче 8") {
			t.Fatalf("ожидалась ошибка формата сообщения, получено: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run не вернул ошибку")
	}
	if !api.closedFlag() {
		t.Fatal("API не закрыт после ошибки")
	}
}

func TestRunSetupErrors(t *testing.T) {
	cases := []struct {
		name      string
		setup     func(*fakeAPI)
		opt       Options
		wantErr   string
		noDial    bool
	}{
		{
			name:    "ошибка InitializeConnection",
			setup:   func(a *fakeAPI) { a.initErr = errors.New("нет провайдера") },
			wantErr: "нет провайдера",
		},
		{
			name:    "ошибка EnumSessions",
			setup:   func(a *fakeAPI) { a.enumErr = errors.New("таймаут перечисления") },
			wantErr: "таймаут перечисления",
		},
		{
			name:    "нет сессий",
			setup:   func(a *fakeAPI) { a.sessions = nil },
			wantErr: "нет доступных сессий",
		},
		{
			name:    "несколько сессий",
			setup:   func(a *fakeAPI) { a.sessions = []SessionInfo{{Name: "A"}, {Name: "B"}} },
			wantErr: "A, B",
			noDial:  true,
		},
		{
			name:    "сессия не найдена",
			setup:   func(a *fakeAPI) { a.sessions = []SessionInfo{{Name: "A"}} },
			opt:     Options{Session: "Z"},
			wantErr: "Z",
		},
		{
			name:    "ошибка Open",
			setup:   func(a *fakeAPI) { a.openErr = errors.New("сессия закрыта") },
			wantErr: "вход в сессию",
		},
		{
			name:    "ошибка CreatePlayer",
			setup:   func(a *fakeAPI) { a.playErr = errors.New("имя занято") },
			wantErr: "создание игрока",
			noDial:  true,
		},
		{
			name:    "ошибка Caps",
			setup:   func(a *fakeAPI) { a.capsErr = errors.New("нет caps") },
			wantErr: "capabilities",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ln, accepted := startBotListener(t)
			api := newFakeAPI([]SessionInfo{{Name: "S"}}, 0x40)
			if tc.setup != nil {
				tc.setup(api)
			}
			opt := Options{Addr: ln.Addr().String(), Host: "127.0.0.1", Player: "Бот", ReceivePoll: 2 * time.Millisecond}
			if tc.opt.Session != "" {
				opt.Session = tc.opt.Session
			}
			err := Run(context.Background(), api, opt)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("ожидалась ошибка %q, получено: %v", tc.wantErr, err)
			}
			if tc.noDial {
				select {
				case <-accepted:
					t.Fatal("мост подключился к боту несмотря на ошибку")
				case <-time.After(30 * time.Millisecond):
				}
			}
		})
	}
}

func TestRunDialErrorClosesAPI(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	api := newFakeAPI([]SessionInfo{{Name: "S"}}, 0x40)
	err = Run(context.Background(), api, Options{Addr: addr, Host: "127.0.0.1", Player: "Бот", ReceivePoll: 2 * time.Millisecond})
	if err == nil || !strings.Contains(err.Error(), "подключение к боту") {
		t.Fatalf("ожидалась ошибка подключения, получено: %v", err)
	}
	if !api.closedFlag() {
		t.Fatal("API не закрыт после ошибки подключения")
	}
}

func TestRunHostAndPlayerPassed(t *testing.T) {
	ln, accepted := startBotListener(t)
	api := newFakeAPI([]SessionInfo{{Name: "Сессия", Instance: [16]byte{9}}}, 0x40)
	cancel, errCh := startRun(t, api, Options{
		Addr:        ln.Addr().String(),
		Host:        "192.168.1.5",
		Player:      "Бот",
		ReceivePoll: 2 * time.Millisecond,
	})
	_ = waitConn(t, accepted)
	api.mu.Lock()
	host, player, opened := api.host, api.player, api.opened
	api.mu.Unlock()
	if host != "192.168.1.5" || player != "Бот" {
		t.Fatalf("host=%q player=%q", host, player)
	}
	if opened.Name != "Сессия" || opened.Instance[0] != 9 {
		t.Fatalf("opened = %+v", opened)
	}
	if err := waitRun(t, cancel, errCh); err != nil {
		t.Fatalf("Run: %v", err)
	}
}
