// Package game задаёт нейтральный к протоколу доменный словарь ядра бота:
// модель мира, события, приказы и интерфейс адаптера-клиента игры.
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
	// Transport — транспорт rom1: tcp или directplay.
	Transport string
	// Session — имя DirectPlay-сессии; пусто — единственная доступная.
	Session string
	// Bridge — путь к мосту rom-dp-bridge; пусто — рядом с исполняемым файлом.
	Bridge string
}

// GameInfo — запись игры в лобби сервера.
type GameInfo struct {
	ID         string
	Name       string
	Players    int
	InProgress bool
}

// EntityID — идентификатор сущности мира; адаптеры приводят протокольные id к нему.
type EntityID uint32

// Position — клеточные координаты сущности; систему координат задаёт адаптер.
type Position struct {
	X, Y int
}

// EntityKind — вид сущности (например, герой или юнит).
type EntityKind string

// Entity — известная миру сущность.
type Entity struct {
	ID   EntityID
	Name string
	Kind EntityKind
	Pos  Position
}

// WorldView — представление мира только для чтения; всё возвращается копиями.
type WorldView interface {
	Tick() uint64
	Self() (Entity, bool)
	Entity(id EntityID) (Entity, bool)
	FindByName(name string) (Entity, bool)
	Entities() []Entity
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

// WorldUpdated — полный снимок известного мира: свой юнит и сущности.
type WorldUpdated struct {
	Self     EntityID
	Entities []Entity
}

func (WorldUpdated) isEvent() {}

// EntityMoved — новая позиция известной сущности.
type EntityMoved struct {
	ID  EntityID
	Pos Position
}

func (EntityMoved) isEvent() {}

// Tick — тик адаптера со значением его счётчика.
type Tick struct{ Value uint64 }

func (Tick) isEvent() {}

// Disconnected — связь с сервером потеряна.
type Disconnected struct{ Err error }

func (Disconnected) isEvent() {}

// Action — приказ бота, который нужно отправить на сервер.
type Action interface{ isAction() }

// Order — синоним приказа: то, что возвращает поведение логики.
type Order = Action

// Say — сказать в общий чат.
type Say struct{ Text string }

func (Say) isAction() {}

// MoveTo — приказ своему юниту идти в клетку назначения.
type MoveTo struct {
	Unit EntityID
	To   Position
}

func (MoveTo) isAction() {}

// Client — сменный адаптер протокола: клиент игры целиком
// (транспорт, кодек, лобби, вход в игру, события и приказы).
type Client interface {
	// Connect подключается к серверу и проходит вход в лобби.
	Connect(ctx context.Context) error
	// Games возвращает список игр в лобби.
	Games(ctx context.Context) ([]GameInfo, error)
	// Join входит в игру по идентификатору из Games.
	Join(ctx context.Context, gameID string) error
	// Send отправляет приказ на сервер.
	Send(ctx context.Context, a Action) error
	// Events возвращает поток событий; канал закрывается при потере связи.
	Events() <-chan Event
	// Close закрывает соединение.
	Close() error
}
