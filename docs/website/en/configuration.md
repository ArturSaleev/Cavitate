# Configuration reference

[Documentation](README.md) | [Русский](../ru/configuration.md)

## Listeners and launchers

| Variable | Default | Purpose |
| --- | --- | --- |
| `MCPBOX_HOST` | `127.0.0.1` | Admin UI/API bind address |
| `MCPBOX_PORT` | `39181` | Admin UI/API TCP port |
| `MCPBOX_MCP_HOST` | `127.0.0.1` | MCP bind address (local machine) |
| `MCPBOX_MCP_PORT` | `39182` | MCP TCP port |
| `MCPBOX_PUBLIC_MCP_URL` | unset | Public HTTPS origin for MCP/OAuth; no path |
| `CAVITATE_REQUIRE_LOGIN` | unset | `1` enforces sign-in even for direct local connections. [Manage access](access.md) |
| `MCPBOX_PRO_BOOTSTRAP_TOKEN` | unset | Emergency admin bearer credential |
| `MCPBOX_OLLAMA_MODEL` | unset | Preferred local Ollama model |
| `MCPBOX_LLAMACPP_MODEL` | unset | Local GGUF model path |
| `MCPBOX_LLAMACPP_MODEL_NAME` | unset | Model name override |
| `MCPBOX_LLAMACPP_PORT` | `39200` | llama.cpp listener port |
| `MCPBOX_LLAMACPP_CHAT_TEMPLATE_FILE` | unset | Chat template file |
| `MCPBOX_LLAMACPP_CTX_SIZE` | unset | Passed as context size to llama-server |
| `MCPBOX_LLAMACPP_N_GPU_LAYERS` | unset | Passed as GPU layer count to llama-server |

When switching from the previous defaults, update saved MCP client URLs to port `39182`. Deployments can retain the previous ports by setting `MCPBOX_PORT` and `MCPBOX_MCP_PORT` explicitly.

Listener precedence: command-line flag, environment, edition default. Flags: `--host`, `--port`, `--mcp-host`, `--mcp-port`. Invalid ports are rejected. For a local-only installation:

```bash
MCPBOX_MCP_HOST=127.0.0.1 ./Cavitate
```

Set variables in the service environment or shell. No `.env` loader is configured by the entry point. Child processes need their runtimes and binaries in the service account's PATH. Ollama and llama.cpp are optional external installations.

## Public MCP URL and OAuth

Set `MCPBOX_PUBLIC_MCP_URL=https://mcp.example.com` in the Cavitate process environment and restart the service. Use an HTTPS origin only: no credentials, path, query or fragment. An optional trailing slash is accepted. Invalid values are ignored; without a valid value, Cavitate uses request/proxy-based address detection.

This origin is used for OAuth discovery, protected-resource metadata and the preferred project connection URL (`https://mcp.example.com/mcp/<project-token>`). The UI displays and copies the URL supplied by the backend, even when the admin panel uses another domain or port. This setting does not change listener bind addresses or configure a proxy.

With separate listeners, `/.well-known/` and `/oauth/` are served on the MCP listener (`39182` by default); the admin listener returns 404 for these routes. Forward these paths and `/mcp/` to the MCP listener. OIDC sign-in to the administration panel still uses `/api/pro/sso/callback` on the admin listener. See [ChatGPT connection](chatgpt.md) and [network access](network-access.md).

## OIDC SSO

Configure `MCPBOX_PRO_OIDC_ISSUER_URL`, `MCPBOX_PRO_OIDC_CLIENT_ID`, `MCPBOX_PRO_OIDC_CLIENT_SECRET`, and `MCPBOX_PRO_OIDC_REDIRECT_URL`. The callback path is `/api/pro/sso/callback`; register its exact public URL with your identity provider.

| Optional variable | Default |
| --- | --- |
| `MCPBOX_PRO_OIDC_PROVIDER_NAME` | `OIDC` |
| `MCPBOX_PRO_OIDC_SCOPES` | `openid profile email` (space-separated) |
| `MCPBOX_PRO_OIDC_DEFAULT_ROLE` | `reader` |
| `MCPBOX_PRO_OIDC_SESSION_DAYS` | `30` |
| `MCPBOX_PRO_OIDC_AUTO_CREATE_USERS` | `true` |
| `MCPBOX_PRO_OIDC_ALLOWED_HD` | empty |

The `MCPBOX_RUNTIME_CONTEXT_HMAC_SECRET` setting is no longer used. See [migration](policybox-migration.md).

## Data and integrations

The default `mcpbox.db` is next to the resolved executable, independently of the current working directory. Runtime data includes `package_store/`, `knowledge_base/managed/`, `knowledge_base/indexes/`, and compatibility directory `.mcpboxpro/rag-shadow/` under the data root. Keep the installation writable for its service account.

