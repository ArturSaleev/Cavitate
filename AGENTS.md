# AGENTS.md

Инструкция для ИИ-агентов, работающих с кодом **Cavitate** — приложения, а не сайта.
Для человека: `README.md` (обзор), `DEVELOPER.md` (архитектура), `CONTRIBUTING.md`
(правила участия), `SECURITY.md` (уязвимости).

Публичный сайт и веб-документация — отдельный проект:
<https://github.com/ArturSaleev/mcpboxsite> (приватный), прод — <https://mcpbox.sh>.
Здесь только исходники продукта.

> Обновляйте этот файл, когда меняется сборка, структура пакетов, релизный процесс
> или правила совместимости.

---

## 1. Что это

Cavitate — self-hosted control plane для MCP-серверов: один Go-бинарник со встроенным
React-интерфейсом и локальным хранилищем.

Что делает:

- группирует MCP-серверы по **проектам** и выдаёт каждому проекту **один MCP URL**;
- запускает локальные `stdio`-серверы и проксирует удалённые `http_stream`;
- агрегирует `tools` / `resources` / `prompts` проекта и маршрутизирует вызовы
  обратно в нужный сервер;
- даёт доступ к разрешённым **CLI**-операциям, **Skills** (каталог, версии, скрипты
  в Docker) и **базе знаний** (локальный Bleve, опционально внешний RagBox);
- ведёт пользователей, роли, сессии, токены, project OAuth и опциональный OIDC SSO;
- показывает health-check, аудит действий и лёгкие метрики запросов;
- синхронизирует каталог интеграций (Market) из JSON-манифеста.

Чем **не** является: распределённой оркестрацией по нескольким хостам и полноценной
observability-платформой (метрики намеренно лёгкие и внутренние).

Лицензия — Apache-2.0. Возможности бывшего MCPBoxPro включены в этот же репозиторий
без активации; исторические имена `pro*` сохранены для совместимости.

Релизы: <https://github.com/ArturSaleev/cavitate/releases>.

---

## 2. Стек и требования

| Слой | Технологии |
|---|---|
| Бэкенд | Go 1.26.9 (`go.mod`), стандартный `net/http`, `mux` без внешнего роутера |
| Хранение | SQLite через GORM (`glebarez/sqlite`, чистый Go, без CGO), опционально PostgreSQL |
| Поиск | Bleve v2 для локальной базы знаний |
| MCP | `mark3labs/mcphost`, `mark3labs/mcp-go`, собственный aggregation-слой |
| UI | React 18 + Vite 6 + MUI 7 + Radix + Tailwind 4 + react-router 7 |
| Раннеры | Docker — только для запуска скриптов Skills; Ollama / llama.cpp / LM Studio — локальные лаунчеры |
| Проверки | Локальные команды из раздела 8, Go из `go.mod` |

Сборка релизов идёт с `CGO_ENABLED=0`, поэтому бинарник переносимый.

---

## 3. Структура

```text
main.go                  точка входа: edition, startup hooks, admin-команды
app/                     рантайм: listeners, пути данных, запуск/остановка, edition API
connectruntime/          общий слой доступа к проекту (MCP-соединение)
internal/httpapi/        HTTP API, MCP-эндпоинт и агрегация, лаунчеры, встроенный UI
internal/orchestrator/   жизненный цикл локальных MCP-процессов, inspection, health
internal/mcphttp/        общий разбор JSON/SSE-ответов удалённых MCP (health и вызовы)
internal/storage/        GORM-хранилище и запросы
internal/models/         GORM-модели
internal/installer/      установка пакетов Market
internal/cli/            реестр CLI, каталог (embed cli.json), ограниченное исполнение
internal/skills/         каталог Skills (embed catalog_seed.json), пакеты, рантайм Docker
internal/rag/            извлечение текста, индексы Bleve, поиск
internal/proauth/        пользователи, роли, сессии, токены
internal/prosso/         OIDC SSO
internal/prohttp/        защищённые админ-маршруты и интеграции
internal/proprojects/    project shadows
internal/proragbox/      внешний RagBox: конфиг, привязки, ingest, поиск
internal/prostorage/     настройки хранилища и опциональный PostgreSQL
internal/httpapi/ui/dist встроенная сборка фронтенда (go:embed)
html/                    исходники админ-UI (React + Vite)
docs/website/{en,ru}/    публичная документация (по 20 страниц)
docs/*.md                внутренние документы: CLI, SKILLS, MERGE, STORAGE_ARCHITECTURE_RU, CI_VALIDATION
catalog/                 манифесты и источники каталога Skills
scripts/                 проверки документации, релизных артефактов, контрольных сумм
cmd/skills-catalog/      утилита сборки каталога Skills
build-release.sh         сборка шести релизных бинарников и SHA256SUMS
```

