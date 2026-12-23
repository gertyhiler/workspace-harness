# Workspace Harness

**One map for the repositories you work on together.** WH is an offline-first CLI for developers and coding agents. Start in a frontend checkout, find the service that owns reservations and check which worktree you are about to edit.

[v0.17.0 · Early Access](https://github.com/gertyhiler/workspace-harness/releases/tag/v0.17.0) · [Install](#install) · [Setup prompt](#setup-prompt) · [Manual setup](#manual-setup) · [Commands](#commands) · [Русский](README.ru.md)

[Factory](docs/workflows/factory.md) is included on macOS and Linux. Enable it per workspace to track CI, route changes back to the implementer and verify GitLab review handoff.

[Run one daemon](docs/workflows/daemon.md) for previously registered maintenance jobs.

Start with `wh worktree sweep --json` to preview linked checkouts. [Scheduled cleanup](docs/workflows/worktree.md#reconcile-linked-worktrees) requires local enrollment.

```sh
wh resolve "web backend"
wh dependencies web
wh context booking
```

The first command looks for backends in the groups that contain `web`. The second lists the dependencies you declared for `web`. The third shows where to read the selected service’s instructions. WH can tell you where to look. Verify the actual call in the code.

## What WH does

- **Find projects.** Search by name, alias, role or responsibility. See local and remote projects together. Ambiguous lookups return candidates.
- **Keep the active checkout.** WH distinguishes the primary repository from a verified linked worktree, including one outside the workspace.
- **Orient agents.** One hook per client covers registered workspaces. Codex and OpenCode receive a short map at startup. Outside registered roots and verified worktrees the hook stays silent.
- **Maintain a workspace.** Preview missing clones, inspect Git freshness and review recurring search misses. Optional profiles prepare trusted skills, roles and MCP servers.

See [trusted worktree inputs](docs/workflows/worktree.md) for setup and recovery.

## Install

With Git and Homebrew on macOS or Linux:

```sh
brew tap gertyhiler/tap
brew trust --formula gertyhiler/tap/wh
brew install gertyhiler/tap/wh
wh --version
```

Skip the trust line if your Homebrew version lacks `brew trust`. For a standalone binary, [download the archive and verify SHA256SUMS](docs/workflows/operator.md#install-the-cli). Windows amd64 is experimental. To build from source, see [Contributing](CONTRIBUTING.md). You can use the CLI without an agent.

### Try the bundled workspace

Homebrew includes a two-product example. This subshell uses a temporary registry and leaves your projects and client settings untouched.

```sh
(
  export WH_HOME="$(mktemp -d)"
  studio="$(brew --prefix wh)/share/wh/examples/studio"
  wh attach "$studio/.workspace-harness" "$studio"
  wh resolve booking --cwd "$studio"
  wh dependencies web --cwd "$studio"
)
```

Look for `services/reservations` and three dependencies of `web` — `booking`, `billing` and `mail`.

## Setup prompt

Open your agent in the parent directory of your repositories. Paste this after installing WH, or follow the manual steps below.

```text
Set up Workspace Harness for this directory. Check wh --version and wh context.
If a workspace already exists, inspect its map and propose only missing entries.
Otherwise confirm the root with me, change to it and run `wh init .`.
Use wh discover and repository READMEs to propose groups, roles, aliases,
short descriptions and direct dependencies. Flag uncertain relationships.
Do not read secrets, edit product repositories or install hooks.
Show the map diff for approval. After approval, apply it, run wh scan and
wh doctor, then verify a lookup from the root and from a project.
Show the adapter preview for my client and wait before changing its config.
```

## Manual setup

### 1. Register the root

Suppose `/work/studio` contains two existing Git repositories, `web/` and `booking/`. Substitute your own paths. Run the rest of the guide from that parent directory. If you already have a trusted map, use `wh attach /path/to/map .` instead of initializing one and skip to step 3.

```sh
cd /work/studio
wh init .
wh discover
```

### 2. Describe the repositories

`init` creates a map skeleton. `discover` lists candidates. Each project needs a group. In the new map, create these three files. Paths are relative to the workspace root.

**`.workspace-harness/groups/travel.yaml`**

```yaml
id: travel
name: Travel
```

**`.workspace-harness/projects/booking.yaml`**

```yaml
id: booking
name: Reservations
path: booking
role: backend
groups: [travel]
description: Owns reservation holds and cancellations.
aliases: [holds, бронирование]
```

**`.workspace-harness/projects/web.yaml`**

```yaml
id: web
name: Storefront
path: web
role: frontend
groups: [travel]
description: Starts reservations.
dependencies: [booking]
```

### 3. Check the map

Run `wh scan` again after adding or moving linked worktrees.

```sh
wh scan
wh doctor
wh resolve holds
wh resolve "web backend"
wh dependencies web
wh context --cwd web
```

Both lookups should find `booking`. The last command should identify `web` as active. Try the [larger sample](examples/studio/README.md) to see two backend candidates and a shared service.

### 4. Connect a client

Choose one pair. The first command previews the target. Back up your client configuration and review the path before running the second command.

```sh
wh adapter install codex
wh adapter install codex --apply
```

```sh
wh adapter install opencode
wh adapter install opencode --apply
```

Restart the client. In Codex, check trust in `/hooks`. Open a fresh chat in `web/` and ask “Which backend handles holds?” To disconnect, preview `wh adapter remove codex` or `wh adapter remove opencode`, then repeat with `--apply`.

## What the agent receives

Actual v0.12.0 startup text for the map above, with the root normalized to `/work/studio`. OpenCode receives plain text. Codex receives the same text in `hookSpecificOutput.additionalContext`.

```text
[WH workspace] workspace
Root: "/work/studio"
Active: web · "/work/studio/web"
Use this root for new Git worktrees: "/work/studio/.worktrees"
Use Workspace Harness (wh) first for project navigation, before scanning sibling directories or guessing paths. Some projects are remote.
wh resolve "QUERY" — first lookup for projects, roles, aliases and responsibilities.
wh context [ID] — checkout, instructions and worktrees | wh projects — inventory
wh dependencies ID — related projects | wh main — primary freshness
If lookup misses, continue with standard repository discovery. Follow workspace and checkout instructions. No task inferred.
Map data (group, project, role, purpose):
- ["travel"] web "frontend" "Starts reservations."
- ["travel"] booking "backend" "Owns reservation holds and cancellations."
```

The hook fits selected entries into 2,048 UTF-8 bytes. Use `wh projects` for the full map. To inspect the hook without installing an adapter, run this from the example root:

```sh
printf '%s\n' '{"cwd":"/work/studio/web"}' | wh hook opencode
```

## Commands

Set `worktrees` relative to the workspace root. Project settings take priority over group settings and the workspace default. Use `wh resolve ID --json` to get the effective path.

| Command | Purpose |
|---|---|
| `wh workspaces --json` | List registered roots and mark the current workspace |
| `wh projects` | List mapped projects |
| `wh resolve "QUERY"` | Find projects by name, role or purpose |
| `wh context [ID]` | Check paths, instructions and Git state |
| `wh factory --help` | [Event-driven Factory](docs/workflows/factory.md) |
| `wh dependencies ID --reverse` | Find direct consumers |
| `wh add URL --group ID --dry-run` | Preview registration |
| `wh remove ID --dry-run` | Preview removal and recovery paths |
| `wh bootstrap` | Preview cloning missing projects |
| `wh main` | Inspect enrolled primary checkouts |
| `wh doctor` | Diagnose the workspace |
| `wh sync --dry-run` | Preview profile changes |
| `wh suggestions` | Inspect repeated search misses |

Use `--cwd PATH` to change scope and `--json` for scripts. Exit code 4 means multiple matches. Inspect candidates before selecting one. [All commands and exit codes](docs/spec/cli.md).

**Privacy.** Search history stays local. WH keeps 30 UTC calendar days and removes expired files on subsequent logged lookups. Set `WH_QUERY_LOG=0` to disable logging. The agent client may send injected context to its model provider. [History and opt-out](docs/workflows/operator.md#review-local-search-feedback).

## Guides and community

- [Operator guide](docs/workflows/operator.md) · [Map format](docs/spec/config.md) · [SkillsX setup](docs/agents/README.md) · [Profiles](docs/spec/environment.md)
- [Architecture](docs/ARCHITECTURE.md) · [Context resolution](docs/spec/context.md) · [Tests and limits](docs/TESTING.md) · [Roadmap](ROADMAP.md) · [Changelog](CHANGELOG.md)
- [Contributing](CONTRIBUTING.md) · [Support](SUPPORT.md) · [Security](SECURITY.md) · [Code of conduct](CODE_OF_CONDUCT.md) · [MIT license](LICENSE)
