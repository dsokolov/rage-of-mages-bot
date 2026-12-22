# Design

## Context

См. `proposal.md` — зачем нужен независимый слой логики и сценарий `follow`. Текущее состояние, которое формирует подход:

- `internal/game` — тонкий нейтральный словарь: `Event` (`Joined`, `ChatMessage`, `TurnStarted`, `Disconnected`), `Action` (`Say`), интерфейс `Client` (`Connect`/`Games`/`Join`/`Send`/`Events`/`Close`).
- `internal/scenario` — контракт `Scenario.Handle(ev) []Action`, `Deps{BotName, Version, Logger}`, глобальный реестр с регистрацией из `init()`, сценарии `greeter` и `ping-pong`.
- `internal/bot` — рантайм: подключается, входит в игру, читает `client.Events()`, сам логирует и трактует события, шлёт действия в `client.Send`, из консоли мутирует сценарий и шлёт `Say`.
- `internal/protocol/fake` — заглушка: `Joined`, через 300 мс `ChatMessage` «пинг», `Send` принимает только `Say`.
- `internal/protocol/rom1/session` — вход, чат, `Say`; снимок мира и команды движения не разобраны.
- `docs/bot-ai.md` — целевая модель (чёрная доска, намерения, черты, речь); раздел 15 фиксирует, что нужен событийно-ходовой слой с `WorldState`, а не `Handle(ev)`.

## Goals / Non-Goals

**Goals:**
- Один нейтральный словарь доменной модели в `internal/game`, которым говорят и адаптеры, и логика.
- Синхронное, детерминированное ядро `internal/logic`: владеет `World`, применяет события, опрашивает поведение.
- Контракт поведения поверх модели; перенос `greeter`/`ping-pong`; новый сценарий `follow`.
- Синтетический мир в `fake` для демо и интеграционных тестов без сервера.

**Non-Goals:**
- Дешифровка снимка мира и исходящей команды движения в `rom1` (отдельный change по реверсу).
- Чёрная доска со свежестью фактов, черты, намерения/утилиты, речь, долгосрочная память.
- Сетевая и консольная обвязка сверх минимально нужной для нового контракта.

## Decisions

### 1. Граница: одна модель в `internal/game`, ядро — в `internal/logic`

`internal/game` дорастает до доменной модели и остаётся единственным языком адаптеров и логики; `internal/logic` использует её и не знает про `config`, `scenario`-реестр, логгер и `Client`. `internal/bot` остаётся композиционным корнем.

Отвергнуто: отдельная модель с проекцией из `game` (два словаря и маппинг для каждого типа) и «логика сама объявляет порт» (лишний шов без выгоды на этом масштабе).

### 2. Форма доменной модели

```go
type EntityID uint32            // адаптеры приводят протокольные id к этому типу

type Position struct{ X, Y int } // клетки; систему координат задаёт адаптер

type Entity struct {
    ID   EntityID
    Name string
    Kind EntityKind             // например, «герой», «юнит»; для follow не важен
    Pos  Position
}

// World и события
type WorldUpdated struct { Self EntityID; Entities []Entity } // полный снимок известного
type EntityMoved  struct { ID EntityID; Pos Position }        // дельта по известной сущности
type Tick         struct { Value uint64 }                     // счётчик адаптера
// Joined, ChatMessage, Disconnected — без изменений

// Приказы
type MoveTo struct { Unit EntityID; To Position }
type Say    struct { Text string }
```

- `World{Tick uint64; SelfID EntityID; Entities map[EntityID]Entity}` живёт в `internal/logic`.
- `WorldUpdated` заменяет словарь сущностей и свой юнит; `EntityMoved` обновляет известную сущность, неизвестную — игнорирует (не создаёт «из воздуха»); `Tick` выставляет счётчик.
- `TurnStarted` удаляется из словаря: `rom1` его не шлёт, реальный поток — непрерывные тики/события, а не походовые снимки (см. `docs/reverse-engineering.md`). Ход — частный случай потока.
- `Client.Send` по-прежнему принимает `Action`; неподдерживаемый приказ — ошибка от `Send`, не паника.

