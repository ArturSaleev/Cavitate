# API overview

[Documentation](README.md) | [Русский](../ru/api.md)

Cavitate has a web UI and HTTP API. Every administration endpoint, including the shared `/api/projects`, `/api/servers`, `/api/logs`, and `/api/projects/{id}/oauth-clients` routes, requires an authenticated admin session or token. Reads enforce `pro:read`, mutations enforce `pro:write`, and deletion or secret-token reveal requires `pro:admin`. Health/meta, login and SSO routes, and MCP/OAuth protocol endpoints remain public. Use HTTPS and do not expose administrative API endpoints publicly without access controls.

## Core API

| Area | Main endpoints |
| --- | --- |
| Project CLI working folders | `GET, PUT /api/projects/{id}/cli/directories`; reads require `pro:read`, changes require `pro:admin` |
| Service status | `GET /healthz`, `GET /api/meta` |
| Projects | `GET, POST /api/projects`; `GET, PUT, DELETE /api/projects/{id}` |
| Project actions | `POST /api/projects/{id}/servers`; project token, bearer-token, pause/resume, and other project actions use `POST /api/projects/{id}/…` |
| Project OAuth connections | `GET, POST /api/projects/{id}/oauth-clients`; reveal token, enable, disable, or delete under `/api/projects/{id}/oauth-clients/{clientID}/…` |
| MCP servers | `GET, PUT, DELETE /api/servers/{id}`; `POST /api/servers/{id}/start` and `/stop` |
| Marketplace | `GET /api/catalog/items`; `POST /api/catalog/sync`; `POST /api/catalog/items/{id}/install` |
| Packages | `GET /api/packages`; `DELETE /api/packages/{id}` |
| Knowledge bases | `GET, POST /api/rag/collections`; `PUT, DELETE /api/rag/collections/{id}` |
| Logs and metrics | `GET /api/logs`, `GET /api/logs/metrics` |
| Project MCP | `/mcp/{project-token}` |

## Admin API

| Area | Main endpoints |
| --- | --- |
| Authentication | `POST /api/pro/login`, `GET /api/pro/auth/me`, OIDC routes under `/api/pro/sso/…` |
| Users, sessions, tokens | `/api/pro/users`, `/api/pro/sessions`, `/api/pro/tokens` |
| RagBox configuration | `GET, PUT /api/pro/ragbox/config` |
| RagBox administration | `/api/pro/ragbox/admin/vector-connections`, `/api/pro/ragbox/admin/workspaces` |
| RagBox knowledge bases | `GET /api/pro/ragbox/knowledge-bases`, `POST /api/pro/ragbox/knowledge-bases/sync` |
| Upload to knowledge base | `POST /api/pro/ragbox/collections/{collectionID}/files:upload` with multipart fields `file` and `storage_mode=keep|transient` |
| Storage | `GET, PUT /api/pro/storage/config`; `GET /api/pro/storage/runtime-status` and `/shadow-status` |

The API evolves with Cavitate releases. Treat this page as an operational overview and use the running service’s UI and release documentation for the exact payload fields. Do not automate destructive operations until they have been tested in a non-production environment.

## Administrator sign-in and accounts

[Access settings](access.md) leave project MCP authentication unchanged. For direct local access the browser requests `POST /api/pro/auth/local-access` with the admin Origin. A `404` is expected when automatic access is unavailable. Protected calls still require a bearer token.

| Method and path | Contract |
| --- | --- |
| `GET /api/pro/auth/login-policy` | `required` indicates whether sign-in is enforced. `editable` indicates whether this connection can change the setting. |
| `PUT /api/pro/auth/login-policy` | Send `{"required":true}` or `{"required":false}` over a direct local connection. Missing value returns 400, enforced policy returns 403, enabling without an active password administrator returns 409. |
| `POST /api/pro/users` | The form sends `display_name`, `email` and `password`. Supplying a password creates a local administrator. Omitting the password field retains the legacy role API. |
| `POST /api/pro/users/{id}/password` | Send the `password` field. Changing the password revokes the user's sessions. |
| `POST /api/pro/users/{id}/disable`, `POST /api/pro/users/{id}/enable`, `DELETE /api/pro/users/{id}` | Disable, enable or delete the account. |

All operations in this table require `pro:admin`.

## Administrative request example

Create an API token in the UI with the required scope and set it in the environment as `MCPBOX_ADMIN_TOKEN`. A project token does not replace an admin credential.

```bash
curl --fail-with-body http://127.0.0.1:39181/healthz
curl --fail-with-body \
  -H "Authorization: Bearer ${MCPBOX_ADMIN_TOKEN}" \
  http://127.0.0.1:39181/api/projects
```

`MCPBOX_ADMIN_TOKEN` is a curl example variable, not a server setting. `POST /api/pro/login` accepts JSON `email` and `password` and returns `token`, `user`, `session`; use that token in the Bearer header. Do not publish login responses in logs.

General read/write scopes do not cover every privileged route: Storage updates and CLI mutations, for example, require `pro:admin`. Exact scope checks are defined alongside route registration.

For `401`, check credentials; for `403`, check permissions. Send MCP JSON-RPC to the MCP listener, not administrative requests. An HTTP health check does not establish that an MCP call succeeds.

## Contract sources

- [Core routes](../../../internal/httpapi/server.go)
- [Login and SSO](../../../internal/prohttp/routes_auth.go)
- [Storage routes](../../../internal/prohttp/routes.go)
- [CLI schema and API](../../CLI.md)
- [Authentication middleware](../../../internal/proauth/middleware.go)

