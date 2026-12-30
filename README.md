# Cavitate

[Русский](README-ru.md) · [Documentation](docs/website/en/README.md)

Cavitate is a self-hosted workspace for AI agents and MCP integrations. It runs as a single Go executable with a built-in web interface. Each project has its own agents and a single MCP endpoint for external clients.

## What you can do

- **Configure agents.** Each project starts with a Main Agent. Add subagents and choose their models, instructions, Skills, tools and knowledge collections.
- **Chat and automate.** Use the built-in chat, call agents over HTTP or through the OpenAI-compatible `/v1/chat/completions` endpoint, and run workflows from the project interface. Review execution history in Cavitate.
- **Connect MCP clients.** Group local stdio servers and remote HTTP servers under one project URL. Cavitate routes tool calls, resource reads and prompt requests to their source.
- **Control tool access.** Assign MCP tools and approved CLI operations to agents. Configure working-directory rules and attach Skills and searchable local documents. Docker is required for Skill script execution.
- **Manage access and storage.** Use project credentials for MCP and separate administrator access for the web interface and management API. SQLite is the default, with optional PostgreSQL for operational storage.

## Run from source

Requires Go 1.26.9 or newer and Node.js with npm. From the repository root:

```bash
npm --prefix html ci
npm --prefix html run build
GOWORK=off go build -o Cavitate .
./Cavitate
```

On Windows, build with `$env:GOWORK = "off"` in PowerShell, use `go build -o Cavitate.exe .`, then run `.\Cavitate.exe`.

1. Open the [web interface](http://127.0.0.1:39181/) and create a project.
2. Open its Main Agent, select a model, and configure the resources it can use.
3. Start a chat. To connect an external MCP client, add servers to the project and copy its MCP URL from the interface.

| Listener | Default address |
| --- | --- |
| Web interface and management API | `http://127.0.0.1:39181/` |
| Project MCP | `http://127.0.0.1:39182/mcp/<project-token>` |

Direct local access is passwordless by default. In **Settings → Users**, create an administrator and select **Require sign-in to Cavitate**. On a server, set `CAVITATE_REQUIRE_LOGIN=1` in the service environment.

[Sign-in and password recovery](docs/website/en/access.md) · [Installation](docs/website/en/installation.md) · [Production security](docs/website/en/production-security.md)

To package a binary, run `./build-release.sh host`. The script installs frontend dependencies from the lockfile and embeds the compiled UI. Use `./build-release.sh all` for macOS, Linux and Windows on amd64 and arm64. The script writes binaries and `SHA256SUMS` to `release/`. [Verify a release](docs/website/en/release-verification.md).

## Data and upgrades

By default, Cavitate stores data next to the executable, including `mcpbox.db`, `package_store/`, `knowledge_base/`, `skill_store/`, `.cavitate-model-key`, `projects/`, and `.mcpboxpro/`. Run the executable from a persistent, writable installation directory. Stop Cavitate before backing up its data, and back up the database, the entire `projects/` folder and the Skill store together. Project/agent settings, Prompt, Soul, memory and large conversation/workflow payloads are file-backed; the first upgraded start migrates existing data with a database snapshot in `backups/project-files/`.

Existing installations retain the historical storage names and API identifiers such as `/api/pro/*`, `pro:*` and `MCPBOX_PRO_*`. See [backup and recovery](docs/website/en/operations.md), [compatibility and migration](docs/MERGE.md), and [PolicyBox migration](docs/website/en/policybox-migration.md).

## Documentation and support

- [Configuration](docs/website/en/configuration.md) and [network access](docs/website/en/network-access.md)
- [Projects and MCP connections](docs/website/en/projects-marketplace-prompts.md) and [ChatGPT setup](docs/website/en/chatgpt.md)
- [Skills](docs/SKILLS.md), [CLI](docs/website/en/cli.md), and [knowledge bases](docs/website/en/knowledge-integrations.md)
- [HTTP API](docs/website/en/api.md) and [developer guide](DEVELOPER.md)
- [GitHub Issues](https://github.com/ArturSaleev/cavitate/issues), [contributing](CONTRIBUTING.md), and [private security reports](SECURITY.md)

[Apache License 2.0](LICENSE).
