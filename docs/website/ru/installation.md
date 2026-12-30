# Установка и настройка Cavitate

[Оглавление](README.md) | [English](../en/installation.md)

В этом руководстве описано стандартное on-premises-развёртывание Cavitate.

## Требования

- поддерживаемый сервер macOS, Linux или Windows;
- права для запуска приложения и открытия выбранных TCP-портов;
- для опционального SSO: OIDC-приложение, зарегистрированное у провайдера идентификации;
- для опциональной базы знаний: доступный экземпляр RagBox;

## 1. Подготовьте бинарник

Для сборки текущих исходников выполните `./build-release.sh host` из корня репозитория. Понадобятся [инструменты сборки](development.md). Для готового бинарника Go и Node.js не нужны.

Выберите файл для своей ОС и архитектуры из `release/` (amd64 для Intel/AMD или arm64 для ARM). [Сверьте SHA-256](release-verification.md) с файлом сумм той же сборки. Скопируйте бинарник в отдельную папку с правом записи и переименуйте в `Cavitate` или `Cavitate.exe`.

## 2. Лицензия открытого ПО

Cavitate распространяется по лицензии Apache-2.0. Активация не требуется.

## 3. Первый запуск на личном компьютере

Из папки установки запустите `./Cavitate` (PowerShell — `.\Cavitate.exe`). Откройте [веб-интерфейс](http://127.0.0.1:39181/) на том же компьютере. При стандартных настройках создавать учётную запись заранее не требуется.

Для входа по паролю откройте **Настройки → Пользователи**, создайте администратора и отметьте **Требовать вход в Cavitate**. [Управление пользователями и восстановление пароля](access.md).

## 4. Первый запуск на сервере

До открытия доступа создайте администратора и включите обязательный вход. Введите пароль дважды по запросу терминала.

```bash
./Cavitate admin add --email admin@example.com --name Admin
CAVITATE_REQUIRE_LOGIN=1 ./Cavitate
```

```powershell
.\Cavitate.exe admin add --email admin@example.com --name Admin
$env:CAVITATE_REQUIRE_LOGIN = "1"
.\Cavitate.exe
```

Для постоянного запуска задайте переменную в окружении службы. Оставьте порт админки закрытым для интернета. См. [безопасность сервера](production-security.md).

## Настройка listeners

Cavitate использует следующие значения по умолчанию:

| Настройка | Значение | Назначение |
| --- | --- | --- |
| Admin host | `127.0.0.1` | веб-интерфейс администрирования и Admin API |
| Admin port | `39181` | веб-интерфейс администрирования и Admin API |
| MCP host | `127.0.0.1` | listener MCP проектов |
| MCP port | `39182` | listener MCP проектов |

Переопределить значения можно переменными окружения:

```bash
MCPBOX_HOST=127.0.0.1 \
MCPBOX_PORT=39181 \
MCPBOX_MCP_HOST=0.0.0.0 \
MCPBOX_MCP_PORT=39182 \
./Cavitate
```

Или параметрами командной строки:

```bash
./Cavitate \
  --host 127.0.0.1 --port 39181 \
  --mcp-host 0.0.0.0 --mcp-port 39182
```

Адрес MCP проекта имеет вид:

```text
http://<server>:<mcp-port>/mcp/<project-token>
```

Project token берётся из интерфейса Cavitate. В production публикуйте endpoint через HTTPS и ограничивайте сетевой доступ в соответствии с политикой безопасности.

## Bootstrap token

Для аварийного/bootstrap-доступа к интерфейсу администрирования можно задать `MCPBOX_PRO_BOOTSTRAP_TOKEN`:

```bash
MCPBOX_PRO_BOOTSTRAP_TOKEN='replace-with-a-long-random-secret' ./Cavitate
```

Используйте длинный уникальный секрет и защищайте его как учётные данные. Для повседневного администрирования предпочтительнее локальные пользователи или SSO.

## Опционально: OIDC single sign-on

Generic OIDC SSO включается, когда заданы следующие переменные:

```bash
MCPBOX_PRO_OIDC_ISSUER_URL=https://id.example.com \
MCPBOX_PRO_OIDC_CLIENT_ID=your-client-id \
MCPBOX_PRO_OIDC_CLIENT_SECRET=your-client-secret \
MCPBOX_PRO_OIDC_REDIRECT_URL=https://mcpbox.example.com/api/pro/sso/callback \
./Cavitate
```

Дополнительные настройки:

- `MCPBOX_PRO_OIDC_PROVIDER_NAME`;
- `MCPBOX_PRO_OIDC_SCOPES`;
- `MCPBOX_PRO_OIDC_ALLOWED_HD`;
- `MCPBOX_PRO_OIDC_DEFAULT_ROLE`;
- `MCPBOX_PRO_OIDC_SESSION_DAYS`;
- `MCPBOX_PRO_OIDC_AUTO_CREATE_USERS`.

Точно зарегистрируйте redirect URL у провайдера идентификации. Для локальной установки обычно используется `http://127.0.0.1:39181/api/pro/sso/callback`.

## Опциональные интеграции

После входа настройте интеграции через интерфейс администрирования.

- **RagBox** предоставляет ingestion базы знаний, vector connections и retrieval. Cavitate проверяет настроенное соединение с RagBox, прежде чем считать интеграцию активной.

Храните сервисные credentials раздельно и выдавайте каждой интеграции только необходимые права.

## Обновление Cavitate

1. Остановите Cavitate.
2. Сделайте [согласованную резервную копию](operations.md), включая скрытые файлы и папку `projects/`.
3. Замените исполняемый файл на новую версию.
4. Запустите Cavitate и проверьте админ-интерфейс и нужные project endpoints.

Если новая версия меняет схему развёртывания, обновите правила firewall, конфигурацию reverse proxy и OIDC redirect URLs.

## Устранение неполадок

| Симптом | Что проверить |
| --- | --- |
| UI недоступен | Убедитесь, что процесс запущен и корректны `MCPBOX_HOST` / `MCPBOX_PORT`. |
| Не удаётся войти | Проверьте учётные данные локального администратора или OIDC-переменные и redirect URL. |
| MCP-клиенты не подключаются | Проверьте MCP host/port, firewall, reverse proxy, project token и bearer/OAuth credentials проекта. |

Настройки по умолчанию выше относятся к текущим исходникам. Опубликованный v1.3.0 использует прежний MCP bind `0.0.0.0`; до обновления явно задавайте `--mcp-host 127.0.0.1`. Удалённый доступ включается через `--mcp-host 0.0.0.0` или `MCPBOX_MCP_HOST=0.0.0.0`. [Сеть и изоляция проектов](network-access.md).