`internal/httpapi/server.go` — самый большой файл (~120 КБ): перед правкой ищите
нужный обработчик, а не читайте целиком. Аналогично `server_test.go`.

---

## 4. Сборка и запуск

Фронтенд **встроен** в бинарник через `//go:embed all:ui/dist`
(`internal/httpapi/ui.go`). Без собранного `internal/httpapi/ui/dist` бинарник
соберётся, но отдаст пустой интерфейс.

Порядок всегда такой:

```bash
npm --prefix html ci
npm --prefix html run build          # пишет в internal/httpapi/ui/dist
GOWORK=off go build -o Cavitate .
./Cavitate
```

Windows (PowerShell):

```powershell
npm --prefix html ci
npm --prefix html run build
$env:GOWORK = "off"
go build -o Cavitate.exe .
.\Cavitate.exe
```

`GOWORK=off` обязателен: так проект собирается независимо от
любых `go.work` рядом.

Запуск из исходников — `GOWORK=off go run .`. Важно: `go run` кладёт бинарник во
временный каталог, а данные хранятся **рядом с исполняемым файлом**, поэтому для
реальной работы и любых ручных проверок используйте собранный бинарник в отдельной
записываемой папке.

Служебные подкоманды (`main.go`): `admin create`, `admin add`, `admin passwd`, `project-http-stdio`,
`ollama-chat`, `llamacpp-chat`.

Для локального доступа учётная запись необязательна. Перед запуском сервера создайте администратора и задайте `CAVITATE_REQUIRE_LOGIN=1` в окружении службы.

```bash
./Cavitate admin add --email admin@example.com --name 'Admin'
```

Команда запрашивает пароль дважды. Восстановление доступа описано в [руководстве](docs/website/ru/access.md).

### Порты и адреса

| Что | По умолчанию |
|---|---|
| Админ-UI и API | `http://127.0.0.1:39181/` |
| MCP проекта | `http://127.0.0.1:39182/mcp/<project-token>` |

Приоритет настроек: CLI-флаг → переменная окружения → значение edition → дефолт.
Флаги `-host`, `-port`, `-mcp-host`, `-mcp-port`; переменные `MCPBOX_HOST`,
`MCPBOX_PORT`, `MCPBOX_MCP_HOST`, `MCPBOX_MCP_PORT`.

В текущих исходниках оба слушателя по умолчанию loopback. Опубликованные бинарники
v1.3.0 слушали MCP на `0.0.0.0` — это историческое отличие, не баг.

### Данные

Рядом с исполняемым файлом: `mcpbox.db`, `package_store/`, `knowledge_base/`,
`skill_store/`, `projects/`, `.cavitate-model-key`, `.mcpboxpro/`. Базу, `projects/` и `skill_store/` нужно бэкапить вместе.
Пути не зависят от рабочего каталога терминала.

---

## 5. Модель и инварианты

Ключевые сущности: `Project`, `MCPServer` (`stdio` или `http_stream`),
`CatalogItem`, `InstalledIntegration`, `InstalledPackage`, `ProjectPackageInstance`,
`PerformanceMetric`.

Инварианты, которые нельзя ломать:

- у проекта ровно один MCP URL: `/mcp/{project_token}` (алиас `/connect/{project_token}`);
- эндпоинт агрегирует **включённые** серверы проекта; выключенные не участвуют;
- paused-проект блокирует новые MCP-соединения;
- `initialize` Cavitate отвечает сам, затем fan-out на list/call;
- при конфликте имён Cavitate добавляет стабильные алиасы;
- в ответы подмешиваются проектные хелперы: `get_project_env_and_rules`,
  `search_project_knowledge` (при подключённой базе знаний), промпт `project_prompt`;
- вызовы `tools/call`, `resources/read`, `prompts/get` маршрутизируются в исходный сервер;
- health-check выполняется при создании, изменении, старте и по кнопке; результат
  (статус, ошибка, время) сохраняется в БД;
- секреты в трейсах health-check маскируются — не добавляйте логирование сырых
  аргументов, URL, заголовков и JSON;
