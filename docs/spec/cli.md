# CLI · 0.5.0

See [operator guide](../workflows/operator.md) for setup, profile trust and rollback. Resolve from the current working directory unless `--cwd PATH` is supplied. Human output defaults to compact Markdown. Queries support `--json`. Never require an LLM.

| First gate | Command | Effect |
|---|---|---|
| 0.1 | `wh init ROOT` | Create a local binding and new map skeleton. Refuse overwrite. |
| 0.1 | `wh attach MAP ROOT` | Validate an existing trusted local map and register the root without modifying project repos. |
| 0.1 | `wh discover` | Inventory candidates read-only, including Git worktrees. |
| 0.1 | `wh scan` | Rebuild the local index and propose map changes. No tracked writes. |
| 0.1 | `wh projects` | List the visible catalog. |
| 0.1 | `wh resolve QUERY [--group ID]` | Match a quoted human term, ID or role. Preserve ties. |
| 0.1 | `wh context [PROJECT] [--group ID]` | Current view or explicit expansion. Use `wh context --startup --json` for a local renderer without status walks or knowledge pointers. The renderer owns its output budget. No remote I/O. |
| 0.1 | `wh dependencies ID [--reverse]` | Direct neighbors with edge direction. |
| 0.2 | `wh adapter install CLIENT` / `wh adapter remove CLIENT` | Preview managed integration changes. Apply only with `--apply`. |
| 0.2 | `wh hook CLIENT` | Read native event on stdin. Output native response or nothing. |
| 0.3 | `wh sync --dry-run` / `wh sync` | Inspect or apply trusted managed capabilities. Never edit arbitrary source files. |
| 0.3 | `wh sync --rollback ID` | Revert unchanged owned entries from a local journal. |
| 0.4 | `wh attach URL ROOT` / `wh clone URL ROOT` | Bring the map into an existing or new layout. Clone project repos only during bootstrap. |
| 0.4 | `wh bootstrap [--apply]` | Preview or create missing checkouts from approved origins. Refuse unrelated destinations. |
| 0.4 | `wh doctor` | Report missing, stale, conflicting and unsupported items without mutation. |
| 0.4 | `wh refresh [PROJECT]` | Contact approved remotes and update local tracking metadata. |
| 0.4 | `wh schedule install` / `wh schedule remove` | Explicitly manage local scan and refresh jobs. |
| 0.3 | `wh fingerprint DIR` | Hash a dedicated local capability payload. |
| 0.3 | `wh launch CLIENT [ARGS]` | Start a client in its prepared profile. |

## Query envelope

```json
{"version":1,"status":"ambiguous","workspace":"studio","items":[{"id":"booking"},{"id":"billing"}],"warnings":[]}
```

Machine output has one JSON document on stdout, stable ordering and no color. Diagnostic text goes to stderr. Each resolved item includes its evidence and native absolute path when known. Include canonical and active paths when different. No secrets or raw environment fields.

Exit codes: 0 success, 1 operational failure, 2 invalid usage or schema, 3 no match, 4 ambiguity, 5 policy or ownership conflict. An optional provider failure can return 0 with a structured warning. The hook translates non-success into bounded host-safe diagnostics or no output and must never prevent opening a chat. Document partial writes and journal ID on failed sync. No fallback from unknown scope to a different workspace.
