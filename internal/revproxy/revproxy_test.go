package revproxy

import (
	"context"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProxyDumpsTraffic(t *testing.T) {
	echoLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echoLn.Close()
	go func() {
		for {
			c, err := echoLn.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}(c)
		}
	}()

	out := t.TempDir()
	log := slog.New(slog.DiscardHandler)
	srv := New(Config{Target: echoLn.Addr().String(), OutDir: out}, log)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ctx, ln) }()

	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("hello-rom-proxy")
	if _, err := conn.Write(payload); err != nil {
		t.Fatal(err)
	}
	reply := make([]byte, len(payload))
	if err := conn.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(conn, reply); err != nil {
		t.Fatalf("чтение ответа: %v", err)
	}
	if string(reply) != string(payload) {
		t.Fatalf("ответ = %q, ожидалось %q", reply, payload)
	}
	conn.Close()

	cancel()
	select {
	case err := <-served:
		if err != nil {
			t.Fatalf("Serve: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Serve не остановился")
	}

	sessions, err := os.ReadDir(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 {
		t.Fatalf("сессий = %d, ожидалась 1", len(sessions))
	}
	dir := filepath.Join(out, sessions[0].Name())

	assertFile := func(name, want string) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != want {
			t.Fatalf("%s = %q, ожидалось %q", name, data, want)
		}
	}
	assertFile("c2s.bin", string(payload))
	assertFile("s2c.bin", string(payload))

	frames, err := os.ReadFile(filepath.Join(dir, "frames.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(frames), " c2s ") || !strings.Contains(string(frames), " s2c ") {
		t.Fatalf("frames.log = %q", frames)
	}
}