- project prompt не заменяет авторизацию в целевой системе.
- CLI: выбор рабочих папок задаётся для проекта (список с подкаталогами или `all`), а не глобально для CLI; `working_directory` проверяется по текущей политике. Это не файловая песочница. Существующие проекты без политики сохраняют `root_path`/временный каталог; изменение политики требует `pro:admin`.

Транспорт: `POST /mcp/{token}` без `sessionId` — синхронный JSON-RPC; `GET` — legacy
SSE-поток с `endpoint`-событием, дальше `POST ...?sessionId=...`. Оба режима
обслуживает один и тот же URL — это требование совместимости клиентов.

---

## 6. Авторизация и API

- При прямом loopback-доступе «Настройки → Пользователи» управляет требованием входа через `/api/pro/auth/login-policy` и таблицу `login_policies`. Сетевая привязка и `CAVITATE_REQUIRE_LOGIN=1` исключают автоматический вход. Новые пользователи формы получают admin. Консольные `admin add` и `admin passwd` разделяют создание и смену пароля, прежняя команда `admin create` сохраняет обновление по email.
- Админ-API требует логин; чтение — scope `pro:read`, запись — `pro:write`,
  привилегированные операции — `pro:admin`.
- Публично доступны только метаданные, логин, SSO-маршруты; MCP/OAuth проверяют
  доступ по своим правилам.
- `GET /api/meta` — идентичность сборки и capabilities для UI.
- Исторические имена сохраняются: маршруты `/api/pro/*`, scopes `pro:*`,
  переменные `MCPBOX_PRO_*`, имена таблиц БД. Менять их можно только вместе с
  планом миграции.

---

- Для проектного OAuth ChatGPT сохраняйте Client ID по имени, старый callback проекта и персональные адреса. Новый стандартный адрес задаёт `models.ChatGPTCallback`. Подтверждение дополнительного адреса требует `pro:admin`. Таблица `chat_gpt_callback_reviews` локальная и не входит в ZIP проекта.
- Для Claude используйте `models.ClaudeClientID` и точный `models.ClaudeCallback`. Без resource проект выбирается только по активному подключению Claude. Проверяйте совместимость обоих клиентов.
- Обнаружение MCP Funnel только читает конфигурацию Tailscale. Проверяйте целевой порт и путь отдельно от Telegram Funnel и других приложений на том же хосте.

## 7. Хранилище

SQLite — базовая БД по умолчанию. PostgreSQL опционален и **не** означает, что все
таблицы ядра переехали: смотрите `docs/STORAGE_ARCHITECTURE_RU.md` и проверяйте,
какая таблица где живёт, прежде чем менять слой хранения.

Миграции — аддитивные. Данные пользователя (БД, настройки, пакеты, база знаний,
`.mcpboxpro/`) нельзя терять; изменения схемы должны иметь путь отката.

---

## 8. Тесты и проверки

```bash
GOWORK=off go test ./...
GOWORK=off go test -race ./internal/httpapi   # для конкурентных изменений
gofmt -l .                                    # должно быть пусто
GOWORK=off go vet ./...
GOWORK=off go mod verify
python3 scripts/check-doc-links.py
python3 -m unittest discover -s scripts -p 'test_*.py'
```

Дополнительные проверки перед выпуском

- `bash -n build-release.sh && bash -n scripts/release-checksums.sh`;
- `GOWORK=off go build -trimpath`;
- `git diff --exit-code -- go.mod go.sum html/package-lock.json` — зависимости
  должны быть зафиксированы (после `npm ci`/`go mod tidy` коммитьте lock-файлы).

У фронтенда
нет отдельного lint/test-скрипта: только `build` и `dev`.

Юнит-тесты не подтверждают интеграцию с реальными MCP-клиентами, OAuth, RagBox и
Docker — это проверяется отдельно, и в отчёте нужно честно разделять одно и другое.

---

## 9. Релизы

```bash
./build-release.sh host    # только текущая платформа
./build-release.sh all     # macos/linux/windows × amd64/arm64
```

Скрипт устанавливает зависимости фронтенда из lock-файла, собирает UI, затем `go build -trimpath -ldflags="-s -w"` с
`CGO_ENABLED=0`, кладёт `release/Cavitate-<os>-<arch>[.exe]` и `SHA256SUMS`.
`release/` в git не коммитится.

В текущем дереве нет `.github/workflows/`. Проверяйте сборку в отдельном
каталоге с помощью `scripts/check-release-artifacts.py`, см. [команды](docs/website/ru/ci.md).
Имена файлов для Darwin используют `macos`.

---