### 3. Ядро и контракт поведения

```go
package scenario // контракт и реестр остаются здесь

type Settings struct { Master string; Distance, Band int }
type Deps struct { BotName, Version string; Settings Settings }

type Behavior interface {
    Name() string
    OnEvent(view game.WorldView, ev game.Event) []game.Order
}
```

`internal/logic`:

```go
type Logic struct { world game.World; behavior scenario.Behavior }
func New(b scenario.Behavior) *Logic
func (l *Logic) Step(ev game.Event) []game.Order   // применить факты к миру → вызвать поведение
func (l *Logic) SetBehavior(b scenario.Behavior)    // смена сценария из консоли, мир сохраняется
func (l *Logic) World() game.WorldView              // для логов/тестов
```

- `WorldView` — только чтение: `Tick()`, `Self() (Entity, bool)`, `Entity(id)`, `FindByName(name) (Entity, bool)`, `Entities() []Entity`; всё возвращается копиями (изменение представления не влияет на мир).
- `Step` синхронный, без горутин, каналов, таймеров и логгера — тесты подают последовательность событий и проверяют мир и приказы.
- Поведение — объект с собственным состоянием (как нынешние сценарии), детерминизм обеспечивается одинаковым входом.
- `Logger` уходит из `Deps`: рантайм сам логирует события и приказы; `BotName`/`Version` остаются (нужны `greeter`), `Settings` — параметры `[scenario]`.
- Реестр (`Register`/`New`/`Names`, регистрация из `init()`) сохраняется; `scenario.New` возвращает `Behavior`.

Рантайм `internal/bot`:
- после `Join` создаёт `logic.New(behavior)`; на каждое событие `orders := l.Step(ev)`, затем отправляет каждый приказ через `client.Send`;
- `Disconnected`/закрытие канала — как сейчас: остановка с ошибкой;
- консоль: `say` шлёт `Say` напрямую; `scenario <имя>` создаёт новое поведение и делает `SetBehavior` (мир не сбрасывается — новый сценарий сразу видит актуальный снимок).

### 4. Алгоритм follow

Параметры из `Settings`: `master` (имя), `D = Distance >= 1`, `B = Band >= 0, B < D`.

На каждом событии (`Tick`, `WorldUpdated`, `EntityMoved` и любом другом):
1. Свой юнит `self` из `view.Self()`; хозяин — сущность с `Name == master`. Если любой отсутствует — приказов нет, запомненная цель сбрасывается (появится хозяин — приказ выдастся), выход.
2. `dx = self.X - master.X`, `dy = self.Y - master.Y`, `dist = max(|dx|, |dy|)` (Чебышёв).
3. Если `dist == 0` или `D-B <= dist <= D+B` — приказов нет, цель сбрасывается, выход.
4. Цель: `target = master + (roundDiv(D*dx, dist), roundDiv(D*dy, dist))`, где `roundDiv` — деление с округлением половины от нуля. Доминирующая ось даёт ровно `±D`, вторая — `|.| <= D`, поэтому `dist(target, master) == D` всегда.
5. Если `target == последняя выданная цель` — приказа нет (дедупликация). Иначе вернуть `MoveTo{Unit: self.ID, To: target}` и запомнить цель.

Один и тот же приказ не повторяется на каждом `Tick`: `fake`/адаптер уже ведёт юнита к цели, а при изменении позиции хозяина цель пересчитывается и меняется. Сброс запомненной цели при входе в кольцо/совпадении/пропаже хозяина позволяет выдать приказ снова после возврата за пределы кольца.

### 5. Конфиг

```go
type Scenario struct {
    Master   string `toml:"master"`
    Distance int    `toml:"distance"`
    Band     int    `toml:"band"`
}
type Config struct { Bot Bot; Server Server; Scenario Scenario `toml:"scenario"` }
```

