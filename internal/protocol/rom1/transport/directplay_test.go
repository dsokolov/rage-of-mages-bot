package transport

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if mode := os.Getenv("ROMDP_FAKE_BRIDGE"); mode != "" {
		os.Exit(runFakeBridge(mode))
	}
	os.Exit(m.Run())
}

func runFakeBridge(mode string) int {
	addr := ""
	for i := 1; i+1 < len(os.Args); i++ {
		if os.Args[i] == "-addr" {
			addr = os.Args[i+1]
		}
	}
	switch mode {
	case "fail":
		fmt.Fprintln(os.Stderr, "сессия не найдена: тестовый отказ")
		return 3
	case "hang":
		time.Sleep(30 * time.Second)
		return 0
	case "ok":
		if addr == "" {
			fmt.Fprintln(os.Stderr, "нет -addr")
			return 2
		}
		conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer conn.Close()
		for {
			f, err := ReadFrame(conn)
			if err != nil {
				if errors.Is(err, io.EOF) {
					return 0
				}
				return 1
			}
			if err := WriteFrame(conn, f.Payload); err != nil {
				return 1
			}
		}
	default:
		fmt.Fprintln(os.Stderr, "неизвестный режим фейкового моста")
		return 2
	}
}

func TestOpenUnknownTransport(t *testing.T) {
	_, err := Open(context.Background(), Options{Transport: "ipx", Host: "127.0.0.1"})
	if err == nil || !strings.Contains(err.Error(), "ipx") {
		t.Fatalf("ожидалась ошибка неизвестного транспорта, получено: %v", err)
	}
}

func TestOpenTCPUsesTCP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		c, err := ln.Accept()
		if err == nil {
			accepted <- c
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := Open(ctx, Options{Host: ln.Addr().String()})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer c.Close()
	srv := <-accepted
	defer srv.Close()
	if err := c.WriteFrame([]byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	fr, err := ReadFrame(srv)
	if err != nil || !bytes.Equal(fr.Payload, []byte{1, 2, 3}) {
		t.Fatalf("frame=%+v err=%v", fr, err)
	}
}

func TestResolveBridgePath(t *testing.T) {
	got, err := ResolveBridgePath(`C:\custom\bridge.exe`)
	if err != nil || got != `C:\custom\bridge.exe` {
		t.Fatalf("явный путь: %q, %v", got, err)
	}
	def, err := ResolveBridgePath("")
	if err != nil {
		t.Fatalf("путь по умолчанию: %v", err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(filepath.Dir(exe), "rom-dp-bridge.exe")
	if def != want {
		t.Fatalf("путь по умолчанию = %q, ожидался %q", def, want)
	}
}

func TestDirectPlayEmptyHost(t *testing.T) {
	_, err := DialDirectPlay(context.Background(), Options{Player: "Бот"})
	if err == nil || !strings.Contains(err.Error(), "хост") {
		t.Fatalf("ожидалась ошибка хоста, получено: %v", err)
	}
}

func TestDirectPlayMissingBridge(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "нет-моста.exe")
	_, err := DialDirectPlay(context.Background(), Options{Host: "127.0.0.1", Player: "Бот", Bridge: missing})
	if err == nil || !strings.Contains(err.Error(), "недоступен") || !strings.Contains(err.Error(), missing) {
		t.Fatalf("ожидалась ошибка отсутствующего моста, получено: %v", err)
	}
}

func TestDirectPlaySuccessAndClose(t *testing.T) {
	t.Setenv("ROMDP_FAKE_BRIDGE", "ok")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := DialDirectPlay(ctx, Options{
		Transport: "directplay",
		Host:      "127.0.0.1",
		Player:    "Бот",
		Bridge:    exe,
	})
	if err != nil {
		t.Fatalf("DialDirectPlay: %v", err)
	}
	payload := []byte{0x91, 1, 2, 3, 4}
	if err := c.WriteFrame(payload); err != nil {
		t.Fatalf("WriteFrame: %v", err)
	}
	fr, err := c.ReadFrame()
	if err != nil {
		t.Fatalf("ReadFrame: %v", err)
	}
	if !bytes.Equal(fr.Payload, payload) {
		t.Fatalf("payload = % x", fr.Payload)
	}
	start := time.Now()
	if err := c.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("Close занял %v", time.Since(start))
	}
	if err := c.Close(); err != nil {
		t.Fatalf("повторный Close: %v", err)
	}
}

func TestDirectPlayBridgeError(t *testing.T) {
	t.Setenv("ROMDP_FAKE_BRIDGE", "fail")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err = DialDirectPlay(ctx, Options{Host: "127.0.0.1", Player: "Бот", Bridge: exe})
	if err == nil {
		t.Fatal("ожидалась ошибка моста")
	}
	if !strings.Contains(err.Error(), "сессия не найдена: тестовый отказ") {
		t.Fatalf("в ошибке нет причины из stderr: %v", err)
	}
}

func TestDirectPlayContextTimeoutKillsBridge(t *testing.T) {
	t.Setenv("ROMDP_FAKE_BRIDGE", "hang")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = DialDirectPlay(ctx, Options{Host: "127.0.0.1", Player: "Бот", Bridge: exe})
	if err == nil {
		t.Fatal("ожидалась ошибка таймаута")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("ожидалась DeadlineExceeded, получено: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("ошибка таймаута заняла %v", elapsed)
	}
}