## 10. Правила и грабли

1. **`internal/httpapi/ui/dist` коммитится.** В `.gitignore` для него стоит
   исключение: «Embedded frontend build output must stay tracked». После правок в
   `html/` пересоберите UI и закоммитьте результат — иначе бинарник повезёт старый
   интерфейс, а Go-код останется прежним.
2. **`GOWORK=off`** для всех go-команд.
3. **Совместимость важнее чистоты.** `pro*`-имена, `/api/pro/*`, `MCPBOX_PRO_*`,
   имена таблиц — публичный контракт; переименование только с миграцией.
4. **Данные пользователя неприкосновенны.** Аддитивные миграции, никаких
   «пересоздадим БД».
5. **Обе локализации документации.** Меняется поведение — обновите
   `docs/website/en/*` и `docs/website/ru/*`, плюс `README.md`/`README-ru.md` при
   необходимости. `CONTRIBUTING.md` требует именно этого.
6. **Секреты.** Ни в коде, ни в фикстурах, ни в скриншотах, ни в логах; в примерах —
   только синтетические данные.
7. **Windows-специфика** вынесена в файлы с суффиксами `_windows.go` / `_unix.go` —
   не ломайте build-теги и проверяйте, что собирается на целевой ОС.
8. **Vite dev-сервер не равен приложению**: у него нет прокси к API, поэтому UI
   проверяется только встроенной сборкой (`npm --prefix html run build` + бинарник).
9. **`app.DefaultPort = 38180`** — историческая константа-фолбэк. Рабочие порты
   задаются edition (`39181` / `39182`); не «исправляйте» это, не разобравшись.
10. **RagBox — внешний сервис.** Не превращайте его в часть ядра и не переносите
    его данные.

---

## 11. Куда идти за типовой задачей

| Задача | Где смотреть |
|---|---|
| HTTP-маршрут, ответ API | `internal/httpapi/server.go`, тесты рядом |
| Семантика MCP, агрегация, транспорт | `internal/httpapi/mcp_aggregate.go`, `connectruntime/` |
| Жизненный цикл локальных серверов, health | `internal/orchestrator/` |
| Модели и запросы к БД | `internal/models/`, `internal/storage/` |
| Логин, роли, токены, OIDC | `internal/proauth/`, `internal/prosso/`, `internal/prohttp/` |
| Market и установка пакетов | `internal/installer/`, `internal/httpapi/integrations.go` |
| CLI-реестр и исполнение | `internal/cli/`, `internal/httpapi/cli*.go` |
| Skills | `internal/skills/`, `internal/httpapi/skills*.go`, `cmd/skills-catalog/` |
| База знаний, Bleve | `internal/rag/` |
| UI | `html/src/`, затем пересборка в `internal/httpapi/ui/dist` |
| Сборка/релизы | `build-release.sh`, `scripts/`, `docs/website/ru/ci.md` |

---

## 12. Версии и документация

- Модуль `github.com/ArturSaleev/Cavitate`. Проверяйте версию Go в `go.mod`.
- Теги v1.4.0 и v1.4.1 используют прежние порты и обязательный вход.
  [Переход на текущие исходники](docs/website/ru/operations.md).
- Версия `html/package.json` относится к фронтенду. Не определяйте по ней
  номер релиза приложения.
- Каталог Skills обновляется через `cmd/skills-catalog`.
- Публичный сайт ведётся отдельно. Изменения `docs/website/` не публикуются автоматически.

---

## 13. Ссылки

- Репозиторий: <https://github.com/ArturSaleev/cavitate>
- Релизы: <https://github.com/ArturSaleev/cavitate/releases>
- Обсуждения: <https://github.com/ArturSaleev/cavitate/discussions>
- Сайт и веб-документация: <https://mcpbox.sh> · репозиторий сайта
  <https://github.com/ArturSaleev/mcpboxsite> (приватный)
- Документация: `docs/website/en/README.md`, `docs/website/ru/README.md`
- Разработка: `DEVELOPER.md`, `docs/website/en/development.md`
- Участие: `CONTRIBUTING.md`

## 14. Cavitate — проекты и агенты

- Новый проект и его Main Agent создаются одной транзакцией в SQLite. Существующие
  проекты получают Main Agent при аддитивной миграции без изменения MCP URL.
- В `internal/models/agent_workspace.go` определены схема состояния агентов,
  выбранные ресурсы и таблицы `agent_workspaces` / `agent_conversations`.
