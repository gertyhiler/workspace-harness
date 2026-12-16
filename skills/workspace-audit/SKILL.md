---
name: workspace-audit
description: Audit Workspace Harness routing, Git freshness and capability drift without applying changes. Use for troubleshooting or pre-rollout review.
---

# Workspace audit

1. Capture `wh --version` and `wh context --json` in the root and affected directory. Verify workspace, active checkout, instruction paths and dependency candidates. Use `wh resolve QUERY --group GROUP` for disputed terms. Exit 4 is a tie.
2. Compare `wh discover` against `wh projects`. Run `wh doctor --json` and `wh sync --dry-run --json` for each requested scope. These may run local SkillsX verification. Report missing tools, pin conflicts, managed drift and uncertain remote freshness separately. Use `wh bootstrap` only for preview.
3. Keep probes offline. Do not scan, refresh, install hooks, read credentials, launch servers or repair state. Redact private paths in shared reports. Identify evidence, smallest corrective action and verification for each discrepancy. Separate projected tools from actual client visibility.
