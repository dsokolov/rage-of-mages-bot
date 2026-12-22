// Package scenario задаёт контракт сценария поведения бота и реестр сценариев.
// Каждый сценарий живёт в своём подпакете и регистрируется из init().
package scenario

import (
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"

	"rom-bot/internal/game"
)

// Deps — то, что сценарий знает о боте при создании.
type Deps struct {
	BotName string
	Version string
	Logger  *slog.Logger
}

// Scenario — поведение бота: на каждое событие возвращает действия.
type Scenario interface {
	Name() string
	Handle(ev game.Event) []game.Action
}

// Factory создаёт сценарий для конкретного запуска бота.
type Factory func(Deps) Scenario

var (
	mu        sync.RWMutex
	factories = map[string]Factory{}
)

// Register добавляет сценарий в реестр.
func Register(name string, f Factory) {
	mu.Lock()
	defer mu.Unlock()
	if _, dup := factories[name]; dup {
		panic("scenario: повторная регистрация сценария " + name)
	}
	factories[name] = f
}

// New создаёт сценарий по имени из конфига.
func New(name string, d Deps) (Scenario, error) {
	mu.RLock()
	f, ok := factories[name]
	mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("неизвестный сценарий %q (доступны: %s)", name, strings.Join(Names(), ", "))
	}
	return f(d), nil
}

// Names возвращает отсортированный список зарегистрированных сценариев.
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
