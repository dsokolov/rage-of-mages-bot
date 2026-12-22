// Package game задаёт нейтральный к протоколу словарь ядра бота:
// события, действия и интерфейс адаптера-клиента игры.
package game

import "context"

// Config — параметры подключения, которые адаптер получает из конфига бота.
type Config struct {
	// Address — адрес сервера (хост:порт).
	Address string
	// Player — имя героя, под которым подключается бот.
	Player string
	// Login и Password — учётные данные для входа на сервер.
	Login    string
	Password string
	// Game — id или имя игры из лобби; пусто — первая доступная.
	Game string
}

// GameInfo — запись игры в лобби сервера.
type GameInfo struct {
	ID         string
	Name       string
	Players    int
	InProgress bool
}

// Event — событие, пришедшее от сервера.
type Event interface{ isEvent() }

// Joined — бот вошёл в игру.
type Joined struct{ Game GameInfo }

func (Joined) isEvent() {}

// ChatMessage — сообщение общего чата.
type ChatMessage struct {
	Sender string
	Text   string
}

func (ChatMessage) isEvent() {}

// TurnStarted — начался новый ход.
type TurnStarted struct{ Turn int }

func (TurnStarted) isEvent() {}

// Disconnected — связь с сервером потеряна.
type Disconnected struct{ Err error }

func (Disconnected) isEvent() {}

// Action — действие бота, которое нужно отправить на сервер.
type Action interface{ isAction() }

// Say — сказать в общий чат.
type Say struct{ Text string }

func (Say) isAction() {}

// Client — сменный адаптер протокола: клиент игры целиком
// (транспорт, кодек, лобби, вход в игру, события и действия).
type Client interface {
	// Connect подключается к серверу и проходит вход в лобби.
	Connect(ctx context.Context) error
	// Games возвращает список игр в лобби.
	Games(ctx context.Context) ([]GameInfo, error)
	// Join входит в игру по идентификатору из Games.
	Join(ctx context.Context, gameID string) error
	// Send отправляет действие на сервер.
	Send(ctx context.Context, a Action) error
	// Events возвращает поток событий; канал закрывается при потере связи.
	Events() <-chan Event
	// Close закрывает соединение.
	Close() error
}
