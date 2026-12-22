// Package dpbridge реализует платформонезависимую логику 32-битного моста
// DirectPlay: выбор сессии, нормализацию кадров rom1, seq/ACK-слой и loopback.
package dpbridge

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"rom-bot/internal/protocol/rom1/transport"
)

const (
	capGuaranteed = uint32(0x40)
	ackSize       = 8
	maxMessage    = transport.HeaderSize + transport.MaxPayload

	defaultRetransmitTimeout = 500 * time.Millisecond
	defaultReceivePoll       = 10 * time.Millisecond
)

// SessionInfo — найденная DirectPlay-сессия.
type SessionInfo struct {
	Name     string
	Instance [16]byte
}

// DirectPlayAPI — минимальный интерфейс DirectPlay, нужный мосту.
type DirectPlayAPI interface {
	InitializeConnection(host string) error
	EnumSessions() ([]SessionInfo, error)
	Open(s SessionInfo) error
	CreatePlayer(name string) error
	Caps() (uint32, error)
	Send(data []byte) error
	Receive(timeout time.Duration) ([]byte, error)
	Close() error
}

// SelectSession выбирает сессию: по точному имени или единственную доступную.
func SelectSession(sessions []SessionInfo, want string) (SessionInfo, error) {
	want = strings.TrimSpace(want)
	if want != "" {
		for _, s := range sessions {
			if s.Name == want {
				return s, nil
			}
		}
		return SessionInfo{}, fmt.Errorf("сессия %q не найдена (доступно: %s)", want, sessionNames(sessions))
	}
	switch len(sessions) {
	case 0:
		return SessionInfo{}, errors.New("на хосте нет доступных сессий DirectPlay")
	case 1:
		return sessions[0], nil
	default:
		return SessionInfo{}, fmt.Errorf("на хосте несколько сессий (%s); укажите server.session", sessionNames(sessions))
	}
}

func sessionNames(sessions []SessionInfo) string {
	if len(sessions) == 0 {
		return "нет"
	}
	names := make([]string, len(sessions))
	for i, s := range sessions {
		if s.Name == "" {
			names[i] = "<без имени>"
		} else {
			names[i] = s.Name
		}
	}
	return strings.Join(names, ", ")
}

// NormalizeIncoming превращает сообщение DirectPlay в канонический кадр rom1:
// первое dword — фактическая длина payload, b4..b7 из заголовка сообщения.
func NormalizeIncoming(msg []byte) ([]byte, error) {
	if len(msg) < transport.HeaderSize {
		return nil, fmt.Errorf("сообщение DirectPlay короче %d байт: %d", transport.HeaderSize, len(msg))
	}
	if len(msg) > maxMessage {
		return nil, fmt.Errorf("сообщение DirectPlay длиннее %d байт: %d", maxMessage, len(msg))
	}
	out := make([]byte, len(msg))
	binary.LittleEndian.PutUint32(out[:4], uint32(len(msg)-transport.HeaderSize))
	copy(out[4:8], msg[4:8])
	copy(out[8:], msg[8:])
	return out, nil
}

// Dumper пишет диагностический дамп: сырые сообщения DP и кадры rom1.
type Dumper struct {
	rawC2S    *os.File
	rawS2C    *os.File
	framesC2S *os.File
	framesS2C *os.File
}

// OpenDumper создаёт файлы дампа в каталоге dir (с перезаписью).
func OpenDumper(dir string) (*Dumper, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("дамп: каталог %s: %w", dir, err)
	}
	var opened []*os.File
	closeOpened := func() {
		for _, f := range opened {
			_ = f.Close()
		}
	}
	open := func(name string) (*os.File, error) {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			return nil, fmt.Errorf("дамп: файл %s: %w", name, err)
		}
		opened = append(opened, f)
		return f, nil
	}
	rawC2S, err := open("raw-c2s.bin")
	if err != nil {
		closeOpened()
		return nil, err
	}
	rawS2C, err := open("raw-s2c.bin")
	if err != nil {
		closeOpened()
		return nil, err
	}
	framesC2S, err := open("frames-c2s.bin")
	if err != nil {
		closeOpened()
		return nil, err
	}
	framesS2C, err := open("frames-s2c.bin")
	if err != nil {
		closeOpened()
		return nil, err
	}
	return &Dumper{rawC2S: rawC2S, rawS2C: rawS2C, framesC2S: framesC2S, framesS2C: framesS2C}, nil
}

