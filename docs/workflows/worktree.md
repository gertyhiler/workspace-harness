# Prepare local inputs for Git checkouts

WH 0.12 uses map v1 with optional fields. Upgrade all readers before adding fields. A project without declarations or earlier receipts has no preparation step. The repository still builds independently of WH. Keep its normal manual setup instructions and ignore local inputs in every branch.

## Example

Use synthetic values for a rehearsal. In the workspace root put a test file at `private/demo/key` and a separate one at `private/catalog/key`. Keep both outside version control. In each project commit ignore rules for `.agent-local/`, `.env.local` and `.sandbox/` before adoption. The following blocks are separate files.

Workspace configuration in `workspace.yaml`

```yaml
version: 1
id: shop
name: Demo shop
worktrees: .worktrees
worktree_base: main
inputs:
  - {kind: directory, target: .sandbox, mode: "0700"}
```

Shared inputs in `groups/services.yaml`

```yaml
id: services
name: Services
inputs:
  - {kind: directory, target: .agent-local, mode: "0700"}
  - {kind: symlink, source: private/demo/key, target: .agent-local/key}
  - {kind: copy, source: private/demo/key, target: .env.local}
```

A project override in `projects/catalog.yaml`

```yaml
id: catalog
name: Catalog
description: Serves products
role: backend
groups: [services]
path: services/catalog
exclude_inputs: [.env.local]
inputs:
  - {kind: symlink, source: private/catalog/key, target: .agent-local/key}
```

A second project in `projects/search.yaml`

```yaml
id: search
name: Search
description: Indexes products
role: backend
groups: [services]
path: services/search
```

Catalog receives the project link and both directories. Search receives the shared link, private copy and both directories. A standalone clone outside this binding receives nothing. For a manual setup, create the ignored directories and supply the files yourself. WH reports existing objects as unmanaged. Move those aside yourself before adopting the paths.

## Adoption and recovery

1. Review every applicable declaration and the repositories that will receive the inputs. Run `wh worktree trust` to check the binding. Use `wh worktree trust --apply` once per workspace root, map directory and ID. This authorizes future map changes and new projects. Restrict who can edit the map and sources.
2. Run `wh sync --dry-run`, then `wh sync`. Profile sync runs first with its own journal. Inputs cover primary and verified linked checkouts, including external paths. Each changed checkout reports its own journal ID. A second healthy sync has no input actions.
3. To prepare future ordinary Git checkouts, preview `wh worktree install catalog`, check the hook path and repeat with `--apply`. Use `wh worktree uninstall catalog --apply` before moving or replacing the CLI. The wrapper calls the absolute executable. Keep the same local WH configuration available to the Git process.
4. Run `wh worktree add catalog feat/search --dry-run` then omit the preview flag to create a new branch. Alternatively use `git -C services/catalog worktree add -b feat/other ../other main`. Git runs its normal hooks. WH never runs project setup. A failed hook can leave a checkout behind. Inspect `git worktree list` from the repository and use `wh sync` after resolving the problem.
5. Use `wh doctor --json` to inspect ownership, origin, status and hook conflicts. Repair missing sources at their original location. Move aside unmanaged files only after review. Restore changed managed files manually or leave them untouched. Rerun the preview. Clients bypassing hooks need explicit sync.
6. Run `wh sync --rollback ID` with the latest input journal for one checkout. An interrupted operation is reported with its ID on preview. WH compares the staged and previous identities before continuing. Inspect any ambiguous objects or leftover private staging files manually. When a rotated source cannot reproduce previous copy bytes, WH preserves the current object. Supply the previous source to retry. Rollback leaves declarations in place, so the next sync can reapply them.
7. To retire inputs, uninstall hooks, remove declarations while the project remains registered, preview and sync. Only unchanged owned objects and empty owned directories are removed. Keep the local state until cleanup finishes.
8. To retire a task checkout, run `wh worktree remove catalog feat/search` from outside the checkout. Repeat with `--apply` after reviewing the path. Stop concurrent work first. Git keeps the branch. Dirty files, extra ignored paths, hidden index flags, operations in progress and changed inputs block removal. WH never forces Git removal.

## Hook behavior and limits