- `internal/prohttp/agent_projects.go` обслуживает серверное сохранение схемы,
  истории и импорт прежних браузерных чатов. Запись использует версии и возвращает
  409 при конфликте. Поздний ответ закрытого чата не должен восстанавливать удалённую историю.
- UI входит через `ProjectAgentHome.tsx`. Нажатие на агента открывает Project
  (общая схема React Flow) и Настройки; на чат — переписку.
- Prompt и инструкции выбранных Skills, а также результаты выбранных локальных
  Bleve-коллекций добавляются на сервере в контекст модели.
- `AgentResourceSettings.tsx` управляет ресурсами непосредственно в настройках агента,
  без отдельного шага подключения к проекту. Skill/CLI и Bleve выбираются из общих
  каталогов; новый MCP создаётся на прежнем проектном API для совместимости.
  Привязки и политика рабочих папок CLI хранятся у агента.
  `ResourcesMigrated` отмечает однократное принятие старых ресурсов Main Agent.
- `internal/httpapi/agent_tools.go` отдаёт модели только назначенные MCP и CLI и
  перепроверяет разрешения перед вызовом. CLI использует политику папок агента.
  `internal/prohttp/agent_tool_loop.go` передаёт результаты модели в пределах
  одного запроса из чата, REST API или сценария. Повтор вызова с теми же
  аргументами блокируется после трёх ошибок подряд. При зацикливании или
  исчерпании бюджета модель получает отдельный запрос на итог без инструментов.
  Агент может поручить задачу
  прямому субагенту с сохранённой моделью API. Поручение использует настройки
  субагента и блокирует дальнейшее делегирование. Журнал вызывающего агента
  хранится в `agent_delegations`.
- Браузерный импорт выполняется по кнопке в пустой проект и сохраняет исходную
  копию localStorage. Новая история хранится в файлах проекта, с версиями и владельцами в SQLite.

- `internal/prohttp/agent_api.go` предоставляет REST-вызов агента с настройками
  выбранного чата и показатели из `agent_usages`. Оба маршрута требуют `pro:admin`.
  Счётчик охватывает запросы из чата и REST API с момента обновления.

- `internal/prohttp/agent_direct_api.go` обслуживает прямой REST-вызов агента и
  `/v1/chat/completions`. Модель задаётся в настройках агента. При указанном
  `session_id` история хранится в `agent_api_sessions` отдельно от UI-чатов.

- `internal/workflow/` валидирует и исполняет ручные сценарии агента.
  `internal/prohttp/agent_workflows.go` обслуживает их редактор и журнал.
  Таблицы `agent_workflows` и `agent_workflow_runs` хранят схему и историю запусков.

- `internal/prohttp/agent_runs.go` хранит карточки выполнения в `agent_runs`.
  Чат и REST получают `X-Cavitate-Run-ID`, шаг сценария сохраняет `run_id`.
  Карточки содержат статусы и краткие итоги шагов без аргументов и сырого вывода.

- Шаблоны проекта версии 1 загружаются из `project_templates/*.json` рядом
  с бинарником или передаются файлом из формы создания. В примере
  `project_templates/application-review.json` хранятся Prompt, текстовый Skill,
  схема сценария и `workflow.exampleInput`.

- `internal/prohttp/agent_images.go` сохраняет защищённый `POST …/agents/{agentID}/images` (PNG + учёт + run ID). `agent_image_providers.go` маршрутизирует Codex OAuth, OpenAI Images API и Google Gemini Interactions API. API-подключения не требуют hostModel; Codex выбирает host из каталога, прежнее поле остаётся optional override. `agent_image_tool.go` выдаёт включённому агенту `generate_image`, перепроверяет настройки при вызове и сохраняет PNG в `projects/<projectID>/generated_images/`. Защищённый GET `…/images/{imageID}` требует `pro:admin`; модель получает ссылку, а не base64. Эти файлы пока не входят в ZIP-перенос. Настройки перенесены в **Модель агента → Изображения**, единое сохранение с текстовой моделью; отдельной вкладки нет. UI добавляет Google/OpenAI API-key подключения прямо в форме. Секреты, промпты и PNG не попадают в журнал запусков.

- Расписания агентов хранятся в SQLite в `agent_schedules`.
  `internal/prohttp/agent_schedules.go` обслуживает настройки и запускает
  разовые и cron-задания в часовом поясе IANA. Фоновый цикл работает в
  процессе Cavitate, отмечает срабатывание до вызова агента и использует
  общий путь выполнения прямого REST-вызова с источником `schedule`.