The Go embedding API accepts `app.Options.StoreDSN`; it is not a documented executable `--db` flag or environment variable. Relative DSNs are resolved beside the executable; absolute and special `:` / `file:` DSNs are preserved. `go run .` uses a temporary executable: build a persistent binary for a persistent installation.

Configure RagBox, PostgreSQL and log backends in Settings. SQLite remains the bootstrap database. Selecting PostgreSQL does not migrate every core table. Inspect storage runtime and shadow status after a change; see [integrations](knowledge-integrations.md).

Compatibility names `MCPBOX_PRO_*`, `/api/pro/*`, `pro:*`, and `.mcpboxpro` remain in the unified application and do not require a paid edition.

Sources: [runtime](../../../app/runtime.go), [entry point](../../../main.go), [SSO](../../../internal/prosso/service.go), [launcher](../../../internal/httpapi/llamacpp.go).

Defaults above describe current source. Published v1.3.0 uses the earlier MCP bind `0.0.0.0`; explicitly set `--mcp-host 127.0.0.1` until updating. Enable direct remote access with `--mcp-host 0.0.0.0` or `MCPBOX_MCP_HOST=0.0.0.0`. [Network access and project isolation](network-access.md).

## Appearance

Use the sun, moon or monitor button at the bottom of the navigation to choose **Light**, **Dark** or **System**. The same control is available on the sign-in screen. System follows the operating system appearance, including changes while Cavitate is open. An explicit Light/Dark choice overrides the system preference. The choice is saved in this browser under `mcpbox-theme` and applies to pages, forms, menus, dialogs and notifications; it does not change server or project settings.

## Local Cavitate access

[Sign-in, users and password recovery](access.md)

At startup, Cavitate prints the UI address in the terminal. Open that address manually.

Direct access from the same computer is passwordless by default. Any local user can open Cavitate as an administrator.

In **Settings → Users**, create an administrator with an email and a password of at least 8 characters, then select **Require sign-in to Cavitate**. The change takes effect immediately and survives restarts. Clear the checkbox there to restore passwordless access. New users created in the UI are administrators. Existing roles are preserved.

Sign-in is mandatory for non-loopback listeners or when `CAVITATE_REQUIRE_LOGIN=1`. Set this variable and restart before exposing the interface through a reverse proxy.

Use the same binary and database. The first command adds an administrator. The second changes an existing user's password and revokes their sessions. Enter the password twice at the hidden terminal prompts.

```bash
./Cavitate admin add --email admin@example.com --name Admin
./Cavitate admin passwd --email admin@example.com
```

## Cavitate chat and model connections

Sign in as an administrator, open **Connections** and add an OpenAI-compatible API base URL, such as `https://api.openai.com/v1` or `http://127.0.0.1:11434/v1`. The server must support `GET /models` and streaming `POST /chat/completions` relative to that URL. Enter a key if the server requires one. In **Chat**, select the connection and model in the composer toolbar. Use **+** to attach PNG, JPEG, WebP, plain-text files, PDF, DOCX, XLSX or PPTX. Images require a model that accepts images. PDF and Office attachments are sent as extracted text. The sidebar groups chats under named agents and nested subagents. Use an agent’s menu to add a subagent. A subagent’s menu also supports renaming and deleting it together with its chats and nested subagents after confirmation. Use a chat’s menu to rename it or delete it together with its history. Each chat remembers its selected connection, model and message history in the project database. Responses support Markdown and code copying. The composer stays at the bottom while the conversation scrolls. Use the message actions to copy or regenerate a response.

API credentials are encrypted in `mcpbox.db`. To restore the connections on another installation, transfer the private `.cavitate-model-key` file from beside the executable separately from the database. Anyone with both files can recover the keys.

In **Connections → OAuth sign-in**, choose **Add account** on a provider card and open the sign-in link. Use the **API connections** tab for OpenAI-compatible endpoints. Cavitate exchanges the callback directly with the provider and stores the credentials encrypted beside the API connections. Temporary callbacks listen on loopback ports `1455` (Codex), `54545` (Claude) and `51121` (Antigravity). If the browser cannot reach it, paste the full redirected URL into the callback field. Select the saved connection in **Chat**. Accounts previously connected in a separate proxy must sign in again in Cavitate.

Qwen, Kimi and xAI use a device code. Qwen sign-in requires an active Plus or Pro subscription at chat.qwen.ai. Open the displayed link, confirm the code and return to Cavitate while it waits for approval.

