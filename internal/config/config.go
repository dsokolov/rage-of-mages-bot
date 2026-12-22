// Package config загружает конфигурацию бота из TOML-файла.
package config

import (
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/BurntSushi/toml"

	"rom-bot/internal/protocol/rom1/charset"
)

// Config — конфигурация бота (см. bot.example.toml).
type Config struct {
	Bot      Bot      `toml:"bot"`
	Server   Server   `toml:"server"`
	Scenario Scenario `toml:"scenario"`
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
	// Transport — транспорт rom1: tcp (по умолчанию) или directplay.
	Transport string `toml:"transport"`
	// Session — имя сессии DirectPlay-хоста; пусто — единственная доступная.
	Session string `toml:"session"`
	// Bridge — путь к 32-битному мосту rom-dp-bridge.exe; пусто — рядом с ботом.
	Bridge string `toml:"bridge"`
}

// Scenario — параметры сценария поведения.
type Scenario struct {
	// Master — имя героя-хозяина (для follow).
	Master string `toml:"master"`
	// Distance — целевая дистанция до хозяина в клетках.
	Distance int `toml:"distance"`
	// Band — допуск кольца вокруг distance.
	Band int `toml:"band"`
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
	if cfg.Server.Protocol == "rom1" && strings.TrimSpace(cfg.Server.Transport) == "" {
		cfg.Server.Transport = "tcp"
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
		if err := checkRom1Name("bot.name", c.Bot.Name); err != nil {
			errs = append(errs, err)
		}
	}
	if c.Server.Protocol == "rom1" {
		errs = append(errs, c.validateRom1Transport()...)
	}
	if c.Bot.Scenario == "follow" {
		errs = append(errs, c.validateFollow()...)
	}
	return errors.Join(errs...)
}

func (c Config) validateRom1Transport() []error {
	var errs []error
	transport := c.Server.Transport
	if strings.TrimSpace(transport) == "" {
		transport = "tcp"
	}
	addr := strings.TrimSpace(c.Server.Address)
	switch transport {
	case "tcp":
		if addr != "" {
			host, port, err := net.SplitHostPort(addr)
			if err != nil || host == "" || port == "" {
				errs = append(errs, fmt.Errorf("server.address: для транспорта tcp нужен адрес host:port, получено %q", c.Server.Address))
			}
		}
	case "directplay":
		if addr != "" {
			if host, _, err := net.SplitHostPort(addr); err == nil || host != "" || strings.Contains(addr, ":") {
				errs = append(errs, fmt.Errorf("server.address: для транспорта directplay нужен хост без порта, получено %q", c.Server.Address))
			}
		}
	default:
		errs = append(errs, fmt.Errorf("server.transport: неизвестный транспорт %q (допустимо tcp, directplay)", c.Server.Transport))
	}
	return errs
}

func (c Config) validateFollow() []error {
	var errs []error
	master := strings.TrimSpace(c.Scenario.Master)
	if master == "" {
		errs = append(errs, errors.New("scenario.master: не задано имя хозяина"))
	} else if c.Server.Protocol == "rom1" {
		if err := checkRom1Name("scenario.master", master); err != nil {
			errs = append(errs, err)
		}
	}
	if c.Scenario.Distance < 1 {
		errs = append(errs, fmt.Errorf("scenario.distance: дистанция %d меньше 1", c.Scenario.Distance))
	}
	if c.Scenario.Band < 0 {
		errs = append(errs, fmt.Errorf("scenario.band: допуск %d меньше 0", c.Scenario.Band))
	} else if c.Scenario.Band >= c.Scenario.Distance {
		errs = append(errs, fmt.Errorf("scenario.band: допуск %d не меньше дистанции %d", c.Scenario.Band, c.Scenario.Distance))
	}
	return errs
}

func checkRom1Name(field, name string) error {
	enc, err := charset.Encode(name)
	switch {
	case err != nil:
		return fmt.Errorf("%s: %w", field, err)
	case len(enc) > charset.MaxNameBytes:
		return fmt.Errorf("%s: имя %q занимает %d байт в кодировке ROM, максимум %d",
			field, name, len(enc), charset.MaxNameBytes)
	}
	return nil
}
