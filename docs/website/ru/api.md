# Обзор API

[Оглавление](README.md) | [English](../en/api.md)

У Cavitate есть web UI и HTTP API. Все административные endpoints, включая общие `/api/projects`, `/api/servers`, `/api/logs` и `/api/projects/{id}/oauth-clients`, требуют аутентифицированную admin session или token. Чтение проверяет `pro:read`, изменения — `pro:write`, а удаление и раскрытие секретных токенов — `pro:admin`. Публичными остаются health/meta, маршруты входа и SSO, а также MCP/OAuth protocol endpoints. Используйте HTTPS и не публикуйте административное API без ограничений доступа.

## Основное API

| Раздел | Основные endpoints |
| --- | --- |
| Рабочие папки CLI проекта | `GET, PUT /api/projects/{id}/cli/directories`; чтение — `pro:read`, изменение — `pro:admin` |
| Статус сервиса | `GET /healthz`, `GET /api/meta` |
| Проекты | `GET, POST /api/projects`; `GET, PUT, DELETE /api/projects/{id}` |
| Действия проекта | `POST /api/projects/{id}/servers`; токены, пауза/возобновление и прочие действия — `POST /api/projects/{id}/…` |
| OAuth-подключения проекта | `GET, POST /api/projects/{id}/oauth-clients`; показать token, включить, отключить или удалить — `/api/projects/{id}/oauth-clients/{clientID}/…` |
| MCP-серверы | `GET, PUT, DELETE /api/servers/{id}`; `POST /api/servers/{id}/start` и `/stop` |
| Marketplace | `GET /api/catalog/items`; `POST /api/catalog/sync`; `POST /api/catalog/items/{id}/install` |
| Пакеты | `GET /api/packages`; `DELETE /api/packages/{id}` |
| Базы знаний | `GET, POST /api/rag/collections`; `PUT, DELETE /api/rag/collections/{id}` |
| Логи и метрики | `GET /api/logs`, `GET /api/logs/metrics` |
| MCP проекта | `/mcp/{project-token}` |

## Admin API

| Раздел | Основные endpoints |
| --- | --- |
| Аутентификация | `POST /api/pro/login`, `GET /api/pro/auth/me`, OIDC-маршруты `/api/pro/sso/…` |
| Пользователи, сессии, токены | `/api/pro/users`, `/api/pro/sessions`, `/api/pro/tokens` |
| Конфигурация RagBox | `GET, PUT /api/pro/ragbox/config` |
| Администрирование RagBox | `/api/pro/ragbox/admin/vector-connections`, `/api/pro/ragbox/admin/workspaces` |
| Базы знаний RagBox | `GET /api/pro/ragbox/knowledge-bases`, `POST /api/pro/ragbox/knowledge-bases/sync` |
| Upload в базу знаний | `POST /api/pro/ragbox/collections/{collectionID}/files:upload`, multipart: `file`, `storage_mode=keep|transient` |
| Storage | `GET, PUT /api/pro/storage/config`; `GET /api/pro/storage/runtime-status`, `/shadow-status` |

API развивается вместе с релизами Cavitate. Эта страница — операционный обзор; точные поля payload следует сверять с UI работающего сервиса и документацией конкретного релиза. Не автоматизируйте destructive operations без проверки в непроизводственной среде.

## Вход в админку и пользователи

[Управление доступом](access.md) не меняет авторизацию проектов MCP. При прямом локальном подключении браузер вызывает `POST /api/pro/auth/local-access` с Origin админки. Если автоматический доступ запрещён, ответ `404` ожидаем. Защищённые запросы по-прежнему требуют Bearer-токен.

| Метод и путь | Контракт |
| --- | --- |
| `GET /api/pro/auth/login-policy` | `required` показывает требование входа, `editable` — возможность изменения с текущего адреса. |
| `PUT /api/pro/auth/login-policy` | Тело `{"required":true}` или `{"required":false}`. Только прямое локальное подключение. Без значения — 400, при запрете изменения — 403, без активного администратора с паролем при включении — 409. |
| `POST /api/pro/users` | Форма передаёт `display_name`, `email`, `password`. При переданном пароле сервер создаёт локального администратора. Без поля пароля сохраняется прежний API ролей. |
| `POST /api/pro/users/{id}/password` | Поле `password`. После смены пароля сессии пользователя отзываются. |
| `POST /api/pro/users/{id}/disable`, `POST /api/pro/users/{id}/enable`, `DELETE /api/pro/users/{id}` | Отключение, включение и удаление учётной записи. |

