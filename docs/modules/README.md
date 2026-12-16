# Module map

- cmd/wh delegates to internal/app. The CLI defines the JSON envelope, exit codes and query views.
- internal/model owns portable paths, strict YAML decoding, graph checks and deterministic matching. go.yaml.in/yaml/v3 exposes syntax nodes for validation. golang.org/x/text supplies Unicode normalization and case folding.
- internal/app/local.go selects the canonical binding, checks linked Git worktrees and maintains disposable observations. The map remains authoritative.
- adapters.go renders the bounded hook and manages native integration files. sync.go reconciles a separate profile per scope and journals managed changes.
- team.go owns explicit transfers and local diagnostics. schedule.go renders platform jobs and checks receipts.
- scripts/checks contains contributor-only fixtures, client probes and benchmarks. See [testing](../TESTING.md) for prerequisites and gaps.
