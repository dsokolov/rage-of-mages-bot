---
id: ROM-2.5
title: Шрифтовая кодировка строк ROM (cp866)
status: Done
assignee: []
created_date: '2026-12-22T11:17:00Z'
updated_date: '2026-12-22T12:55:00Z'
labels: []
dependencies: []
references:
  - dumps/20261222-143741-4
documentation:
  - docs/reverse-engineering.md
parent_task_id: ROM-2
type: feature
ordinal: 3500
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
Строки протокола rom1 (имена в 0x96, текст чата 0x91, имя в профиле 0x02) передаются в кодировке шрифта игры, не в UTF-8 и не в cp1251. По дампу 4 кириллические байты совпадают с cp866 (OEM): имя игрока `90 A5 AD A8 A5 E1 E2 A0` = «Рениеста» (в docs/reverse-engineering.md ошибочно «Регнеста»), строки групп Self/Enemy/HumanFriends/Neutral — ASCII. Пример из заметок «Параметры» = `8F A0 E0 A0 AC A5 E2 E0 EB` (в заметке опечатка: последняя «р» — E0, а не F0). Без таблицы кодировки ping-pong не распознает «пинг» (UTF-8) во входящем тексте, greeter не отправит русское приветствие, а имя бота с кириллицей не попадёт в профиль. Нужно подтвердить кодировку по шрифту ROM.EXE и реализовать перекодировку внутри адаптера rom1 (отдельный подпакет, например charset).
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [x] #1 Кодировка подтверждена по шрифту ROM.EXE (или экранному выводу клиента): таблица байт → символ покрывает ASCII и кириллицу; результат подтверждения (или уточнения) занесён в docs/reverse-engineering.md.
<!-- AC:END -->

## Implementation Notes

<!-- SECTION:NOTES:BEGIN -->
Реализовано: internal/protocol/rom1/charset (Encode/Decode cp866, ошибка UnsupportedRuneError, MaxNameBytes=31). Подтверждение по шрифту ROM.EXE и font5.dat занесено в docs/reverse-engineering.md, оговорка «гипотеза» снята; тесты на «Рениеста», «пинг»/«понг», приветствие, ASCII, невыразимый символ — зелёные.
<!-- SECTION:NOTES:END -->

## Final Summary

<!-- SECTION:FINAL_SUMMARY:BEGIN -->
Кодировка строк rom1 подтверждена и реализована подпакетом charset; тесты и документация обновлены.
<!-- SECTION:FINAL_SUMMARY:END -->
