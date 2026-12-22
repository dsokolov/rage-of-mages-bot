# Spec Delta

## ADDED Requirements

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
