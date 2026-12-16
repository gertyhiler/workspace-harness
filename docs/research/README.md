# Stage 0 field study · 2026-12-16

Three existing environments exercise different parts of this product. This report abstracts findings. It includes no organization identifiers, credentials, hostnames, private snippets or operational payloads. The public [studio fixture](../../examples/studio/README.md) is independently authored.

## Findings from direct inspection

| Environment | Mechanism observed | Failure or limitation | WH consequence |
|---|---|---|---|
| Multi-service enterprise | Global Python hook walks from the machine boundary to cwd, including above the inner Git root. A second adapter reads selected instruction files. An independent transport index connects HTTP and messaging candidates. | External linked tree was outside the boundary. A six-entry registry snapshot differed from eight on-disk services. A plugin test assumes a specific local worktree and heading. | Verify Git identity, separate inventory from descriptions and test in disposable layouts. |
| Multi-product engineering | Registered project kinds and paths, Markdown vocabulary, Node hook, runtime snapshot, per-project skill registry and a root workflow router. | An operations MCP was visible from root and one child, absent in another. Matching skill pins in two projects did not expose either skill at root. | Track native visibility, root projections and snapshot freshness separately. |
| Client portfolio | Python hook plus global fallback, worktree owner detection, per-client worktree roots, external vault pointers and separate operational systems. | One product existed in two checkouts with different histories. A similar name pointed to an unrelated site. Root and project hooks can both fire. | Store aliases and canonical identity explicitly. Deduplicate injection. Link knowledge without ingesting it. |

### Observed evidence

- Enterprise: 19 Python tests passed. The plugin passed 3 of 4 tests. The failing assertion expected an agreement heading in a machine-specific fixture. The basic doctor reported seven checks green. Those checks did not prove plugin behavior.
- Two ephemeral sessions in the same website checkout separated startup knowledge from search. Without tools the agent named the repository and revision but could not list neighboring services. With read-only local tools it traced a reservation request to a handler in six calls using directory and source search. The active backend branch was 41 commits behind the tracking ref. A separate remote check confirmed the newer ref and handler. One case cannot establish search performance.
- Both graph and transport queries appeared in prior sessions. Historical evidence does not establish which index was faster. Keep deep indexing optional and use [controlled comparisons](../TESTING.md).
- Multi-product: 80 Node tests passed and registry validation succeeded. Inspected the installed startup output separately. Client portfolio: 10 Python tests passed with the documented import path. The explicit project hook returned the root view.
- A client inventory query demonstrates registration only. No live MCP invocation, cross-platform product run or agent acceptance is claimed here.

## Prior art and adoption decisions

| Source | Relevant mechanism | Implication |
|---|---|---|
| [gita](https://github.com/nosarthur/gita) | Multi-repository status and grouping | Reuse the idea of compact inventory. Keep branch mutation outside WH. |
| [Nx](https://nx.dev/docs/features/explore-graph) | Project and task graph exploration | Offer direct and reverse relationships across independent checkouts. Treat declared, discovered and verified links differently. |
| [Git worktree](https://git-scm.com/docs/git-worktree) | Shared repository and multiple working trees | Read Git metadata instead of guessing ownership from a directory name. |
| [OpenAI harness engineering](https://openai.com/index/harness-engineering/) and [Anthropic context engineering](https://www.anthropic.com/engineering/effective-context-engineering-for-ai-agents) | Short entry points and on-demand retrieval | Make progressive disclosure testable. Do not reuse benchmark numbers from unrelated tasks. |
| [SkillsX](https://github.com/gertyhiler/skillsx) | Source revisions, package hashes and projections | Delegate installation and verification. Keep scope and client reconciliation in WH. |

## Adapter evidence and remaining proof

[Codex projects](https://learn.chatgpt.com/docs/projects) use the primary folder for automatic discovery. [Hooks](https://learn.chatgpt.com/docs/hooks) expose SessionStart. [Skill discovery](https://developers.openai.com/codex/skills/) is a separate mechanism. Test inherited settings, untrusted roots, native discovery and duplicate resume events under a temporary client home.

[OpenCode plugins](https://opencode.ai/docs/plugins/), [skills](https://opencode.ai/docs/skills/), [agents](https://opencode.ai/docs/agents/) and [MCP configuration](https://opencode.ai/docs/mcp-servers/) provide distinct extension points. The initial implementation studied used an experimental system transform. WH uses the [server plugin context hook](https://opencode.ai/docs/build/plugins/server) on OpenCode 2.5.1. Treat it as version-sensitive. Before shipping, verify exact plugin events, cwd, prompt injection and restart behavior in an isolated client. A successful plugin import is insufficient.

This is a focused comparison, not an exhaustive market survey. The remaining uncertainty is measurable integration behavior. No existing environment should be replaced on this evidence alone.
