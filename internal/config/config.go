// Package config загружает конфигурацию бота из TOML-файла.
package config

import (
	"errors"
	"fmt"
	"strings"

	"github.com/BurntSushi/toml"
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
	return errors.Join(errs...)
}
