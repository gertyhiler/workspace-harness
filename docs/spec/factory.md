# WH Factory pilot specification

**Status — local pilot.** See the [operator guide](../workflows/factory.md) for the implemented subset and limits. This specification also describes intended recovery and acceptance criteria. Examples are synthetic.

## Operator outcome

In the morning an operator reviews five issues, settles the requirements and marks them `ready-for-agent`. The operator can then leave the queue unattended. Each issue should reach its agreed handoff or present a specific decision that requires the operator. Nobody should have to remind an agent to check CI, resume after feedback or prepare the handoff.

For example, a repository may require a non-draft merge request with green checks assigned to a reviewer. That task is complete for Factory even while the issue stays open. Another workflow may require QA handoff or verification of a deployed revision. The destination and the authority to act are separate.

## Ownership and scope

Factory is an optional Go module in this repository, shipped in the existing `wh` binary. An explicit start runs one local scheduler per machine. Ordinary WH navigation and startup hooks stay offline and work when Factory, Codex and trackers are unavailable. See [ADR 0001](../adr/0001.md), [ADR 0004](../adr/0004.md) and [ADR 0006](../adr/0006.md).

| Owner | Responsibility |
|---|---|
| Operator and tracker | Scope, priorities, authority, issues, handoff states and feedback |
| WH | Registered roots, groups, project identity, checkout context, worktree paths and trusted inputs |
| Factory | Polling, dispatch, concurrency, durable progress, retries, escalation, independent completion checks and cleanup |
| Project Harness (PH) and project instructions | Engineering practices, setup, testing, independent review and release rules |
| SkillsX | Installation and verification of skills |
| Local Codex App Server | Agent threads, turns, tools, questions and approvals |
| `codex agents` | Observe work, steer a running agent, answer questions and grant or decline permissions |

