// Package bot — ядро бота: связывает адаптер протокола, сценарий и консоль.
package bot

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"rom-bot/internal/config"
	"rom-bot/internal/game"
	"rom-bot/internal/scenario"
)

// Bot — экземпляр бота.
type Bot struct {
	cfg     config.Config
	client  game.Client
	log     *slog.Logger
	version string

	// Console — источник консольных команд; nil означает os.Stdin.
	Console io.Reader

	mu     sync.RWMutex
	scen   scenario.Scenario
	cancel context.CancelFunc
}

// New создаёт бота и начальный сценарий из конфига.
func New(cfg config.Config, client game.Client, log *slog.Logger, version string) (*Bot, error) {
	b := &Bot{cfg: cfg, client: client, log: log, version: version}
	sc, err := scenario.New(cfg.Bot.Scenario, b.deps())
	if err != nil {
		return nil, err
	}
	b.scen = sc
	return b, nil
}

func (b *Bot) deps() scenario.Deps {
	return scenario.Deps{BotName: b.cfg.Bot.Name, Version: b.version, Logger: b.log}
}

// Run подключается к серверу, входит в игру и обрабатывает события,
// пока не отменят ctx, не придёт «quit» или связь не оборвётся.
func (b *Bot) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	b.cancel = cancel
	defer cancel()

	b.log.Info("rom-bot запущен",
		"версия", b.version,
		"имя", b.cfg.Bot.Name,
		"сценарий", b.cfg.Bot.Scenario,
		"протокол", b.cfg.Server.Protocol,
		"сервер", b.cfg.Server.Address,
	)
	b.log.Debug("локальная база", "каталог", b.cfg.Bot.DataDir)

	if err := b.client.Connect(ctx); err != nil {
		return fmt.Errorf("подключение к %s: %w", b.cfg.Server.Address, err)
	}
	defer b.client.Close()
	b.log.Info("подключено к серверу", "адрес", b.cfg.Server.Address)

	if err := b.joinGame(ctx); err != nil {
		return err
	}

	go b.console()

	events := b.client.Events()
	for {
		select {
		case <-ctx.Done():
			b.log.Info("остановка")
			return nil
		case ev, ok := <-events:
			if !ok {
				return errors.New("соединение закрыто сервером")
			}
			if err := b.handleEvent(ctx, ev); err != nil {
				return err
			}
		}
	}
}

func (b *Bot) joinGame(ctx context.Context) error {
	games, err := b.client.Games(ctx)
	if err != nil {
		return fmt.Errorf("список игр в лобби: %w", err)
	}
	if len(games) == 0 {
		return errors.New("в лобби нет игр")
	}
	g, err := pickGame(games, b.cfg.Server.Game)
	if err != nil {
		return err
	}
	b.log.Info("выбрана игра", "игра", g.Name, "игроков", g.Players, "идёт", g.InProgress)
	if err := b.client.Join(ctx, g.ID); err != nil {
		return fmt.Errorf("вход в игру %q: %w", g.Name, err)
	}
	return nil
}

func pickGame(games []game.GameInfo, want string) (game.GameInfo, error) {
	if want == "" {
		return games[0], nil
	}
	for _, g := range games {
		if g.ID == want || g.Name == want {
			return g, nil
		}
	}
	names := make([]string, 0, len(games))
	for _, g := range games {
		names = append(names, g.Name)
	}
	return game.GameInfo{}, fmt.Errorf("игра %q не найдена в лобби (есть: %s)", want, strings.Join(names, ", "))
}

func (b *Bot) handleEvent(ctx context.Context, ev game.Event) error {
	switch e := ev.(type) {
	case game.Joined:
		b.log.Info("в игре", "игра", e.Game.Name)
	case game.ChatMessage:
		b.log.Info("чат", "от", e.Sender, "текст", e.Text)
	case game.TurnStarted:
		b.log.Debug("новый ход", "ход", e.Turn)
	case game.Disconnected:
		if e.Err != nil {
			return fmt.Errorf("связь потеряна: %w", e.Err)
		}
		return errors.New("связь потеряна")
	default:
		b.log.Debug("неизвестное событие", "тип", fmt.Sprintf("%T", ev))
	}

	for _, a := range b.currentScenario().Handle(ev) {
		if err := b.send(ctx, a); err != nil {
			return err
		}
	}
	return nil
}

func (b *Bot) send(ctx context.Context, a game.Action) error {
	if err := b.client.Send(ctx, a); err != nil {
		return fmt.Errorf("отправка действия %T: %w", a, err)
	}
	if s, ok := a.(game.Say); ok {
		b.log.Info("сказано в чат", "текст", s.Text)
	}
	return nil
}

func (b *Bot) currentScenario() scenario.Scenario {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.scen
}

func (b *Bot) stop() {
	if b.cancel != nil {
		b.cancel()
	}
}

func (b *Bot) console() {
	in := b.Console
	if in == nil {
		in = os.Stdin
	}
	sc := bufio.NewScanner(in)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		cmd, arg, _ := strings.Cut(line, " ")
		arg = strings.TrimSpace(arg)
		switch strings.ToLower(cmd) {
		case "say", "сказать":
			b.consoleSay(arg)
		case "scenario", "сценарий":
			b.consoleScenario(arg)
		case "help", "справка":
			fmt.Println("команды: say <текст>, scenario <имя>, help, quit")
		case "quit", "exit", "выход":
			fmt.Println("выход")
			b.stop()
			return
		default:
			fmt.Printf("неизвестная команда %q (help — список)\n", cmd)
		}
	}
}

func (b *Bot) consoleSay(text string) {
	if text == "" {
		fmt.Println("использование: say <текст>")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := b.send(ctx, game.Say{Text: text}); err != nil {
		b.log.Error("не удалось сказать", "ошибка", err)
	}
}

func (b *Bot) consoleScenario(name string) {
	if name == "" {
		fmt.Println("доступные сценарии:", strings.Join(scenario.Names(), ", "))
		return
	}
	sc, err := scenario.New(name, b.deps())
	if err != nil {
		b.log.Error("смена сценария", "ошибка", err)
		return
	}
	b.mu.Lock()
	b.scen = sc
	b.mu.Unlock()
	b.log.Info("сценарий переключён", "сценарий", name)
}
