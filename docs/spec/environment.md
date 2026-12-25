# Agent environment contract

A session hook supplies context. A separate sync prepares client capabilities before the client reads them. Listing a tool in Markdown does not install it or authorize its use.

See the [implemented subset](../workflows/operator.md). Native inventory checks require separate client probes. The following contract also describes longer-term acceptance criteria.

## Desired state

Plan one record per client, capability kind, logical ID and target. Record the provider, trusted source, expected version or digest, scope, effective config fingerprint and owning layer. Never fingerprint raw credentials. Compare desired, installed, client-visible and successfully invoked states separately.

- **Workspace** exposes a capability at the root only. **Group** includes explicitly selected group members. **Project** selects one project and its verified worktrees. **Shared** names an explicit set of targets including the root if desired. No implicit global union.
- **Downward** example: inventory MCP is available at the studio root and reservation service. It stays absent in the editorial project and all other workspaces.
- **Upward** example: a root triage skill is available from a selected project's pinned registry. Deduplicate only equivalent source, payload and dependencies. Two pins with the same name require an explicit selection or supported namespacing. Preserve project versions. Before following a workflow, resolve the target and read its current instructions and adapter.
- **SkillsX** installs and verifies skill packages. WH reconciles where they belong. A missing installer degrades only the affected operation. Four onboarding skills ship in this checkout. See [installation plan](../agents/README.md).
- **MCP** records a trusted server identity, executable version, non-secret options and external credential reference. Never promote credentials or make a scoped server global to cover missing native support.
- **Roles** retain permissions, model selection and user overrides. Never weaken limits because a capability appears in another group.

## Reconciliation

Inventory native config without logging secrets. Compute add, change, unchanged, drift, conflict and unsupported entries. Show target paths and redacted changes. Require local trust before executing a provider or installing an adapter. Compare observed fingerprints immediately before writing. Stage atomic per-file replacements, journal the transaction and restore managed changes on failure. Preserve unrelated keys and previous symlinks. If a user changes a managed file after sync, stop on conflict. A rollback must not overwrite later edits. A second identical sync has an empty diff.

Prefer an external managed profile or supported projection so repositories remain unmodified. Require explicit opt-in for project-local writes. If a client cannot isolate a capability, report unsupported and leave it disabled. Never claim isolation from tools the user already configured globally. Report them as unmanaged exposure.

## Adapter interface

Probe version and native support, inspect existing hooks and ownership, install one global integration, render scoped context, reconcile supported targets, diagnose and remove only owned entries. Preserve existing hooks and suppress duplicate injection on startup or resume. Outside a workspace return no content. No remote lookups during startup.

Codex injects context at SessionStart. The updated adapter also sends UserPromptSubmit and Stop events to the local hook. [Factory records activity](../workflows/factory.md#session-boundaries-and-cost) only for bound session IDs in the same workspace and discards prompt text. One OpenCode plugin exposes both the 1.19.6 server system transform and the 2.5.1 setup context hook. Reinstall to upgrade an unchanged managed plugin at the same WH executable path, then restart the client. Where a running client cannot reload a projection, report restart required. Validate real visibility after restart. [Research](../research/README.md) separates working examples from portability assumptions.
