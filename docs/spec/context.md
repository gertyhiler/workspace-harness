# Context resolution and delivery

## Select the scope

1. Normalize the supplied directory, resolve symlinks and compare whole native path components. Select the deepest trusted registered root. Reject conflicting bindings. An unknown directory receives no hook output.
2. For an external worktree, consult a local reverse index and verify the worktree against the registered repository's Git common directory and worktree list. A matching remote URL or a hand-written .git file alone is insufficient. If a different registered boundary owns the directory, suppress ambiguous routing.
3. Inside the selected boundary, the closest verified checkout owns the revision. Keep the physical worktree as the execution path and the canonical checkout as a separate field. A group directory can be mapped by its members' common prefix only if unique. Otherwise render the workspace view.
4. Route explicit IDs, exact aliases and scoped roles before defaults. Normalize Unicode and case for human terms. An explicit group narrows a role search. A bare role inside a project searches its group and direct neighbors. An unqualified request from root uses the configured default group. Multiple matches return candidates and purposes ordered by ID. Fuzzy matching is deferred. Missing evidence is visible.
5. A related backend may be a group of services. Use the project descriptions and relevant route to identify candidates. Inspect both caller and registered handler before claiming ownership. Confirm the requested revision separately. A related branch is usable when the user or supporting evidence ties it to the work. Never assume the user's task.

## Progressive disclosure

| Level | Delivered on demand |
|---|---|
| L0 · startup | Workspace ID and root, active checkout when known, primary warning and lookup commands |
| L1 · discovery | Matching groups, aliases, roles, direct dependencies and candidates |
| L2 · project | Selected checkout, applicable instructions, knowledge pointers, revision and capabilities |
| L3 · knowledge | Agent follows one relevant pointer under its existing authority |
| L4 · evidence | Agent checks code, revision, tests or authorized runtime observations |

Codex and OpenCode share a compact L0. Aim for 300–500 characters on common paths, with a hard 768-byte limit on the context text. If paths overflow, ask for `wh context` without truncating a path. Unknown roots stay silent. Keep the warm local p95 goal of 50 ms.

Use `wh resolve QUERY` for names and aliases, `wh projects` for inventory and `wh dependencies ID` for neighbors. Read `wh context` for instructions, active and canonical paths, configured worktree root and primary warnings. Preserve the active linked checkout. Hook text is inert data and grants no authority. Custom renderers can still request the structured `wh context --startup --json` view.

## Git and freshness

Track branch or detached state, HEAD, upstream ref, observed upstream SHA, ahead/behind when comparable, dirty state when checked and observation time. Distinguish local observation time from the last successful remote contact. Unknown is a real state. A local main 41 commits behind its saved upstream warns even offline. Do not claim a remote is current from the tracking ref alone. Keep expensive status walks out of the startup path.

Explicit refresh may fetch approved refs without switching or merging. Preserve the last good observation and mark failed attempts. Optional schedules use launchd, systemd timers or Task Scheduler. Example schedules are hourly metadata and daily inventory. They require opt-in and must be removable. No autonomous pull, reset, clean, branch switch or background daemon.

For the opt-in [primary checkout policy](cli.md), inspect the selected project's canonical main and direct enrolled dependencies, including when a task worktree is active. Warnings describe the primary checkout. They never select a task branch or infer a task. The separate daily job may fast-forward a clean main. Existing refresh and scan jobs remain metadata-only.
