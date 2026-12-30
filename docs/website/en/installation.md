# Install and configure Cavitate

[Documentation](README.md) | [Русский](../ru/installation.md)

This guide covers a standard on-premises installation of Cavitate.

## Prerequisites

- A supported macOS, Linux, or Windows server
- Permission to run the application and open the selected TCP ports
- For optional SSO: an OIDC application registered with your identity provider
- For optional knowledge-base integration: a reachable RagBox instance

## 1. Prepare the executable

To build the current source, install the [build tools](development.md) and run `./build-release.sh host` at the repository root. A prebuilt binary runs without Go or Node.js.

Choose the file for your OS and architecture from `release/` (amd64 for Intel/AMD or arm64 for ARM). [Verify SHA-256](release-verification.md) against the manifest from that build. Copy the binary into a dedicated writable directory and rename it to `Cavitate` or `Cavitate.exe`.

## 2. Open-source license

Cavitate uses Apache-2.0. No activation is required.

## 3. First launch on a personal computer

Run `./Cavitate` (PowerShell: `.\Cavitate.exe`) in the installation directory. Open the [web interface](http://127.0.0.1:39181/) on that computer. The default setup requires no account in advance.

To sign in with a password, open **Settings → Users**, create an administrator and select **Require sign-in to Cavitate**. [Manage users and recover passwords](access.md).

## 4. First launch on a server

Before granting access, create an administrator and enforce sign-in. Enter the password twice at the terminal prompts.

```bash
./Cavitate admin add --email admin@example.com --name Admin
CAVITATE_REQUIRE_LOGIN=1 ./Cavitate
```

```powershell
.\Cavitate.exe admin add --email admin@example.com --name Admin
$env:CAVITATE_REQUIRE_LOGIN = "1"
.\Cavitate.exe
```

For persistent deployments set the variable in the service environment. Keep the admin port private. See [production security](production-security.md).

## Listener configuration

Cavitate uses these defaults:

| Setting | Default | Purpose |
| --- | --- | --- |
| Admin host | `127.0.0.1` | Web administration UI and Admin API |
| Admin port | `39181` | Web administration UI and Admin API |
| MCP host | `127.0.0.1` | Project MCP listener |
| MCP port | `39182` | Project MCP listener |

For direct remote MCP access, explicitly override them using environment variables:

```bash
MCPBOX_HOST=127.0.0.1 \
MCPBOX_PORT=39181 \
MCPBOX_MCP_HOST=0.0.0.0 \
MCPBOX_MCP_PORT=39182 \
./Cavitate
```

The same values may also be passed as command-line flags:

```bash
./Cavitate \
  --host 127.0.0.1 --port 39181 \
  --mcp-host 0.0.0.0 --mcp-port 39182
```

The project MCP URL has the following form:

```text
http://<server>:<mcp-port>/mcp/<project-token>
```

Retrieve the project token from the Cavitate administration interface. In production, publish the endpoint through HTTPS and restrict network access as required by your security policy.

## Bootstrap token

You may configure an emergency/bootstrap token for the administration interface with `MCPBOX_PRO_BOOTSTRAP_TOKEN`:

```bash
MCPBOX_PRO_BOOTSTRAP_TOKEN='replace-with-a-long-random-secret' ./Cavitate
```

Use a long, unique secret and protect it as a credential. Prefer named local users or SSO for daily administration.

## Optional: OIDC single sign-on

Cavitate enables generic OIDC SSO when the following variables are set:

```bash
MCPBOX_PRO_OIDC_ISSUER_URL=https://id.example.com \
MCPBOX_PRO_OIDC_CLIENT_ID=your-client-id \
MCPBOX_PRO_OIDC_CLIENT_SECRET=your-client-secret \
MCPBOX_PRO_OIDC_REDIRECT_URL=https://mcpbox.example.com/api/pro/sso/callback \
./Cavitate
```

Optional settings:

- `MCPBOX_PRO_OIDC_PROVIDER_NAME`
- `MCPBOX_PRO_OIDC_SCOPES`
- `MCPBOX_PRO_OIDC_ALLOWED_HD`
- `MCPBOX_PRO_OIDC_DEFAULT_ROLE`
- `MCPBOX_PRO_OIDC_SESSION_DAYS`
- `MCPBOX_PRO_OIDC_AUTO_CREATE_USERS`

Register the redirect URL exactly as shown in your identity provider. For a local installation, the callback is normally `http://127.0.0.1:39181/api/pro/sso/callback`.

## Optional integrations

Configure integrations from the Administration interface after signing in.

- **RagBox** provides knowledge-base ingestion, vector connections, and retrieval. Cavitate checks the configured RagBox connection before treating it as active.

Keep service credentials separate and grant only the permissions each integration needs.

## Updating Cavitate

1. Stop Cavitate.
2. Make a [consistent backup](operations.md), including hidden files and `projects/`.
3. Replace the executable with the new version.
4. Start Cavitate and verify that the administration interface and required project endpoints work.

If the new release changes your deployment topology, update firewall rules, reverse-proxy configuration, and OIDC redirect URLs accordingly.

## Troubleshooting

| Symptom | What to check |
| --- | --- |
| The UI is unavailable | Confirm that the process is running and that `MCPBOX_HOST` / `MCPBOX_PORT` are correct. |
| Cannot sign in | Confirm the local admin credentials, or verify the OIDC variables and redirect URL. |
| MCP clients cannot connect | Check the MCP host/port, firewall, reverse proxy, project token, and project bearer/OAuth credentials. |

Defaults above describe current source. Published v1.3.0 uses the earlier MCP bind `0.0.0.0`; explicitly set `--mcp-host 127.0.0.1` until updating. Enable direct remote access with `--mcp-host 0.0.0.0` or `MCPBOX_MCP_HOST=0.0.0.0`. [Network access and project isolation](network-access.md).
