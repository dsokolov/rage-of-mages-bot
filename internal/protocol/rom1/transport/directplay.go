package transport

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Options — параметры открытия транспорта rom1.
type Options struct {
	// Transport — tcp (по умолчанию для пустого значения) или directplay.
	Transport string
	// Host — адрес: host:port для tcp, хост DirectPlay-сессии для directplay.
	Host string
	// Session — имя DirectPlay-сессии; пусто — единственная доступная.
	Session string
	// Player — имя игрока в DirectPlay-сессии.
	Player string
	// Bridge — путь к 32-битному мосту; пусто — rom-dp-bridge.exe рядом с ботом.
	Bridge string
}

// FrameConn — соединение с кадрированием протокола rom1.
type FrameConn interface {
	ReadFrame() (Frame, error)
	WriteFrame(payload []byte) error
	Close() error
}

// Open открывает соединение выбранного транспорта.
func Open(ctx context.Context, opt Options) (FrameConn, error) {
	switch strings.ToLower(strings.TrimSpace(opt.Transport)) {
	case "", "tcp":
		c, err := Dial(ctx, opt.Host)
		if err != nil {
			return nil, err
		}
		return c, nil
	case "directplay":
		return DialDirectPlay(ctx, opt)
	default:
		return nil, fmt.Errorf("транспорт: неизвестный транспорт %q", opt.Transport)
	}
}

// ResolveBridgePath возвращает путь к мосту DirectPlay: явный из конфига
// либо rom-dp-bridge.exe рядом с исполняемым файлом бота.
func ResolveBridgePath(configured string) (string, error) {
	if strings.TrimSpace(configured) != "" {
		return configured, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("транспорт: путь к исполняемому файлу бота: %w", err)
	}
	return filepath.Join(filepath.Dir(exe), "rom-dp-bridge.exe"), nil
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// DialDirectPlay запускает мост DirectPlay и ждёт его подключения к loopback.
// Подключение моста означает успешный вход в DP-сессию и создание игрока.
func DialDirectPlay(ctx context.Context, opt Options) (FrameConn, error) {
	if strings.TrimSpace(opt.Host) == "" {
		return nil, errors.New("транспорт: не задан хост DirectPlay")
	}
	if strings.TrimSpace(opt.Player) == "" {
		return nil, errors.New("транспорт: не задано имя игрока DirectPlay")
	}
	bridge, err := ResolveBridgePath(opt.Bridge)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(bridge); err != nil {
		return nil, fmt.Errorf("транспорт: мост DirectPlay %s недоступен: %w", bridge, err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("транспорт: loopback-listener моста: %w", err)
	}

	stderr := &syncBuffer{}
	cmd := exec.Command(bridge, "-addr", ln.Addr().String(), "-host", opt.Host, "-session", opt.Session, "-player", opt.Player)
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		_ = ln.Close()
		return nil, fmt.Errorf("транспорт: запуск моста DirectPlay %s: %w", bridge, err)
	}

	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()

	type acceptResult struct {
		conn net.Conn
		err  error
	}
	acceptCh := make(chan acceptResult, 1)
	go func() {
		c, err := ln.Accept()
		acceptCh <- acceptResult{conn: c, err: err}
	}()

	select {
	case res := <-acceptCh:
		_ = ln.Close()
		if res.err != nil {
			_ = cmd.Process.Kill()
			select {
			case <-waitCh:
			case <-time.After(2 * time.Second):
			}
			return nil, fmt.Errorf("транспорт: подключение моста DirectPlay: %w%s", res.err, bridgeReason(stderr))
		}
		return &DirectPlayConn{conn: res.conn, cmd: cmd, waitCh: waitCh, stderr: stderr}, nil

	case werr := <-waitCh:
		_ = ln.Close()
		reason := strings.TrimSpace(stderr.String())
		if reason != "" {
			return nil, fmt.Errorf("транспорт: мост DirectPlay завершился до подключения: %s (%v)", reason, werr)
		}
		return nil, fmt.Errorf("транспорт: мост DirectPlay завершился до подключения: %v", werr)

	case <-ctx.Done():
		_ = ln.Close()
		_ = cmd.Process.Kill()
		select {
		case <-waitCh:
		case <-time.After(2 * time.Second):
		}
		return nil, fmt.Errorf("транспорт: ожидание моста DirectPlay: %w", ctx.Err())
	}
}

func bridgeReason(stderr *syncBuffer) string {
	reason := strings.TrimSpace(stderr.String())
	if reason == "" {
		return ""
	}
	return ": " + reason
}

// DirectPlayConn — соединение через мост DirectPlay; Close завершает процесс моста.
type DirectPlayConn struct {
	conn      net.Conn
	cmd       *exec.Cmd
	waitCh    chan error
	stderr    *syncBuffer
	closeOnce sync.Once
}

func (c *DirectPlayConn) ReadFrame() (Frame, error) {
	return ReadFrame(c.conn)
}

func (c *DirectPlayConn) WriteFrame(payload []byte) error {
	return WriteFrame(c.conn, payload)
}

func (c *DirectPlayConn) Close() error {
	var err error
	c.closeOnce.Do(func() {
		if cerr := c.conn.Close(); cerr != nil && !errors.Is(cerr, net.ErrClosed) {
			err = cerr
		}
		if c.cmd.Process != nil {
			_ = c.cmd.Process.Kill()
		}
		select {
		case <-c.waitCh:
		case <-time.After(2 * time.Second):
			err = errors.New("транспорт: мост DirectPlay не завершился за 2 с")
		}
	})
	return err
}
