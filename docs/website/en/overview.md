# Cavitate

[Documentation](README.md) | [Русский](../ru/overview.md)

Cavitate groups agents and MCP servers into projects. A single executable serves the web interface and stores data next to the binary by default.

## First project

1. [Start Cavitate](installation.md) and create a project. Cavitate creates its Main Agent automatically.
2. Add a model connection under **Connections**, then select the model in the agent settings. Start a chat and verify the response.
3. Assign resources to each agent. Folders, MCP, CLI, Skills and knowledge collections are configured per agent.
4. Add subagents or use [Agent Builder and Agent Store](agent-packs.md). See [configuration](configuration.md) for workflows, schedules, Telegram and image generation.
5. Copy the project MCP URL for external clients. [HTTP agent calls](api.md) use separate routes.

## Platforms

The build script targets macOS, Linux and Windows on amd64 and arm64.

## Documentation

- [Installation and configuration](./installation.md)
- [Open-source license](./license.md)
- [Projects, MCP servers, Marketplace, and prompts](./projects-marketplace-prompts.md)
- [Knowledge bases, logging, and integrations](./knowledge-integrations.md)
- [API overview](./api.md)
- [Run Cavitate safely in production](./production-security.md)
- [Troubleshooting](./troubleshooting.md)
- [Connect a Cavitate project to ChatGPT](./chatgpt.md)

## Default addresses

| Surface | Default address |
| --- | --- |
| Administration interface | `http://127.0.0.1:39181/` |
| Project MCP endpoint | `http://127.0.0.1:39182/mcp/<project-token>` |

Both addresses default to loopback. Configure [administrator sign-in](access.md) and [MCP network access](network-access.md) separately. Each connected system must enforce its own permissions.
