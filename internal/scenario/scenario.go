// Package scenario задаёт контракт поведения бота и реестр сценариев.
// Каждое поведение живёт в своём подпакете и регистрируется из init().
package scenario

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"rom-bot/internal/game"
)

// Settings — параметры сценария из секции [scenario] конфига.
type Settings struct {
	Master   string
	Distance int
	Band     int
}

// Deps — то, что поведение знает о боте при создании.
type Deps struct {
	BotName  string
	Version  string
	Settings Settings
}

// Behavior — поведение бота: на каждое событие получает мир только для чтения
// и возвращает приказы на этот шаг.
type Behavior interface {
	Name() string
	OnEvent(view game.WorldView, ev game.Event) []game.Order
}

// Factory создаёт поведение для конкретного запуска бота.
type Factory func(Deps) Behavior

var (
	mu        sync.RWMutex
	factories = map[string]Factory{}
)

// Register добавляет поведение в реестр.
func Register(name string, f Factory) {
	mu.Lock()
	defer mu.Unlock()
	if _, dup := factories[name]; dup {
		panic("scenario: повторная регистрация сценария " + name)
	}
	factories[name] = f
}

// New создаёт поведение по имени из конфига.
func New(name string, d Deps) (Behavior, error) {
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
