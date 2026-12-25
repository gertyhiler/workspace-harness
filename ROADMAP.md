# Roadmap

Milestones describe capability gates, not release dates. Each row includes all earlier gates. The implementing agent runs the checks, fixes regressions within scope and records the tested revision, environment and remaining gaps. It does not wait for a human between authorized engineering steps. Publishing, installing into a live workspace and human acceptance remain distinct actions.

| Stage | Deliverable | Evidence required to exit |
|---|---|---|
| 0 · design | Charter, field audit, alternatives, ADRs, v1 schema draft, command contract, synthetic workspace | Fresh setup, schema and negative tests, example path and link checks, reproducible design archive. No runtime claim. |
| 0.1.0 | Go CLI, local init and attach, config loader, discover/scan, map, resolver, context, local Git facts | Run [navigation cases](docs/TESTING.md) on Linux, macOS and Windows, including external worktrees and offline startup. Show no repository writes. Measure warm latency and prompt size. |
| 0.2.0 | Codex and OpenCode integration, one global entry per client, progressive disclosure | Replay startup fixtures and run real client probes. Demonstrate root, repo, resume, outside, nested and duplicate-hook behavior. Record supported client versions. |
| 0.3.0 | Skills, MCP and roles, SkillsX bridge, drift detection and scoped sync | Compare desired, installed and client-visible inventory. Exercise conflicting pins, missing adapter, rollback, user edits, no cross-workspace leakage and empty second diff. |
| 0.4.0 | Team clone/bootstrap, remote attach, doctor, refresh and optional scheduling | Recreate a clean machine from a synthetic remote, preserve dirty and existing checkouts, diagnose partial failure, uninstall schedules on each OS. |
| 0.5.0 | Bundled init, onboard, audit and update skills plus contributor and operator guides | Install with SkillsX into a disposable consumer. Rehearse manual and agent routes. Review generated diffs against the gold map. Run [pilot protocol](docs/workflows/pilots.md). |
| 0.6.0 | Opt-in primary checkout maintenance and offline dependency warnings | Verify fast-forward safety, identity checks, scheduler receipts and preservation of local changes. |
| 0.7.0 | Remote project references and optional Project Harness inspection | Check checkout transitions, offline resolution, provider failures and partial reports. |
| 0.8.0 | Add and remove projects | Exercise offline previews, guided registration, dependency checks and checkout recovery. |
| 0.9.0 | Compact Codex and OpenCode startup | Verify root, project, linked worktree, warning and overflow cases without injecting inventory. |
| 0.10.0 | Group-aware project navigation and local search feedback | Verify scoped role resolution, bounded startup maps, checkout availability, history retention and opt-out. |
| 0.11.0 | Workspace inventory and scoped worktree roots | Verify mixed binding states, inheritance, conflicting memberships and old maps. |
| 0.12.0 | Trusted checkout inputs and worktree lifecycle | Validate inheritance, ignored destinations, external Git hooks, interrupted operations, rollback and safe removal. |
| 0.13.0 | Linked checkout maintenance | Prove exact-head checks, preservation, pins, reports, schedule and opt-in checkpoints. |
| 0.14.0 | One host daemon for maintenance and compiled providers | Check single ownership, cancellation, receipt validation, user services and rollback. |
| 1.0.0 | Stable formats, migration guide, reproducible examples, packaging and support matrix | Resolve pilot findings, obtain operator acceptance, document rollback and compatibility, test signed or checksummed release artifacts on clean machines. |

## Release track

Target GitHub Releases for versioned archives and checksums, then Homebrew and WinGet. Reserve neither a package name nor a command globally until checking collisions. Publish English source and reference docs with a Russian onboarding path. Use SemVer for the CLI and separately version persisted schemas and machine output. During 0.x publish breaking-change notes and migration fixtures.

## Factory · 0.15–0.20

Factory ships with WH on macOS and Linux. Version 0.16 added CI handoff and 0.17 added staged GitLab review. Version 0.18 unifies issue selection under CEL. Version 0.19 moves workflow sequencing and CI waits into private configuration. Version 0.20 adds local workpads, managed session accounting and a per-workspace intake switch. The [Factory specification](docs/spec/factory.md) defines an opt-in module for the existing CLI. Test five approved issues through verified handoff, including recovery and operator interaction. The [event contract](docs/adr/0009.md) separates adapter support from full operator acceptance.

## Deferred experiments

- HTTP and AMQP first, then optional gRPC, OpenAPI and package edges. Compare against direct search before enabling. No full AST graph in the core.
- Cached activity, task hints and MCP results only after measuring accuracy, cost, staleness and privacy. No automatic current task.
- Claude Code, Orca and an MCP facade over the same query logic after adapter evidence. No duplicate resolver.

See [decisions](docs/adr/README.md) and [verification](docs/TESTING.md).

## Implementation status

The 0.1–0.10 features are included in the 0.10.0 early-access release. See [verification evidence and remaining gates](docs/TESTING.md#local-05-candidate-evidence). The daily primary checkout job has run on macOS and Linux. Operator acceptance remains open.

**Windows: end-to-end operation unverified.** GitHub Actions has run the Go tests and build on Windows. The downloadable Windows amd64 CLI, agent integration and Task Scheduler lifecycle still need a native operator trial. This remains on the roadmap and does not block early access.
