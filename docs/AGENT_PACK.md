# Agent Pack v1

[Working 3D Studio archive](../internal/agentpack/examples/agent.cavitate) · [Go types and validation](../internal/agentpack/pack.go)

## Interchange contract

A .cavitate file is a ZIP with exactly one regular entry named manifest.json at the root. Both ZIP and decoded JSON are limited to 2 MiB each. Use UTF-8 without BOM, unique keys and no additional fields. Do not add folders, binaries, scripts, symlinks, absolute paths, credentials, URLs or private data. The importer reads the manifest in memory. It rejects unknown fields, additional files and unsupported format or compatibility values.

Minimal manifest

```json
{
  "Format": 1,
  "Compatibility": "agent-pack-v1",
  "Name": "Design review",
  "Version": "1.0.0",
  "Author": "Example team",
  "Category": "Design",
  "License": "Apache-2.0",
  "Description": "Review a brief",
  "Rules": "Distinguish observations from suggestions.",
  "Agents": [
    {"ID":"main","Name":"Coordinator","Prompt":"Delegate review to critic."},
    {"ID":"critic","Parent":"main","Name":"Critic","Prompt":"Review the brief.","Tools":["MCP Blender"],"Skills":["check"]}
  ],
  "Skills": [
    {"ID":"check","Markdown":"---\nname: check\ndescription: Quality checklist\n---\n\nVerify scale and units."}
  ]
}
```

Create the archive from its directory with `zip -X agent.cavitate manifest.json` using a fresh output name. Format fixes the wire schema. Compatibility names the required Cavitate feature. Version identifies a publisher release and must be a nonempty string. Prefer semantic versions. Author, Category, Description, License and Rules are optional. Rules maps to the project prompt. Installed projects use the existing database and project files. The archive is never a live configuration file.

| Field | Meaning |
|---|---|
| Agents | 1–128. ID uses ASCII letters, digits, hyphen or underscore. Keep it within 123 characters to leave room for the chat suffix. Exactly one agent omits Parent. Others reference their parent by ID. No cycles. |
| Name, Alias, Prompt, Soul, Profiles, Position | Agent display name, optional API alias, instructions, personality, native prompt profiles and optional x/y coordinates. |
| Model, Tools | Suggested model and up to 64 dependency names per agent. Use CLI followed by a space and slug or MCP followed by a space and server name. Names never grant access. |
| Links | Optional workspace links with source and target agent IDs. |
| Skills | Up to 128 objects with unique ID and Markdown containing SKILL.md including YAML name and description. Limit 32 KiB each. Reference IDs in each agent's Skills array. Use a text Skill for portable reference material. |
| Workflows | Up to 128 objects with ID, Owner and native Definition. Use name, nodes and edges as in the example archive. Node kinds are start, agent, condition and result. Targets must be the owner or a descendant. Agent.Workflow selects a workflow owned by that agent. Installation assigns fresh database IDs. |
| Memory | Optional array of at most 200 objects with Kind (decision or progress) and Text (up to 2048 bytes). Decisions arrive as proposals. |

Private ZIP migration remains separate. Public export omits conversations, private memory, model connections, OAuth, folders, indexes, plugin credentials, Telegram, schedules, executable Skills and workflow example inputs. Reconnect external dependencies locally. A heuristic blocks common sensitive strings and may reject benign text. Review all content manually. The format does not authenticate authors.

## Admin API

Use authenticated JSON POST under `/api/pro/ai/packs/` with pro:admin. For preview send exactly one of the following inputs.

- `{"Project":42}` exports a project. Add `"IncludeMemory":true` for the latest 200 confirmed decisions and progress entries.
- `{"Archive":"<standard base64 ZIP>"}` loads a file.
- `{"Plan":{...}}` validates a manifest.
- `{"Source":"builtin:studio"}` or a supported GitHub source loads a remote or embedded example.

Review the returned plan. Repeat the same request to download or install with Confirm set to the returned hash. A changed plan requires a new preview. This digest detects changes and provides no signature or authentication. Download returns ZIP bytes. Install returns HTTP 201 with id. Optionally supply `"Bindings":{"main":{"Connection":"1","Model":"local-model"}}` at installation. Each mapping is checked against the local connection catalog. Missing mappings leave models unset. No installation request runs a workflow or tool.

Inventory accepts Project and returns enabled CLI slugs, project MCP names and installed source metadata. Roles accepts Project to read roles, then Project, Version and Roles for a preview. Repeat with Confirm to apply. Submit the returned before object for an inverse preview. Stale workspace versions return 409.

GET `/api/pro/ai/projects/{projectID}/team-memory` returns the last 200 journal entries. POST with Confirm true and Kind grant or revoke requires Agent. Kind decision or progress requires Text. Agents with access can request five recent entries of each approved kind, append progress and propose decisions. The journal is append-only. Correct a decision by entering a new confirmed decision identifying what it supersedes.

## GitHub

Publish agent.cavitate in the repository root or as a release asset. Repository links read HEAD. Release tags use /releases/tag/v1.0.0. Direct /releases/download/v1.0.0/name.cavitate, blob links and raw.githubusercontent.com links are supported. Keep path segments simple and omit query strings. The loader permits HTTPS only and limits redirects, time and bytes.

For catalog send Source pointing to a repository containing catalog.json or a raw JSON file. Use an array of up to 200 entries. Each version should have its own pinned Source. Example

```json
[{"Name":"Design review","Version":"1.0.0","Source":"https://github.com/example/team/releases/tag/v1.0.0","Description":"Review a brief","Category":"Design","Author":"Example team","License":"Apache-2.0"}]
```

Catalog metadata is untrusted. Review the actual manifest before installing. Update comparison uses the latest release for release URLs and the original source otherwise. Updates create independent projects. Compare a different catalog entry manually for pinned raw URLs.