- Необязательные папки проекта хранятся в SQLite в `project_file_folders`.
  Агент получает только выбранные `fileFolderIds`. Встроенные инструменты
  в `internal/httpapi/agent_file_tools.go` перепроверяют назначение при
  каждом вызове, а `internal/agentfiles/` ограничивает операции через `os.Root`.

- LSP для агента включается на уровне доверенной папки проекта
  (`project_file_folders.lsp_enabled`). `internal/agentlsp/` определяет язык,
  запускает установленные на хосте языковые серверы и обрабатывает запросы
  навигации. Инструменты ограничивают результаты назначенной папкой.

- `html/src/app/components/AgentEditorDialog.tsx` — общее модальное окно для
  создания субагента и редактирования имени и API-идентификатора агента.
  Его открывают из дерева агентов, схемы проекта и раздела использования API.

### Статус проверки и открытые задачи

- Расписания, файловые инструменты, модальное окно и LSP реализованы.
  Проверены разовый запуск после перезапуска, чтение и создание файла через
  агента, сохранение изменений из модального окна и три операции LSP на пяти
  языковых серверах с тестовыми проектами.
- При диагностике файлового доступа проверяйте две настройки отдельно:
  папка должна быть назначена конкретному агенту через **Настройки → Файлы**.
  Переключатель **Анализ кода (LSP)** в **Project → Файлы** включает только
  навигацию по коду. Отсутствие вызова инструмента можно увидеть в журнале
  запуска, а назначение — проверить в `settings.fileFolderIds`.
- Остаётся проверить LSP на крупных рабочих репозиториях и измерить время
  индексации. Сейчас сервер запускается заново на каждый запрос. Решение о
  переиспользовании процессов стоит принимать по результатам замеров.
- Изоляция процессов языковых серверов остаётся открытой задачей. Сейчас
  они работают с правами Cavitate. LSP следует включать для доверенных папок.

- Режим агента `settings.executionMode`: пустое значение/`normal` — обычный вызов,
  `workflow` — выполнение выбранного `workflowId` для чата, REST и расписания.
  `internal/prohttp/agent_execution_mode.go` адаптирует результат схемы к ответу чата.
  Вход: `message` и `messages`, не более 64 КиБ. Ошибка схемы не включает fallback.
  Шаги используют API-модель и контекст исполнителя, обходят его режим сценария
  и запрещают дальнейшее делегирование. Настройки хранятся в JSON workspace
  без отдельной миграции; UI — `AgentExecutionSettings.tsx`.

- `internal/prohttp/project_transfer.go` — экспорт ZIP версии 2 без `projects.id` и `project_id`.
  Импорт версий 1 и 2 получает числовые ID от целевой БД. Маршруты:
  `GET /api/pro/ai/projects/{projectID}/export` и
  `POST /api/pro/ai/projects/import`, только `pro:admin`. Явный список таблиц,
  переназначение ID и путей, новые токены проекта/клиентов, OAuth и ключи не
  переносятся. Пакеты Skills, задания, назначенные папки и снимки Bleve входят
  в архив; внешние данные RagBox, веса моделей и образы Docker не копируются.
  Импорт создаёт новый проект транзакционно, очищает файлы при ошибке.
  UI — `ProjectTransfer.tsx`, лимит 256 МиБ / 20 000 файлов.

- Telegram: `internal/prohttp/telegram_webhook.go` автоматически регистрирует
  `setWebhook` после сохранения подключения; секрет генерируется при отсутствии
  и шифруется с токеном. Стабильный публичный POST
  `/api/pro/ai/projects/{projectID}/agents/{agentID}/plugins/{connectionID}/telegram`
  проверяет секрет и вызывает владельца подключения через общий путь агента.
  Старый URL с workflowID сохранён. Один бот — одно активное подключение,
  прежние привязки Telegram-триггеров относятся к legacy URL сценариев. `CAVITATE_PUBLIC_URL` задаёт публичный
  HTTPS origin HTTP API (не MCP URL); localhost сохраняет подключение без
  регистрации. UI показывает статус и повтор регистрации. В экспорт проекта
  статус/URL вебхука не переносятся. Тесты используют mock HTTP, не живого бота.

