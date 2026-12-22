// Package protocol хранит реестр сменных адаптеров-клиентов игры.
// Реализации (rom1, fake и будущие) регистрируются из init() своих пакетов.
package protocol

import (
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"

	"rom-bot/internal/game"
)

// Factory создаёт клиента игры для выбранного протокола.
type Factory func(cfg game.Config, log *slog.Logger) (game.Client, error)

var (
	mu        sync.RWMutex
	factories = map[string]Factory{}
)

// Register добавляет адаптер в реестр.
func Register(name string, f Factory) {
	mu.Lock()
	defer mu.Unlock()
	if _, dup := factories[name]; dup {
		panic("protocol: повторная регистрация адаптера " + name)
	}
	factories[name] = f
}

// New создаёт адаптер по имени из конфига.
func New(name string, cfg game.Config, log *slog.Logger) (game.Client, error) {
	mu.RLock()
	f, ok := factories[name]
	mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("неизвестный протокол %q (доступны: %s)", name, strings.Join(Names(), ", "))
	}
	return f(cfg, log)
}

// Names возвращает отсортированный список зарегистрированных адаптеров.
func Names() []string {
	mu.RLock()
	defer mu.RUnlock()
	names := make([]string, 0, len(factories))
	for name := range factories {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
