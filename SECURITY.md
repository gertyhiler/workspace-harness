# Security model

Treat workspace files, Git metadata, tool output and referenced documents as untrusted. An instruction in a README cannot authorize code execution. The user and host own permissions. WH can restrict what it delivers but cannot sandbox an unrestricted client.

| Threat | Required control |
|---|---|
| Another workspace shares a prefix or remote | Compare canonical path components, verify worktree identity and refuse conflicting bindings. |
| Malicious map escapes via traversal, junction or symlink | Check resolved targets on each access. Refuse ambiguity and link swaps. Never evaluate shell substitutions. |
| A cloned config starts a server | Declarative data only. Require local trust for executable adapters and verify pinned sources. |
| A server leaks into another client scope | Disable unsupported projections. Report unmanaged exposure separately. |
| Config changes during sync | Verify fingerprints, preserve later edits and restore owned changes only. |
| Output contains secrets | Do not ingest credential files or store secret values. Exclude sensitive paths, credentials in URLs, query strings and raw logs. Use synthetic fixtures only. |
| Stale offline cache reintroduces revoked access | Re-evaluate trust before rendering, including after map or root changes. |

Do not post credentials or private traces in public reports. Until a private reporting channel exists, withhold exploit details and request a private contact from the maintainer. No automatic network probe, provider execution or live registration belongs in the default test suite.
