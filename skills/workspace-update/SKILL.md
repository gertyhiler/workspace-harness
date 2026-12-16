---
name: workspace-update
description: Apply a reviewed Workspace Harness map or profile update and verify the resulting scope. Use for maintenance after an audit.
---

# Workspace update

1. Inspect the current map diff and `wh context`, `wh doctor` and `wh sync --dry-run`. Keep a reversible copy of only the affected configuration. Preserve unrelated edits. Verify source, scope and exact pin before changing local trust. Team files cannot grant approval.
2. Apply only requested changes. For map edits run `wh scan` then repeat the affected resolutions. For an authorized network update run `wh refresh ID` and compare tracking and active revisions. Never switch a dirty checkout. Reinstall any scheduled job only after reviewing the changed map.
3. For an authorized profile update inspect the new dry run in the intended directory, run `wh sync --json` and retain the journal ID. Require an empty second plan. Check another root for leakage. Verify client visibility after restart using `wh launch CLIENT` only if authorized.
4. If necessary use `wh sync --rollback ID` in the same scope. Restore only your map diff and rescan. Stop on drift, retain manual changes and report any pending operator checks.
