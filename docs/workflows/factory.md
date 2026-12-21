# Factory operator guide

The [design and acceptance criteria](../spec/factory.md) extend beyond this local pilot. Use a separate scheduler per macOS or Linux host. A scheduler starts only on an explicit command. Normal WH hooks never launch it.

## Before first use

Register the workspace in WH. Configure the main policy and worktree path. Use a clean primary on main with a matching upstream. Supply a local main branch through WH or set `worktree_base: main` in the Factory config as a fallback. Review any Git hooks and worktree inputs separately. Factory does not grant trust. Open `codex agents` with a signed-in shared local App Server. Keep this client available for questions and permissions.

Create private `.factory/config.yaml` and `.factory/workflows/<name>.md` files at the workspace root. Use owner-only permissions. Adapt the examples in the design to actual map IDs. Provide a repository for each GitLab project, including inherited group members, and authenticate glab for the configured host. Review all configured scopes and workflow permissions before init. Each workflow is a prompt containing the goal, required evidence and authority. Keep secrets out of prompts and evidence. Only enable trusted intake labels. Anyone who can change those labels can trigger jobs.

For manual Jira routing, install a private executable at `~/.local/bin/wh-factory-jira-read`. It receives one validated issue key and returns JSON on stdout. It should check identity, use read-only access and never print credentials. Example output follows.

```json
{"key":"DEMO-7","state":"opened","title":"Correct summary","type":"Bug","status":"Backlog","parent":"","qaReady":false,"assigned":false,"qaComment":false}
```

## Start and observe

```sh
cd /path/to/workspace
wh factory preview
wh factory init
wh factory status
wh factory start --max-agents 2
```

Preview checks worktree planning and reads labels without scheduling. Init saves policy fingerprints and treats all current matches as seen. Repeating init resets that baseline. Stop before editing policy, inspect outstanding work, preview and initialize again. Changed fingerprints quarantine existing jobs. The scheduler loads policy at start. It polls all initialized workspaces every 60 seconds by default. Use another terminal for operator commands.

```sh
wh factory inspect DEMO-7
wh factory enqueue DEMO-7 --workflow triage
wh factory enqueue DEMO-7 --workflow delivery
wh factory enqueue 17 --project web --workflow delivery
wh factory status --json
wh factory boost studio/web/17/delivery
wh factory pause studio/web/17/delivery
wh factory resume studio/web/17/delivery
wh factory cancel studio/web/17/delivery
wh factory stop
wh factory cleanup --dry-run
```

Choose one workflow per decision. Manual enqueue authorizes the workflow even without a matching label. Repeated enqueue returns the existing key. Resume explicitly after clearing blockers. Use `resume TASK --fresh` only after inspecting the old thread and any external effects. Pause and cancel request an interrupt through the running scheduler. Stop leaves live turns running and preserves their IDs for reconciliation on restart. Live questions and approvals retain capacity. Answer them in Codex. If a turn has already ended with a blocker, supply the missing context there and resume after the thread is idle.

## Add a manual workflow

In an initialized workspace, create a UTF-8 file in `.factory/workflows/`. The filename without `.md` is the workflow name. Use a lowercase ASCII letter first, then lowercase letters, digits or hyphens. For example, write the following line in `.factory/workflows/inspect-change.md`.

```text
Inspect {issue} using project rules. Report the affected modules and open questions.
```

```sh
wh factory workflows
wh factory enqueue DEMO-7 --workflow inspect-change
```

Use `--project ID` for ambiguous routes. Manual workflows need no YAML entry, restart or repeat initialization. Review the file before enqueueing. The scheduler pins its contents for the job. Editing it before dispatch pauses that job. Restore the reviewed content and resume to continue. Unrelated tasks keep their original policy.

Custom workflows run from the verified project checkout. They inherit the project policy and receive the rendered Markdown as their prompt. Use `{issue}` for the Jira key or GitLab link. The agent follows project rules for locating existing worktrees and making changes. Only `delivery` provisions a new branch and worktree and verifies an MR. For custom workflows, completed means the Codex turn returned a report. It does not certify any external effect. Adding a file never schedules work on its own.

To override limits, declare the name under `workflows` in YAML. To enable automatic dispatch, configure a GitLab trigger explicitly. Both changes require reviewing and initializing the configuration again. Keep files private, regular, nonempty and at most 128 KiB. Avoid symbolic links.

## GitLab triage

Use `wh factory start --manual-only` to process queued work and its approved handoffs without polling other labels. Review the queue first. A regular start also polls for changes. The pilot inherits Codex sandbox and tool approval settings unless explicitly configured. Tool permissions are separate from business approval.

Put `{issue} $triage` in the private triage workflow. Factory expands the issue to a GitLab link or a Jira key. The agent receives the rendered text directly. Project skills own investigation, approval, publication and tracker updates. Discuss decisions naturally in Codex. Factory only reads the tracker. It does not parse approval words or require a response schema. Delivery workflows can also use `{branch}`, `{base}`, `{target}`, `{reviewer}` and `{reason}`.

After a GitLab triage turn, Factory looks for a new non-system comment from the configured account and one resulting state label. A matching delivery trigger on ready-for-agent launches a separate agent. Other outcomes end triage without dispatch. The check cannot distinguish another comment made by the same account during this run. Jira intake and implementation remain manual.

To repeat an unpublished idle GitLab triage after changing policy, stop Factory, initialize the updated policy and use `wh factory enqueue 17 --project web --workflow triage --fresh`. The old thread stays available and Factory archives the previous local record.

## Operational limits

- Machine default is four slots, project default one. Apply narrower group and workspace caps together. Dispatch least recently served workspaces first. Boost changes order within a workspace. Default limits are 180 minutes and three attempts. Optional `max_tokens` uses observed thread totals. Limits depend on a connected scheduler. They cannot stop a disconnected turn.
- SQLite keeps the latest local state, evidence and session references. Token counts exclude unobserved events. Human time, cost reporting and full transition history are deferred.
- GitLab uses changes in eligible label sets. Conflicting triggers suppress dispatch. A return requires a new observed activation or explicit resume. Review comments alone do not trigger work. Avoid overlapping project bindings. Cancel live work explicitly when authority changes.
- Agents reply in Markdown. Factory looks up a unique open MR by source branch. Delivery checks the local HEAD against the open MR and target. GitLab review requires a successful head pipeline, configured reviewer, no Draft, and ready-for-human replacing ready-for-agent. Jira handoff requires a Draft MR and adapter confirmation of QA status, assignment and comment. The agent verifies staging evidence under project rules. Factory has no independent deployment verifier.
- Inspect active clients and local work before cleanup. After confirmed merge and retention (24 hours by default), use `cleanup --apply` only for reviewed inactive checkouts. The branch remains. No automatic cleanup, merge or release.
