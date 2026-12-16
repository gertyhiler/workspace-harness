---
name: workspace-onboard
description: Add a repository to an existing Workspace Harness map, including routing evidence and dependencies. Use for onboarding one project.
---

# Workspace onboard

1. From the intended root run `wh projects --json` and `wh discover --json`. Compare canonical paths and active worktrees. A linked checkout belongs to its primary project. Never merge clones by URL alone.
2. Inspect the target README, AGENTS.md and relevant API or import evidence. Propose a single projects/<id>.yaml with a unique lowercase ID, name, root-relative path with forward slashes, short description, role and groups. Add only verified aliases, directed dependencies by ID and optional instruction or knowledge pointers. Keep document bodies in their original locations.
3. Apply the authorized map diff, preserving other edits. Run `wh scan`, `wh resolve ID` and `wh dependencies ID --reverse`. Check `wh context --cwd CHECKOUT` and a shorthand query in the parent group. Report ties as candidates. Read the destination instructions before any subsequent project work.
