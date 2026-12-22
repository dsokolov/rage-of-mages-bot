# bot-config Specification

## Purpose
Загрузка конфигурации бота из TOML-файла: параметры бота и сервера, учётные данные подключения и проверки, гарантирующие корректный запуск выбранного адаптера протокола.

## Requirements

### Requirement: Учётные данные сервера в конфиге
Конфиг SHALL содержать в секции `[server]` поля `login` и `password`. Загрузка конфига MUST отклонять пустые или состоящие из пробелов значения с ошибкой, указывающей имя поля (`server.login` или `server.password`).

#### Scenario: Корректные учётные данные
- **WHEN** в `[server]` заданы непустые `login` и `password`
- **THEN** конфиг загружается без ошибок

#### Scenario: Пустой логин или пароль
- **WHEN** `login` или `password` пуст либо состоит из пробелов
- **THEN** загрузка возвращает ошибку с именем соответствующего поля

### Requirement: Проверки имени героя для rom1
При `server.protocol = "rom1"` загрузка конфига MUST проверять, что `bot.name` представим в шрифтовой кодировке ROM и влезает в профиль 0x02 (не длиннее 31 байта в этой кодировке). Для других протоколов (в том числе `fake`) эти проверки MUST не применяться.

#### Scenario: Кириллическое имя допустимо
- **WHEN** указан `protocol = "rom1"` и имя «Рениеста»
- **THEN** конфиг загружается без ошибок

#### Scenario: Слишком длинное имя
- **WHEN** указан `protocol = "rom1"` и имя длиннее 31 байта в кодировке
- **THEN** загрузка возвращает ошибку с полем `bot.name`

#### Scenario: Невыразимый символ в имени
- **WHEN** указан `protocol = "rom1"` и имя содержит символ вне шрифтовой кодировки
- **THEN** загрузка возвращает ошибку с полем `bot.name`

#### Scenario: Fake без ограничений имени
- **WHEN** указан `protocol = "fake"` и имя не проходит проверки rom1 (длинное или с невыразимым символом)
- **THEN** конфиг загружается без ошибок

### Requirement: Пример конфигурации актуален
Файл `bot.example.toml` SHALL содержать примеры `login` и `password` и параметров сценария `follow` с пояснениями и MUST проходить проверки загрузки без ошибок.

#### Scenario: Пример загружается
- **WHEN** выполняется загрузка `bot.example.toml`
- **THEN** проверки конфига проходят без ошибок

#### Scenario: Пример показывает follow
- **WHEN** в `bot.example.toml` выбран сценарий `follow`
- **THEN** в файле заданы `scenario.master`, `scenario.distance` и `scenario.band` с пояснениями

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

### Requirement: Поля транспорта в секции сервера
Конфиг SHALL поддерживать в `[server]` необязательные поля `transport`, `session` и `bridge`. Для `server.protocol = "rom1"` отсутствие `transport` MUST быть эквивалентно `"tcp"`, а значение вне `tcp`/`directplay` MUST отклоняться с ошибкой с полем `server.transport`. Для других протоколов поле MUST игнорироваться.

#### Scenario: Старый конфиг без транспорта
- **WHEN** указан `protocol = "rom1"` и в `[server]` отсутствует `transport`
- **THEN** конфиг загружается, транспорт равен `tcp`

#### Scenario: Неизвестный транспорт
- **WHEN** указан `protocol = "rom1"` и `transport = "ipx"`
- **THEN** загрузка возвращает ошибку с полем `server.transport`

#### Scenario: Fake игнорирует транспорт
- **WHEN** указан `protocol = "fake"` и задан любой `transport`
- **THEN** конфиг загружается без ошибок

### Requirement: Проверка адреса по транспорту
При `server.protocol = "rom1"` загрузка MUST проверять `server.address` по выбранному транспорту: для `tcp` — непустой `host:port`, для `directplay` — непустой хост без порта. Ошибка MUST указывать поле `server.address`. Для других протоколов проверка адреса MUST оставаться прежней.

#### Scenario: Корректный адрес tcp
- **WHEN** указаны `protocol = "rom1"`, `transport = "tcp"` и `address = "127.0.0.1:16415"`
- **THEN** конфиг загружается без ошибок

#### Scenario: Адрес tcp без порта
- **WHEN** указаны `protocol = "rom1"`, `transport = "tcp"` и `address = "127.0.0.1"`
- **THEN** загрузка возвращает ошибку с полем `server.address`

#### Scenario: Корректный адрес directplay
- **WHEN** указаны `protocol = "rom1"`, `transport = "directplay"` и `address = "127.0.0.1"`
- **THEN** конфиг загружается без ошибок

#### Scenario: Адрес directplay с портом
- **WHEN** указаны `protocol = "rom1"`, `transport = "directplay"` и `address = "127.0.0.1:16415"`
- **THEN** загрузка возвращает ошибку с полем `server.address`

### Requirement: Путь к мосту DirectPlay
Поле `server.bridge` SHALL задавать путь к 32-битному мосту DirectPlay. Пустое значение MUST означать файл `rom-dp-bridge.exe` рядом с исполняемым файлом бота; непустое MUST использоваться как указанный путь. Поле MUST учитываться только для `rom1` с транспортом `directplay`.

#### Scenario: Пустой путь по умолчанию
- **WHEN** указан транспорт `directplay` и `bridge = ""`
- **THEN** используется путь к `rom-dp-bridge.exe` рядом с ботом

#### Scenario: Явный путь к мосту
- **WHEN** указан транспорт `directplay` и непустой `bridge`
- **THEN** используется указанный путь

### Requirement: Передача параметров транспорта адаптеру
Адаптер `rom1` SHALL получать из конфига значения `transport`, `session` и `bridge` вместе с адресом, именем, логином и паролем. Адаптер `fake` MUST продолжать работать, игнорируя эти поля.

#### Scenario: Адаптер rom1 получает параметры транспорта
- **WHEN** бот запущен с `protocol = "rom1"` и транспортом `directplay`
- **THEN** адаптер получает адрес, `session`, путь к мосту, имя, логин и пароль

#### Scenario: Работа с fake не изменилась
- **WHEN** бот запущен с `protocol = "fake"`
- **THEN** поведение адаптера `fake` и сценариев не меняется

### Requirement: Пример конфигурации с DirectPlay
Файл `bot.example.toml` SHALL содержать закомментированный пример настроек DirectPlay (`transport`, `session`, `bridge`) с пояснением и MUST проходить проверки загрузки без ошибок.

#### Scenario: Пример загружается
- **WHEN** выполняется загрузка `bot.example.toml`
- **THEN** проверки конфига проходят без ошибок, а пример DirectPlay присутствует в закомментированном виде
