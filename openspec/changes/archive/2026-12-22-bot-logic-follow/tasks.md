# Tasks

## 1. Доменная модель в `internal/game`

- [x] 1.1 Добавить в `internal/game` типы модели (`EntityID`, `Position`, `EntityKind`, `Entity`, события `WorldUpdated`/`EntityMoved`/`Tick`, приказы `MoveTo`/`Say`) и интерфейс представления мира `WorldView` только для чтения; удалить `TurnStarted`, сохранить `Config`/`GameInfo`/`Client`/`Joined`/`ChatMessage`/`Disconnected`. Проверка: `go build ./internal/game` проходит.

## 2. Ядро логики и контракт поведения

- [x] 2.1 Реализовать `internal/logic`: `World` (тик, свой юнит, словарь сущностей), `New(Behavior)`, синхронный `Step(Event) []Order` (применение `WorldUpdated`/`EntityMoved`/`Tick`, игнор неизвестного `EntityMoved`), `SetBehavior`, `World() WorldView` с копиями. Тесты: модель (пустой мир, снимок, перемещение известной и неизвестной сущности, тик), шаг «событие → обновлённый мир → приказы поведения», детерминизм двух логик, неизменность мира при изменении `WorldView`. Проверка: `go test ./internal/logic`.
- [x] 2.2 Заменить контракт `internal/scenario` на `Behavior{Name(); OnEvent(view, ev) []Order}`, ввести `Settings{Master, Distance, Band}` и `Deps{BotName, Version, Settings}` без `Logger`; сохранить реестр (`Register`/`New`/`Names`) с выбором по имени и ошибкой со списком для неизвестного имени. Перенести `greeter` на новый контракт с прежним текстом приветствия. Проверка: `go test ./internal/scenario/greeter`.
- [x] 2.3 Перенести `ping-pong` на новый контракт (ответ на «пинг»/«ping», игнор собственных сообщений) и обновить тесты реестра `internal/scenario/scenario_test.go` под новый контракт. Проверка: `go test ./internal/scenario/...`.

## 3. Конфиг

- [x] 3.1 Добавить в `internal/config` секцию `[scenario]` (`master`, `distance`, `band`) и проверки при `bot.scenario = "follow"`: непустой `master`, представимость в кодировке ROM и лимит 31 байт при `server.protocol = "rom1"`, `distance >= 1`, `band >= 0`, `band < distance`; ошибки с полями `scenario.*`; для других сценариев секция необязательна. Тесты на все сценарии требования `Параметры сценария в конфиге`. Проверка: `go test ./internal/config`.
- [x] 3.2 Перевести `bot.example.toml` на `scenario = "follow"` с `protocol = "fake"` (`master = "Хозяин"`, `distance = 3`, `band = 1`), пояснить в комментариях `greeter`/`ping-pong` и поля `[scenario]`. Проверка: тест загрузки примера в `internal/config` проходит (`go test ./internal/config`).

## 4. Поведение follow

- [x] 4.1 Реализовать `internal/scenario/follow`: поиск хозяина по имени из `Settings`, метрика Чебышёва, кольцо `distance ± band`, цель на луче хозяин → бот на расстоянии `distance` с округлением, `MoveTo` только вне кольца, дедупликация по последней цели, сброс цели при входе в кольцо/совпадении/исчезновении хозяина или своего юнита, молчание на прочих событиях. Табличные тесты покрывают все сценарии `follow-behavior`. Проверка: `go test ./internal/scenario/follow`.
- [x] 4.2 Зарегистрировать `follow` в реестре сценариев и актуализировать раздел 15 `docs/bot-ai.md` (слой логики и `follow` на синтетическом мире; проводка `rom1` — отдельным change после реверса). Проверка: `scenario.Names()` содержит `follow`, текст раздела 15 соответствует коду.

## 5. Синтетический мир fake и приказы адаптеров

- [x] 5.1 Расширить `internal/protocol/fake`: после `Join` — `Joined`, `WorldUpdated` (бот с именем из конфигурации и хозяин «Хозяин»), тики каждые 200 мс, челночное движение хозяина по клетке за тик с `EntityMoved`, сохранённый `ChatMessage` «пинг» через 300 мс. Тесты: снимок, тики и движение хозяина, сохранённый «пинг». Проверка: `go test ./internal/protocol/fake`.
- [x] 5.2 Добавить в `fake` приём `MoveTo` своего юнита (шаг на клетку к цели за тик, `EntityMoved`, остановка на цели, замена цели новым приказом) и ошибки `Send` для чужого/неизвестного юнита и прочих приказов. Тесты: движение к цели за два тика, ошибки чужого и неизвестного юнита. Проверка: `go test ./internal/protocol/fake`.
- [x] 5.3 Убедиться, что `rom1` отклоняет `MoveTo` ошибкой `Send` (и принимает `Say`); добавить тест в `internal/protocol/rom1/session`. Проверка: `go test ./internal/protocol/...`.

## 6. Рантайм и интеграция

- [x] 6.1 Перевести `internal/bot` на `internal/logic`: после `Join` создать логику с поведением из `scenario.New`, каждое событие прогонять через `Step` и отправлять полученные приказы в `client.Send`; `Disconnected` — остановка с ошибкой, как раньше; консоль `say` шлёт `Say`, `scenario <имя>` — `SetBehavior` с сохранением мира; передавать `Settings` из конфига в `Deps`. Обновить `internal/bot/bot_test.go` под новый контракт (`greeter`, `ping-pong`, консоль). Проверка: `go test ./internal/bot`.
- [x] 6.2 Подключить регистрацию `follow` в `cmd/rom-bot` и убедиться, что `go build ./...` проходит.
- [x] 6.3 Добавить интеграционный тест `follow` на `fake`: бот подходит к кольцу вокруг хозяина, держит дистанцию и не шлёт повторных `MoveTo` без изменения цели. Проверка: `go test ./internal/bot -run Follow`.
- [x] 6.4 Финальная проверка: `go test ./...` и `go build ./...` зелёные; прогон `rom-bot --config bot.example.toml` (fake) показывает движение бота к хозяину и удержание кольца.

## Workflow follow-up

- После ревью и выполнения всех задач заархивировать change: `openspec archive bot-logic-follow -y`.