Use [Symphony](https://github.com/openai/symphony/blob/main/SPEC.md) as a reference for polling, per-issue workspaces, retries and reconciliation. Factory owns its configuration and lifecycle. The pilot assumes current PH practices. **No PH audit, version check or readiness score gates dispatch.** A missing tool or instruction encountered during execution follows the normal recovery policy. Project work remains possible without Factory.

## Workspace configuration

Discover roots through the same registry as [`wh workspaces`](cli.md#registered-workspaces). Skip unavailable bindings with a reason. Only roots with a locally authorized `.factory/config.yaml` and configured sources participate. No separate Factory registry. A startup hook, current branch, issue description or team map alone cannot opt a project in.

| Location | Contents |
|---|---|
| `<root>/.factory/config.yaml` | Sources, scope, triggers, execution settings, limits and workflow selection |
| `<root>/.factory/workflows/<name>.md` | Reusable goal, authority, expected evidence, handoff and escalation instructions |
| Machine-local private storage | Machine limits, SQLite state, logs and runtime files |

Keep personal policy outside team repositories. A later team rollout may use repository configuration and workflow documentation. Resolve provider credentials through existing machine-owned integrations. Keep secret values out of workflow text, SQLite, logs and Git. Treat tracker text as task data. Apply local trust checks before executing instructions or provisioning inputs.

### Example of a shared queue

```yaml
max_agents: 4
branch: {template: 'task-{key}', pattern: 'task-([0-9]+)\b', sources: [branch]}
gates:
  triage: '"intake" in issue.labels'
  resolved: '!("intake" in issue.labels)'
  delivery: '"approved" in issue.labels'
  handoff: '"inspect" in issue.labels'
workflows:
  triage:
    reasoning_effort: medium
  delivery:
    reasoning_effort: high
  frontend-delivery: {}
groups:
  travel:
    tracker: gitlab
    host: git.example.org
    max_agents: 3
    selectors:
      triage:
        where: '"intake" in issue.labels'
        workflow: triage
      delivery:
        where: '"approved" in issue.labels'
        workflow: delivery
projects:
  web:
    repository: travel/web
    max_agents: 2
    selectors:
      delivery:
        workflow: frontend-delivery
  booking:
    repository: travel/booking
    selectors:
      triage:
        enabled: false
```

A **source** identifies where to read issues. A **selector** selects eligible issues. A **workflow** tells the agent what to accomplish. Here each group member uses its own GitLab issue tracker. The `web` override retains the delivery condition and selects `workflows/frontend-delivery.md`. The `booking` project still receives delivery tasks. New members inherit the configured group rules within the owner's trust boundary.

- Merge named selectors field by field. Project overrides group, group overrides workspace. Inherit through WH group ancestry. Report conflicting group values that lack an explicit resolution. Never select by file order.
- Inherit Codex model, reasoning effort, sandbox and approvals by default. Resolve model and reasoning effort independently, from workspace through parent and child groups, project, workflow and finally explicit enqueue flags. Persist the selection with the job. Retries keep that selection. Only model and effort can be overridden at enqueue. An override can never widen that authority.
- Capacity limits apply together. A project limit cannot override a full machine or group.
- Resolve exact project IDs within the binding. Scope a repository source to its approved provider, host and repository. Missing or ambiguous routing blocks only affected work. Revalidate eligibility before dispatch. Reconcile changed rules before further external actions.

### Example of a project queue

Jira accepts manual entries and configured CEL selectors. A backlog status alone never dispatches work.

```yaml
projects:
  web:
    tracker: jira
    prefix: DEMO
    host: git.example.org
    repository: travel/web
workflows:
  triage: {}
  delivery: {}
```

Other WH projects remain available for permitted investigation. Reading related code does not enroll those projects or authorize changes there. The pilot executes each task against one repository.

## Workflow contract

Manual workflow names come from Markdown filenames. The built-in names `triage`, `implement` and legacy `delivery` have specialized lifecycle rules. See [implementation checkout](../workflows/factory.md#implementation-checkout) for temporary branch ownership and handoff checks. See [manual workflow registration](../workflows/factory.md#add-a-manual-workflow) for invocation, trust and completion semantics.

| Workflow | Entry | Expected outcome |
|---|---|---|
| `triage` | Configured intake label or equivalent rule | Research, relevant evidence, unresolved questions and a recommendation for the owner. A verified delivery gate starts a separate delivery thread. |
| `delivery` | Explicitly agreed work selected by label or status and assignee | Implement and validate under project rules, address confirmed findings, observe CI and reach the configured handoff. |

A workflow defines the next actor and which tracker updates are permitted. Private engineering questions go to the operator in Codex. Post to a tracker only where the workflow authorizes it. Removing Draft, merging and releasing each require applicable authority. Honor any narrower task-specific handoff.

The optional [CI handoff](../workflows/factory.md#ci-handoff) replaces the waiting step for Factory implementation and delivery jobs. An explicit final turn marker transfers ownership. Store the issue, author thread, change, source and target revisions, pipeline references, stage counters and decision in one durable job. No waiting slot or model call is permitted. Reject competing CI event rules, stale verdicts and replays. Preserve project admission, publication, label and QA gates. Gated routes require an owner decision on the displayed candidate before independent verification.

Example of `workflows/delivery.md` for a review handoff without scheduler-managed CI.

> Follow the selected checkout's instructions. Reproduce the issue, implement the agreed change, run required checks and independent review, then address findings. Publish the candidate under the project's delivery rules. Wait for required CI on that candidate. When authorized, remove Draft and request review. Record the handoff, replace the dispatch label with the review label and return the candidate identity, evidence and next actor. Stop before merge.

**Completion requires two observations.** The agent returns a readable report containing the task and workflow, result or blocker, candidate revision where applicable, check evidence, relevant tracker and change links, next actor and outstanding risks. Factory independently reads the applicable machine-verifiable conditions from authoritative systems.

For the example, check the issue transition, target repository, PR or MR identity, head revision, draft flag, required checks and requested reviewer. Invalidate stale evidence when the candidate changes. For QA verify the agreed handoff. For a release verify the actual deployed revision and required runtime checks. A successful turn, green CI or a merged branch alone cannot prove deployment. Missing evidence keeps the run open or escalates it.

## Scheduling and recovery

Poll configured sources and claim each eligible unit of work once. Use a stable provider, host, repository or project and issue identity. Record the binding, workflow and activation that caused the run. Avoid concurrent claims for the same issue across overlapping selectors. A repeated poll of an unchanged label must not reopen completed work. Explicit re-entry or new actionable feedback can resume work against the existing candidate.

Distribute slots fairly across eligible workspaces. Allow explicit priority boosts for individual issues. Within a workspace prefer CI fixes, review or QA returns, owner-unblocked tasks, new delivery and then triage. Use tracker priority and waiting time to break ties. Keep unrelated queues moving during failures.

One running task consumes one scheduler slot, including its internal subagents. Account for their usage separately. Enforce machine, workspace, applicable group and project limits together. Start with one concurrent task per repository by default. A higher limit allows parallel changes in separate worktrees. Reconcile conflicts and recheck affected evidence before integration.

### Internal states

Factory state is separate from tracker status. Persist the reason, next action and evidence for every transition.

| State | Meaning and next transition |
|---|---|
| `queued` | Eligible. Revalidate scope and acquire capacity before entering `running`. |
| `running` | Preparing, executing or verifying. Continue, wait, retry or finish. |
| `waiting_input` | Progress requires an answer, decision or permission. Reconcile the response before continuing. |
| `waiting_external` | CI, review or another dependency is outstanding. Record what event or poll can wake the run. |
| `retrying` | Transient failure. Persist attempt count and next eligible time, then requeue. |
| `completed` | Verified handoff reached. Retain evidence and track cleanup independently. |
| `failed` | Recovery exhausted. Retain the checkout and explain the next decision. |
| `cancelled` | Authority withdrawn or work cancelled. Stop further execution and preserve the checkout. |

Release capacity while genuinely blocked. Reacquire it before scheduling further work. A pending asynchronous question alone does not establish that work has stopped. Reconcile a handoff performed by the worker before interpreting disappearance of the dispatch label as cancellation.

### Codex interaction

Connect Factory and `codex agents` to the same local Codex App Server. Use one thread per task when possible. Persist thread and turn IDs. Subscribe to events and reconcile live state after reconnecting. Avoid starting another writer against an active thread. The operator can observe and intervene throughout the run.

1. Detect structured questions on asynchronous agent messages, even when `waitingOnUserInput` is absent. Correlate the reply with its question and turn. Support ordinary steering too. A shell invocation is not an answer.
2. Observe `waitingOnApproval`, the specific approval request, resolution and actual command outcome. Let the operator respond through Codex. Never grant access on the operator's behalf or retry a denial as a transient error.
3. Prefer resuming the same thread. When unavailable or out of context, start a replacement only after checking the previous writer. Supply the approved scope, completed actions, worktree, candidate, evidence, remaining work and pending decisions.

A question or approval can resume a live turn directly through the client. The pilot must measure this race with slot reuse. Until resumption can be controlled, conservatively count any turn that can resume autonomously against capacity. This proposed safeguard needs a concurrency test.

### Integration evidence and limits

A local protocol rehearsal verified two paths with a shared server and `codex agents`. A structured question received a linked answer and the agent continued in the same turn. A separate one-time command approval produced a waiting event, a resolution and a successful command result. The question arrived without a waiting flag. Repeat these probes against the deployed CLI version. They establish client interaction only. A second independent server reading the same history can encounter an active writer lock. Desktop takeover, denial handling and restart recovery still need separate verification.

### Durability and escalation

Use machine-local SQLite for claims, transitions, effective policy identity, workspace and checkout identity, branch and revisions, sessions, attempts, next wake-up, budgets, usage, pending decisions and external operation references. Keep a recovery record after each stage. The tracker remains authoritative for project work.

On restart reconcile tracker state, live sessions, Git and existing external results before dispatch. Record intent before side effects. After ambiguous failures look up the existing branch, PR, MR, comment, handoff or deployment before retrying. If the result cannot be established, stop and escalate. A restart cannot reset a budget or clear a pending approval.

| Condition | Action |
|---|---|
| Same error three times without progress | Escalate with reproduction and prior attempts |
| Time or cost limit reached | Pause for an owner decision |
| Stalled agent | Check liveness, then recover the session within retry limits |
| Service unavailable | Back off with a cap, then retry or escalate |
| Product decision, denied permission or missing capability | Explain what happened, what was tried and exactly what the operator must decide |

## Checkout lifecycle

Use WH's [worktree contract](../workflows/worktree.md) for mutations. Resolve the canonical checkout, configured base and effective worktree root. Verify revision freshness and local trust. Create a dedicated branch with `wh worktree add` semantics. Inspect partial creation after a failed hook before retrying. Preserve the primary checkout and other people's work. Do not grant trust or install hooks automatically. Current WH worktree mutation support limits this pilot to macOS and Linux.

Reuse the recorded checkout across sessions, CI waits, review, QA and rework after verifying identity. Keep it through handoff. Default cleanup eligibility begins 24 hours after confirmed merge. Cancelled and failed tasks require a manual retention decision. Preview with `wh factory cleanup --dry-run`. Recheck ownership, inactivity, cleanliness, inputs and merge evidence at removal. Use `wh worktree remove` safeguards, retain the branch and never force removal. A dirty or ambiguous checkout is preserved.

## Activity routing

The [pilot 5 guide](../workflows/factory.md#activity-and-commands) defines declarative activity rules, user services, source baselines and known review grouping limits. Treat tracker text as data unless an authorized command rule matches. Existing project approval and deployment rules remain in force.

## Operator commands

Use full task keys from status for task actions. Running WH without Factory remains supported.

| Command | Purpose |
|---|---|
| `wh factory init` | Trust existing personal configuration and baseline current matches |
| `wh factory start` | Start local orchestration and reconcile saved work |
| `wh factory stop` | Stop scheduling and preserve recoverable state |
| `wh factory status` | Show task, workflow, state, next actor, blockers, evidence, usage and session reference |
| `wh factory pause` / `wh factory resume` | Suspend and resume selected work without losing progress |
| `wh factory cleanup --dry-run` | Explain eligible checkouts and retention reasons |

## Pilot and acceptance

1. **Controlled fixtures before live trials.** Run five agreed tasks, plus a separate triage case. Verify selection, concurrency, worktree isolation and operator interaction.
2. **GitLab Issues, delivery to a reviewer.** Verify actual MR handoff, draft removal, review feedback and rework. Stop at the authorized boundary.
3. **Jira, manual queue.** Verify local execution on a managed machine, status and assignee selection, permissions and the transition to QA or an authorized release. First validate read-only access and triage. Automatic entry requires a CEL selector.
4. **Private GitHub Projects.** Verify explicit field selection, distinct area routing, isolated read-only review and successful checks on the reviewed SHA. See the [operator guide](../workflows/factory.md) for limits.

Use [synthetic rehearsals](../workflows/pilots.md) before live trials. Keep private transcripts, maps, identities and acceptance evidence outside Git. These checks define the exit criteria.

| Exercise | Required observation |
|---|---|
| Five eligible issues plus duplicate polls | Every task reaches verified handoff or a justified operator decision without manual dispatch or reminders. No duplicate work. |
| Disabled trigger, conflicting groups, unavailable root | Unaffected work continues. No out-of-scope launch. |
| Two busy workspaces, a boosted issue and one saturated project | Fair progress, visible priority and no capacity breach |
| Two tasks in one repository | Distinct branches and checkouts. Changed target triggers revalidation. |
| Async question and permission request | Operator can intervene in the same thread. Exercise approval and denial separately. Confirm no automatic approval or duplicate execution. |
| Failed CI, review return, restart during handoff | Resume from evidence without a second publication or lost decision |
| Exhausted budget, repeat error or outage | Bounded recovery, actionable escalation and progress on unrelated tasks |
| Merge, dirty checkout and cancellation | Delayed cleanup only for safe, owned checkouts |

Report intervention count and reasons, operator minutes, agent time, token usage, estimated cost where measurable, retries and handoff evidence per task. Separate required decisions from avoidable coordination. Record local checks, CI, delivery and human acceptance separately.

### Beyond the pilot

The longer-term topology is a central scheduler with workers on separate developer machines, managed laptops and servers. Preserve local trust, credentials and execution boundaries on each host. Keep scheduling and execution separable inside the single binary during the local pilot. A later dashboard can aggregate queues, questions and metrics without becoming a required step for answering an agent.

### Remaining design details

After operator trials revisit exact configuration keys, workflow result schema, trigger re-entry identity, fairness and boost mechanics, default budgets, approval wake-up accounting, CLI target selectors and safe shutdown behavior. The pilot does not require a web dashboard, distributed workers, OpenCode execution or multi-repository changes. Keep one task environment as the unit of isolation so later designs can extend it. Product analytics and PH improvement remain separate initiatives.
