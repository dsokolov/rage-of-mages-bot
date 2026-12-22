// Package session реализует сессию протокола ROM.EXE: вход по логину/паролю,
// синтетическое лобби, вход в мир, таблицу имён, чат и очередь событий.
package session

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"rom-bot/internal/game"
	"rom-bot/internal/protocol/rom1/charset"
	"rom-bot/internal/protocol/rom1/codec"
	"rom-bot/internal/protocol/rom1/transport"
)

const (
	defaultGameID   = "rom1-1"
	defaultGameName = "Игра ROM"

	authTimeoutDefault = 10 * time.Second
	joinTimeoutDefault = 10 * time.Second
)

// conn — соединение с кадрированием; в тестах подменяется net.Pipe.
type conn interface {
	ReadFrame() (transport.Frame, error)
	WriteFrame(payload []byte) error
	Close() error
}

type state int

const (
	stateNew state = iota
	stateAuthenticating
	stateAuthenticated
	stateJoining
	stateInGame
	stateClosed
)

type authResult struct{ err error }

type joinResult struct{ err error }

// Session — клиент протокола ROM.EXE.
type Session struct {
	cfg         game.Config
	log         *slog.Logger
	dial        func(ctx context.Context, addr string) (conn, error)
	authTimeout time.Duration
	joinTimeout time.Duration

	mu          sync.Mutex
	state       state
	conn        conn
	names       map[uint16]string
	authText    string
	joinText    string
	streamBytes int64
	lostErr     error
	snapshot    []codec.Packet
	world       *worldState

	writeMu sync.Mutex

	authCh chan authResult
	joinCh chan joinResult

	eventsCh chan game.Event
	qMu      sync.Mutex
	queue    []game.Event
	qNotify  chan struct{}
	qClosed  bool

	stopCh   chan struct{}
	stopOnce sync.Once
	pumpDone chan struct{}
}

// New создаёт сессию; соединение устанавливается в Connect.
func New(cfg game.Config, log *slog.Logger) *Session {
	if log == nil {
		log = slog.Default()
	}
	s := &Session{
		cfg:         cfg,
		log:         log,
		authTimeout: authTimeoutDefault,
		joinTimeout: joinTimeoutDefault,
		state:       stateNew,
		names:       make(map[uint16]string),
		authCh:      make(chan authResult, 1),
		joinCh:      make(chan joinResult, 1),
		eventsCh:    make(chan game.Event),
		qNotify:     make(chan struct{}, 1),
		stopCh:      make(chan struct{}),
		pumpDone:    make(chan struct{}),
	}
	s.dial = func(ctx context.Context, addr string) (conn, error) {
		return transport.Open(ctx, transport.Options{
			Transport: cfg.Transport,
			Host:      addr,
			Session:   cfg.Session,
			Player:    cfg.Player,
			Bridge:    cfg.Bridge,
		})
	}
	go s.pump()
	return s
}

// Connect подключается к серверу, отправляет логин 0x0c (+ тик 0x64) и ждёт 0x0e.
func (s *Session) Connect(ctx context.Context) error {
	s.mu.Lock()
	if s.state != stateNew {
		st := s.state
		s.mu.Unlock()
		if st == stateClosed {
			return errors.New("rom1: клиент закрыт")
		}
		return errors.New("rom1: уже подключено")
	}
	s.state = stateAuthenticating
	s.authText = ""
	s.joinText = ""
	s.lostErr = nil
	s.mu.Unlock()

	c, err := s.dial(ctx, s.cfg.Address)
	if err != nil {
		s.abort()
		return err
	}
	s.mu.Lock()
	if s.state != stateAuthenticating {
		s.mu.Unlock()
		_ = c.Close()
		return errors.New("rom1: клиент закрыт")
	}
	s.conn = c
	s.mu.Unlock()

	go s.readLoop(c)

	loginPacket, err := s.loginPacket()
	if err != nil {
		s.abort()
		return err
	}
	if err := s.writeFrame(append(loginPacket, tickPacket()...)); err != nil {
		s.abort()
		return fmt.Errorf("rom1: отправка логина: %w", err)
	}

	timer := time.NewTimer(s.authTimeout)
	defer timer.Stop()
	select {
	case res := <-s.authCh:
		if res.err != nil {
			s.abort()
			return res.err
		}
		return nil
	case <-ctx.Done():
		s.abort()
		return fmt.Errorf("rom1: вход: %w", ctx.Err())
	case <-timer.C:
		s.abort()
		return errors.New("rom1: таймаут ожидания ответа на вход")
	case <-s.stopCh:
		return errors.New("rom1: клиент закрыт")
	}
}