`POST /api/projects/{id}/migrate-policybox` requires `pro:admin`: rotates the bearer credential, clears the legacy flag, and pauses the project. Retired `/api/pro/policybox/*`, `/connect/runtime`, and `/api/agentbox/bootstrap` return `410 Gone`. Direct bootstrap remains: `POST /api/agentbox/direct-bootstrap` accepts `mcp_url`, `page_url`, `page_title` and uses project bearer/OAuth authentication, pause and migration gates. See [migration](policybox-migration.md).

## Call an agent

Select a connection and model under **Settings → Agent model**. Open **REST API settings** in the side panel to copy the identifiers. The **REST API** checkbox controls chat recording. Calls require a Cavitate token with `pro:admin`.

Replace `42` and `reviewer` below with the project ID and agent identifier. Supply the token through the `MCPBOX_ADMIN_TOKEN` environment variable.

```bash
curl -sS http://127.0.0.1:39181/v1/chat/completions \
  -H "Authorization: Bearer $MCPBOX_ADMIN_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"model":"cavitate/42/reviewer","messages":[{"role":"user","content":"Reply with OK"}],"stream":false}'
```

On success, check `choices[0].message.content`. Use `stream: true` for SSE. The direct endpoint `POST /api/pro/ai/projects/{projectID}/agents/{agentID}/completions` accepts the same body without `model`. To continue a conversation, reuse the same `session_id` (up to 128 bytes without whitespace or control characters) and send only new messages.

### Agent teams and shared memory

[Agent Store and Agent Builder](agent-packs.md) support POST requests to `/api/pro/ai/packs/preview`, `/api/pro/ai/packs/download` and `/api/pro/ai/packs/install`. Review the preview before installation, which creates a separate project. Use `GET` and `POST /api/pro/ai/projects/{projectID}/team-memory` to read and update shared memory. These operations require `pro:admin`.

## Agent image generation

Send `POST /api/pro/ai/projects/{projectID}/agents/{agentID}/images` with a Cavitate bearer token with `pro:admin`. Enable generation and save a connection and model under **Settings → Agent model → Images**. Use Codex OAuth or an API key for OpenAI or Google Gemini. Disabled or incomplete settings return 409. Send JSON with a required `prompt`, optional `size` (such as `1024x1024`), and optional `images` containing up to eight PNG or JPEG data URLs. With references, the request edits or uses those images. Cavitate maps the requested aspect ratio to a supported image size. The provider chooses the final pixel dimensions. Success returns one binary PNG. Provider failures return an HTTP error.

## Adding and editing agents

Use **Add subagent** or **Edit agent** in the agent tree or the project graph
to open the agent form. The form saves the name and optional API identifier.

The agent **History** tab includes chat runs, even if the chat closed before
an answer. Expand a run to see its status, the reason it stopped, and its tool
steps. Existing API clients can opt in to chat runs with `includeChat=1` on the
agent's runs endpoint.

## Scheduled agent runs

Open an agent and select **Settings → Schedules**. Choose a one-time run, a
daily or weekday recurrence, or a five-field cron expression such as
`0 9 * * 1-5`. Set an IANA time zone and enter the task to send to the agent.
The agent uses its saved API connection and model. Runs appear in the agent's
history and follow its REST transcript setting.

Cavitate stores schedules in SQLite and checks for due runs while the process
is running. After downtime, a due schedule runs once and recurring schedules
advance to the next future time. Runs due while a project is paused are
skipped. An interrupted occurrence is not retried automatically.

The schedules API requires `pro:admin`. Use GET or POST on
`/api/pro/ai/projects/{projectID}/agents/{agentID}/schedules` and PUT or DELETE
on the same path with `/{scheduleID}` appended. POST and PUT take `prompt`,
`time_zone`, `enabled` and either `once_at` (local `YYYY-MM-DDTHH:mm`) or `cron`.

## Agent file access

Open **Project → Files** to give a host directory a short name such as
`inbox`. Read-only is the default. Enable file creation for a directory
such as `reports` if the agent needs to save output. Then open the chosen
agent's **Settings → Files** and select its folders. Agents without assigned
folders receive no file tools. You can also change access for the selected
agent directly under **Project → Files**.

Agents can list directories, search names, read small UTF-8 text files, and
create new UTF-8 text files of up to 64 KiB where permitted. Paths are relative
to an assigned folder. Existing files are preserved. Removing a folder
binding revokes agent access and leaves its disk contents intact.

Use dedicated directories on the Cavitate host. Files and mount points exposed
inside a directory are part of the data you grant access to. The file tools
use their own permissions independently of the CLI working-directory policy.

## Code navigation with LSP

Under **Project → Files**, enable **Code navigation (LSP)** on a trusted source
folder and assign the folder to the agent. Cavitate detects supported languages
from source files and project markers. It exposes definitions, references and
file symbols when a matching server is available on the Cavitate host. Source
positions use 1-based lines and UTF-16 columns.

| Source | Host command |
| --- | --- |
| Go | `gopls` |
| PHP | `intelephense` |
| JavaScript, TypeScript, JSX and TSX (including React and React Native) | `typescript-language-server` and a compatible TypeScript SDK with `tsserver.js` |
| Rust | `rust-analyzer` |
| Python | `jedi-language-server` |

Install the servers separately and put them on Cavitate's `PATH`. The
TypeScript SDK can be discovered from `tsserver` on that path or specified as
an absolute `tsserver.js` path through `CAVITATE_LSP_TSSERVER`. Use a trusted
host SDK, for example TypeScript 5.9, alongside the language server.

Each query starts a short-lived server, so large workspaces may take longer
to index. Cavitate returns only locations within the selected folder. The
server process runs with the Cavitate service account's permissions, so
enable LSP only for trusted source folders.
