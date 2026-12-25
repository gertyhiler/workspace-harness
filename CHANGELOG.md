# Changelog

User-facing changes for published Early Access releases. See [GitHub Releases](https://github.com/gertyhiler/workspace-harness/releases) for archives, checksums and full release notes.

## [0.20.0](https://github.com/gertyhiler/workspace-harness/releases/tag/v0.20.0) · 2026-12-25

- Track decisions, proofs, managed sessions and observed usage in a private Markdown workpad. Recheck linked jobs without dispatching work.
- Pause future automatic polls per workspace with `wh factory intake off`. Jobs already accepted can still run. Configure an optional full-review limit across linked workflows.
- [Upgrade from 0.19](docs/workflows/factory.md#upgrade-from-019). Opening the queue adds local tables. Review adapter changes before reinstalling hooks. Live client coverage and human acceptance remain separate checks.

## [0.19.0](https://github.com/gertyhiler/workspace-harness/releases/tag/v0.19.0) · 2026-12-23

- Breaking Factory change. Configure workflow capabilities and CEL transitions in private YAML. Drain 0.18 before [migration](docs/workflows/factory.md#process-migration). The former CI modes and reconciliation commands have been removed.
- Persist verified workflow outcomes, independent verdicts and distinct candidate and deployment waits. Verify GitLab publication, reviewer handoff and optional Jira notification with provider reads.
- Synthetic coverage includes repair, restart, cancellation and separate integration revisions. Production rollout and human acceptance remain operator decisions.

## [0.18.0](https://github.com/gertyhiler/workspace-harness/releases/tag/v0.18.0) · 2026-12-23

- **Breaking Factory change.** Before upgrading, stop scheduling and [migrate trusted routes](docs/workflows/factory.md#selector-migration). Legacy triggers and user JQL are rejected. Keep the previous binary for rollback.
- Use typed CEL selectors across GitLab, Jira, GitHub Issues and private Projects. Configure field bindings, gates, branch conventions and feedback in workspace YAML.
- Preserve event cursors, holds and job identities while baselining the reviewed selection. Issue polling uses overlapping updates and regular full reconciliation.

## [0.17.0](https://github.com/gertyhiler/workspace-harness/releases/tag/v0.17.0) · 2026-12-23

- Opt into [separate GitLab review and release assessment](docs/workflows/factory.md#separate-gitlab-review-and-release-assessment). Verify published verdicts, return actionable findings to the implementer and check the actual handoff before completion.
- Recover a rejected repair session after verifying the previous turn and checkout. Inspect legacy jobs with `wh factory reconcile`.
- Support OpenCode 1.19.6 and 2.5.1 with one adapter. Reinstall the managed plugin from the same executable path. Local edits remain protected.
- Migration: staged `check-release` CLI requests require both `--mr` and `--sha`. Register all staged workflows before initialization. Review any existing workflow named `ci-review` before upgrading.

## [0.16.0](https://github.com/gertyhiler/workspace-harness/releases/tag/v0.16.0) · 2026-12-23

- Hand off pending CI to [Factory](docs/workflows/factory.md#ci-handoff) without keeping a model turn or slot. Repair failures in the original thread. Verify the exact candidate in a separate review thread.
- Opt into owner-gated release checks, verified GitLab verdicts and per-stage counters. Existing routes retain their policy until explicitly updated.

## [0.15.0](https://github.com/gertyhiler/workspace-harness/releases/tag/v0.15.0) · 2026-12-22

- Run the optional [Factory](docs/workflows/factory.md) in the WH daemon. One scheduler and database per user, with independent source polling and workspace, group and project limits.
- Configure GitHub Projects, GitHub Issues, GitLab and Jira in the consumer workspace. Inspect effective settings with `wh factory plan`. Use CEL for normalized activity and selector conditions.
- Existing maintenance-only installs retain their configuration. Private pilot users must migrate databases and trust offline before replacing the executable. Windows supports the CLI without Factory or daemon operation.

## [0.14.0](https://github.com/gertyhiler/workspace-harness/releases/tag/v0.14.0) · 2026-12-22

- Run existing main, scan and worktree schedules in one opt-in [user daemon](docs/workflows/daemon.md) on macOS and Linux.
- Inspect planned units and the runtime heartbeat. Preserve previous timers for rollback. No automatic migration.
- The public binary includes maintenance. Factory remains a separate pilot.

## [0.13.0](https://github.com/gertyhiler/workspace-harness/releases/tag/v0.13.0) · 2026-12-21

- Inspect linked checkouts, pin exceptions and opt into scheduled reconciliation on macOS or Linux.
- Preserve uncertain integrations. Remove only verified clean worktrees and try normal local branch deletion.
- Read local JSON reports and receive deduplicated desktop reminders after 24 hours without observed progress.
- Choose checkpoint behavior per repository. Defaults preserve existing maps and leave automatic publication disabled.

## [0.12.0](https://github.com/gertyhiler/workspace-harness/releases/tag/v0.12.0) · 2026-12-20

- Create and safely remove task checkouts under the scoped worktree root.
- Share ignored links, copies and directories across trusted checkouts. Preview drift, recover per checkout and opt into Git post-checkout preparation.
- Existing maps remain valid. Review [adoption and platform limits](docs/workflows/worktree.md) before enabling inputs.

## [0.11.1](https://github.com/gertyhiler/workspace-harness/releases/tag/v0.11.1) · 2026-12-20

- Mark the current binding in `wh workspaces --json`, including nested roots and verified external worktrees. Use `--cwd PATH` to inspect another directory.

## [0.11.0](https://github.com/gertyhiler/workspace-harness/releases/tag/v0.11.0) · 2026-12-20

- List all registered workspace roots with `wh workspaces --json`, including missing or invalid bindings.
- Override the default worktree root by group or project. Resolve the effective path with `wh resolve ID --json`.
- Existing maps remain compatible. [Upgrade from 0.10.0](docs/workflows/operator.md#upgrade-from-0100).

## [0.10.0](https://github.com/gertyhiler/workspace-harness/releases/tag/v0.10.0) · 2026-12-20

- Resolve roles relative to a group or project and show checkout availability.
- Include selected project metadata in startup context within 2,048 UTF-8 bytes.
- Record local search feedback and review repeated misses with `wh suggestions`. Set `WH_QUERY_LOG=0` to disable logging.
- Existing maps remain compatible. [Upgrade from 0.9.0](docs/workflows/operator.md#upgrade-from-090).

## [0.9.0](https://github.com/gertyhiler/workspace-harness/releases/tag/v0.9.0) · 2026-12-19

- Shorten Codex and OpenCode startup output and direct agents to explicit lookups.

## [0.8.0](https://github.com/gertyhiler/workspace-harness/releases/tag/v0.8.0) · 2026-12-19

- Add guided project registration, recoverable removal, explicit purge and Fish completions.

## [0.7.0](https://github.com/gertyhiler/workspace-harness/releases/tag/v0.7.0) · 2026-12-19

- Support remote project references and optional Project Harness inspection.

## [0.6.0](https://github.com/gertyhiler/workspace-harness/releases/tag/v0.6.0) · 2026-12-16

- Add opt-in primary checkout maintenance and offline warnings.
