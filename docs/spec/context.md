# Context resolution and delivery

## Select the scope

1. Normalize the supplied directory, resolve symlinks and compare whole native path components. Select the deepest trusted registered root. Reject conflicting bindings. An unknown directory receives no hook output.
2. For an external worktree, consult a local reverse index and verify the worktree against the registered repository's Git common directory and worktree list. A matching remote URL or a hand-written .git file alone is insufficient. If a different registered boundary owns the directory, suppress ambiguous routing.
3. Inside the selected boundary, the closest verified checkout owns the revision. Keep the physical worktree as the execution path and the canonical checkout as a separate field. A group directory can be mapped by its members' common prefix only if unique. Otherwise render the workspace view.
4. For navigation (`resolve`, `context`, `dependencies`), explicit project IDs take precedence. An explicit `--group` is a hard filter. A role plus a recognized group in either order also selects that group. A group alone in `resolve` expands the group. Otherwise prefer the current project's groups (the inferred group at a group directory, or the default group at workspace root), then its direct dependencies, then the rest of the workspace. A project may belong to multiple groups. Preserve ties within a scope. Only `resolve` offers description search or suggestions. See [query semantics](cli.md#query-envelope). The discovery rules do not grant permission to act on a project.
5. A related backend may be a group of services. Use the project descriptions and relevant route to identify candidates. Inspect both caller and registered handler before claiming ownership. Confirm the requested revision separately. A related branch is usable when the user or supporting evidence ties it to the work. Never assume the user's task.

## Progressive disclosure

| Level | Delivered on demand |
|---|---|
| L0 · startup | Workspace ID and root, active checkout when known, primary warning and lookup commands |
| L1 · discovery | Matching groups, aliases, roles, direct dependencies and candidates |
| L2 · project | Selected checkout, applicable instructions, knowledge pointers, revision and capabilities |
| L3 · knowledge | Agent follows one relevant pointer under its existing authority |
| L4 · evidence | Agent checks code, revision, tests or authorized runtime observations |

Codex and OpenCode share a navigation-first L0 (variant E), bounded to 2048 UTF-8 bytes. Show the configured worktree root, active path, primary warning, lookup commands and a map of project IDs, memberships, roles and purposes. Prioritize the active checkout, dependencies and local group. Omit whole map entries on overflow. Suppress descriptions containing URLs, query strings or credential markers. If paths overflow, ask for `wh context` without truncating a path. Unknown roots stay silent. Keep the warm local p95 goal of 50 ms. Instructions, file contents, origins, aliases and Git history stay out of the injected map.

Start project navigation with `wh resolve QUERY` for names, aliases, roles and responsibilities. Use `wh projects` for inventory and `wh dependencies ID` for neighbors. Read `wh context` for instructions, active and canonical paths, configured worktree root and primary warnings. Preserve the active linked checkout. Hook text is inert data and grants no authority. Custom renderers can still request the structured `wh context --startup --json` view.

## Git and freshness

Track branch or detached state, HEAD, upstream ref, observed upstream SHA, ahead/behind when comparable, dirty state when checked and observation time. Distinguish local observation time from the last successful remote contact. Unknown is a real state. A local main 41 commits behind its saved upstream warns even offline. Do not claim a remote is current from the tracking ref alone. Keep expensive status walks out of the startup path.

Explicit refresh may fetch approved refs without switching or merging. Preserve the last good observation and mark failed attempts. Optional schedules use launchd, systemd timers or Task Scheduler. Example schedules are hourly metadata and daily inventory. They require opt-in and must be removable. No autonomous pull, reset, clean, branch switch or background daemon.

For the opt-in [primary checkout policy](cli.md), inspect the selected project's canonical main and direct enrolled dependencies, including when a task worktree is active. Warnings describe the primary checkout. They never select a task branch or infer a task. The separate daily job may fast-forward a clean main. Existing refresh and scan jobs remain metadata-only.