func (s *Session) loginPacket() ([]byte, error) {
	login, err := charset.Encode(s.cfg.Login)
	if err != nil {
		return nil, fmt.Errorf("rom1: логин: %w", err)
	}
	password, err := charset.Encode(s.cfg.Password)
	if err != nil {
		return nil, fmt.Errorf("rom1: пароль: %w", err)
	}
	raw := make([]byte, 0, len(login)+1+len(password))
	raw = append(raw, login...)
	raw = append(raw, 0x01)
	raw = append(raw, password...)
	return encodePacket(0x0c, stringPayload(0, raw))
}

// Games возвращает единственную синтетическую игру без сетевых запросов.
func (s *Session) Games(ctx context.Context) ([]game.GameInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	st := s.state
	lost := s.lostErr
	s.mu.Unlock()
	if st == stateClosed {
		if lost != nil {
			return nil, fmt.Errorf("rom1: соединение потеряно: %w", lost)
		}
		return nil, errors.New("rom1: клиент закрыт")
	}
	if st != stateAuthenticated && st != stateJoining && st != stateInGame {
		return nil, errors.New("rom1: список игр доступен после подключения")
	}
	return []game.GameInfo{s.gameInfo()}, nil
}

func (s *Session) gameInfo() game.GameInfo {
	if s.cfg.Game != "" {
		return game.GameInfo{ID: s.cfg.Game, Name: s.cfg.Game}
	}
	return game.GameInfo{ID: defaultGameID, Name: defaultGameName}
}

// Join отправляет последовательность входа в мир и блокируется до метки 0x03.
func (s *Session) Join(ctx context.Context, _ string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	st := s.state
	lost := s.lostErr
	if st == stateClosed {
		s.mu.Unlock()
		if lost != nil {
			return fmt.Errorf("rom1: соединение потеряно: %w", lost)
		}
		return errors.New("rom1: клиент закрыт")
	}
	if st != stateAuthenticated {
		s.mu.Unlock()
		if st == stateJoining || st == stateInGame {
			return errors.New("rom1: вход в игру уже выполнен")
		}
		return errors.New("rom1: вход в игру до подключения")
	}
	s.state = stateJoining
	s.joinText = ""
	s.snapshot = nil
	s.world = nil
	s.mu.Unlock()

	frames, err := s.joinFrames()
	if err != nil {
		s.abort()
		return err
	}

	sendCh := make(chan error, 1)
	go func() { sendCh <- s.sendFrames(frames) }()

	var sendErr error
	timer := time.NewTimer(s.joinTimeout)
	defer timer.Stop()
	for {
		select {
		case res := <-s.joinCh:
			if res.err != nil {
				s.abort()
				return res.err
			}
			return nil
		case err := <-sendCh:
			if err != nil {
				sendErr = err
				s.log.Debug("rom1: отправка входа в игру прервана", "ошибка", err)
			} else {
				sendCh = nil
			}
		case <-ctx.Done():
			s.abort()
			return fmt.Errorf("rom1: ожидание входа в мир: %w", ctx.Err())
		case <-timer.C:
			s.abort()
			if sendErr != nil {
				return fmt.Errorf("rom1: отправка шагов входа: %w", sendErr)
			}
			return errors.New("rom1: таймаут ожидания входа в мир")
		case <-s.stopCh:
			return errors.New("rom1: клиент закрыт")
		}
	}
}

func (s *Session) sendFrames(frames [][]byte) error {
	for i, f := range frames {
		if err := s.writeFrame(f); err != nil {
			return fmt.Errorf("шаг %d: %w", i+1, err)
		}
	}
	return nil
}