- Проверки в `config.Load` только при `Bot.Scenario == "follow"`: `Master` непустой; при `Server.Protocol == "rom1"` — `charset.Encode` без ошибки и `len <= MaxNameBytes`; `Distance >= 1`; `Band >= 0`; `Band < Distance`. Ошибки с именами `scenario.master`, `scenario.distance`, `scenario.band`.
- Для прочих сценариев секция не читается и не проверяется.
- `bot` передаёт `config.Scenario` в `scenario.Deps.Settings` (общий пакет `config` не тянется в слой поведения).
- `bot.example.toml` переводится на `scenario = "follow"` с `protocol = "fake"`: `master = "Хозяин"`, `distance = 3`, `band = 1`; в комментариях — `greeter`/`ping-pong` и параметры `[scenario]`.

### 6. Синтетический мир `fake`

- Идентификаторы: бот `1`, хозяин `2`; имя бота — `game.Config.Player`, хозяин — фиксированное имя `"Хозяин"` (поведение ищет его по имени из конфига).
- Старт после `Join`: `Joined` → `WorldUpdated{Self: 1, Entities: [бот (2,2), хозяин (10,2)]}` → `ChatMessage{Tester, «пинг»}` через 300 мс (как сейчас) → тики каждые 200 мс с `Tick{Value: counter}`.
- Хозяин двигается по челночному маршруту `(10,2) <-> (16,2)` на клетку за тик, при сдвиге публикует `EntityMoved{2, pos}`.
- `MoveTo{Unit: 1, To}` задаёт цель бота; на каждом тике бот сдвигается на клетку к цели по обеим осям (шаг `-1/0/+1`) и публикует `EntityMoved{1, pos}`; по достижении цели движение прекращается; повторный `MoveTo` заменяет цель. `MoveTo` с `Unit != 1` (хозяин или неизвестный id) и любой другой приказ кроме `Say` — ошибка `Send`.
- Состояние цели и позиций под мьютексом: `Send` вызывается из горутины рантайма, тикер — из горутины адаптера; события уходят в буферизованный канал.
- Смена частоты тика — константа в пакете; тесты используют ожидание с запасом по времени.

### 7. Тесты

- `internal/logic`: модель (снимок, `EntityMoved`, неизвестный id, `Tick`), синхронный шаг, детерминизм, `WorldView` без мутаций.
- `internal/scenario/follow`: табличные прогоны событий — кольцо, лучи (включая наклонный и совпадение), поиск по имени, ожидание, дедупликация, сброс цели.
- `internal/protocol/fake`: снимок, движение хозяина, движение по `MoveTo`, ошибки для чужого юнита и чужих приказов, сохранён «пинг».
- `internal/config`: все сценарии требования `Параметры сценария в конфиге`, пример загружается.
- `internal/scenario`, `internal/bot`: `greeter`/`ping-pong` на новом контракте; интеграционные `TestBotGreeter`, `TestBotPingPong`, консоль; новый прогон `follow` на `fake` (бот приближается к кольцу).

## Risks / Trade-offs

- [Координаты и приказы реального протокола ещё не известны] → адаптер нормализует снимок в клеточные `Position`; follow зависит только от относительной метрики, начало координат и масштаб адаптер подберёт при проводке `rom1`.
- [`MoveTo` точкой может не совпадать с примитивом протокола «направление + сегменты»] → перевод точки в последовательность/одиночную команду — задача адаптера; доменная модель остаётся точкой назначения.
- [Эвристика кольца и метрика могут потребовать подстройки на реальной карте] → `distance`, `band` в конфиге; алгоритм изолирован в одном поведении.
- [Демо на `fake` не доказывает работу на живом сервере] → явная граница в proposal; проводка `rom1` — отдельный change по реверсу снимка и команды движения.
- [Смена контракта ломает существующие сценарии и тесты] → миграция `greeter`/`ping-pong` и их тестов в том же change; реестр регистрации сохранён.
- [`WorldUpdated` как полный снимок может не совпадать с инкрементальным потоком протокола] → модель поддерживает и снимок, и дельты `EntityMoved`; адаптер вправе слать повторные `WorldUpdated`, мир просто заменяется.

## Migration Plan

Миграции данных нет. Изменения кода — в одном change: модель → ядро логики → контракт поведения и перенос сценариев → конфиг → `fake` → рантайм. Откат — реверт коммита change; персистентного состояния не создаётся.
