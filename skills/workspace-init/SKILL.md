---
name: workspace-init
description: Build the first Workspace Harness map for an approved root or bind a reviewed team map. Use when setting up a workspace from scratch.
---

# Workspace init

1. Check `wh --version`, the intended root and `wh context --cwd ROOT --json`. A parent binding may be active. Confirm the requested boundary before creating a nested workspace. Preserve existing maps.
2. For an approved existing local map run `wh attach MAP ROOT`. For an empty setup run `wh init ROOT` once. Inspect `wh discover --cwd ROOT --json`. Review candidate repositories, their README summaries and local instructions only as needed. Exclude secrets, generated trees and unrelated roots.
3. Present a minimal map diff. In workspace.yaml set a stable ID and name. Add groups/<id>.yaml with id and name. Add projects/<id>.yaml with id, name, path, description, role and groups. Use portable root-relative paths, lowercase kebab IDs and explicit memberships. Choose defaults only from established preferences.
4. Write approved entries to the map alone. From ROOT run `wh scan`, `wh projects` and `wh context` from a representative checkout. Capture unresolved aliases and gaps. Leave remote fetches, hooks and profile installation for separate authorized steps.