// Close закрывает файлы дампа.
func (d *Dumper) Close() error {
	var firstErr error
	for _, f := range []*os.File{d.rawC2S, d.rawS2C, d.framesC2S, d.framesS2C} {
		if f == nil {
			continue
		}
		if err := f.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func record(f *os.File, b []byte) error {
	var hdr [4]byte
	binary.LittleEndian.PutUint32(hdr[:], uint32(len(b)))
	if _, err := f.Write(hdr[:]); err != nil {
		return err
	}
	_, err := f.Write(b)
	return err
}

// RawC2S сохраняет сырое исходящее сообщение DP (u32 длина + байты).
func (d *Dumper) RawC2S(msg []byte) error { return record(d.rawC2S, msg) }

// RawS2C сохраняет сырое входящее сообщение DP (u32 длина + байты).
func (d *Dumper) RawS2C(msg []byte) error { return record(d.rawS2C, msg) }

// FrameC2S дописывает канонический исходящий кадр rom1.
func (d *Dumper) FrameC2S(frame []byte) error {
	_, err := d.framesC2S.Write(frame)
	return err
}

// FrameS2C дописывает канонический входящий кадр rom1.
func (d *Dumper) FrameS2C(frame []byte) error {
	_, err := d.framesS2C.Write(frame)
	return err
}

// Options — параметры запуска моста.
type Options struct {
	// Addr — адрес loopback-сокета бота (host:port).
	Addr string
	// Host — хост DirectPlay-сессии.
	Host string
	// Session — имя сессии; пусто — единственная доступная.
	Session string
	// Player — имя игрока в DP-сессии.
	Player string
	// DumpDir — каталог дампа; пусто — дамп выключен.
	DumpDir string
	// RetransmitTimeout — таймаут повтора для режима без бита 0x40.
	RetransmitTimeout time.Duration
	// ReceivePoll — максимальное ожидание одного Receive.
	ReceivePoll time.Duration
}

type pendingFrame struct {
	seq    uint32
	wire   []byte
	sentAt time.Time
}

type runner struct {
	api     DirectPlayAPI
	dumper  *Dumper
	conn    net.Conn
	mode40  bool
	pending []pendingFrame
	nextSeq uint32
	expect  uint32
}

// Run входит в DP-сессию, создаёт игрока и обслуживает loopback-кадры,
// пока контекст не отменён или соединение с ботом не закрыто.
func Run(ctx context.Context, api DirectPlayAPI, opt Options) error {
	if strings.TrimSpace(opt.Addr) == "" {
		return errors.New("мост: не задан адрес loopback-сокета бота")
	}
	if opt.RetransmitTimeout <= 0 {
		opt.RetransmitTimeout = defaultRetransmitTimeout
	}
	if opt.ReceivePoll <= 0 {
		opt.ReceivePoll = defaultReceivePoll
	}

	if err := api.InitializeConnection(opt.Host); err != nil {
		return fmt.Errorf("мост: инициализация соединения с %s: %w", opt.Host, err)
	}
	defer func() { _ = api.Close() }()

	sessions, err := api.EnumSessions()
	if err != nil {
		return fmt.Errorf("мост: перечисление сессий: %w", err)
	}
	sess, err := SelectSession(sessions, opt.Session)
	if err != nil {
		return fmt.Errorf("мост: %w", err)
	}
	if err := api.Open(sess); err != nil {
		return fmt.Errorf("мост: вход в сессию %q: %w", sess.Name, err)
	}
	if err := api.CreatePlayer(opt.Player); err != nil {
		return fmt.Errorf("мост: создание игрока %q: %w", opt.Player, err)
	}
	caps, err := api.Caps()
	if err != nil {
		return fmt.Errorf("мост: capabilities: %w", err)
	}

	r := &runner{
		api:     api,
		mode40:  caps&capGuaranteed != 0,
		nextSeq: 1,
		expect:  1,
	}
	if opt.DumpDir != "" {
		d, err := OpenDumper(opt.DumpDir)
		if err != nil {
			return fmt.Errorf("мост: %w", err)
		}
		r.dumper = d
		defer func() { _ = d.Close() }()
	}

	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", opt.Addr)
	if err != nil {
		return fmt.Errorf("мост: подключение к боту %s: %w", opt.Addr, err)
	}
	r.conn = conn
	defer func() { _ = conn.Close() }()

	outCh := make(chan []byte)
	readErrCh := make(chan error, 1)
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			f, err := transport.ReadFrame(conn)
			if err != nil {
				readErrCh <- err
				return
			}
			frame := canonicalFrame(f)
			select {
			case outCh <- frame:
			case <-done:
				return
			}
		}
	}()

	for {
		msg, rerr := api.Receive(opt.ReceivePoll)
		if rerr != nil {
			return fmt.Errorf("мост: приём сообщения DirectPlay: %w", rerr)
		}
		if msg != nil {
			if err := r.handleIncoming(msg); err != nil {
				return err
			}
		}

		select {
		case frame := <-outCh:
			if err := r.handleOutgoing(frame); err != nil {
				return err
			}
		case err := <-readErrCh:
			return r.readEnd(err)
		default:
		}

		if !r.mode40 {
			if err := r.retransmit(time.Now(), opt.RetransmitTimeout); err != nil {
				return err
			}
		}

		select {
		case <-ctx.Done():
			return nil
		case err := <-readErrCh:
			return r.readEnd(err)
		default:
		}
	}
}

