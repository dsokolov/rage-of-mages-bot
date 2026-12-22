---
name: run-game-server
description: Запуск, остановка и проверка выделенного сервера оригинальных «Аллодов» (ROM.EXE -internetserver) для отладки. Используй, когда нужно поднять, перезапустить, остановить или проверить игровой сервер (порт 16415) перед тестами бота, прокси или клиента.
---

# Запуск игрового сервера (ROM.EXE -internetserver)

Единственный надёжный способ — скрипт `scripts/server.py` (только Windows с интерактивным рабочим столом; Python 3 + Pillow).

```bash
python .agents/skills/run-game-server/scripts/server.py start    # по умолчанию, ~5-7 с
python .agents/skills/run-game-server/scripts/server.py status
python .agents/skills/run-game-server/scripts/server.py stop
python .agents/skills/run-game-server/scripts/server.py restart
```

Вывод — одна ASCII-строка, код возврата 0 = успех:

- `READY pid=N` (`READY pid=N existing` — сервер уже был запущен) — в консоли, порты `0.0.0.0:16415` и `0.0.0.0:16671` слушаются.
- `RUNNING pid=N ports=ok|incomplete screen=console|dialog|loading|background`
- `STOPPED pid=N`, `NOT_RUNNING`, `ERROR: ...`

## Что делает скрипт

- Запускает `ROM.EXE -internetserver` из каталога установки (реестр `HKLM\SOFTWARE\WOW6432Node\1C\Allods\INSTALLDIR`; переопределяется `ROM_DIR`).
- Ждёт ~4,5 с, пока окно 640×480 «устоится» (пока диалог рисуется без полей — клики игнорируются или роняют игру), кликает «Принять» по координатам из bbox диалога и ждёт окно-консоль «Стоп»/«Сменить карту».
- Идемпотентен: если сервер уже слушает 16415 — докликает застрявший диалог и вернёт `READY ... existing`.
- `stop` завершает только владельца `0.0.0.0:16415` — не трогает прокси на `127.0.0.2:16415` и клиента.
- `default.srv`, `passbase.txt`, `*.chr`, `famehall.dat` читаются/пишутся в каталоге установки: игра делает `SetCurrentDirectoryA(INSTALLDIR)`, запуск из `C:\Users\Public\romsrv\` CWD не изолирует.
- `passbase.txt` для штатного входа (без патча): 4 строки на запись — логин, пароль, две неиспользуемые строки, переводы строк **CRLF**; например `test\r\ntest2\r\ntest\r\ntest\r\nbot\r\nbotpass\r\nbot\r\nbot\r\n`. Файл с одной строкой через пробел или с LF-переводами не разбирается — сервер отвечает `Incorrect password`. Подробности — `docs/reverse-engineering.md`.

## Когда запускать вручную

- Нужна другая карта (Deadly Islands, Golds Paradise, DarkClaw, Waters), другой `-ip`/`-serverid` или нужен видимый экран: запусти `ROM.EXE -internetserver`, выбери карту, нажми «Принять». Дальше `status`/`stop` работают со скриптом.
- Стенд с прокси и клиентом: сервер этим скиллом + `go run ./cmd/rom-proxy -listen 127.0.0.2:16415 -target 127.0.0.1:16415 -out dumps` + `ROM.EXE -aslfile"C:\...\file.asl"` (3 строки: логин, пароль, `127.0.0.2`). Детали — `docs/reverse-engineering.md`.

## Чего не делать

- Не используй `-startserver`: это GUI-ветка меню, уходит в диалог DirectPlay и выглядит как зависание. Выделенный сервер — только `-internetserver`.
- `-map"..."` не убирает диалог выбора карты.
- Не запускай второй сервер: порт 16415 один (скрипт вернёт `existing` или `ERROR: ... busy`).
- Нужен интерактивный незаблокированный рабочий стол (реальный клик мышью + фокус окна); в headless/сервисной сессии не сработает.
