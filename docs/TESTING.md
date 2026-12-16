# Verification and benchmarks

Stage 0 runs `make verify` against local documents, schema drafts and a synthetic fixture. `make build` produces a deterministic ZIP for inspection. Passing these does not prove a working resolver. Later gates add Go tests, isolated integration fixtures and client probes.

## Required behavioral cases

| Case | Oracle |
|---|---|
| Root, nested root, unknown cwd | One correct workspace or empty output |
| Alias, explicit group, default role, ambiguous backend | Correct project or complete candidate set, zero guessed actions |
| Linked worktree outside root, same-origin clone, detached HEAD | Match verified worktree only and preserve its revision |
| Dirty backend, stale remote, no upstream | No writes, no false current claim |
| Shared dependency and cyclic edges | Stable deduplicated neighbors with bounded traversal |
| Duplicate hook and resume | Single context contribution per intended event |
| Vault and remote pointers | No document body, network traffic or credential output |
| Untrusted executable, symlink escape, changed config | Reject unsafe operation and preserve user state |
| Missing skill, conflicting pins, failed sync | Explain conflict, preserve pins, rollback owned changes only |
| Two clients, two unrelated roots | Compare native visible tools before and after restart in both roots |

## Experiment design

Compare direct search, L0 plus lookup, and full map injection on identical seeded tasks. Later add transport and graph providers one at a time. Freeze fixture commit, model, reasoning settings, tool permissions and client version. Use fresh chats and counterbalance order. Separate cold and warm runs. Record raw samples with no private data.

Measure routing correctness and false negatives first. Track first correct repository, calls to first relevant code, total calls including delegated work, input tokens, latency and evidence completeness. Test stale and ambiguous cases. A shorter answer with a wrong checkout fails. Report median and p95 over at least 100 warm local startup calls per OS on a 200-repository fixture. Report hardware, cache state and output bytes. Distinguish estimates from measured tokens. The 50 ms and 500–1500 token targets are provisional. Live client timing is a separate metric.

Run native Windows, Linux and macOS jobs. Include spaces, case collisions, Unicode paths, separators and permission failures. Record skipped environments explicitly. [Pilots](workflows/pilots.md) cover human evaluation.