- `internal/prohttp/project_funnel.go` — необязательный Tailscale CLI, отдельный
  путь проекта на HTTPS 8443 и выделенный loopback Telegram-only listener.
  `project_funnels` хранит локальные настройки enabled/autoStart, URL и последний
  target; таблица аддитивная и не экспортируется. GET/PUT
  `/api/pro/ai/projects/{projectID}/telegram-funnel` требуют `pro:admin`.
  Чужие маршруты на 8443 приводят к конфликту; reset/автовход/sudo не используются.
  Startup + цикл 30 секунд восстанавливают автозапуск, штатная остановка снимает
  только свои маршруты. При удалении проекта gateway сразу блокируется, цикл
  очищает маршрут. UI — `ProjectFunnelPanel.tsx` в настройках плагинов агента.
  Проверки CLI — синтетические; работа с живым Funnel отдельно не подтверждена.

- `telegram_deliveries` и `internal/prohttp/telegram_diagnostics.go` — ограниченный
  журнал этапов доставки Telegram (100 записей/подключение, UI показывает 30),
  без текста сообщений, chat/user ID, токенов, заголовков и сырых ошибок.
  GET `.../plugins/{connectionID}/telegram-diagnostics` требует `pro:admin`;
  `check=1` делает read-only getMe/getWebhookInfo с классификацией ошибок.
  UI — `TelegramDiagnostics.tsx`. Наличие setWebhook не доказывает доставку:
  проверяйте этот журнал, режим агента и модель внешних каналов.

- `internal/prohttp/agent_telegram_channel.go` — Telegram как канал того же агента,
  без обязательного сценария. Chat/HTTP/Telegram используют settings.executionMode;
  HTTP отвечает JSON/SSE, Telegram автоматически отправляет итог в исходный диалог.
  `runAssignedWorkflow` нормализует message/text/messages/source; старые telegram.send
  в agent-invoked схемах — passthrough, чтобы не отправлять ответ дважды или не в тот
  канал. Legacy URL явного запуска сценария сохраняет прежнее поведение.
  `telegram_receipts` — дедупликация и временный outbox (не экспортируется), внутренние
  Telegram API-сессии используют зарезервированный хешированный префикс. Повтор send
  не вызывает модель заново; после успеха Response очищается. История запусков
  включает source=telegram. Тесты проверяют все три канала на mock-модели/Telegram.

- UI папок (`ProjectFileFolders.tsx`) показывает только `fileFolderIds` выбранного агента. Добавление автоматически обновляет его назначение, удаление из списка снимает только его доступ; проектный реестр и файлы на диске сохраняются.

- Возможности команды агентов: `docs/AGENT_TEAM_IMPLEMENTATION_RU.md`. Модель вынесена в `AgentModelSettings.tsx`; `/readiness` проверяет только локальные настройки.
- `ProjectFileFolder.can_edit` — отдельное разрешение редактирования (default false). `files_replace_text` требует хеш исходного текста, использует `os.Root` и атомарную замену; создание не даёт права перезаписывать.
- `agent_background_tasks.go`: фоновые поручения в `agent_delegations` (`background=true`), лимит 30 минут, отмена через БД, один worker; RegisterBackground запускает восстановление. Running-задачи не переигрываются; импорт queued/running помечает interrupted.
- `agent_project_queue.go` сериализует модельные запросы одного проекта; дочерние вызовы наследуют lease. Внешние редакторы, другие проекты и сторонние процессы не блокируются.

- `AgentTasksPanel.tsx` показывает поручения/результаты в чате и истории отправителя/исполнителя. `/delegations` включает входящие по target_id с обязательным project_id; origin_chat_id задаёт исходный чат новых фоновых поручений. История UI включает delegation/workflow.

- Память агента: тексты в файлах, индекс `agent_memories` в SQLite, включена в ZIP-перенос проекта. `save_agent_memory` доступен по умолчанию во всех каналах; `memorySuggestions=true` сохраняет прежний режим предложений с подтверждением. Явная команда «Запомни:» обрабатывается до executionMode для всех источников. Память изолирована по project_id/agent_id; 32 записи по 1 КиБ, без скрытого удаления. Автовыбор фактов требует tool-capable модели и не обрабатывает старую историю задним числом.

