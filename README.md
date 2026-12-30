# Cavitate

[Русский](README-ru.md) · [Documentation](docs/website/en/README.md)

**Cavitate is a self-hosted workspace for building and running teams of AI agents.** It runs on your computer or server as a single Go executable with a built-in web interface.

Ask the main agent what might break if you change a function. It can send one subagent to find call sites and another to check the proposed change against the documentation, then bring their findings together in one answer.

## What you can do

- **Build a team.** Give each agent its own model, instructions, personality (SOUL.md), Skills and private memory. Keep decisions and progress updates in [shared team memory](docs/website/en/agent-packs.md).
- **Give agents access to code and knowledge.** Choose folders, document collections and allowed CLI commands. With a language server installed, agents can use LSP to find symbol definitions and references.
- **Automate tasks.** Run agents from chat, on a schedule or via the API, including the OpenAI-compatible `/v1/chat/completions` endpoint. Build multi-step workflows and review run history.
- **Connect tools through MCP.** The gateway gives external clients one project URL for local stdio servers and remote HTTP servers. Choose which tools each agent can use.

Cavitate uses SQLite by default and supports PostgreSQL for operational storage. Running Skill scripts requires Docker.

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
