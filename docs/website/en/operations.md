# Backup, upgrade and recovery

[Documentation](README.md) | [Русский](../ru/operations.md)

## Persistent installation

Keep a built `Cavitate` executable in a dedicated writable directory. Run it as a dedicated OS account and retain its environment in your service manager. Configure restart behavior and logs there. The repository does not provide a universal systemd, launchd, Windows service or Docker Compose installation.

Current source defaults both listeners to localhost. Published v1.3.0 binaries still bind MCP to all IPv4 interfaces unless explicitly configured. For remote administration, an SSH tunnel can keep the admin port private:

Before using a tunnel, [create an administrator](access.md), set `CAVITATE_REQUIRE_LOGIN=1` in the service environment, restart Cavitate and verify sign-in in a private window.

```bash
ssh -N -L 39181:127.0.0.1:39181 user@server
```

Open `http://127.0.0.1:39181/` locally. For externally reachable MCP endpoints, use HTTPS through your reverse proxy and configure project authentication. See [production security](production-security.md).

## Consistent backup

1. Record the executable version, listener settings, integration configuration and external storage locations.
2. Stop Cavitate with your service manager and confirm it has exited. Stop writers before copying SQLite.
3. Copy the whole installation/data directory to protected backup storage, including hidden directories: `mcpbox.db`, any remaining `mcpbox.db-wal` and `mcpbox.db-shm`, `package_store/`, `knowledge_base/`, `skill_store/`, `projects/`, `.cavitate-model-key`, `schedule-reports/`, and `.mcpboxpro/`.
   Include `.cavitate-model-key` if present. It is required to decrypt saved model credentials.
4. Back up source folders outside the installation separately. Retain service environment/secrets and reverse-proxy configuration securely.
5. If PostgreSQL, external log storage or RagBox is used, take matching backups with those services' own tools. Copying SQLite alone does not back up these systems.
6. Restart Cavitate and verify login, projects, server health and knowledge search. Protect and periodically test the backup.

## Upgrading from earlier versions

| Source | Administration | MCP | Administrator sign-in |
| --- | --- | --- | --- |
| Tags v1.4.0 and v1.4.1 | `127.0.0.1:38181` | `127.0.0.1:38182` | Required |
| Current working tree | `127.0.0.1:39181` | `127.0.0.1:39182` | Optional for direct local access by default |

These are defaults. To retain the previous addresses and mandatory login, set `MCPBOX_PORT=38181`, `MCPBOX_MCP_PORT=38182` and `CAVITATE_REQUIRE_LOGIN=1` in the service environment before first launch. Check command-line flags, which take precedence over environment ports. If changing ports, update clients, proxies, tunnels and SSO callbacks.

## Upgrade and migration

Stop the old service, take the backup above, then replace only the executable in the existing installation. Preserve data and environment. Never run two versions against the same SQLite database. Startup performs additive schema migrations; retain a matching old executable and pre-upgrade backup for rollback.

The former MCPBoxPro features are included in Cavitate without activation. Existing accounts and compatibility names remain. Check [sign-in settings](access.md) after upgrading. Having an account alone does not disable automatic access. Old standalone Cavitate deployments using port `38180` must explicitly set `MCPBOX_PORT=38180` if that address must be retained. Two independent databases are not automatically merged.

## Restore and rollback

Stop the service. Restore the matching executable, entire data snapshot, external stores and configuration into a separate test installation first. Keep test listeners private and prevent unintended access to production integrations. Check ownership and permissions. Start only one process per data directory.

Verify login, project count/settings, one local server, one remote server if used, a client MCP tool call, and a representative knowledge search. Check storage runtime/shadow status and errors. Rebuildable indexes do not replace original documents: transient uploads may no longer have a retained original.

For rollback after an unsuccessful upgrade, stop the new executable and restore the previous binary together with its matching pre-upgrade data and external state. Replacing only the executable does not reverse database changes.

## Diagnose before changing data

`GET /healthz` confirms HTTP service health, not the health of every integration. Use Logs/Analytics and individual server checks. A `401` usually needs the correct credential; `403` needs the required scope or project authorization. A paused project, disabled server, missing executable or unavailable dependency needs its own fix. See [troubleshooting](troubleshooting.md).


Project and agent payloads are file-backed. Always include `projects/` in a consistent backup; SQLite alone contains only the selected revision references. The initial migration keeps a database snapshot in `backups/project-files/`. Restore that snapshot with the previous binary to roll back the initial migration; see [project files and migration](configuration.md). Old and unreferenced file revisions are retained and are not automatically pruned.

### Per-request usage for book integrations

Direct completions expose the configured model in `X-Cavitate-Model` in addition
to `X-Cavitate-Usage`. Image responses expose host and image-tool usage separately
in `X-Cavitate-Usage-Components`, with `kind`, `model` and numeric `usage` fields.
Repeated SSE representations of one image tool call are deduplicated by its ID.
Unavailable usage is `null`, including on failures or OAuth responses without
image counters. Headers contain no prompts, references or generated image bytes.
These counters support API-equivalent estimates; OAuth usage is not an API bill.

### Scheduled Telegram reports

To opt in, place `schedule-reports/<schedule ID>.json` beside the executable with `{"connection":"<Telegram connection ID for this agent>"}`. Only the current owner with a verified private chat receives reports. After importing a legacy binding, the owner must message the bot once to record the ID. Remove the file to disable reports.

Cavitate requests a decision and proposal in JSON. Incomplete responses, pending background tasks and delivery errors result in a partially completed status. Model failures trigger a short notice without raw error details. Recurring schedules reporting pending work or starting a background task continue once after 35 minutes if that falls on the same local day before the next occurrence. Enable this only for tasks that can resume without repeating side effects. Project exports omit the routing file.

### Telegram member access to CLI

On initial import from `telegram-access.json`, setting `cli_for_members: true` grants the CLI named in `cli` to all authorized private chat members of that bot. A configured `pattern` still restricts eligible messages. Without a pattern, the agent interprets the current message in conversation context. Every regular member message carries the technical grant in this mode. Consider this when admitting users. Cavitate checks membership again before CLI execution. The default remains owner-only with a required pattern. Scheduled report recipients are unchanged. Existing connections use the imported rule in `telegram_accesses`.
