# Skills and client integration

The CLI runs without an agent. [Bundled skills](../../skills) include four packages. workspace-init for first inventory, workspace-onboard for a new project, workspace-audit for drift and workspace-update for a reviewed change. Each invokes CLI operations and explains the manual equivalent. Skills grant no extra authority.

## Installation with SkillsX 0.2.2

Use [SkillsX](https://github.com/gertyhiler/skillsx) as the recommended installer. In a disposable consumer, initialize its registry if needed. Register the trusted WH repository as a Git source, select a verified release revision, install the desired package from its matching path, then verify the registry and restart the client. For a local trial in an empty disposable consumer, copy the reviewed top-level skills directory into packages inside the consumer. Then run the following commands.

```sh
skillsx init
skillsx source wh --copy-path packages
for name in workspace-init workspace-onboard workspace-audit workspace-update; do
  skillsx install "$name" --source wh --path "$name"
done
skillsx verify
```

For a published source use a separate registry and replace the placeholder with the reviewed commit. This assumes the repository has been published.

```sh
skillsx source wh --url https://github.com/gertyhiler/workspace-harness.git --ref main
skillsx install workspace-init --source wh --path skills/workspace-init --revision "$WH_RELEASE_SHA"
skillsx verify
```

Repeat for each selected skill. Keep versions pinned and record the visible client inventory. WH's executable remains independent of SkillsX. [Environment contract](../spec/environment.md) covers capability ownership.

## Contributor harness

Use [Project Harness](https://github.com/gertyhiler/project-harness) as the audit baseline. Stage 0 covers repository routing, Make commands, synthetic tests, docs CI and local checks. The versioned contributor registry pins 43 packages. Native role definitions are configuration examples until exercised on the target client. Restore the contributor environment from this checkout with Node 22+ and network access.

```sh
npx --yes @gertyhiler/skillsx@0.2.2 restore
npx --yes @gertyhiler/skillsx@0.2.2 verify
python3 -IB .agents/skills/processes/setup-workflows/scripts/audit.py --root .
```

Inspect the source revisions before restoring into a trusted agent environment. Installed packages stay ignored. Before release audit the Go toolchain, probe roles and enforce candidate-specific Git checks. The design package does not establish a complete Project Harness rollout.

Run the contributor skill `architecture-audit` only for an explicit architecture audit request. Follow [review](workflows/review.md) for normal changes. The CLI uses local Git and SQLite. Database administration, Grafana and frontend checks require a matching task.
