# Workspace Harness

**Одна карта для репозиториев, с которыми вы работаете вместе.** WH — консольный инструмент для разработчиков и агентов. Из каталога фронтенда можно найти сервис бронирования и проверить, в какой рабочей копии вы собираетесь менять код. Для навигации сеть не нужна.

[v0.17.0 · Ранний доступ](https://github.com/gertyhiler/workspace-harness/releases/tag/v0.17.0) · [Установка](#установка) · [Промпт](#промпт-для-настройки) · [Настройка вручную](#настройка-вручную) · [Команды](#команды) · [English](README.md)

[Factory](docs/workflows/factory.md) входит в WH для macOS и Linux. Включите её в выбранном workspace, чтобы отслеживать CI, возвращать замечания исполнителю и проверять передачу MR на ревью в GitLab.

Проверка рабочих деревьев и автоматическая уборка после слияния включаются [отдельно](docs/workflows/worktree.md#reconcile-linked-worktrees). Начните с `wh worktree sweep --json`.

```sh
wh resolve "web backend"
wh dependencies web
wh context booking
```

Первая команда ищет бэкенды в группах проекта `web`. Вторая показывает зависимости, указанные в карте для `web`. Третья находит рабочую копию сервиса и его инструкции. Чтобы подтвердить конкретный вызов, проверьте код.

## Возможности

- **Поиск проектов.** Ищите по имени, псевдониму, роли или назначению. WH показывает локальные и удалённые проекты, а при неоднозначности предлагает варианты.
- **Рабочие копии.** WH различает основной репозиторий и связанный Git worktree, даже если он находится за пределами рабочего пространства.
- **Контекст для агентов.** Один хук на клиент обслуживает все зарегистрированные пространства. Codex и OpenCode получают краткую карту. Вне известных корней и проверенных worktree хук молчит.
- **Обслуживание.** Можно проверить актуальность репозиториев, посмотреть план клонирования и разобрать неудачные запросы. Дополнительные профили подключают доверенные навыки, роли и MCP-серверы.

[Настройка локальных файлов и Git worktree](docs/workflows/worktree.md) доступна с версии 0.12.0.

## Установка

На macOS или Linux с Git и Homebrew выполните команды ниже.

```sh
brew tap gertyhiler/tap
brew trust --formula gertyhiler/tap/wh
brew install gertyhiler/tap/wh
wh --version
```

Если ваша версия Homebrew не поддерживает `brew trust`, пропустите эту строку. Для установки без Homebrew [скачайте архив и проверьте SHA256SUMS](docs/workflows/operator.md#install-the-cli). Windows amd64 пока поддерживается экспериментально. [Сборка из исходников](CONTRIBUTING.md). CLI работает и без агента.

### Попробуйте на учебной карте

Homebrew устанавливает пример с двумя продуктами. Блок ниже использует временный реестр в отдельной оболочке. Ваши проекты и настройки агентов останутся без изменений.

```sh
(
  export WH_HOME="$(mktemp -d)"
  studio="$(brew --prefix wh)/share/wh/examples/studio"
  wh attach "$studio/.workspace-harness" "$studio"
  wh resolve booking --cwd "$studio"
  wh dependencies web --cwd "$studio"
)
```

В результате вы увидите путь `services/reservations` и три зависимости проекта `web` — `booking`, `billing` и `mail`.

## Промпт для настройки

После установки WH откройте агента в каталоге, где лежат ваши репозитории. Вставьте этот промпт или настройте карту вручную.

```text
Настрой Workspace Harness для текущего каталога. Проверь wh --version и wh context.
Если пространство уже есть, изучи карту и предложи только недостающие записи.
Иначе согласуй со мной корень, перейди в него и выполни `wh init .`.
По wh discover и README репозиториев предложи группы, роли, псевдонимы,
краткие описания и прямые зависимости. Отметь сомнительные связи.
Не читай секреты, не меняй продуктовые репозитории и не устанавливай хуки.
Покажи изменения карты. После согласования примени их, запусти wh scan
и wh doctor, проверь поиск из корня и из проекта. Покажи предварительный
план подключения моего клиента и дождись согласования перед изменением настроек.
```

## Настройка вручную

### 1. Зарегистрируйте корень

В примере внутри `/work/studio` уже есть два Git-репозитория — `web/` и `booking/`. Подставьте свои пути. Все дальнейшие команды выполняются из родительского каталога. Если у вас уже есть проверенная карта, выполните в нём `wh attach /path/to/map .` и переходите к шагу 3.

```sh
cd /work/studio
wh init .
wh discover
```

### 2. Опишите репозитории

`init` создаёт каркас карты, а `discover` показывает найденные репозитории. Каждому проекту нужна группа. В новой карте создайте три файла. Пути считаются от корня пространства.

**`.workspace-harness/groups/travel.yaml`**

```yaml
id: travel
name: Travel
```

**`.workspace-harness/projects/booking.yaml`**

```yaml
id: booking
name: Reservations
path: booking
role: backend
groups: [travel]
description: Owns reservation holds and cancellations.
aliases: [holds, бронирование]
```

**`.workspace-harness/projects/web.yaml`**

```yaml
id: web
name: Storefront
path: web
role: frontend
groups: [travel]
description: Starts reservations.
dependencies: [booking]
```

### 3. Проверьте карту

Повторяйте `wh scan` после добавления или переноса связанных рабочих копий.

```sh
wh scan
wh doctor
wh resolve holds
wh resolve "web backend"
wh dependencies web
wh context --cwd web
```

Оба запроса должны найти `booking`, а последняя команда — показать активный проект `web`. В [расширенном примере](examples/studio/README.md) есть два бэкенда и общий сервис.

### 4. Подключите клиент

Выберите одну пару команд. Первая показывает, какой файл изменится. Проверьте путь и сохраните копию настроек клиента перед запуском второй.

```sh
wh adapter install codex
wh adapter install codex --apply
```

```sh
wh adapter install opencode
wh adapter install opencode --apply
```

Перезапустите клиент. В Codex проверьте доверие к хуку через `/hooks`. Откройте новый чат в `web/` и спросите «Какой бэкенд отвечает за бронирование?». Для отключения проверьте вывод `wh adapter remove codex` или `wh adapter remove opencode` и повторите команду с `--apply`.

## Что получает агент

Пример стартового контекста v0.12.0 для карты выше. В выводе заменён только путь к корню. OpenCode получает текст напрямую, а Codex — в поле `hookSpecificOutput.additionalContext`.

```text
[WH workspace] workspace
Root: "/work/studio"
Active: web · "/work/studio/web"
Use this root for new Git worktrees: "/work/studio/.worktrees"
Use Workspace Harness (wh) first for project navigation, before scanning sibling directories or guessing paths. Some projects are remote.
wh resolve "QUERY" — first lookup for projects, roles, aliases and responsibilities.
wh context [ID] — checkout, instructions and worktrees | wh projects — inventory
wh dependencies ID — related projects | wh main — primary freshness
If lookup misses, continue with standard repository discovery. Follow workspace and checkout instructions. No task inferred.
Map data (group, project, role, purpose):
- ["travel"] web "frontend" "Starts reservations."
- ["travel"] booking "backend" "Owns reservation holds and cancellations."
```

Хук выбирает записи в пределах 2048 байт UTF-8. Всю карту покажет `wh projects`. Чтобы увидеть контекст без установки адаптера, выполните из корня примера следующую команду.

```sh
printf '%s\n' '{"cwd":"/work/studio/web"}' | wh hook opencode
```

## Команды

Путь `worktrees` задаётся относительно корня рабочего пространства. Путь проекта имеет приоритет над настройкой группы, затем действует общий путь. Итоговый каталог покажет `wh resolve ID --json`.

| Команда | Назначение |
|---|---|
| `wh workspaces --json` | Список рабочих пространств с отметкой текущего |
| `wh projects` | Список проектов карты |
| `wh resolve "QUERY"` | Поиск по имени, роли или назначению |
| `wh context [ID]` | Пути, инструкции и состояние Git |
| `wh dependencies ID --reverse` | Кто напрямую зависит от проекта |
| `wh add URL --group ID --dry-run` | Предпросмотр регистрации |
| `wh remove ID --dry-run` | План удаления и пути восстановления |
| `wh bootstrap` | План клонирования недостающих проектов |
| `wh main` | Состояние основных рабочих копий под управлением WH |
| `wh doctor` | Диагностика пространства |
| `wh sync --dry-run` | Изменения профиля до применения |
| `wh suggestions` | Повторяющиеся неудачные запросы |

Для смены точки входа используйте `--cwd PATH`, для скриптов — `--json`. Код выхода 4 означает несколько совпадений. Проверьте варианты перед выбором. [Все команды и коды выхода](docs/spec/cli.md).

**Приватность.** Журнал поиска хранится локально за 30 календарных дней по UTC. Старые файлы удаляются при следующей записи. Для отключения задайте `WH_QUERY_LOG=0`. Клиент агента может передавать стартовый контекст провайдеру модели. [Как устроен журнал](docs/workflows/operator.md#review-local-search-feedback).

## Руководства и участие

- [Руководство оператора](docs/workflows/operator.md) · [Формат карты](docs/spec/config.md) · [Установка навыков](docs/agents/README.md) · [Профили](docs/spec/environment.md)
- [Архитектура](docs/ARCHITECTURE.md) · [Контекст](docs/spec/context.md) · [Проверки и ограничения](docs/TESTING.md) · [Планы](ROADMAP.md) · [История изменений](CHANGELOG.md)
- [Как участвовать](CONTRIBUTING.md) · [Поддержка](SUPPORT.md) · [Безопасность](SECURITY.md) · [Правила общения](CODE_OF_CONDUCT.md) · [Лицензия MIT](LICENSE)

[Единая служба обслуживания](docs/workflows/daemon.md) объединяет зарегистрированные расписания WH на macOS и Linux.
