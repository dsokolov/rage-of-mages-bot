---
id: ROM-2.4
title: Прогон минимального бота на стенде ROM
status: To Do
assignee: []
created_date: '2026-12-22T11:12:00Z'
updated_date: '2026-12-22T11:27:00Z'
labels: []
dependencies:
  - ROM-2.3
references:
  - dumps/20261222-140956-1
  - dumps/20261222-142327-2
  - dumps/20261222-143302-3
  - dumps/20261222-143741-4
documentation:
  - docs/reverse-engineering.md
parent_task_id: ROM-2
type: task
ordinal: 6000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
Нужна проверка, что минимальный rom1 действительно работает с живым сервером и клиентом, а не только в юнит-тестах: стенд из docs/reverse-engineering.md (ROM.EXE -internetserver на порту 16415, passbase или патч 0x4d192d, второй клиент ROM.EXE). Заодно фиксируются находки, выявленные при живом прогоне.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [ ] #1 Бот запускается с bot.toml (protocol="rom1", address="127.0.0.1:16415") и входит в игру на стенде с ROM.EXE -internetserver
- [ ] #2 Приветствие сценария greeter появляется в чате игрового клиента
- [ ] #3 Сообщение «пинг» из клиента получает ответ «понг» от бота; в логе бота видны входящее сообщение с именем отправителя и отправленный ответ
- [ ] #4 Бот остаётся в игре не менее 5 минут, в том числе в простое без действий, без рассинхрона и разрыва соединения
- [ ] #5 Бот корректно завершается по quit/Ctrl+C с закрытием соединения, клиент не ругается
- [ ] #6 Отличия от дампа 4 и новые наблюдения, выявленные при живом прогоне бота (включая статус пакетов 0x16 и 0x03), занесены в docs/reverse-engineering.md
<!-- AC:END -->