Antigravity requires `CAVITATE_ANTIGRAVITY_CLIENT_ID` and `CAVITATE_ANTIGRAVITY_CLIENT_SECRET` in the Cavitate process environment and an account with an existing Antigravity project. Register `http://localhost:51121/oauth-callback` with the OAuth client. The native flows follow the provider contracts used by [CLIProxyAPI 8.0.52](https://github.com/router-for-me/CLIProxyAPI/tree/v8.0.52). Model availability depends on the account. Cavitate administrators share the saved connections.

## Cavitate projects and agents

In **Project → Agents**, the graph automatically refreshes each agent’s active or latest run status. The toolbar above the graph shows the selected agent’s active or latest run. Open **History** to inspect REST and image runs. If the server records a REST conversation while you edit the project, Cavitate adds it to the chat list and automatically retries saving your changes. Cavitate remembers the selected agent and chat in the browser. On wider screens, drag the right edge of the agent panel to resize it. The browser remembers the width across projects. The badge on the **History** tab shows the selected agent’s total REST calls and image generations. History lists the latest 20 entries.

**Settings → Agent model → Images** is an optional agent capability, disabled by default. Choose an image connection and model; one save updates text and image settings together. Add Google Gemini (Nano Banana) or OpenAI with an API key directly in the form, or select an existing API-key connection or Codex OAuth. Google connections use `https://generativelanguage.googleapis.com/v1beta/openai`; image requests use Google's native Interactions API. The main tool-capable model receives `generate_image` and can use a different provider for images. References select indices from images attached to the current request. API-key generation needs no host model. Models are selected only from a dropdown: `GET /api/pro/ai/connections/{id}/image-models` loads the selected connection catalog, filters by output modality/capabilities or recognized generation families, and follows Google pagination. Discovery does not confirm account entitlement to generate images. If Codex does not enumerate image models, the UI explicitly labels its integration catalog. Failed or empty catalogs can be refreshed; there is no manual model-ID entry, including for the technical Codex host. Previously saved values absent from the catalog remain visible but cannot be newly selected; editing only the text model does not require replacing them. Codex OAuth selects its technical host from the connection catalog automatically; existing `hostModel` values remain optional advanced overrides. If the automatic choice is incompatible, select an available host from the list. `POST …/images` retains its PNG, accounting headers and run-ID contract; disabled or incomplete configurations return 409. The tool saves PNG files under `projects/<projectID>/generated_images/` and returns an authenticated `GET …/images/{imageID}` URL requiring `pro:admin`. The UI loads it with authorization and displays the image with a download action. Other Markdown image URLs are not fetched. PNG bytes are not sent back to the text model. Run records contain status, model and size without prompts, references or PNG data. Back up generated tool artifacts with `projects/`; project ZIP transfer does not yet include these files.

In **Project → Agents**, choose **Export agent** to download the selected agent’s name, Prompt, and Soul as a version 1 JSON file. **Import agent** creates a new subagent under the selected agent. Configure its model and resource access in the destination project.

In the project creation form, choose **Empty project**, pick a template from the list, or choose **Load a JSON template** to use a file from your computer. Cavitate lists valid JSON files from the `project_templates/` directory beside the running binary. Copy `project_templates/application-review.json` from the source tree to that directory to make the demo appear in the list. Reopen the creation form after adding a file.

Share the JSON file to give someone the same starting point. Version 1 requires `name`, `prompt`, a text-only `skill` and a `workflow` with `exampleInput`. Use the demo file as the reference for node and edge fields. Cavitate creates the Main Agent, attaches the Skill and saves the workflow with the sample input. Select the agent’s API connection and model before running it. The limit is 256 KiB per file.

Create or select a project in Chat. Each project has one Main Agent, created with it. Existing projects receive their Main Agent when the additive migration runs. Select an agent to open **Project** and **Settings**, or select one of its chats to open the conversation.

To delete a project, open **Settings** on its Main Agent and choose **Delete project** at the bottom of the side panel. The confirmation names the project. Deleting it removes its agents, chats, workflows and run history.

**Project** shows the common agent graph. Create subagents, move nodes and connect agents. Node positions and connections are saved. In **Settings**, choose Prompt, Skill, CLI, MCP or RAG. Each agent has one Prompt field with a Save button. Other resource selections save automatically. Configure resources directly for the selected agent: select Skills and CLI from their libraries, set agent CLI working folders, add and edit MCP servers or attach an installed package from the shared Installed tab, or use the shared knowledge base panel to attach or create Bleve collections, index source folders, and upload and search documents. The separate project-resource connection step is no longer required. Legacy project resources are adopted by Main Agent once; existing data and MCP URLs are retained. Subagents have independent selections and CLI folders. Shared libraries remain installation-wide. RAG uses local Bleve. The saved prompt, selected Skill instructions and retrieved Bleve passages are included in the model context. Agents can automatically call their assigned CLI and MCP tools from chat, REST and workflows when the selected model supports tool calling. CLI uses the agent’s working-folder policy and the registry’s exact operation and argument allowlist. MCP tools must be enabled, and local STDIO servers must be running. Tool outputs go back to the model before Cavitate sends the final answer. Three consecutive failures for the same tool and arguments block the next retry. If the model attempts a blocked retry, three rounds repeat the same results, or the time or context budget runs out, Cavitate stops tool execution and asks for a summary of the available results. The run history shows the reason.

In **Settings → Soul (SOUL.md)**, describe an agent’s personality, communication style, and principles in Markdown. Write it in the editor or load a UTF-8 Markdown file up to 16 KiB, then click **Save**. Use **Download SOUL.md** to export the editor contents. The saved text is included alongside the agent’s Prompt in chats, REST calls, and workflows.

Useful facts and preferences are saved automatically through the model’s `save_agent_memory` tool, regardless of source: UI chat, REST, Telegram, schedules, workflows or delegated tasks. This requires a model with tool calling; the model selects which established facts to save, so saving is not guaranteed for every message. Open **Settings → Memory** to inspect, edit or delete entries. Enable **Review automatic memories before saving** to use proposals instead; pending proposals are excluded from context until approved. `Remember: Report language | Write reports in English` saves directly from any text channel, including workflow mode, without calling the model. Reusing a topic updates it. Memory belongs to one agent and is shared across its conversations and channels, not across other agents. Memory text is stored in `projects/<project-id>/agents/<agent-id>/memory/`; `agent_memories` in SQLite keeps the ownership, topic/status index and selected file reference. Project ZIP export/import includes saved and pending memories. The separate agent JSON export contains only name, Prompt and Soul and does not include memory. Memory files are readable JSON, not encrypted separately. Up to 32 entries of 1 KiB each can be stored; only entries fitting the context budget are included. A full memory returns an error rather than silently deleting facts. Previous conversations are not automatically processed retroactively.

A model with tool calling can delegate up to three tasks per request to direct subagents with a saved API connection and model. This works in chat, REST and workflow agent calls. The subagent uses its own prompt, Skills, Bleve and assigned MCP and CLI tools. It returns the result to the calling agent without creating a chat or delegating further. **Delegation history** shows the latest 20 tasks, results and errors for the calling agent.

In the agent’s **Skill** settings, choose **Create custom skill**, enter a name and instructions, and click **Save and attach**. Cavitate saves the text as a `SKILL.md` package in the shared library and attaches it to the selected agent.

Choose the connection and model for REST under **Settings → Agent model**. The right panel shows model request and chat counts. Send `POST /api/pro/ai/projects/{projectID}/agents/{agentID}/completions` with `messages` and optional `stream` and `session_id`. Alternatively, send the same body to `POST /v1/chat/completions` with `model: "cavitate/<projectID>/<agentID>"`. Both endpoints require a Cavitate Bearer token with `pro:admin`. Use `stream: true` for SSE or omit it (or set it to `false`) for a JSON completion.

A new agent can have a human-readable API identifier. Cavitate suggests one for names that use Latin letters and digits. Change it with **Edit agent**. The identifier is unique within its project and is used in the completion URL and the `cavitate/<projectID>/<identifier>` model name. An empty identifier uses the original ID. Chats, sessions, and workflows keep their internal agent references.

Open **Execution details** beneath a chat reply or an agent step in a workflow run to see its status, elapsed time, tool calls and delegated runs. The trace stores outcome summaries, such as exit codes and result counts, and omits raw tool arguments and outputs. REST completions expose the run ID in the `X-Cavitate-Run-ID` header and the `run_id` field in JSON and SSE chunks. Read the trace with `GET /api/pro/ai/projects/{projectID}/runs/{runID}` using a token with `pro:admin`.

Enable **REST API** in the settings side panel to archive incoming messages and the full reply as a new chat under the selected agent when a call ends. This also stores partial replies and request errors. Refresh the project to load the new chats. Recording is on by default for every agent. Clear the checkbox to stop recording. Message content is stored in project files; SQLite indexes its owner, version and active revision.

Under **History**, see the latest 20 text REST calls for the selected agent. Select **Refresh** to reload the list, and expand a run to inspect its status, duration, and tool steps. Expand the REST call to see saved input, reply, and any request error.

Send only new messages when reusing a `session_id`. Cavitate saves successful turns in that agent’s API session. Omit `session_id` for a standalone request, or use a new ID for a separate conversation. API sessions are separate from the chats in the sidebar. Send turns for the same session in sequence. If concurrent writes conflict, retry the message. The earlier chat-specific endpoint `/api/pro/ai/projects/{projectID}/agents/{agentID}/chats/{chatID}/completions` still uses the chat’s saved model and streams the supplied history.

**Settings → Execution mode** selects **Normal agent** (the default for existing agents) or **Workflow**. Save a workflow under **Project → Workflows**, then select it in the agent settings. Chat, REST API and scheduled text requests execute that graph on the server and return its final result. The workflow input contains `message` (the latest user text) and `messages` (the supplied conversation, including API session history). Input is limited to 64 KiB. A missing, deleted or invalid workflow returns an error without falling back to a normal model call. Each agent step uses its own Prompt, Soul, Skills, memory, assigned resources and API model; its execution mode is bypassed within the step to prevent recursive workflow execution. Model-driven delegation is disabled within workflow steps. The caller’s execution details include links to agent-step runs; full workflow outputs remain in the workflow run history. Image generation and manual workflow runs remain separate actions.

**Project → Workflows** opens the selected agent’s workflow editor. Save a graph with a manual start, agent calls, conditions and results. Agent steps use the owner by default. You can also select one of its descendants. Each target uses the connection and model configured under **Agent model**. Steps pass JSON values forward. A field path such as `review.priority` can select the input for an agent or the final result. Conditions compare a field with a JSON value and follow the Yes or No output. Ask the model to return plain JSON when a later step reads fields from its reply.

Run a saved workflow with a JSON input and inspect the run history for inputs, step outputs, branch decisions and errors. Runs are separate from chat history. This version supports manual starts and graphs without cycles.

Agent structure, settings and conversation history are saved in project files, with versions and ownership indexed in SQLite. To transfer old browser chats, select an unused project and click **Import browser chats**. The browser backup is retained. New writes use revisions; a conflict asks you to reload rather than overwrite another window's changes. If a save fails, a recovery copy is retained in that browser.

The additive migration creates `agent_workspaces` and `agent_conversations`; it preserves existing Cavitate tables and MCP URLs. Before rolling back a build, back up the database and the matching projects folder together so agent data can be restored.

## Workflow plugins

Open **Plugins** in the main navigation and install Telegram or HTTP
from the local catalog. Open **Agent → Settings → Plugins** and create
a connection from an installed plugin. Each agent has its own connections.
**Save for reuse** creates a shared preset available to administrators.
Applying a preset creates an independent copy. Preset settings and secrets
are encrypted.

For Telegram, enter the bot token and a random 32–256 character secret
using ASCII letters, digits, underscores, and hyphens. Select the same
connection in the start and send nodes. Set the agent's field path to
`text` to pass only the message text. Save the workflow and register the
start node's path as a public HTTPS webhook with Telegram Bot API
`setWebhook`, using the same `secret_token` and `allowed_updates: ["message"]`.
Each bot has one webhook.

For a custom HTTP handler, enter its URL in an HTTP connection and choose
it in a plugin action node. Cavitate sends a POST with `input` (workflow
input) and `value` (previous output). The handler returns a successful
HTTP status and JSON of up to 64 KiB. The JSON becomes the next node's input.

## Exporting and importing a project

The agent workspace header shows the current agent on the left, a project dropdown
in the center, and icon buttons for adding, exporting and importing projects on
the right. Hover or focus an icon to see its tooltip.

The add button opens a dialog with the project name, template selection and JSON
upload. Successful creation closes the dialog and selects the new project; errors
are displayed inside the dialog.

Use **Export project** / **Import project** beside the project selector in the
agent workspace. The ZIP archive creates a new independent project when imported;
existing projects and shared resources are not overwritten. Both operations require
`pro:admin`.

Version 2 ZIP archives omit `projects.id` and `project_id`. The destination database assigns the project ID and numeric resource IDs on each import. Version 1 archives are also accepted. Their original project ID is ignored.

The versioned archive includes project settings and prompt profiles, every agent
and its model selections (including image settings), chats and API sessions,
Prompt/Soul, memory, workflows and their history, schedules, execution history and
usage, MCP configurations, CLI definitions and bindings, complete Skill packages
and job files, installed integration packages, assigned folders and their files,
and local knowledge collections with a consistent Bleve index snapshot. RagBox
binding settings are included when present; remote RagBox data and globally
configured services remain in their owning service. Model names and connection
settings are portable; model weights, host executables and Docker images must be
available separately on the destination host.

OAuth access/refresh tokens, project access tokens, API keys, client secrets,
passwords and authorization headers are removed from structured connection
settings. Project URLs and named client credentials receive fresh tokens. Reconnect
OAuth and enter credentials after importing. Workflow plugin settings are
re-encrypted using the destination installation's key. Cavitate's database and
credential stores are excluded from copied directories. User file contents and
free-form chat/prompt text are copied as stored; do not place credentials there
if the archive will be shared.

Files are restored under `project_imports/`, with new resource IDs and rewritten
configuration paths; Skills and Skill jobs use their normal managed directories.
The archive and expanded files are limited to 256 MiB and 20,000 files. Missing
resource directories, symbolic links and special files cause export to fail
explicitly. Invalid paths, duplicate ZIP entries and unsupported archive versions
are rejected. Failed imports roll back database changes and remove imported files.
Schedules retain their enabled state and can run after import.

API: `GET /api/pro/ai/projects/{projectID}/export` downloads the ZIP;
`POST /api/pro/ai/projects/import` accepts its binary body as `application/zip`
and returns the new `project_id`.

### Agent settings side panel

In **Settings**, execution mode, REST API and usage appear in a right side panel
with independent scrolling on wide screens. On narrow screens the panel follows
the main form. The separate “Usage and API” tab has been removed.

The **REST API** checkbox still controls recording REST calls as chats; it does
not disable the REST endpoint. When checked, the **REST API settings** icon opens
a dialog containing the API identifier, endpoints and
the curl example. **Delegation history** opens in a separate dialog. Usage shows
only **Model requests** and **Chats**, without the last request time. The Main Agent
also retains project deletion here, with its existing confirmation.

The panel icon above settings on the right hides or shows the side panel;
the main form expands into the available space.

Panel visibility is saved in this browser’s localStorage and restored after
reloading the page, including when switching projects.

Agent settings sections appear as vertical icon tabs on the left, with tooltips.
The active section is highlighted and its name appears above the form. The
knowledge section is named “Knowledge Base”. Use the up/down arrow keys to move
between tabs.

Expand the agent graph or workflow graph editor using the expand icon on the
right above the graph. The same button restores the normal size; Escape also
exits the expanded view. Unsaved edits and graph state are retained.

Graph controls, edge labels and the React Flow attribution use the current
application theme colors in both graph editors.

### Automatic Telegram connection

In the agent plugin settings, select Telegram and enter the connection name and
bot token. Cavitate generates the webhook secret and encrypts it with the token.
It automatically calls Telegram `setWebhook` and displays the registration status.
**Retry registration** reuses the saved token and secret; existing connections
with manually configured secrets are supported too.

Incoming messages require a public HTTPS address reachable by Telegram. Open the
UI at that address or set, for example,
`CAVITATE_PUBLIC_URL=https://cavitate.example.com` on the server. This is the
application HTTP API address, not the separate MCP listener. Behind a local or
private reverse proxy, `X-Forwarded-Proto` and `X-Forwarded-Host` are used; the proxy
must overwrite these headers itself. The URL must have no path prefix, query or
credentials. Telegram webhook ports 443, 80, 88 and 8443 are supported, always
using HTTPS.

On localhost the connection is saved with a status requiring public HTTPS; no
unreachable webhook is registered. Telegram registration failures also leave the
connection saved. Correct the token or public address and retry. Raw provider
errors and bot tokens are never returned in API responses.

After connection, messages go to the owning agent. Normal mode requires no workflow;
workflow mode executes the workflow selected in the agent settings. Replies return
to the original Telegram conversation automatically. Legacy workflow webhook URLs
and `CAVITATE_TELEGRAM_*` variables remain compatible with explicit workflow execution.
Deleting a connection stops local processing without calling `deleteWebhook`.
After import, re-enter the token and register the webhook again.

### Project Telegram access through Tailscale Funnel

**Agent Settings → Plugins** contains **Telegram · Tailscale Funnel**, shared by
the current project. **Check Tailscale** reads CLI status without changing its
configuration. **Enable Funnel** creates a separate project path on this computer's
`.ts.net` hostname using HTTPS port **8443**, then registers saved Telegram bot
webhooks for the project. Bot users do not need Tailscale. On the Cavitate host,
Tailscale must be installed, running and signed in, with Funnel/HTTPS allowed by
the account. Without Tailscale, other Cavitate features keep working. Cavitate does
not install Tailscale, sign in or elevate privileges automatically.

Each project path targets a dedicated loopback listener exposing only that
project's Telegram webhook POST endpoint. It does not serve the admin API, UI or
other projects, and Telegram secrets are still verified. Foreign Serve/Funnel
routes on port 8443 cause a conflict instead of being published or overwritten.
No global `tailscale funnel reset` is used. Route installation is verified rather
than inferred solely from the command exit status.

**Restore when Cavitate starts** is saved in local SQLite. Startup and a 30-second
background cycle restore enabled routes with this option. Normal shutdown removes
public routes while preserving the autostart preference. After a crash, a stale
Tailscale route can remain until the next start rebinds it. The computer and
Tailscale must be running to receive messages. Without autostart, enable the saved
Funnel manually after restarting the application.

**Disable Funnel** first denies requests locally, then removes only the project's
route. If Tailscale is unavailable, cleanup is retried by the background cycle.
Deleting a project immediately makes its receiver reject requests; the next cycle
cleans up its route. Publication and autostart are installation settings and are
excluded from project exports. `CAVITATE_PUBLIC_URL` remains an alternative for
hosts with their own public HTTPS address.

Admin routes: `GET` and `PUT /api/pro/ai/projects/{projectID}/telegram-funnel`, both
requiring `pro:admin`. PUT accepts boolean `enabled` and `autoStart` fields. Automated
tests use a fake CLI and never change the host's actual Tailscale configuration.

### Telegram delivery diagnostics

A Telegram connection's **Diagnostics and log** button shows the latest 30 incoming
requests, the execution mode and whether the model or selected workflow is ready. The latest 100
requests per connection are retained locally. Stages distinguish receipt, secret
rejection, missing workflows, execution, failures and sent replies. Entries store
timestamps, stage, HTTP status and run IDs; no message texts, chat/user IDs, tokens
or headers. Existing workflow history retains its previous behavior.

**Refresh log** only reads local entries. **Check Telegram** calls `getMe` and
`getWebhookInfo`, showing the bot username, webhook match, pending update count and
last delivery error category. It does not change webhooks or send messages. Foreign
webhook URLs and raw Telegram errors are never returned. If the log is empty, send
a new `/start` after updating the application; earlier deliveries cannot be recovered.

`GET /api/pro/ai/projects/{projectID}/agents/{agentID}/plugins/{connectionID}/telegram-diagnostics`
requires `pro:admin`; `check=1` enables the remote Telegram check.

### One agent for chat, Telegram and HTTP

Chat, Telegram and REST API share agent execution and assigned resources. Chat
replies return to chat, HTTP replies use the same HTTP JSON/SSE response, and
Telegram replies return to the originating Telegram conversation automatically.
Normal mode needs no workflow. Telegram and HTTP use the agent's saved API
connection/model; browser chats retain their own model selection. Workflow mode
runs the agent's selected workflow for every channel.

Workflow input contains `message`, its compatible alias `text`, `messages` history
and `source` (`chat`, `telegram`, `http`, or `schedule`). A simple reply workflow is
“Incoming message → Call agent → Result”. For agent-invoked workflows, legacy
`telegram.send` nodes pass through their current result without another send: the
transport delivers the final result once. Explicit legacy Telegram workflow URLs
retain their original plugin behavior.

Telegram history is isolated per connection/conversation in `agent_api_sessions`
using hashed internal keys; REST clients cannot use this reserved prefix. Telegram
messages do not create a REST chat for every call. `telegram_receipts` stores update
ID deduplication and temporary outbound replies. Send retries reuse the cached
reply without another model call; long replies are split using UTF-16 limits
without breaking characters. The cached reply is cleared after successful sending.
Completed receipts older than 30 days are pruned on new updates. Receipts are
excluded from exports so imports cannot replay outbound messages. A crash between
Telegram accepting a send and its local commit can still duplicate the last chunk.
Diagnostic logs never include message texts or secrets. Telegram runs appear in
the agent run history.

Delete a saved workflow using the trash icon next to Save, including in the
expanded editor. A confirmation dialog explains that the definition and its run
history will be deleted. The action is disabled for unsaved drafts. If the workflow
is selected in agent execution mode, choose another workflow or normal mode after
deleting it.


Create a workflow with the “+” button: enter its name in the dialog and confirm. The saved workflow opens immediately with an initial graph. Action buttons use icons with text tooltips on hover or focus; switch workflows using the dropdown menu.

Nodes with no path from the incoming message are highlighted in red. Connect them to the main graph or remove unused nodes before saving: every node must be reachable from the input.

Telegram runs show execution details without requesting a REST transcript. Past failed runs remain in history after changing the agent execution mode.

The files section shows only folders assigned to the selected agent. Adding a folder immediately assigns it to that agent; no separate access checkbox is needed. “Remove from agent” removes only that assignment, preserving files on disk and other agents’ assignments.

Folder management is available only in the selected agent’s **Settings → Files**. Preserved records without an assignment are available in the collapsed “Saved folders without an agent” section, where they can be restored for the current agent without entering the path again.

**Settings → Skills** shows only Skills selected for the current agent. The “+” button opens a searchable picker of installed Skills. Confirm to apply the selection; cancel leaves assignments unchanged. Detaching a Skill from an agent does not uninstall its package from the shared library.

## Agent teams and code editing

**Settings → Agent model** configures the connection and text model for Telegram,
HTTP, schedules and delegations. Chats keep their own model selection; image
settings are separate. Configuration checks inspect the saved connection, model,
selected workflow and assigned folders locally. They do not call the provider or
verify OAuth credentials or remote model availability. Missing-model errors are
recorded in execution history even before a provider request starts.

Folders have independent permissions for creating files and **editing existing
files**. Editing defaults to off, including existing folders. Enable it in
**Settings → Files**. `files_read_text` returns text and `sha256`;
`files_replace_text` requires `expected_sha256`, the complete replacement text and
`can_edit` permission. Only existing regular UTF-8 files up to 64 KiB are supported;
editing symlinks is rejected. Replacement uses a temporary file and preserves file
permissions. Stale versions are rejected rather than silently overwritten.

The **Delegation history** dialog can start a background task for a direct child
with a configured model. Tasks persist in SQLite and run for up to 30 minutes,
independently of the browser. States include queued, running, completed, failed
and canceled, with saved results and an execution-details link. Cancellation does
not undo file changes already made. Each project can have up to 20 active tasks;
one background worker processes the queue sequentially. Started tasks are marked
interrupted on shutdown/restart and never automatically replayed. Tasks not yet
started remain queued. Imported unfinished tasks are marked interrupted rather
than executed.

Main Agent can use `start_subagent_task`, `get_subagent_task` and
`cancel_subagent_task`. Background tasks start after the current project request
finishes; do not poll in a loop within that request. Check results in the journal
or a later message. The existing `delegate_to_subagent` remains synchronous with
a 90-second limit. Further delegation inside a delegated task is disabled.

Model executions within one project are serialized, including nested calls
within the owning request. This is not a Git lock: other projects, external
editors and separately launched processes do not participate. Hash checks help
detect external changes but cannot replace coordination with those processes.
Independent parallel development still requires separate Git worktrees.

Chat messages show running and canceled states. Regular requests and synchronous delegations depend on the chat connection and may be canceled when it closes. Use a background task to continue independently and retrieve the saved result from delegation history.

Tasks and saved results appear as cards in the caller’s chat and as incoming tasks for the executor, with automatic status updates. They are also available in agent history and the delegation journal. New model-created background tasks retain their originating chat; legacy records without a chat remain visible. Execution details are linked once the task starts. A separate conversation is not created for each task.


### Project files and migration

Cavitate stores large project payloads under `projects/<project-id>/` next to the executable. Agent workspace revisions contain `workspace.json` and `agents/<agent-id>/settings.json`, `PROMPT.md`, and `SOUL.md`. Memory entries, chat histories, API session messages, workflow definitions and run input/output/steps, delegation tasks/results, and schedule prompts are also stored as files. Project description, root path, prompt profiles, project prompt and llama.cpp model paths/names are file-backed. SQLite retains project/agent identities, permissions, security settings, resource links, versions, statuses, scheduling fields and references to the selected revisions. Authentication secrets retain their existing storage/encryption rules.

On the first start after upgrading, Cavitate creates a consistent database snapshot in `backups/project-files/before-*.db`, writes and verifies the payload files, then switches the SQL references in one transaction. Existing project IDs, MCP URLs, agents, conversations and versions are retained. A failed write rolls back the SQL changes; incomplete or unreferenced revisions may remain on disk but are never selected. Missing or malformed active files cause an error rather than a fallback to stale database contents. Unknown workspace JSON fields are preserved.

Application writes create immutable revision paths; SQLite selects the committed revision. Previous revisions are retained, so moving data to files does not impose a disk quota or delete old data. Use the UI for editing; if editing files manually, stop Cavitate, identify the active reference in SQLite and reload the UI after restarting. Do not choose a revision by its modification time. The separate agent JSON export remains limited to name, Prompt and Soul; project ZIP export materializes all selected payloads and import creates independent files in the destination installation. Raw file references are not included in the archive.

For backup, stop Cavitate and copy `mcpbox.db`, the entire `projects/` folder and the existing Skill/package/knowledge stores together. A database file alone is no longer a complete backup. To roll back the initial migration, stop Cavitate, keep a copy of the new data, restore the pre-migration database snapshot and run the previous binary. A later database snapshot containing file references also needs its matching `projects/` data. Do not run an old binary against a migrated database. SQLite may retain reusable pages after migration; this does not mean payloads are still the active source in SQL.

## Selecting Skill scripts

In a Skill execution profile, “Select all” and “Clear all” update the entire allowed script list. The counter shows how many files are selected. Click “Save profile” to apply the permissions.


OpenAI API-key connections at `https://api.openai.com/v1` use the native Responses API for text and tool calls, without model-specific parameters. Other OpenAI-compatible endpoints (including Google) retain Chat Completions; OAuth connections use their existing provider adapters. Switching models does not require changing agent instructions or disabling reasoning.
