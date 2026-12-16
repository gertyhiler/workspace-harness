# Skills and client integration

The first usable CLI must run without an agent. The planned top-level skills directory will ship four packages: workspace-init for first inventory, workspace-onboard for a new project, workspace-audit for drift and workspace-update for a reviewed change. Each invokes CLI operations and explains the manual equivalent. Skills grant no extra authority.

## Installation design for 0.5

Use [SkillsX](https://github.com/gertyhiler/skillsx) as the recommended installer. In a disposable consumer, initialize its registry if needed. Register the trusted WH repository as a Git source, select a verified release revision, install the desired package from its matching path, then verify the registry and restart the client. This template is for a future release containing those packages.

```sh
skillsx source wh --url https://github.com/gertyhiler/workspace-harness.git --ref main
skillsx install workspace-init --source wh --path skills/workspace-init --revision "$WH_RELEASE_SHA"
skillsx verify
```

Repeat for each selected skill. Keep versions pinned and record the visible client inventory. WH's executable remains independent of SkillsX. [Environment contract](../spec/environment.md) covers capability ownership.

## Contributor harness

Use [Project Harness](https://github.com/gertyhiler/project-harness) as the audit baseline. Stage 0 covers repository routing, Make commands, synthetic tests, docs CI and local checks. The versioned contributor registry pins 42 packages. Native role definitions are configuration examples until exercised on the target client. Restore the contributor environment from this checkout with Node 22+ and network access.

```sh
npx --yes @gertyhiler/skillsx@0.2.2 restore
npx --yes @gertyhiler/skillsx@0.2.2 verify
python3 -IB .agents/skills/processes/setup-workflows/scripts/audit.py --root .
```

Inspect the source revisions before restoring into a trusted agent environment. Installed packages stay ignored. Before product implementation audit the Go toolchain, probe roles and enforce candidate-specific Git checks. The design package does not establish a complete Project Harness rollout.
