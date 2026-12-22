// Package config загружает конфигурацию бота из TOML-файла.
package config

import (
	"errors"
	"fmt"
	"strings"

	"github.com/BurntSushi/toml"

	"rom-bot/internal/protocol/rom1/charset"
)

// Config — конфигурация бота (см. bot.example.toml).
type Config struct {
	Bot    Bot    `toml:"bot"`
	Server Server `toml:"server"`
}

// Bot — параметры бота.
type Bot struct {
	// Name — имя героя/игрока в сети.
	Name string `toml:"name"`
	// Scenario — имя сценария поведения.
	Scenario string `toml:"scenario"`
	// DataDir — каталог локальной базы данных.
	DataDir string `toml:"data_dir"`
}

// Server — параметры подключения к серверу.
type Server struct {
	// Protocol — имя адаптера протокола (rom1, fake).
	Protocol string `toml:"protocol"`
	// Address — адрес сервера (хост:порт).
	Address string `toml:"address"`
	// Game — id или имя игры в лобби; пусто — первая доступная.
	Game string `toml:"game"`
	// Login и Password — учётные данные для входа на сервер.
	Login    string `toml:"login"`
	Password string `toml:"password"`
}

// Load читает и проверяет конфиг по указанному пути.
func Load(path string) (Config, error) {
	var cfg Config
	if _, err := toml.DecodeFile(path, &cfg); err != nil {
		return Config{}, fmt.Errorf("чтение конфига %s: %w", path, err)
	}
	if cfg.Bot.DataDir == "" {
		cfg.Bot.DataDir = "data"
	}
	if err := cfg.validate(); err != nil {
		return Config{}, fmt.Errorf("конфиг %s: %w", path, err)
	}
	return cfg, nil
}

func (c Config) validate() error {
	var errs []error
	if strings.TrimSpace(c.Bot.Name) == "" {
		errs = append(errs, errors.New("не задано bot.name"))
	}
	if strings.TrimSpace(c.Bot.Scenario) == "" {
		errs = append(errs, errors.New("не задано bot.scenario"))
	}
	if strings.TrimSpace(c.Server.Protocol) == "" {
		errs = append(errs, errors.New("не задано server.protocol"))
	}
	if strings.TrimSpace(c.Server.Address) == "" {
		errs = append(errs, errors.New("не задано server.address"))
	}
	if strings.TrimSpace(c.Server.Login) == "" {
		errs = append(errs, errors.New("не задано server.login"))
	}
	if strings.TrimSpace(c.Server.Password) == "" {
		errs = append(errs, errors.New("не задано server.password"))
	}
	if c.Server.Protocol == "rom1" && strings.TrimSpace(c.Bot.Name) != "" {
		enc, err := charset.Encode(c.Bot.Name)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("bot.name: %w", err))
		case len(enc) > charset.MaxNameBytes:
			errs = append(errs, fmt.Errorf("bot.name: имя %q занимает %d байт в кодировке ROM, максимум %d",
				c.Bot.Name, len(enc), charset.MaxNameBytes))
		}
	}
	return errors.Join(errs...)
}
