# Verification and benchmarks

Run `make setup verify build` for Go tests, vet, schema checks, contract tests, binary and deterministic specification ZIP. See [operator guide](workflows/operator.md) for disposable use.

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

## Local 0.5 candidate evidence

From a built checkout with Git, Go, Python 3.12, Codex CLI 0.178.0, OpenCode 2.5.1, SkillsX 0.2.2 and Docker on PATH:

```sh
go mod verify
go test -race ./...
sh scripts/checks/platforms.sh
python3 scripts/checks/clients.py dist/wh
python3 scripts/checks/profiles.py dist/wh
python3 scripts/checks/rehearsal.py dist/wh
python3 scripts/checks/benchmark.py dist/wh context 'hook codex'
```

- On Apple M4 Max, Darwin arm64, Go 1.27.0, 200 synthetic projects without Git, one warm-up and 100 new processes, warm filesystem cache, the root Codex event took 15.79 ms median and 17.10 ms p95. The JSON response was 4,151 bytes. Full context was 51,948 bytes. This measures local startup only. Token use, repository discovery and model performance need separate measurements.
- Local Go tests run on macOS and as a Linux ARM64 binary in an offline Alpine Git container. Windows amd64 binaries and tests are cross-built. The CI matrix covers native OS runs when triggered. Native Windows execution, other OS latency and CI results are outstanding.
- Client checks use disposable homes. A loopback model stub captures prompt markers and intentionally rejects the request. The Codex probe skips hook trust prompts only in this test home. OpenCode auxiliary requests can have zero markers. Hook fixtures replay resume and outside-root events. The profile probe checks native Codex MCP listing and OpenCode role discovery at root, an allowed project, another project and an unrelated workspace. These checks do not prove production authentication or successful tool invocation.
- Git tests redirect a synthetic HTTPS origin to a local Git fixture. They cover provisioning, remote drift, stale tracking and a dirty checkout. Scheduler tests substitute command runners for all three platforms and validate the launchd plist on macOS. Native job registration, firing and removal require disposable user sessions on each OS.
- The SkillsX rehearsal installs four packages and replays the documented operator steps with a reviewed project fixture. It checks discovery, aliases, ambiguity, membership, map restoration, skill projection and rollback. No claim of autonomous map inference, model-quality evaluation or real pilot acceptance.

## OpenCode adapter smoke test

Run `python3 scripts/checks/clients.py dist/wh opencode` with each of OpenCode 1.19.6 and 2.5.1 on PATH. Allow time for client dependency installation in a fresh home. Agent discovery must exit successfully without plugin load errors. The loopback provider rejects requests intentionally. Identify the main request by its nonempty tools and sole user message `ping`. Require a main request in both directories, one WH marker in each workspace system prompt and none in any request from the unrelated directory. Auxiliary requests may omit the marker.

## Checkout preparation

On macOS or Linux run `make setup verify build`, `go test -race ./...` and `.venv/bin/python scripts/checks/worktree.py dist/wh`. The rehearsal reads the YAML blocks in the [operator example](workflows/worktree.md), checks their schemas, creates two temporary Git repositories and verifies the effective links and copies. The Go tests exercise default and custom Git hooks, concurrent checkouts, interrupted journals and changed user files. The offline Linux container uses the cross-built CLI as WH_TEST_BINARY. Windows cross-builds check compilation only. Record real IDE and Codex checkout behavior separately.