Для всех операций таблицы требуется `pro:admin`.

## Пример административного запроса

Создайте API-токен в админке с нужным scope и задайте его в окружении как `MCPBOX_ADMIN_TOKEN`. Токен проекта не заменяет административный токен.

```bash
curl --fail-with-body http://127.0.0.1:39181/healthz
curl --fail-with-body \
  -H "Authorization: Bearer ${MCPBOX_ADMIN_TOKEN}" \
  http://127.0.0.1:39181/api/projects
```

`MCPBOX_ADMIN_TOKEN` здесь — переменная для примера curl, а не настройка сервера. `POST /api/pro/login` принимает JSON с `email` и `password` и возвращает `token`, `user`, `session`; используйте полученный token в заголовке Bearer. Не публикуйте ответ login в журналах.

Общие read/write scopes не описывают все привилегированные маршруты: изменение Storage и CLI, например, требует `pro:admin`. Точные проверки находятся рядом с регистрацией маршрутов.

При `401` проверьте токен, при `403` — права. На MCP listener отправляйте MCP JSON-RPC, а не административные запросы. Обычный HTTP health-check не подтверждает успешность MCP-вызова.

## Исходники контракта

- [Core routes](../../../internal/httpapi/server.go)
- [Login and SSO](../../../internal/prohttp/routes_auth.go)
- [Storage routes](../../../internal/prohttp/routes.go)
- [CLI schema and API](../../CLI.md)
- [Authentication middleware](../../../internal/proauth/middleware.go)

`POST /api/projects/{id}/migrate-policybox` требует `pro:admin`: заменяет bearer-токен, отключает legacy-флаг и ставит проект на паузу. Старые `/api/pro/policybox/*`, `/connect/runtime` и `/api/agentbox/bootstrap` отвечают `410 Gone`. Direct bootstrap сохраняется: `POST /api/agentbox/direct-bootstrap` принимает `mcp_url`, `page_url`, `page_title` и использует bearer/OAuth проекта, его паузу и migration gate. См. [миграцию](policybox-migration.md).

## Вызов агента

В **Настройки → Модель агента** выберите подключение и модель. В правой панели откройте **Настройки REST API** и скопируйте идентификаторы. Галочка **REST API** управляет записью запросов в чаты. Для вызова нужен токен Cavitate с `pro:admin`.

В примере замените `42` и `reviewer` на ID проекта и идентификатор агента. Передайте токен через переменную окружения `MCPBOX_ADMIN_TOKEN`.

```bash
curl -sS http://127.0.0.1:39181/v1/chat/completions \
  -H "Authorization: Bearer $MCPBOX_ADMIN_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"model":"cavitate/42/reviewer","messages":[{"role":"user","content":"Reply with OK"}],"stream":false}'
```

При успехе проверьте текст в `choices[0].message.content`. Для SSE задайте `stream: true`. На прямом маршруте `POST /api/pro/ai/projects/{projectID}/agents/{agentID}/completions` поле `model` можно опустить. Для продолжения диалога передавайте тот же `session_id` (до 128 байт без пробелов и управляющих символов) и только новые сообщения.

### Команды и общая память

Для [Agent Store и Agent Builder](agent-packs.md) доступны POST-запросы к `/api/pro/ai/packs/preview`, `/api/pro/ai/packs/download` и `/api/pro/ai/packs/install`. Сначала проверьте предпросмотр. Установка создаёт отдельный проект. Чтение и изменение общей памяти выполняются через `GET` и `POST /api/pro/ai/projects/{projectID}/team-memory`. Все эти операции требуют `pro:admin`.

## Генерация изображений агентом

Отправьте `POST /api/pro/ai/projects/{projectID}/agents/{agentID}/images` с bearer-токеном Cavitate с правом `pro:admin`. В **Настройки → Модель агента → Изображения** включите генерацию и сохраните подключение и модель. Поддерживаются Codex OAuth, OpenAI и Google Gemini по API-ключу. При отключённой генерации или неполной настройке сервер возвращает 409. В JSON передайте обязательный `prompt`, необязательный `size` (например `1024x1024`) и до восьми PNG или JPEG в массиве `images` в виде data URL. При наличии референсов они передаются модели для редактирования или использования в композиции. Cavitate подбирает формат по пропорциям, итоговые размеры определяет провайдер. Успешный ответ содержит один бинарный PNG. Ошибка провайдера возвращается как HTTP-ошибка.

