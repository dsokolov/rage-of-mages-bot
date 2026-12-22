// Команда rom-proxy — TCP-прокси-логгер для стенда реверса протокола.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"rom-bot/internal/revproxy"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:7411", "локальный адрес прослушивания")
	target := flag.String("target", "", "адрес оригинального сервера (хост:порт), обязателен")
	out := flag.String("out", "dumps", "каталог для дампов")
	verbose := flag.Bool("verbose", false, "подробный лог")
	flag.Parse()

	if *target == "" {
		fmt.Fprintln(os.Stderr, "нужен -target <хост:порт>")
		os.Exit(2)
	}

	level := slog.LevelInfo
	if *verbose {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level}))

	srv := revproxy.New(revproxy.Config{Listen: *listen, Target: *target, OutDir: *out}, log)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := srv.ListenAndServe(ctx); err != nil {
		log.Error("прокси остановлен", "ошибка", err)
		os.Exit(1)
	}
}