func (r *runner) readEnd(err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) {
		return nil
	}
	return fmt.Errorf("мост: чтение от бота: %w", err)
}

func canonicalFrame(f transport.Frame) []byte {
	out := make([]byte, transport.HeaderSize+len(f.Payload))
	binary.LittleEndian.PutUint32(out[:4], uint32(len(f.Payload)))
	out[4] = f.B4
	out[5] = f.B5
	out[6] = f.B6
	out[7] = f.B7
	copy(out[8:], f.Payload)
	return out
}

func (r *runner) handleIncoming(msg []byte) error {
	if r.dumper != nil {
		if err := r.dumper.RawS2C(msg); err != nil {
			return fmt.Errorf("мост: %w", err)
		}
	}
	if !r.mode40 && len(msg) == ackSize {
		ack := binary.LittleEndian.Uint32(msg[:4])
		r.handleAck(ack)
		return nil
	}
	frame, err := NormalizeIncoming(msg)
	if err != nil {
		return fmt.Errorf("мост: %w", err)
	}
	if r.mode40 {
		return r.deliver(frame)
	}
	seq := binary.LittleEndian.Uint32(msg[:4])
	switch {
	case seq < r.expect:
		// Дубликат: подтверждаем повторно, кадр не доставляем.
		return r.sendAck(seq)
	case seq > r.expect:
		// Разрыв последовательности: ждём повторную передачу.
		return nil
	default:
		r.expect++
		if err := r.deliver(frame); err != nil {
			return err
		}
		return r.sendAck(seq)
	}
}

func (r *runner) deliver(frame []byte) error {
	if r.dumper != nil {
		if err := r.dumper.FrameS2C(frame); err != nil {
			return fmt.Errorf("мост: %w", err)
		}
	}
	if err := writeFull(r.conn, frame); err != nil {
		return fmt.Errorf("мост: запись боту: %w", err)
	}
	return nil
}

func (r *runner) sendAck(seq uint32) error {
	ack := make([]byte, ackSize)
	binary.LittleEndian.PutUint32(ack[:4], seq)
	if r.dumper != nil {
		if err := r.dumper.RawC2S(ack); err != nil {
			return fmt.Errorf("мост: %w", err)
		}
	}
	if err := r.api.Send(ack); err != nil {
		return fmt.Errorf("мост: отправка ACK: %w", err)
	}
	return nil
}

func (r *runner) handleOutgoing(frame []byte) error {
	if r.dumper != nil {
		if err := r.dumper.FrameC2S(frame); err != nil {
			return fmt.Errorf("мост: %w", err)
		}
	}
	if r.mode40 {
		if r.dumper != nil {
			if err := r.dumper.RawC2S(frame); err != nil {
				return fmt.Errorf("мост: %w", err)
			}
		}
		if err := r.api.Send(frame); err != nil {
			return fmt.Errorf("мост: отправка сообщения DirectPlay: %w", err)
		}
		return nil
	}
	seq := r.nextSeq
	r.nextSeq++
	wire := make([]byte, len(frame))
	copy(wire, frame)
	binary.LittleEndian.PutUint32(wire[:4], seq)
	r.pending = append(r.pending, pendingFrame{seq: seq, wire: wire, sentAt: time.Now()})
	if r.dumper != nil {
		if err := r.dumper.RawC2S(wire); err != nil {
			return fmt.Errorf("мост: %w", err)
		}
	}
	if err := r.api.Send(wire); err != nil {
		return fmt.Errorf("мост: отправка сообщения DirectPlay: %w", err)
	}
	return nil
}

func (r *runner) handleAck(seq uint32) {
	kept := r.pending[:0]
	for _, p := range r.pending {
		if p.seq > seq {
			kept = append(kept, p)
		}
	}
	r.pending = kept
}

func (r *runner) retransmit(now time.Time, timeout time.Duration) error {
	for i := range r.pending {
		p := &r.pending[i]
		if now.Sub(p.sentAt) < timeout {
			continue
		}
		p.sentAt = now
		if r.dumper != nil {
			if err := r.dumper.RawC2S(p.wire); err != nil {
				return fmt.Errorf("мост: %w", err)
			}
		}
		if err := r.api.Send(p.wire); err != nil {
			return fmt.Errorf("мост: повторная отправка сообщения DirectPlay: %w", err)
		}
	}
	return nil
}

func writeFull(w io.Writer, b []byte) error {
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