func (s *Session) joinFrames() ([][]byte, error) {
	name, err := charset.Encode(s.cfg.Player)
	if err != nil {
		return nil, fmt.Errorf("rom1: имя героя: %w", err)
	}
	if len(name) > charset.MaxNameBytes {
		return nil, fmt.Errorf("rom1: имя героя занимает %d байт в кодировке ROM, максимум %d",
			len(name), charset.MaxNameBytes)
	}

	// Профиль 0x02: тип + 12-байтовый шаблон + имя с NUL + нулевое заполнение.
	profile := make([]byte, 44)
	copy(profile, profileTemplate)
	copy(profile[len(profileTemplate):], name)
	profilePacket, err := encodePacket(0x02, profile)
	if err != nil {
		return nil, err
	}

	// 0x48 и 0x04 — фиксированные шаги из дампа 4.
	step48, err := encodePacket(0x48, []byte{0x15, 0x19, 0x21, 0x29, 0x02, 0xc1, 0x00, 0x00})
	if err != nil {
		return nil, err
	}
	step04, err := encodePacket(0x04, []byte{0x00, 0x00, 0x00, 0x00, 0x02, 0xc1, 0x00, 0x00})
	if err != nil {
		return nil, err
	}

	tick := tickPacket()
	frames := [][]byte{
		append(profilePacket, tick...),
		append(step48, tick...),
		append(step04, tick...),
	}
	flags := []uint32{0, 1, 1}
	for i := 0; i < 3; i++ {
		payload := make([]byte, 8)
		binary.LittleEndian.PutUint32(payload[0:4], uint32(i+1))
		binary.LittleEndian.PutUint32(payload[4:8], flags[i])
		pkt, err := encodePacket(0x46, payload)
		if err != nil {
			return nil, err
		}
		frames = append(frames, append(pkt, tick...))
	}
	return frames, nil
}

var profileTemplate = []byte{
	0xf3, 0x93, 0xeb, 0xb5, 0x1f, 0x00, 0x00, 0x00,
	0x01, 0x00, 0x00, 0x00,
}

// Send отправляет действие в игру: чат (0x91) или приказ движения (0x16).
func (s *Session) Send(ctx context.Context, a game.Action) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	switch act := a.(type) {
	case game.Say:
		return s.sendSay(act)
	case game.MoveTo:
		return s.sendMoveTo(act)
	default:
		return fmt.Errorf("rom1: действие %T не поддерживается", a)
	}
}

func (s *Session) sendSay(say game.Say) error {
	text, err := charset.Encode(say.Text)
	if err != nil {
		return fmt.Errorf("rom1: текст сообщения: %w", err)
	}
	if len(text) > 255 {
		return fmt.Errorf("rom1: текст сообщения занимает %d байт, максимум 255", len(text))
	}

	s.mu.Lock()
	st := s.state
	lost := s.lostErr
	s.mu.Unlock()
	if st != stateInGame {
		if st == stateClosed && lost != nil {
			return fmt.Errorf("rom1: соединение потеряно: %w", lost)
		}
		if st == stateClosed {
			return errors.New("rom1: клиент закрыт")
		}
		return errors.New("rom1: отправка возможна только в игре")
	}

	pkt, err := encodePacket(0x91, stringPayload(0, text))
	if err != nil {
		return err
	}
	if err := s.writeFrame(append(pkt, tickPacket()...)); err != nil {
		return fmt.Errorf("rom1: отправка сообщения: %w", err)
	}
	return nil
}

func moveOrderErr(format string, args ...any) error {
	return fmt.Errorf("rom1: приказ движения: "+format, args...)
}

func (s *Session) sendMoveTo(m game.MoveTo) error {
	s.mu.Lock()
	st := s.state
	lost := s.lostErr
	var self game.EntityID
	inBounds := false
	if st == stateInGame && s.world != nil {
		self = s.world.self
		inBounds = s.world.cellInBounds(m.To)
	}
	s.mu.Unlock()

	if st != stateInGame {
		if st == stateClosed && lost != nil {
			return moveOrderErr("соединение потеряно: %w", lost)
		}
		if st == stateClosed {
			return moveOrderErr("%s", "клиент закрыт")
		}
		return moveOrderErr("%s", "отправка возможна только в игре")
	}
	if self == 0 {
		return moveOrderErr("%s", "свой юнит ещё не известен")
	}
	if m.Unit != self {
		return moveOrderErr("юнит %d не является своим", m.Unit)
	}
	if !inBounds {
		return moveOrderErr("клетка (%d, %d) вне границ карты", m.To.X, m.To.Y)
	}
	pkt, err := encodeMoveOrder(self, m.To)
	if err != nil {
		return moveOrderErr("кодирование: %v", err)
	}
	if err := s.writeFrame(append(pkt, tickPacket()...)); err != nil {
		return moveOrderErr("отправка: %w", err)
	}
	return nil
}

