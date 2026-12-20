# Support

Start with the [setup guide](README.md#manual-setup) or the [operator guide](docs/workflows/operator.md). For a suspected vulnerability, use the [private reporting route](SECURITY.md#report-a-vulnerability).

| Symptom | First check |
|---|---|
| No context on startup | Run `wh context` from the same directory. Check the adapter path, restart the client and verify hook trust. Outside a registered workspace, silence is expected. |
| Wrong checkout or missing worktree | Compare `wh context` with `git rev-parse --show-toplevel`. Run `wh scan` from the workspace root after moving worktrees. |
| Several backends match | Inspect `wh resolve backend --group GROUP` and the declared dependencies. Exit 4 preserves ambiguity. |
| Missing skills | Inspect `wh sync --dry-run` in the intended scope and compare the client's visible inventory. Check project-owned packages separately. |
| Uncertain Git freshness | Check `wh main` and the last successful fetch. An offline status cannot confirm the current remote revision. |

If the problem persists, [search existing issues](https://github.com/gertyhiler/workspace-harness/issues) and open a bug report with the smallest synthetic reproduction you can provide. Use the [studio example](examples/studio/README.md) when possible. For a feature request, describe the workflow and the result you expected.

Public issues are visible to everyone. Replace local paths, repository names and hostnames with invented examples. Keep credentials, session transcripts, raw command output and private maps out of public posts.
