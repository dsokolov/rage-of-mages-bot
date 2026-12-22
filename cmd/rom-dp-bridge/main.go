// Утилита rom-dp-bridge — 32-битный мост DirectPlay для транспорта rom1:
// входит в DP-сессию хоста и обменивается кадрами rom1 по loopback с ботом.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"runtime"

	"rom-bot/internal/directplay"
	"rom-bot/internal/dpbridge"
)

func main() {
	runtime.LockOSThread()

	addr := flag.String("addr", "", "адрес loopback-сокета бота host:port")
	host := flag.String("host", "127.0.0.1", "хост DirectPlay-сессии")
	session := flag.String("session", "", "имя сессии DirectPlay (пусто — единственная доступная)")
	player := flag.String("player", "", "имя игрока в DirectPlay-сессии")
	dump := flag.String("dump", "", "каталог диагностического дампа (raw + frames)")
	flag.Parse()

	if *addr == "" || *player == "" {
		fmt.Fprintln(os.Stderr, "rom-dp-bridge: обязательны флаги -addr и -player")
		os.Exit(2)
	}

	api, err := directplay.Open()
	if err != nil {
		fmt.Fprintf(os.Stderr, "rom-dp-bridge: %v\n", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	err = dpbridge.Run(ctx, api, dpbridge.Options{
		Addr:    *addr,
		Host:    *host,
		Session: *session,
		Player:  *player,
		DumpDir: *dump,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "rom-dp-bridge: %v\n", err)
		os.Exit(1)
	}
}