The wrapper runs on branch checkouts before the previous executable post-checkout hook. It forwards arguments and preserves that hook's exit status, even on preparation errors. The previous hook stays alongside it as `post-checkout.wh-original`. WH leaves core.hooksPath unchanged. Installation supports the default directory and existing absolute custom directories outside working trees. Inspect shared directories carefully. A conflicting wrapper, relative hook path or symlink needs manual integration. In a project-owned hook invoke `wh worktree post-checkout catalog --cwd /absolute/workspace` from the checkout before setup on branch events, or use explicit sync. Session hooks are independent.

Use standard Git metadata directories and a checkout on the same filesystem as its Git directory. WH stages inputs inside Git metadata before an atomic rename. A hard interruption can leave a private `wh-input-*` staging object there. Inspect it before cleanup. Separate Git administration directories are unsupported. File identities and locking currently support macOS and Linux. Windows builds reject preparation and worktree mutation. Symlinks require filesystem support and never fall back to copies. Directory links expose the source tree directly. Changes through a link can modify the shared input. Keep credential directories narrowly scoped. Avoid concurrent external edits during apply and removal. A WH writer lock serializes preparation per checkout, without locking out other programs.

## Reconcile linked worktrees

Run `wh worktree sweep --json` in a workspace to inspect linked checkouts.
Use `wh worktree pin PROJECT BRANCH --apply` to exclude a branch and
`unpin` to restore normal handling. The primary checkout, unprefixed branches (including dev), origin/HEAD and conventional release and environment namespaces are protected. Pin any custom long-lived branches before enabling cleanup.
Run `wh worktree enroll --apply` after reviewing the local projects and their
origins. Enrollment stays on this computer. Run `wh worktree sweep --apply`
to reconcile, or install the per-workspace job with
`wh worktree watch --apply`. Remove it with `wh worktree unwatch --apply`.
Review again after changing workspace membership or remote identity.

The job checks for Git changes and reconciles daily even without local events.
A day without progress can raise an attention item. Age never establishes
integration. Automatic cleanup requires a merged same-project request for
the exact branch and head, verified main history, an inactive clean checkout
and the normal WH removal checks. It preserves uncertain history, local pins,
locked trees, unowned files, runtime-managed checkouts and remote branches.
An offline or unavailable provider cannot authorize cleanup. The local JSON
report is suitable for separate agent automation. WH does not infer intent
from conversations or send tracker messages.

Use a stable installed binary. On macOS the LaunchAgent runs every 15 minutes.
On Linux the systemd user timer runs at the same interval. The job samples
changes to refs, status and file timestamps, and repeats provider checks at least
daily while the machine is running. Run an applied sweep explicitly after a
session or merge for immediate reconciliation. Inspect the last result with
`wh worktree report --json`. Desktop notices use osascript or notify-send. On WSL, if notify-send fails, WH tries a Windows toast through PowerShell. Only a count and fixed text are sent.
A desktop notification is a hint to review the report, not a task assignment.

Use authenticated gh for github.com and glab for GitLab, Git and lsof.
Refresh origin/main through normal project maintenance. Only exact ancestry
and a matching live main qualify. Review squash merges, stale refs, orphan
reflog commits, root symlinks to another checkout, out-of-workspace checkouts
and managed editor trees separately. WH tries git branch -d after removal.
If a tool depends on a checkout through a nested link or a closed editor
session, pin the branch. Remove the schedule before moving the binary.
After a map change, unwatch, review, enroll and watch again.

### Optional checkpoints

Keep the default `off` on public or untrusted repositories. After enrollment
use `wh worktree checkpoint PROJECT MODE --apply` only after reviewing every
task branch, tracked file, hook, remote and CI policy for that project.
Re-enrolling clears this consent. Only inactive, eligible trees with unchanged
work for 24 hours are considered, once per observed change.

- `local` stores a tracked-file snapshot under refs/wh/checkpoints/BRANCH.
- `separate` also pushes it to checkpoint/BRANCH on origin.
- `task` only pushes existing commits to their task branch. It never advances
  the working branch with a synthetic commit.

An isolated checkout runs normal commit hooks for WIP snapshots. A failure
may leave that checkout registered for inspection. No force push, ignored
input collection or untracked file collection. Staged and working changes
are represented by the tracked working file state, not separate versions.
Inspect tracked secrets and commit history before opting in. This is not
a secret scanner. CI may run on push. Review retained checkpoint refs manually.
