# Map format v1

A workspace has a local binding and a portable map. The schema documents in [schemas](../../schemas/README.md) cover the first offline slice. Optional capabilities.yaml describes [profile requests](../workflows/operator.md). Project origin accepts a credential-free HTTPS URL. Unknown keys fail validation.

## Layout and binding

The operator registers an absolute canonical workspace root locally. The usual map is a separate checkout in `.workspace-harness/` under that root. A local binding can point to a separately stored trusted map, including for read-only trees. Store bindings outside team Git. Registering a nested directory does not grant its parent access to it.

| Purpose | Linux and macOS | Windows |
|---|---|---|
| Registry, preferences | XDG_CONFIG_HOME or ~/.config | %APPDATA% |
| Durable local data | XDG_DATA_HOME or ~/.local/share | %LOCALAPPDATA%/Data |
| State, journals | XDG_STATE_HOME or ~/.local/state | %LOCALAPPDATA%/State |
| Rebuildable indexes | XDG_CACHE_HOME or ~/.cache | %LOCALAPPDATA%/Cache |

Append `workspace-harness` to each base. Honor absolute [XDG overrides](https://specifications.freedesktop.org/basedir/latest/). Expand home only at local registration. Use native path APIs and volume case rules. A different mount or machine can use the same team map. The registry example in [the fixture](../../examples/studio/README.md) is illustrative.

## Portable map

- UTF-8 YAML, one object per file. Reject duplicate keys, aliases, merges, custom tags and multi-document input. Use JSON-compatible scalar values. Limit file size, depth and count before indexing.
- `workspace.yaml` defines schema version, stable ID, name, default group and optional worktree root, instructions and knowledge. Recursively discover `groups/**/*.yaml` and `projects/**/*.yaml`. Do not follow directory symlinks during discovery.
- Each group has an ID, name and optional parent, aliases and default project. A project declares its ID, name, purpose, role, path, memberships and optional directed dependencies. IDs are unique across the workspace. Filenames do not determine identity. Membership is many-to-many. Parent cycles are invalid. Dependency cycles are legal and traversal uses a visited set.
- Default group and default project must exist. A group's default project must belong to that group. A project has one canonical path. Reject duplicate physical roots and OS-specific collisions. Compute reverse dependencies from forward edges.
- **Every portable path is relative to the workspace root**, including references inside nested YAML files. Use slash separators. Reject absolute, drive-qualified, UNC, home, environment substitution, empty, dot and traversal segments. Resolve symlinks and junctions before access. Reject escapes, including through an existing parent of a missing path. External linked worktrees need independent Git identity proof.
- Knowledge entries have a title and exactly one path or credential-free HTTPS URL. They may attach to any scope. Keep the source in its owning repository, vault or documentation service. No copying or startup fetch. Optional shared notes may live under `.workspace-harness/knowledge/`.

## Worktree roots

Since 0.11.0, `worktrees` is optional on workspace, group and project entries. Each value is a complete path relative to the workspace root. For example use `worktrees: .worktrees` on the workspace, `worktrees: clients/demo/.worktrees` on a group and `worktrees: clients/demo/.worktrees/web` on a project.

1. A project setting wins.
2. For each membership, take the closest configured group walking up its parents. Ignore branches with no setting. Different inherited paths require an explicit project setting or the map fails validation.
3. Fall back to the workspace setting. Without a setting the CLI omits the path.

Upgrade every reader before sharing overrides. Older versions reject the new keys. Changing the setting leaves existing worktrees in place.

## Precedence targets

0.5 resolves group and project membership, references and defaults. Personal alias overlays, automatic rename detection and permission merging remain design targets.

Workspace defaults → ancestor groups → selected group → project → personal preferences. A local preference may narrow permissions. Restrictions accumulate across all applicable groups. A conflict requiring a choice produces candidates, never arbitrary file-order precedence. A personal alias cannot bypass an isolation boundary. Team config cannot install executable extensions or relax machine policy.

Moving a folder preserves its project ID after review. Match a moved checkout by verified Git identity and normalized, credential-free origin as a hint. Multiple clones of the same origin remain distinct until confirmed. Present additions, removals and renames as a diff. Never delete approved descriptions during scan.

## Checkout strategy

A project may set `checkout: local` (default) or `checkout: remote`. Both reserve a unique relative path. Remote projects require a credential-free HTTPS origin. Example:

```yaml
id: accounts
name: Accounts
description: Handles customer sign-in
role: backend
groups: [services]
path: services/accounts
origin: https://example.invalid/services/accounts.git
checkout: remote
```

The map remains offline. A remote dependency exposes its origin to agents for explicit lookup with the user's authorized tools. Verify the revision separately. Change the strategy to local and run `wh bootstrap` to preview, then `wh bootstrap --apply` to clone. Switching back preserves any existing checkout and local edits. Upgrade readers before adding this field to a shared map. Earlier CLIs reject unknown fields.

## Checkout inputs in v1

See the [two-project example](../workflows/worktree.md). Each optional `inputs` list declares unique checkout-relative targets. This is an exception to the workspace-relative path rule. Sources remain workspace-relative. Declare missing parent directories explicitly. Use `kind: directory` with a quoted mode from `"0700"` to `"0777"`, `kind: symlink` for a file or directory, or `kind: copy` for an independent regular file up to 16 MiB with mode 0600. Only ignored, untracked destinations outside Git metadata qualify.

Combine workspace and all group ancestors. Equal declarations coalesce. Conflicts include both origins. Project inputs replace matching inherited targets and project `exclude_inputs` removes exact targets. A project cannot both override and exclude a target. A parent target must be a directory. Case-folded collisions fail.

The project can override the workspace `worktree_base`. Set an explicit local branch. When remotes exist, configure an upstream and refresh first. WH compares the local and tracking commits offline. Remote freshness remains unknown. New checkout paths are the effective worktree root followed by project ID and branch name, preserving slash components.