- Файловое хранение проектов: `internal/projectfiles/` и `internal/storage/project_files.go`. Настройки workspace агентов (settings/PROMPT/SOUL), тексты памяти, истории UI/API, определения и входы/выходы/шаги сценариев, task/result поручений и промпты расписаний вынесены в `projects/<id>/`. Описание/root_path/Prompt/профили/настройки llama.cpp проекта также файловые. SQLite содержит служебные индексы и ссылки `cavitate-file:v1:`. GORM callbacks материализуют typed/map запросы и записывают новые версии до фиксации SQL, сохраняя CAS/rollback. Прямые SQL/Scan запросы обходят материализацию: для payload используйте typed Find/First или map Find, не Raw/Scan/Pluck. NewStore переносит legacy данные автоматически, со снимком БД в backups/project-files и проверкой содержимого; неизвестные поля workspace сохраняются. Новая версия файла не перезаписывает текущую. Старые и незавершённые версии не удаляются автоматически. Отсутствие/порча активного файла — ошибка, без fallback. Полный бэкап обязательно включает projects; старый бинарник нельзя запускать на БД со ссылками. ZIP проекта материализует payload и импортирует независимые файлы, формат v1 совместим. Авторизация и параметры безопасности остаются в БД.

- Выбор моделей изображений: `GET /api/pro/ai/connections/{id}/image-models` (`pro:admin`, без платных запросов). Каталог API фильтруется по выходной модальности/возможностям и семействам генерации; Google — нативный `/models` с пагинацией. Codex возвращает `source=integration`, если его каталог не перечисляет image-модели. UI показывает только select, включая host override; ошибки/пустой каталог имеют повтор загрузки. Старые значения хранятся без удаления, вне списка показываются недоступными для нового выбора.

- OpenAI API-key (`https://api.openai.com/v1`): Responses API для чата и tool loop, включая encrypted reasoning при stateless-продолжении и учёт usage. Протокол выбирается по подключению, не имени модели; Google/локальные OpenAI-compatible адреса сохраняют Chat Completions. Не добавляйте обходные параметры LUNA/SOL.

### Локальное ограничение Telegram для агента

При наличии `telegram-access.json` в DataRoot обработчик в `internal/prohttp/telegram_access.go` проверяет правило по ID подключения. Поле `session` задаёт разрешённую ранее созданную Telegram-сессию, требуется личный чат с совпадающим отправителем. Необязательные `cli` и `pattern` передают `CAVITATE_TELEGRAM_UPDATE` только указанной операции CLI по slug в рамках подходящего сообщения проекта. Для проверки разрешения исполняемый файл обязан отклонять вызовы без этой переменной. Запросы Cron и REST не получают её. Правила импортируются один раз при первом обращении к настройкам доступа или получении личного сообщения. Доступ закрыт по умолчанию. Управление пользователями через Telegram Access, привязка по /auth действует пять минут, максимум пять попыток. По умолчанию право CLI требует владельца и совпадения pattern. При явном cli_for_members=true право назначенного CLI получают участники личных чатов, pattern применяется только если задан. Членство перепроверяется перед исполнением. История остаётся раздельной, запросы к общему CLI обрабатываются последовательно. Файл хранится локально и не входит в экспорт проекта.

- Локальный файл `schedule-reports/<scheduleID>.json` включает отчёты планировщика только подтверждённому владельцу Telegram этого агента. В `internal/prohttp/schedule_reports.go` проверяются привязка, структурированный ответ и статус partial. Поле agent_schedules.continuation ограничивает продолжение незавершённых фоновых задач одним запуском в тот же день. Без файла сохраняется обычный режим. Настройку не переносить в ZIP.

### Agent Pack v1

- Формат и встроенный пример находятся в `internal/agentpack`, спецификация в `docs/AGENT_PACK.md`. Публичный .cavitate отделён от приватного ZIP. Сохраняйте разрешительный список полей, запрет дополнительных файлов и плагинов, повторную проверку перед установкой и отсутствие автоматической выдачи прав.
- `internal/prohttp/agent_pack.go`, `pack_builder.go`, `pack_store.go` используют pro:admin, AgentWorkspace, штатные Skills, workflow и каталог моделей. `pack_origins` хранит источник и зависимости. При расширении формата обновите проверки совместимости.
- `team_entries` хранит журнал проекта. Доступ по явному grant с повторной проверкой в team_memory. Решения из пакета всегда становятся предложениями. Обе таблицы локальные и удаляются вместе с проектом.
- Интерфейс в `html/src/app/components/AgentPacks.tsx`, вход через ProjectAgentHome. Проверяйте `GOWORK=off go test ./internal/agentpack ./internal/prohttp` и встроенную сборку с отдельной тестовой базой.

## Проверка перед коммитом

Установите Gitleaks 8.24 или новее в PATH и выполните `git config --local core.hooksPath .githooks`.
Хук проверяет подготовленные изменения. Перед публикацией отдельно просмотрите скриншоты и архивы.