// encodeMoveOrder собирает пакет 0x16: слова координат полклеточной сетки,
// N=1 и слово unit id.
func encodeMoveOrder(unit game.EntityID, to game.Position) ([]byte, error) {
	if unit > 0xffff {
		return nil, fmt.Errorf("id юнита %d не помещается в слово", unit)
	}
	xw, ok := wireCoordToWord(cellToWire(to.X))
	if !ok {
		return nil, fmt.Errorf("клетка (%d, %d) не представима в слове координаты", to.X, to.Y)
	}
	yw, ok := wireCoordToWord(cellToWire(to.Y))
	if !ok {
		return nil, fmt.Errorf("клетка (%d, %d) не представима в слове координаты", to.X, to.Y)
	}
	payload := make([]byte, 11)
	binary.LittleEndian.PutUint16(payload[0:2], xw)
	binary.LittleEndian.PutUint16(payload[2:4], yw)
	payload[8] = 1
	binary.LittleEndian.PutUint16(payload[9:11], uint16(unit))
	return encodePacket(0x16, payload)
}

// Events возвращает поток событий; канал закрывается при остановке сессии.
func (s *Session) Events() <-chan game.Event { return s.eventsCh }

// Close закрывает соединение; повторные вызовы безопасны, Disconnected не шлётся.
func (s *Session) Close() error {
	s.abort()
	<-s.pumpDone
	return nil
}

func (s *Session) writeFrame(payload []byte) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.mu.Lock()
	c := s.conn
	st := s.state
	s.mu.Unlock()
	if c == nil || st == stateClosed {
		return errors.New("rom1: соединение закрыто")
	}
	return c.WriteFrame(payload)
}

func (s *Session) abort() {
	s.stopOnce.Do(func() {
		s.mu.Lock()
		s.state = stateClosed
		c := s.conn
		s.conn = nil
		s.snapshot = nil
		s.mu.Unlock()

		s.qMu.Lock()
		s.qClosed = true
		s.queue = nil
		s.qMu.Unlock()

		close(s.stopCh)
		if c != nil {
			_ = c.Close()
		}
	})
}

func (s *Session) readLoop(c conn) {
	dec := codec.NewDecoder()
	for {
		frame, err := c.ReadFrame()
		if err != nil {
			s.handleStreamError(err)
			return
		}
		pkts, derr := dec.Feed(frame.Payload)
		for _, pkt := range pkts {
			s.handlePacket(pkt)
		}
		s.mu.Lock()
		s.streamBytes += int64(len(frame.Payload))
		s.mu.Unlock()
		if derr != nil {
			s.handleStreamError(derr)
			return
		}
	}
}

func (s *Session) handleStreamError(err error) {
	s.mu.Lock()
	st := s.state
	if st == stateClosed {
		s.mu.Unlock()
		return
	}
	s.state = stateClosed
	s.lostErr = err
	c := s.conn
	s.conn = nil
	s.snapshot = nil
	s.mu.Unlock()
	if c != nil {
		_ = c.Close()
	}
	s.log.Debug("rom1: обрыв соединения", "ошибка", err)

	switch st {
	case stateAuthenticating:
		deliver(s.authCh, authResult{err: fmt.Errorf("rom1: соединение прервано во время входа: %w", err)})
	case stateJoining:
		deliver(s.joinCh, joinResult{err: fmt.Errorf("rom1: соединение прервано во время входа в игру: %w", err)})
	}
	s.finishEvents(game.Disconnected{Err: err})
}

func (s *Session) bufferSnapshot(pkt codec.Packet) {
	switch pkt.Type {
	case 0x03, 0x0b, 0x0e:
		return
	}
	s.mu.Lock()
	if s.state == stateJoining {
		s.snapshot = append(s.snapshot, pkt)
	}
	s.mu.Unlock()
}

func (s *Session) applyWorldPacket(pkt codec.Packet) {
	s.mu.Lock()
	if s.state != stateInGame || s.world == nil {
		s.mu.Unlock()
		return
	}
	evs := s.world.update(pkt)
	s.mu.Unlock()
	for _, ev := range evs {
		s.pushEvent(ev)
	}
}

