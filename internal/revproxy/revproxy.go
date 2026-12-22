// Package revproxy — TCP-прокси-логгер для стенда реверса протокола:
// пересылает трафик между оригинальным клиентом и сервером и пишет дампы.
package revproxy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// Config — параметры прокси-логгера.
type Config struct {
	// Listen — локальный адрес прослушивания, например 127.0.0.1:7411.
	Listen string
	// Target — адрес оригинального сервера, например 127.0.0.1:7410.
	Target string
	// OutDir — каталог, куда пишутся дампы сессий.
	OutDir string
}

// Server — TCP-прокси-логгер.
type Server struct {
	cfg Config
	log *slog.Logger

	mu  sync.Mutex
	seq int
}

func New(cfg Config, log *slog.Logger) *Server {
	return &Server{cfg: cfg, log: log}
}

// ListenAndServe слушает cfg.Listen и обслуживает соединения до отмены ctx.
func (s *Server) ListenAndServe(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.cfg.Listen)
	if err != nil {
		return fmt.Errorf("прослушивание %s: %w", s.cfg.Listen, err)
	}
	s.log.Info("прокси запущен", "слушаю", ln.Addr().String(), "цель", s.cfg.Target, "дампы", s.cfg.OutDir)
	return s.Serve(ctx, ln)
}

// Serve обслуживает соединения из ln до отмены ctx или ошибки Accept.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	stop := context.AfterFunc(ctx, func() { ln.Close() })
	defer stop()

	var wg sync.WaitGroup
	defer wg.Wait()

	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("accept: %w", err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.handle(ctx, conn); err != nil {
				s.log.Warn("сессия не удалась", "ошибка", err)
			}
		}()
	}
}

func (s *Server) handle(ctx context.Context, client net.Conn) error {
	defer client.Close()

	target, err := net.DialTimeout("tcp", s.cfg.Target, 5*time.Second)
	if err != nil {
		return fmt.Errorf("подключение к %s: %w", s.cfg.Target, err)
	}
	defer target.Close()

	stop := context.AfterFunc(ctx, func() {
		client.Close()
		target.Close()
	})
	defer stop()

	dir, err := s.newSessionDir()
	if err != nil {
		return err
	}
	c2s, err := os.Create(filepath.Join(dir, "c2s.bin"))
	if err != nil {
		return err
	}
	defer c2s.Close()
	s2c, err := os.Create(filepath.Join(dir, "s2c.bin"))
	if err != nil {
		return err
	}
	defer s2c.Close()
	framesFile, err := os.Create(filepath.Join(dir, "frames.log"))
	if err != nil {
		return err
	}
	defer framesFile.Close()
	fmt.Fprintf(framesFile, "# rom-proxy client=%s target=%s\n", client.RemoteAddr(), target.RemoteAddr())

	frames := &frameLog{f: framesFile}
	s.log.Info("сессия", "клиент", client.RemoteAddr().String(), "дампы", dir)

	var c2sBytes, s2cBytes atomic.Int64
	errs := make(chan error, 2)
	go func() {
		n, err := pump(client, target, c2s, "c2s", frames)
		c2sBytes.Store(n)
		closeWrite(target)
		errs <- err
	}()
	go func() {
		n, err := pump(target, client, s2c, "s2c", frames)
		s2cBytes.Store(n)
		closeWrite(client)
		errs <- err
	}()
	if err := errors.Join(<-errs, <-errs); err != nil {
		s.log.Debug("сессия: обрыв", "ошибка", err)
	}
	s.log.Info("сессия завершена", "c2s", c2sBytes.Load(), "s2c", s2cBytes.Load(), "дампы", dir)
	return nil
}

func pump(src, dst net.Conn, dump io.Writer, dir string, frames *frameLog) (int64, error) {
	buf := make([]byte, 32*1024)
	var total int64
	for {
		n, rerr := src.Read(buf)
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return total, fmt.Errorf("%s: пересылка: %w", dir, werr)
			}
			if _, werr := dump.Write(buf[:n]); werr != nil {
				return total, fmt.Errorf("%s: запись дампа: %w", dir, werr)
			}
			frames.add(dir, n)
			total += int64(n)
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) || errors.Is(rerr, net.ErrClosed) {
				return total, nil
			}
			return total, fmt.Errorf("%s: чтение: %w", dir, rerr)
		}
	}
}

func closeWrite(c net.Conn) {
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.CloseWrite()
	}
}

func (s *Server) newSessionDir() (string, error) {
	s.mu.Lock()
	s.seq++
	seq := s.seq
	s.mu.Unlock()
	dir := filepath.Join(s.cfg.OutDir, time.Now().Format("20060102-150405")+"-"+strconv.Itoa(seq))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("каталог дампа: %w", err)
	}
	return dir, nil
}

type frameLog struct {
	mu sync.Mutex
	f  *os.File
}

func (l *frameLog) add(dir string, n int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	fmt.Fprintf(l.f, "%s %s %d\n", time.Now().Format(time.RFC3339Nano), dir, n)
}
