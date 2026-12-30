# Agent Builder and Agent Store

[Contents](README.md) · [Русский](../ru/agent-packs.md)

Open the boxes icon beside the project creation button as an administrator. Configure a text model connection first.

## Build a team

In Agent Builder select a connection and model. Describe the goal, output and constraints. Answer clarification questions. The selected model receives available model and tool names. Review the proposed roles, instructions, Skills and workflow. Request revisions in the same conversation.

Map each role to a model from the selected connection and confirm creation. Bindings can also be configured later. Builder runs up to six tool-free model checks. Provider charges may apply. These checks exercise instructions only. Open the new project and grant resources individually after reviewing all instructions.

Edit current roles sends the names, prompts and Soul to the selected model. Compare versions before confirming. Use Preview undo before closing the window and confirm the inverse edit. Stale revisions require a refresh.

## Share a team

Agent Store accepts a local .cavitate file, a GitHub URL or a catalog entry. The browser remembers the catalog address. Tool name matches refer to the current environment. Assign connections, permissions, folders and indexes separately. Check updates compares the current team with the source. Installation always creates a new project.

In Export enter metadata, update the preview and inspect all text in manifest.json. The filter can miss private content or reject benign strings. Private memory and chats are excluded. Optionally preview and include up to 200 recent decisions and progress entries. Publish agent.cavitate at the repository root or as a GitHub release asset. See the [format and catalog specification](../../AGENT_PACK.md).

## Shared memory

In Memory grant access to individual agents. The team_memory tool retrieves the five latest decisions and five progress entries on demand. Agents can append progress and submit proposals. Review and edit a proposal before confirming a decision. To supersede a decision record a new one identifying the old entry. Both remain in the journal. Imported decisions require approval again.

## Try 3D Studio

Install the built-in example and assign models to Coordinator, Designer and Reviewer. Connect an existing Blender MCP to Designer and prefer a read-only connection for Reviewer. Start with an empty test scene. Run the Coordinator workflow Cube to GLB with `{"message":"Create a one-meter cube named DemoCube and export DemoCube.glb to the approved folder"}`. Inspect the steps and reimport the artifact in Blender. Without Blender, TestStudio exercises the workflow with simulated data only.
