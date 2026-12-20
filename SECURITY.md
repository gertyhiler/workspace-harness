# Security policy

## Report a vulnerability

Contact [Andrew privately on Telegram](https://t.me/bananawinst). The [maintainer profile](https://github.com/gertyhiler) identifies the project owner. If you cannot use that channel, request a private contact without describing the vulnerability publicly.

Include the WH version, OS, affected command or client, expected boundary and impact. A small synthetic map and steps to reproduce help distinguish a workspace isolation problem from client configuration. Never send credentials, private repositories, real maps or full session logs. Coordinate disclosure with the maintainer before publishing details.

## Versions and local data

WH is in Early Access. Include the affected release tag and whether the behavior also occurs on the newest release if you can check safely. There is no published long-term support schedule.

Search history is local and enabled by default. See [retention and opt-out](docs/workflows/operator.md#review-local-search-feedback). Review what your agent client sends to its model provider before enabling hooks on private workspaces.

## Security model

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

No automatic network probe, provider execution or live registration belongs in the default test suite.

## Checkout input trust

[Input preparation](docs/workflows/worktree.md) grants every future revision of the bound map permission to expose workspace files in verified checkouts. Review map writers, project hooks and ignore rules before trust. Never put values into declarations. WH reads copy bytes locally and records keyed integrity tags, paths and file identities under private state. Protect the state directory and backups. Ignore rules cannot prevent explicit Git staging or access by other local programs. Shared symlinks allow writes to their sources.
