# Run one user daemon

WH 0.15.0 supports macOS launchd and Linux user systemd. Use the same user that enrolled the schedules. Keep the configuration and state directories private. The foreground command supports WH_HOME for isolated tests. Service management uses the default paths only.

## Migrate registered jobs

1. Inventory the current timers and back up user service files, WH config, registration receipts and any provider databases. Verify the old binary is available for rollback. Verify that no work is currently being modified.
2. Write a regular file at `~/.config/workspace-harness/daemon.json` with mode 0600. Include only previously registered jobs. Each workspace root must be an absolute path to an existing binding.

```json
{
  "version": 1,
  "units": [
    {"kind": "main"},
    {"kind": "worktree", "root": "/home/demo/studio"},
    {"kind": "scan", "root": "/home/demo/office"}
  ]
}
```

3. Run `wh daemon plan --json` and `wh daemon install` for previews. The plan verifies manifest structure, bindings and receipt presence. A task checks its receipt and policy again when due. Disabling a timer does not revoke its receipt.
4. Stop and disable the corresponding launchd jobs or systemd timers. Move their definitions outside automatic startup directories and keep them for rollback. Keep receipts in place. Do not run the original timers in parallel. A fresh registration through legacy install commands also creates a timer. Migrate it before adding it to the manifest.
5. Run `wh daemon install --apply` from a stable binary path. Check `wh daemon status --json` after five seconds and inspect each unit. The heartbeat expires after twenty seconds. Inspect the underlying main and worktree reports for individual checkout outcomes. Installation confirms registration only. If registration fails, inspect the receipt and service manager before retrying.

Main and scan jobs run daily, worktree reconciliation every fifteen minutes. A first run can perform writes immediately. Successful schedules retain their next due time across restarts. A scan retains the refresh setting in its receipt. A daemon restart does not approve changed maps. Worktree cleanup and publication still require the existing trust and checkpoint policies. A provider compiled into a pilot can accept slots and a poll interval in seconds. Unknown providers are rejected.

## Stop and recover

Use `wh daemon run` for foreground supervision only when the service is stopped. SIGTERM or Ctrl+C requests shutdown and waits for current maintenance to finish. For upgrades, stop the service first, verify that the process has exited and preserve the original executable. Preview `wh daemon remove` and repeat with `--apply` to unregister. A changed service definition requires inspection. Restore the previous user jobs only after the daemon has exited. Never restore an old queue over newer work.

A missing binding or receipt fails the plan. At runtime that unit reports an error until the operator restores the registration and restarts the daemon. Other units continue. The changed field records the time of each transition separately from the process heartbeat. A graceful stop preserves the next deadline for work that finishes successfully. A forced termination after the service manager timeout can interrupt that write.

After a failed bootstrap, verify the saved service definition and receipt against the preview. Run `wh daemon remove --apply` before retrying installation. Removal accepts an already unloaded macOS service only when launchctl confirms the service is absent. On Linux, inspect `systemctl --user status wh-daemon` and run `systemctl --user daemon-reload` if reload failed after removal.
