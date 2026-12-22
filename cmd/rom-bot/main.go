// Команда rom-bot — консольный бот для сетевой игры «Аллоды: Печать тайны».
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"rom-bot/internal/bot"
	"rom-bot/internal/config"
	"rom-bot/internal/game"
	"rom-bot/internal/protocol"

	_ "rom-bot/internal/protocol/fake"
	_ "rom-bot/internal/protocol/rom1"
	_ "rom-bot/internal/scenario/follow"
	_ "rom-bot/internal/scenario/greeter"
	_ "rom-bot/internal/scenario/pingpong"
)

// version задаётся при сборке: -ldflags "-X main.version=1.0.0".
var version = "dev"

func main() {
	configPath := flag.String("config", "bot.toml", "путь к файлу конфигурации")
	verbose := flag.Bool("verbose", false, "подробный лог (отладка)")
	showVersion := flag.Bool("version", false, "показать версию и выйти")
	flag.Parse()

	if *showVersion {
		fmt.Println("rom-bot", version)
		return
	}

	level := slog.LevelInfo
	if *verbose {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level}))

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Error("не удалось загрузить конфиг", "ошибка", err)
		os.Exit(1)
	}

	client, err := protocol.New(cfg.Server.Protocol, game.Config{
		Address:   cfg.Server.Address,
		Player:    cfg.Bot.Name,
		Login:     cfg.Server.Login,
		Password:  cfg.Server.Password,
		Game:      cfg.Server.Game,
		Transport: cfg.Server.Transport,
		Session:   cfg.Server.Session,
		Bridge:    cfg.Server.Bridge,
	}, log)
	if err != nil {
		log.Error("не удалось создать клиента", "ошибка", err)
		os.Exit(1)
	}

	b, err := bot.New(cfg, client, log, version)
	if err != nil {
		log.Error("не удалось создать бота", "ошибка", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := b.Run(ctx); err != nil {
		log.Error("бот остановлен с ошибкой", "ошибка", err)
		os.Exit(1)
	}
}
