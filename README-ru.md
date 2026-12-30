# Cavitate

[English](README.md) · [Документация](docs/website/ru/README.md)

Cavitate — приложение для запуска ИИ-агентов и управления MCP-интеграциями на своём компьютере или сервере. Оно поставляется одним Go-бинарником со встроенным веб-интерфейсом. У каждого проекта свои агенты и единый MCP-адрес для внешних клиентов.

## Возможности

- **Настраивайте агентов.** Каждый проект создаётся с Main Agent. Добавляйте субагентов, выбирайте модели, инструкции, Skills, инструменты и коллекции знаний.
- **Работайте в чате и автоматизируйте задачи.** Вызывайте агентов через HTTP, в том числе через совместимый с OpenAI эндпоинт `/v1/chat/completions`. Запускайте сценарии из интерфейса проекта и просматривайте историю выполнения.
- **Подключайте MCP-клиенты.** Объединяйте локальные stdio-серверы и удалённые HTTP-серверы под одним адресом проекта. Cavitate направляет вызовы инструментов и запросы ресурсов и промптов на нужный сервер.
- **Управляйте доступом к инструментам.** Назначайте агентам MCP-инструменты и разрешённые CLI-операции, задавайте правила рабочих папок, подключайте Skills и локальные документы с полнотекстовым поиском. Для выполнения скриптов Skills нужен Docker.
- **Управляйте доступом и данными.** Для MCP используются учётные данные проекта, а для веб-интерфейса и API управления предусмотрен отдельный административный доступ. По умолчанию используется SQLite, для операционного хранилища можно подключить PostgreSQL.

## Запуск из исходников

Понадобятся Go 1.26.9 или новее и Node.js с npm. Из корня репозитория:

```bash
npm --prefix html ci
npm --prefix html run build
GOWORK=off go build -o Cavitate .
./Cavitate
```

На Windows задайте `$env:GOWORK = "off"` в PowerShell, соберите `go build -o Cavitate.exe .` и запустите `.\Cavitate.exe`.

1. Откройте [веб-интерфейс](http://127.0.0.1:39181/) и создайте проект.
2. Откройте его Main Agent, выберите модель и настройте доступные агенту ресурсы.
3. Начните чат. Для подключения внешнего MCP-клиента добавьте серверы в проект и скопируйте MCP-адрес из интерфейса.

| Слушатель | Адрес по умолчанию |
| --- | --- |
| Веб-интерфейс и API управления | `http://127.0.0.1:39181/` |
| MCP проекта | `http://127.0.0.1:39182/mcp/<project-token>` |

При прямом локальном подключении вход по умолчанию свободный. В **Настройки → Пользователи** создайте администратора и включите **Требовать вход в Cavitate**. На сервере задайте `CAVITATE_REQUIRE_LOGIN=1` в окружении службы.

[Вход и восстановление пароля](docs/website/ru/access.md) · [Установка](docs/website/ru/installation.md) · [Безопасность](docs/website/ru/production-security.md)

Для сборки бинарника под текущую платформу выполните `./build-release.sh host`. Скрипт установит зависимости фронтенда из lock-файла и встроит собранный интерфейс в бинарник. Команда `./build-release.sh all` собирает версии для macOS, Linux и Windows на amd64 и arm64. Бинарники и `SHA256SUMS` появятся в `release/`. [Проверка релиза](docs/website/ru/release-verification.md).

## Данные и обновление

По умолчанию Cavitate хранит данные рядом с бинарником, включая `mcpbox.db`, `package_store/`, `knowledge_base/`, `skill_store/`, `.cavitate-model-key`, `projects/` и `.mcpboxpro/`. Запускайте бинарник из постоянного каталога с правами записи. Перед резервным копированием остановите Cavitate и сохраните базу вместе со всей папкой `projects/` и хранилищем Skills. Настройки проектов/агентов, Prompt, Soul, память и крупные данные диалогов/сценариев хранятся в файлах; первый запуск обновления переносит прежние данные со снимком БД в `backups/project-files/`.

Для совместимости с прежними установками используются исторические имена файлов и идентификаторы, в том числе `/api/pro/*`, `pro:*` и `MCPBOX_PRO_*`. См. [резервное копирование и восстановление](docs/website/ru/operations.md), [совместимость и миграцию](docs/MERGE.md) и [переход с PolicyBox](docs/website/ru/policybox-migration.md).

## Документация и поддержка

- [Конфигурация](docs/website/ru/configuration.md) и [сетевой доступ](docs/website/ru/network-access.md)
- [Проекты и подключение MCP](docs/website/ru/projects-marketplace-prompts.md) и [настройка ChatGPT](docs/website/ru/chatgpt.md)
- [Skills](docs/SKILLS-ru.md), [CLI](docs/website/ru/cli.md) и [базы знаний](docs/website/ru/knowledge-integrations.md)
- [HTTP API](docs/website/ru/api.md) и [руководство разработчика](DEVELOPER-ru.md)
- [GitHub Issues](https://github.com/ArturSaleev/cavitate/issues), [участие в разработке](CONTRIBUTING-ru.md) и [сообщения об уязвимостях](SECURITY-ru.md)

## Локальная разработка

После установки зависимостей можно запускать пересборку при изменениях через `watchexec`.

```bash
watchexec --restart --debounce 500ms \
  --watch main.go --watch go.mod --watch go.sum \
  --watch app --watch connectruntime --watch internal --watch html \
  --ignore '**/node_modules/**' \
  --ignore '**/ui/dist/**' \
  --ignore 'html/dist/**' \
  --exts go,mod,sum,ts,tsx,js,jsx,css,html,json \
  --shell=none -- /bin/zsh -c '
    mkdir -p .cavitate-dev &&
    npm --prefix html run build &&
    GOWORK=off go build -o .cavitate-dev/Cavitate . &&
    exec ./.cavitate-dev/Cavitate
  '
```

## Лицензия

[Apache License 2.0](LICENSE).
