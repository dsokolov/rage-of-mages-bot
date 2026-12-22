---
id: ROM-1
title: 'Каркас rom-bot: CLI, конфиг, сценарии, адаптеры, прокси-логгер'
status: Done
assignee:
  - '@assistant'
created_date: '2026-12-22T08:59:00Z'
updated_date: '2026-12-22T09:06:00Z'
labels: []
dependencies: []
type: feature
ordinal: 1000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
Старт проекта по решениям опроса (DESIGN.md, решения 1–10): самостоятельный headless-клиент на Go с сменным адаптером протокола. Нужен скелет репозитория, на котором сразу можно ревёрсить оригинальный протокол (прокси-логгер) и на котором уже работают сценарии v1 (greeter) и v2 (ping-pong) через отладочный адаптер fake.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [x] #1 go build ./... и go test ./... проходят; собираются бинарники rom-bot и rom-proxy
- [x] #2 rom-bot --config bot.example.toml запускается с адаптером fake: заходит в игру, сценарий greeter пишет приветствие «Привет, бот <имя> <версия> подключился»
- [x] #3 Сценарий ping-pong отвечает «понг» на «пинг» и «pong» на «ping» (без учёта регистра и пробелов, не отвечает сам себе)
- [x] #4 Консольные команды say/scenario/help/quit работают; логи по умолчанию краткие, --verbose включает отладку
- [x] #5 Сценарии выделены в отдельный пакет internal/scenario (интерфейс + реестр), сценарии — подпакеты greeter и pingpong
- [x] #6 Адаптер клиента игры — за интерфейсом internal/game (нейтральные события/действия), реализации rom1 (заглушка) и fake
- [x] #7 rom-proxy пересылает TCP, пишет c2s.bin, s2c.bin и журнал кадров; покрыт тестом
- [x] #8 Каталог data/ с описанием формата локальной базы; README с устройством и запуском
<!-- AC:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Go-модуль, зависимость TOML, .gitignore.
2. internal/game — нейтральные события/действия и интерфейс Client.
3. internal/protocol — реестр адаптеров; rom1 (заглушка), fake (демо без сети).
4. internal/scenario — интерфейс, Deps, реестр; подпакеты greeter и pingpong.
5. internal/config — загрузка bot.toml с проверкой.
6. internal/bot + cmd/rom-bot — ядро: подключение, вход в игру, события → сценарий → действия, консоль, тихие логи.
7. internal/revproxy + cmd/rom-proxy — TCP-прокси-логгер с дампами; тест.
8. Тесты, сборка, демо-запуск с fake, README, data/README.md, bot.example.toml.
<!-- SECTION:PLAN:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Реализовано: Go-модуль rom-bot (go 1.27, github.com/BurntSushi/toml v1.6.0), внутренние пакеты internal/{game,protocol,scenario,config,bot,revproxy}, команды cmd/rom-bot и cmd/rom-proxy, сценарии greeter и ping-pong, адаптеры fake и rom1 (заглушка), прокси-логгер с дампами c2s.bin/s2c.bin/frames.log. Добавлены bot.example.toml, data/README.md, README.md, .gitignore.

Проверка (2026-12-22, Go 1.27.5): go vet/build/test ./... — все тесты проходят; gofmt -l пуст. Демо с bot.example.toml и fake (--version 0.1.0): greeter пишет «Привет, бот helper-bot 0.1.0 подключился», с переключением на ping-pong отвечает «понг» на «пинг» от Tester, say из консоли уходит в чат, quit останавливает; --verbose даёт level=DEBUG.

Исправлено в ходе проверки: fake закрывал канал событий через 300 мс (имитация обрыва связи), из-за чего бот завершался с ошибкой; теперь fake держит соединение до отмены контекста.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
Создан каркас rom-bot: ядро на нейтральных типах internal/game, сменные адаптеры протокола (fake для демо/тестов, rom1-заглушка), реестр сценариев с пакетами greeter и ping-pong, конфиг TOML, консольные команды say/scenario/help/quit, тихие логи с --verbose, TCP-прокси-логгер rom-proxy с дампами и тестом. Проверено сборкой, тестами и демо-запуском с fake. Следующий шаг: реверс оригинального протокола на стенде (ROM.EXE -startserver + клиент через rom-proxy) и реализация адаптера rom1.
<!-- SECTION:FINAL_SUMMARY:END -->
