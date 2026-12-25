# CLI · 0.20.0

See [operator guide](../workflows/operator.md) for setup, profile trust and rollback. Resolve from the current working directory unless `--cwd PATH` is supplied. Human output defaults to compact Markdown. Queries support `--json`. Never require an LLM.

| First gate | Command | Effect |
|---|---|---|
| 0.20 | `wh factory work` | [Track assignments and managed sessions](../workflows/factory.md#local-work-and-acceptance) in local state on macOS and Linux. |
| 0.20 | `wh factory intake on`, `off` or `status` | [Control future source polls](../workflows/factory.md#switching-automatic-intake) for one workspace on this host. |
| 0.13 | `wh worktree enroll [--apply]` | Review or pin local repository identities. Resets checkpoint opt-ins. |
| 0.13 | `wh worktree sweep [--apply]`, `wh worktree report` | Inspect locally, apply bounded cleanup or retrieve the last saved JSON report. |
| 0.13 | `wh worktree watch` or `unwatch [--apply]` | Install or remove a receipt-checked scheduler per workspace. |
| 0.13 | `wh worktree pin` or `unpin PROJECT BRANCH [--apply]` | Exclude a branch from automation or restore normal checks. |
| 0.13 | `wh worktree checkpoint PROJECT MODE [--apply]` | [Choose backup policy](../workflows/worktree.md#optional-checkpoints) for one enrolled repository. |
| 0.12 | `wh worktree trust [--apply]` | Inspect or grant local workspace input trust. |
| 0.12 | `wh worktree add PROJECT BRANCH [--dry-run]` | Create a new branch and prepare its checkout. |
| 0.12 | `wh worktree remove PROJECT BRANCH [--apply]` | Preview or remove a clean task checkout, keeping its branch. |
| 0.12 | `wh worktree install\|uninstall PROJECT [--apply]` | Preview or change Git post-checkout integration. |
| 0.12 | `wh sync` and `wh doctor` | Include [checkout input reconciliation](../workflows/worktree.md), with independent rollback IDs. |
| 0.11 | `wh workspaces` | List registered workspace roots and their status from any directory. |
| 0.1 | `wh init ROOT` | Create a local binding and new map skeleton. Refuse overwrite. |
| 0.1 | `wh attach MAP ROOT` | Validate an existing trusted local map and register the root without modifying project repos. |
| 0.1 | `wh discover` | Inventory candidates read-only, including Git worktrees. |
| 0.1 | `wh scan` | Rebuild the local index and propose map changes. No tracked writes. |
| 0.1 | `wh projects` | List the visible catalog. |
| 0.1 | `wh resolve QUERY [--group ID]` | Match a quoted human term, ID or role. Preserve ties. |
| Local | `wh suggestions` | Review repeated lookup misses in this workspace. No alias changes. |
| 0.1 | `wh context [PROJECT] [--group ID]` | Current view or explicit expansion. Use `wh context --startup --json` for a local renderer without status walks or knowledge pointers. The renderer owns its output budget. No remote I/O. |
| 0.1 | `wh dependencies ID [--reverse]` | Direct neighbors with edge direction. |
| 0.2 | `wh adapter install CLIENT` / `wh adapter remove CLIENT` | Preview managed integration changes. Apply only with `--apply`. |
| 0.2 | `wh hook CLIENT` | Read native event on stdin. Output native response or nothing. |
| 0.3 | `wh sync --dry-run` / `wh sync` | Inspect or apply trusted managed capabilities. Never edit arbitrary source files. |
| 0.3 | `wh sync --rollback ID` | Revert unchanged owned entries from a local journal. |
| 0.4 | `wh attach URL ROOT` / `wh clone URL ROOT` | Bring the map into an existing or new layout. Clone project repos only during bootstrap. |
| 0.4 | `wh bootstrap [--apply]` | Preview or create missing checkouts from approved origins. Refuse unrelated destinations. |
| 0.4 | `wh doctor` | Report missing, stale, conflicting and unsupported items without mutation. |
| 0.4 | `wh refresh [PROJECT]` | Contact approved remotes and update local tracking metadata. |
| 0.4 | `wh schedule install` / `wh schedule remove` | Explicitly manage local scan and refresh jobs. |
| 0.3 | `wh fingerprint DIR` | Hash a dedicated local capability payload. |
| 0.3 | `wh launch CLIENT [ARGS]` | Start a client in its prepared profile. |

## Registered workspaces

`wh workspaces --json` reads the local registry and validates each binding and map offline. It does not scan repositories or require a current workspace. Version 1 returns an empty top-level `workspace` and one item per root sorted by absolute path. Use `root` as the binding key. IDs can repeat across checkouts.

Each item has `root`, `status` and a boolean `current`. Since 0.11.1, the binding selected by the same rules as `wh context` has `current: true`. Use `--cwd PATH` to override the working directory. Outside a workspace or when resolution fails, all rows have `current: false`. The top-level `workspace` stays empty. Only `ok` items include `id`, `name` and, if set, the absolute workspace default `worktrees`. Skip `missing` (root or map absent), `inaccessible` (permission denied) and `invalid` (changed binding, invalid map or other validation failure). Unavailable entries yield overall `warning` with exit 0. An empty registry returns `ok` and an empty list. Unreadable or malformed registry JSON returns `error` and exit 1.

For a project, pass the returned root via `--cwd` to `wh resolve ID --json`. Project rows in resolve, projects, context and dependencies include the effective absolute `worktrees` when configured. The first context row follows the selected project or group, otherwise the workspace default.

## Query envelope

[Navigation scope](context.md) applies before matching a project. A single project result from `resolve` reports `scope=group`, `dependency` or `workspace`. Within a scope prefer names and aliases, roles, full descriptions, then partial words. Russian frontend and backend terms (for example `фронтенд`, `бэк`, `бек`) and `front`, `back` can name roles. A literal ID remains unambiguous. In each scope a literal role wins over its shorthand expansion. A group qualifier and --group intersect, retaining the narrower group or no match for disjoint groups. For a group-qualified role use `wh resolve "frontend editorial"` or `wh resolve frontend --group editorial`. For `resolve`, qualify a role with a project ID in either order (`web backend`, `backend web`) or refer to the active scope (`backend current project`, `бэк текущего проекта`). Search the union of the referenced project’s groups and their descendants, subject to any explicit group filter. Preserve ties. A group qualifier takes precedence over a project reference. A recognized reference with no matching role stops without falling back to unrelated projects.

Human-readable `resolve` output lists candidates with their roles, descriptions, checkout modes and actual directory presence. A single project also shows its location, groups, scope, configured worktree root and any remote origin. Request neighbors separately with `dependencies`. The JSON envelope and exit codes are unchanged.

With no match, resume ordinary repository discovery. Never infer the absence of a repository from a map miss.

Only `resolve` also searches project metadata within the selected workspace and group.
An exact full description (case folded, ignoring punctuation between words) can resolve a project.
Otherwise all query words must appear in a single name, ID, alias or description, in any order.
Prefer whole words over a single typo (one insertion, deletion, substitution or adjacent swap in a word of at least five characters on both sides).
Try typo hints only after all eligible scopes lack a stronger match. These candidates never select a project. One suggestion returns code 3 with status `suggestion`, multiple candidates return 4 and at most three items with an overflow warning.
Inspect the purpose, then use `wh context ID` to confirm the target.
Discovery skips paths, repeated words, single terms shorter than three characters, and queries above 512 bytes or 12 words.
Single-project results and discovery candidates include match kind, configured worktree root and direct dependency IDs when present. No source indexing or network lookup is involved.


```json
{"version":1,"status":"ambiguous","workspace":"studio","items":[{"id":"booking"},{"id":"billing"}],"warnings":[]}
```

Machine output has one JSON document on stdout, stable ordering and no color. Diagnostic text goes to stderr. Each resolved item includes its evidence and native absolute path when known. Include canonical and active paths when different. No secrets or raw environment fields.

Exit codes: 0 success, 1 operational failure, 2 invalid usage or schema, 3 no match, 4 ambiguity, 5 policy or ownership conflict. An optional provider failure can return 0 with a structured warning. The hook translates non-success into bounded host-safe diagnostics or no output and must never prevent opening a chat. Document partial writes and journal ID on failed sync. No fallback from unknown scope to a different workspace.

## Primary checkouts (0.6)

- `wh main pin PATH...` previews a complete replacement allowlist of trusted local primary checkouts. Add `--apply` to persist absolute paths and SHA-256 digests of effective origin URLs in the user configuration directory (`main.json`). Team maps cannot enroll repositories.
- `wh main` inspects this checkout (including from linked worktrees) or enrolled descendants of a non-repository directory. `wh main all` selects the entire machine. Neither contacts a remote without `--apply`. A completed inspection can return status `warning` with exit 0. Inspect each row for blockers. Missing scope exits 3.
- Apply fetches only origin main via HTTPS or SSH, without tags or a forced ref update. Only clean main with stable identity, no operation in progress and a strict fast-forward can advance. Git hooks, recursive submodule updates, autostashing and overwriting ignored files are disabled. Failed fetches never authorize an update from a cached ref.
- `wh main install|remove [--apply]` previews or manages a daily user job. A policy change invalidates its receipt. A successful fetch records a timestamp and revision under local state. Context includes compact `main_warnings` for enrolled current and direct dependency roots. These local observations expire after 25 hours. No network request or update runs on startup. A clean warning list does not certify remote freshness or worktree cleanliness.

## Project Harness (0.7)

Run `wh ph` for the full current workspace, `wh ph web` for one mapped project by ID or alias, or `wh ph all` for all registered workspaces from any directory. The last form explicitly combines private contexts. Only share the output with authorized readers.

WH looks up the optional trusted `ph` executable on PATH and runs `ph inspect PATH --format json` on each canonical directory as it exists on disk. This includes local edits. Linked task checkouts, unmapped repositories and the separate main maintenance list do not expand the selection. No installation, refresh, history or startup checks occur.

Columns count PH audit questions by reported state. PH owns their meaning. With `--json`, each item has `workspace`, `id`, `path`, `counts` and the complete PH schema 1 `report`. Findings do not change the exit code. An unavailable directory, failed inspection, timeout (one minute per project) or incompatible report yields an item with `error` instead of counts and report. Other inspections continue. Unavailable bindings in all mode produce warnings. Partial results exit 1 with status `partial`.

## Remote dependencies (0.7)

Projects, resolution, context and dependency queries expose the configured checkout strategy and the HTTPS origin for remote entries. The path is a reserved destination. The exists flag independently records a directory on disk. An absent remote directory has no Git observations. Scan and doctor accept its absence. Bootstrap and refresh report remote entries as skipped, including when a checkout remains. PH returns `skipped: remote` instead of a report or error. Independent operator pins for `wh main` are unchanged.

## Project lifecycle (0.8)

Run `wh add git@example.invalid:team/service.git` or pass a credential-free HTTPS clone URL. In a terminal the wizard selects a registered workspace when outside one, then offers the derived ID, existing or new group, checkout strategy, relative destination, role and description. Enter accepts the displayed default. Use a root-relative path even inside a project. SSH input uses SSH for this clone and records the equivalent HTTPS origin. Configure Git URL rewrites on other machines if they require SSH.

```sh
wh add https://example.invalid/team/orders.git --workspace studio --group services --remote --apply
wh add git@example.invalid:team/web.git --new-group sites --path apps/web --role frontend --apply
wh remove orders --dry-run
wh remove web --apply
```

Use `--cwd PATH` or `--workspace ID` for scope. Use `--id` or `--description` to override defaults. JSON, noninteractive input and dry runs preview unless explicitly applied. Interactive removal requires typing the exact project ID. Incoming dependencies and group defaults must be reassigned first. The last member leaving a group does not remove that group. No commit or push is performed.

Default removal stores project YAML and moves a clean primary checkout to a recovery directory under WH state. Both paths must be on the same filesystem. Move the checkout back to its original path, restore the saved YAML files at their previous map locations and run `wh scan` to recover. Remote entries never remove local files. Missing checkouts require only a map edit. Linked worktrees, changes and local commits absent from remote-tracking refs block checkout removal.

`wh remove ID --purge` permanently deletes instead. An applied purge contacts origin and requires matching published branch and tag tips, a normal checkout, no stash, no ignored files and no hidden index entries. Even a branch behind origin can block it. It does not preserve local Git settings, hooks or reflogs. A preview never contacts the remote. Use default removal when in doubt.

For a generated map at `CONFIG/maps/ID` with a digest receipt at `CONFIG/managed-maps/ID.json`, create a local `CONFIG/managed-maps/ID.source.json` containing a JSON string with the absolute source map directory. Both maps must load with the same workspace ID. WH updates both project files and the receipt. A missing pointer blocks edits. Keep these absolute paths local. Independent machine policies such as `wh main` are unchanged.

## User daemon

See the [service contract](../workflows/daemon.md). Use `wh daemon plan`, `run`, `status`, `install` or `remove`. Installation and removal require `--apply` for writes.
