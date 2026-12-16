# Architecture

The deployable unit is a Go binary. A small client adapter can use the host's language. One local registry selects the workspace before any provider reads a map.

```mermaid
flowchart TD
    Client[Client hook or CLI] --> Resolve[Resolve cwd and Git identity]
    Resolve --> Scope[Select one trusted workspace and scope]
    Scope --> Providers[Local providers]
    Map[Team map and personal settings] --> Scope
    Index[Rebuildable index] --> Providers
    Providers --> Build[Budget and deduplicate]
    Build --> Render[Markdown or JSON]
    Map --> Plan[Desired capabilities]
    Actual[Client inventory] --> Plan
    Plan --> Diff[Inspect plan]
    Diff --> Apply[Explicit sync with rollback]
    Apply --> Adapters[Client adapters and SkillsX]
```

## Proposed package boundaries

| Package | Owns | Must not do |
|---|---|---|
| cmd/wh | Flags, exit status, output streams | Decide project ownership |
| internal/config | Strict decoding, schema migration, ID validation, overlays | Execute config content |
| internal/discovery | Inventory, worktree identity, local refs | Change checkouts |
| internal/resolve | Boundary, aliases, groups, ranked candidates | Infer user intent from recent tasks |
| internal/context | Providers, provenance, priority, truncation, renderer | Read unbounded documents or contact remotes |
| internal/index | Versioned, disposable local facts | Replace approved metadata |
| internal/environment | Capability plan, ownership journal, drift and rollback | Rewrite unmanaged settings |
| adapters | Client event translation and native projections | Define independent routing rules |

CLI queries and adapters consume the same resolved model. A provider accepts a cancellation context, immutable scoped view and remaining budget. It returns typed items with source, freshness, priority and warnings. Optional failures remove that contribution. A missing or ambiguous trust boundary suppresses the whole injection. Indexers emit candidate edges with evidence and revision. Providers can expose them without granting them policy authority.

## Lifecycle

Startup reads a validated snapshot. A scan prepares a replacement in the same filesystem, validates it and swaps it atomically under a per-workspace writer lock. Readers keep a complete old or new generation. A rejected configuration cannot widen trust through an old cached copy. Cache keys include workspace identity, normalized root, map digest and format version. Store Git observations separately by checkout and revision.

A separate explicit reconciliation path owns writes. [Environment](spec/environment.md) defines how a capability reaches a client. [Context](spec/context.md) defines how a session finds the correct source files. Neither path assumes that changing directory inside a running agent reloads its settings.
