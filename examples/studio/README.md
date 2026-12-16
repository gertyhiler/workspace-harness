# Example Studio

Synthetic offline map. The example simulates five repositories. The folders have placeholder READMEs and contain no nested Git metadata. Treat this directory as the workspace root. Bind the local ID `studio` to the absolute path of this folder and the map to its .workspace-harness directory. The following are expected outcomes for implementation, not CLI captures.

| Starting point | Request | Expected |
|---|---|---|
| Root | site | web → apps/travel |
| Root | frontend | web in the default travel group |
| Root | backend | booking and billing, ask which behavior |
| Root | бронирование | booking → services/reservations |
| Editorial | frontend | magazine → apps/magazine |
| Travel site | where is mail? | one shared worker in both groups |
| External verified mail worktree | current project | mail at the worktree path, both groups, its own HEAD |
| Outside | startup | no injection |

## Example L0 from an active worktree

```text
Example Studio / mail · Mail delivery
Active: /tmp/example-wt/mail-fix
Canonical: /work/studio/services/mail
Groups: travel, editorial
Worktrees: /work/studio/.worktrees
Read the active checkout's instructions before editing.
Callers: wh dependencies mail --reverse
```

A root view would instead name Travel as default and list Editorial. The [hold lifecycle](.workspace-harness/knowledge/holds.md) appears as a pointer on the booking view only. No command here should fetch remote data.
