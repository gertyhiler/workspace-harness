# Workspace Harness

WH помогает агенту понять, где он находится, какой проект отвечает за запрос и где проверить ответ. Пользователь задаёт цель. Ветка и история дают подсказки о рабочей копии.

**[v0.10.0 · ранний доступ](https://github.com/gertyhiler/workspace-harness/releases/tag/v0.10.0)** · [Установка и проверка](docs/workflows/operator.md#install-the-cli). [Запуск, изоляция и откат](docs/workflows/operator.md) · [Установка скиллов](docs/agents/README.md). [English](README.md)

WH 0.10.0 учитывает группу проекта при поиске. Команда `wh suggestions` показывает повторяющиеся промахи. Локальную запись запросов можно отключить через `WH_QUERY_LOG=0`. [Хранение истории](docs/workflows/operator.md#review-local-search-feedback).

- Одна интеграция на агентский клиент обслуживает несколько изолированных рабочих пространств.
- Из корня видны группы и привычные названия. Внутри проекта агент получает пути к связанным репозиториям и актуальным инструкциям.
- Внешние знания подключаются по ссылке. Контекст раскрывается постепенно.
- WH согласует состав навыков, MCP и ролей. Установкой пакетов навыков занимается SkillsX. Ядро работает и без него.

[Пример](examples/studio/README.md) · [Цели](docs/product.md) · [Дорожная карта](ROADMAP.md) · [Архитектура](docs/ARCHITECTURE.md) · [Решения](docs/adr/README.md)

Для проверки нужны Go 1.25+, Git, Make и uv. Выполни `make setup`, затем `make verify`. Команда `make build` собирает dist/wh и архив спецификации. [Инструкция для Windows](CONTRIBUTING.md).

## Быстрая проверка

В отдельной оболочке из корня репозитория используй временный реестр. Настройки клиентов останутся прежними.

```sh
export WH_HOME="$(mktemp -d)"
dist/wh attach examples/studio/.workspace-harness examples/studio
dist/wh resolve 'сайт студии' --cwd examples/studio
dist/wh context --cwd examples/studio/services/reservations
dist/wh resolve backend --cwd examples/studio
unset WH_HOME
```

Первый запрос найдёт web. Последний вернёт два сервиса с кодом 4. Для уточнения смотри описание и зависимости. Перед работой в выбранном репозитории прочитай его актуальные инструкции.
