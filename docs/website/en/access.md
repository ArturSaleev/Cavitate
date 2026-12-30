# Sign-in and user management

[Contents](README.md) · [Русский](../ru/access.md) · [API](api.md)

## Choose an access mode

| Environment | Recommended setup |
| --- | --- |
| Personal computer | Open http://127.0.0.1:39181/ directly. By default the browser receives a temporary administrator credential without a password. |
| Shared computer | Create an administrator and require sign-in. Until then any local user can manage Cavitate. |
| Service, SSH tunnel or reverse proxy | Before granting access, create an administrator, set `CAVITATE_REQUIRE_LOGIN=1` in the service environment and restart it. Tunnelled traffic may appear local. |
| Admin listener bound to a network address | Sign-in is mandatory. Restrict administration to a private network. |

This setting controls the Cavitate interface. [MCP clients](network-access.md) use separate project credentials. Changing the MCP listener does not change administrator sign-in.

## Enable and verify sign-in

1. Open **Settings → Users**. On narrow screens, choose Users from the settings section selector.
2. If you do not have an active local administrator with a known password, create a user. Enter a name, email and password of at least 8 characters. New accounts receive full administrator privileges automatically.
3. Select **Require sign-in to Cavitate**. The page reloads. Sign in with the email and password.
4. Open the same URL in a private window. Expect a sign-in form. Your usual window may have a saved session.

The setting persists in SQLite and immediately invalidates the temporary local credential. Existing named sessions and API tokens remain valid. To restore passwordless access, sign in as an administrator directly on this computer, clear the checkbox and confirm. Accounts are retained.

## Manage accounts

Use the same section to change a local password, disable or enable an account, or delete it. Changing a password ends that user's existing sessions. When sign-in is mandatory, the last active local administrator with a password cannot be disabled or deleted. To replace that account, add a second administrator and test sign-in first.

Existing roles are preserved. OIDC accounts follow SSO settings. The internal automatic access account is hidden. Protected bootstrap accounts cannot be disabled or deleted.

## Create an administrator or recover a password

Use the executable **in the installation directory you intend to manage**. Data lives next to the executable. A copy in another directory may open a different database.

| Task | macOS and Linux |
| --- | --- |
| Create a new administrator | `./Cavitate admin add --email admin@example.com --name Admin` |
| Change an existing local user's password | `./Cavitate admin passwd --email admin@example.com` |

In PowerShell replace `./Cavitate` with `.\Cavitate.exe`. Enter the password twice at the hidden terminal prompts. Non-interactive use requires `--password`. Keep passwords out of shell history and logs.

`add` rejects duplicate local emails. `passwd` requires an existing account, preserves its name and roles, and leaves disabled accounts disabled. The legacy `admin create` command creates or updates an administrator by email, including the name, role and bootstrap flag. Use `passwd` for routine password resets.

## Troubleshooting

- **Checkbox unavailable.** Check the admin address and service environment. A network bind, forced login or proxied request can prevent changing the setting.
- **Enabling sign-in fails.** At least one active local administrator must have a password. SSO alone is insufficient.
- **Forgotten password or locked account.** Use `passwd`. For a disabled account, use `add` with another email, sign in and enable the original account.
- **Missing tab or unknown command.** Check the running binary. For source builds, [rebuild the interface and binary](development.md).