## Добавление и редактирование агентов

В дереве агентов и на схеме проекта действия **Добавить субагента** и
**Редактировать агента** открывают форму с именем и API-идентификатором.

Вкладка **История** агента показывает запуски из чата, в том числе когда
соединение закрылось до ответа. В карточке запуска доступны статус, причина
остановки и шаги инструментов. Клиенты API могут включить запуски чата
параметром `includeChat=1` на маршруте истории агента.

## Запуск агента по расписанию

Откройте **Настройки → Расписание** выбранного агента. Укажите задачу, часовой
пояс IANA и время разового запуска, ежедневного запуска или запуска по будням.
Для произвольного повторения используйте cron из пяти полей, например
`0 9 * * 1-5`. Агент использует подключение и модель из своих настроек API.
Вызовы отображаются в истории запусков агента. Сохранение переписки зависит
от его настройки записи REST-чатов.

Cavitate хранит расписания в SQLite и проверяет их, пока процесс запущен.
После простоя просроченное задание выполняется один раз. Повторяющееся
расписание затем переходит к ближайшему будущему запуску. Если проект на
паузе в момент запуска, задание пропускается. Прерванный запуск автоматически
не повторяется.

API расписаний требует `pro:admin`. Используйте GET и POST на
`/api/pro/ai/projects/{projectID}/agents/{agentID}/schedules`. Для PUT и DELETE
добавьте к пути `/{scheduleID}`. POST и PUT принимают `prompt`, `time_zone`,
`enabled` и одно из полей: `once_at` (локальное время `YYYY-MM-DDTHH:mm`) или `cron`.

## Доступ агента к файлам

Откройте **Project → Файлы** и задайте короткое имя каталога на сервере,
например `inbox`. По умолчанию разрешено чтение. Для каталога `reports`
можно отдельно разрешить создание файлов. Затем откройте **Настройки → Файлы**
выбранного агента и отметьте нужные папки. Доступ выбранного агента можно
также изменить в **Project → Файлы**. Агент без назначенных папок
не получает файловых инструментов.

Агент может просматривать каталоги, искать по именам, читать небольшие
UTF-8-файлы и создавать новые UTF-8-файлы размером до 64 КиБ там, где это
разрешено. Пути указываются относительно назначенной папки. Существующие
файлы сохраняются. Удаление привязки отзывает доступ агентов и сохраняет
содержимое каталога на диске.

Используйте выделенные каталоги на сервере Cavitate. Файлы и точки
монтирования внутри каталога входят в область предоставленного доступа.
У файловых инструментов свои разрешения, независимые от настройки рабочей
папки CLI.

## Навигация по коду через LSP

В **Project → Файлы** включите **Анализ кода (LSP)** для доверенной папки с
исходниками и назначьте её агенту. Cavitate определит поддерживаемые языки по
файлам и конфигурации проекта. При наличии соответствующего сервера агент
получит поиск определений, поиск использований и список символов файла.
Номера строк и столбцов начинаются с 1, столбцы считаются в единицах UTF-16.

| Исходники | Команда на сервере |
| --- | --- |
| Go | `gopls` |
| PHP | `intelephense` |
| JavaScript, TypeScript, JSX и TSX, включая React и React Native | `typescript-language-server` и совместимый TypeScript SDK с `tsserver.js` |
| Rust | `rust-analyzer` |
| Python | `jedi-language-server` |

Установите нужные серверы отдельно и добавьте их в `PATH` процесса Cavitate.
TypeScript SDK определяется по `tsserver` в этом пути. Также можно указать
абсолютный путь к `tsserver.js` через `CAVITATE_LSP_TSSERVER`. Используйте
доверенный SDK хоста, например TypeScript 5.9.

Для каждого запроса запускается отдельный процесс, поэтому индексирование
крупной папки может занять больше времени. Cavitate возвращает только
местоположения внутри выбранной папки. Языковой сервер работает с правами
процесса Cavitate, поэтому включайте LSP только для доверенных исходников.
