# Spec Delta

## ADDED Requirements

### Requirement: Передача параметров подключения адаптеру
При запуске выбранный адаптер SHALL получать из конфига адрес сервера, имя героя, логин и пароль. Адаптер `fake` MUST продолжать работать, игнорируя учётные данные.

#### Scenario: Адаптер rom1 получает данные
- **WHEN** бот запущен с `protocol = "rom1"`
- **THEN** адаптер получает логин и пароль из `[server]`, адрес из `[server].address` и имя из `[bot].name`

#### Scenario: Fake игнорирует учётные данные
- **WHEN** бот запущен с `protocol = "fake"` и валидными логином и паролем
- **THEN** адаптер не использует их и работает с синтетическим миром

### Requirement: Параметры сценария в конфиге
Конфиг SHALL поддерживать секцию `[scenario]` с полями `master`, `distance` и `band`. При `bot.scenario = "follow"` загрузка MUST проверять непустой `master`, `distance >= 1`, `band >= 0`, `band < distance` и представимость `master` в кодировке ROM при `server.protocol = "rom1"`; ошибки MUST указывать поле `scenario.*`. Для остальных сценариев секция MUST быть необязательной.

#### Scenario: Корректные параметры follow
- **WHEN** `bot.scenario = "follow"`, `scenario.master = "Хозяин"`, `distance = 3`, `band = 1`
- **THEN** конфиг загружается без ошибок

#### Scenario: Пустое имя хозяина
- **WHEN** `bot.scenario = "follow"` и `scenario.master` пуст или состоит из пробелов
- **THEN** загрузка возвращает ошибку с полем `scenario.master`

#### Scenario: Недопустимая дистанция
- **WHEN** `bot.scenario = "follow"` и `scenario.distance` меньше 1
- **THEN** загрузка возвращает ошибку с полем `scenario.distance`

#### Scenario: Недопустимый допуск
- **WHEN** `bot.scenario = "follow"` и `scenario.band` меньше 0 или не меньше `distance`
- **THEN** загрузка возвращает ошибку с полем `scenario.band`

#### Scenario: Имя хозяина для rom1
- **WHEN** `bot.scenario = "follow"`, `server.protocol = "rom1"` и `scenario.master` длиннее 31 байта в кодировке ROM или содержит невыразимый символ
- **THEN** загрузка возвращает ошибку с полем `scenario.master`

#### Scenario: Другому сценарию секция не нужна
- **WHEN** `bot.scenario = "greeter"` и секция `[scenario]` отсутствует
- **THEN** конфиг загружается без ошибок

## MODIFIED Requirements

### Requirement: Пример конфигурации актуален
Файл `bot.example.toml` SHALL содержать примеры `login` и `password` и параметров сценария `follow` с пояснениями и MUST проходить проверки загрузки без ошибок.

#### Scenario: Пример загружается
- **WHEN** выполняется загрузка `bot.example.toml`
- **THEN** проверки конфига проходят без ошибок

#### Scenario: Пример показывает follow
- **WHEN** в `bot.example.toml` выбран сценарий `follow`
- **THEN** в файле заданы `scenario.master`, `scenario.distance` и `scenario.band` с пояснениями

## REMOVED Requirements

### Requirement: Передача учётных данных адаптеру
При запуске выбранный адаптер SHALL получать из конфига адрес сервера, имя героя, логин и пароль. Адаптер `fake` MUST продолжать работать, игнорируя учётные данные.

**Reason**: Сценарий «Работа с fake не изменилась» перестал быть верным — адаптер `fake` получил синтетический мир, события мира и приём `MoveTo`.

**Migration**: Заменено требованием «Передача параметров подключения адаптеру» с актуальным поведением `fake`; изменений в коде не требуется.