func (s *Session) handlePacket(pkt codec.Packet) {
	s.bufferSnapshot(pkt)
	switch pkt.Type {
	case 0x96:
		id, text := parseStringPacket(pkt)
		s.mu.Lock()
		if s.state != stateClosed {
			s.names[id] = text
		}
		var evs []game.Event
		if s.state == stateInGame && s.world != nil {
			evs = s.world.update(pkt)
		}
		s.mu.Unlock()
		for _, ev := range evs {
			s.pushEvent(ev)
		}

	case 0x91:
		id, text := parseStringPacket(pkt)
		s.mu.Lock()
		st := s.state
		switch st {
		case stateAuthenticating:
			if id == 0 {
				s.authText = text
			}
			s.mu.Unlock()
		case stateJoining:
			if id == 0 {
				s.joinText = text
			}
			s.mu.Unlock()
		case stateInGame:
			sender := ""
			if id != 0 {
				sender = s.names[id]
			}
			s.mu.Unlock()
			s.pushEvent(game.ChatMessage{Sender: sender, Text: text})
		default:
			s.mu.Unlock()
		}

	case 0x0e:
		s.mu.Lock()
		if s.state == stateAuthenticating {
			s.state = stateAuthenticated
			s.mu.Unlock()
			deliver(s.authCh, authResult{})
			return
		}
		s.mu.Unlock()

	case 0x0b:
		s.mu.Lock()
		st := s.state
		text := s.authText
		if st == stateJoining {
			text = s.joinText
			s.snapshot = nil
		}
		s.mu.Unlock()
		switch st {
		case stateAuthenticating:
			deliver(s.authCh, authResult{err: refusalError("вход", text)})
		case stateJoining:
			deliver(s.joinCh, joinResult{err: refusalError("вход в игру", text)})
		}

	case 0x03:
		s.mu.Lock()
		if s.state == stateJoining {
			s.state = stateInGame
			pkts := s.snapshot
			s.snapshot = nil
			w := newWorldState(func(id uint16) string { return s.names[id] }, s.cfg.Player)
			s.world = w
			self, entities := w.applySnapshot(pkts)
			gi := s.gameInfo()
			s.mu.Unlock()
			s.pushEvent(game.Joined{Game: gi})
			s.pushEvent(game.WorldUpdated{Self: self, Entities: entities})
			deliver(s.joinCh, joinResult{})
			return
		}
		s.mu.Unlock()

	default:
		s.applyWorldPacket(pkt)
	}
}

func refusalError(stage, text string) error {
	if text == "" {
		return fmt.Errorf("rom1: %s отклонён сервером", stage)
	}
	return fmt.Errorf("rom1: %s отклонён: %s", stage, text)
}

func parseStringPacket(pkt codec.Packet) (uint16, string) {
	dword := binary.LittleEndian.Uint32(pkt.Payload[0:4])
	l := int(pkt.Payload[4])
	return uint16(dword), charset.Decode(pkt.Payload[5 : 5+l])
}

func stringPayload(dword uint32, raw []byte) []byte {
	payload := make([]byte, 6+len(raw))
	binary.LittleEndian.PutUint32(payload[0:4], dword)
	payload[4] = byte(len(raw))
	copy(payload[5:], raw)
	return payload
}

func encodePacket(t byte, payload []byte) ([]byte, error) {
	return codec.Encode(codec.Packet{Type: t, Payload: payload})
}

func tickPacket() []byte {
	pkt, err := encodePacket(0x64, []byte{1, 0, 0, 0})
	if err != nil {
		panic(err)
	}
	return pkt
}

func deliver[T any](ch chan T, v T) {
	select {
	case ch <- v:
	default:
	}
}

func (s *Session) pushEvent(ev game.Event) {
	s.qMu.Lock()
	if s.qClosed {
		s.qMu.Unlock()
		return
	}
	s.queue = append(s.queue, ev)
	s.qMu.Unlock()
	s.notifyPump()
}

func (s *Session) finishEvents(ev game.Event) {
	s.qMu.Lock()
	if !s.qClosed {
		s.queue = append(s.queue, ev)
		s.qClosed = true
	}
	s.qMu.Unlock()
	s.notifyPump()
}

func (s *Session) notifyPump() {
	select {
	case s.qNotify <- struct{}{}:
	default:
	}
}

func (s *Session) pump() {
	defer close(s.pumpDone)
	defer close(s.eventsCh)
	for {
		s.qMu.Lock()
		if len(s.queue) > 0 {
			ev := s.queue[0]
			s.queue = s.queue[1:]
			s.qMu.Unlock()
			select {
			case s.eventsCh <- ev:
			case <-s.stopCh:
				return
			}
			continue
		}
		closed := s.qClosed
		s.qMu.Unlock()
		if closed {
			return
		}
		select {
		case <-s.qNotify:
		case <-s.stopCh:
			return
		}
	}
}
