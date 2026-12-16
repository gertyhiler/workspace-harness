# Product charter

A developer can work across independent clients, dozens of services and several agent tools on the same machine. A root chat needs the team's vocabulary. A service chat needs its immediate neighbors. A linked worktree needs the right revision and its own rules.

## Outcomes

1. A new contributor can attach an existing tree or recreate its layout from a versioned team map. A solo developer can register a directory without a server or team account.
2. A chat can resolve “our studio site”, “the storefront backend” or “who handles reservations?” with evidence. Ambiguity is visible. A stale or missing checkout is never presented as current.
3. A root session can invoke approved workflows and discover the target checkout's rules. Opening the same repository directly yields consistent routing.
4. Client-specific configuration converges to an inspectable desired state. A second sync produces no changes. Unrelated user settings survive updates and rollback.
5. Startup is local and bounded. Measure navigation quality before adding more context.

## Boundaries

WH owns the map, scope resolution, context rendering and reconciliation of managed client settings. [Project Harness](https://github.com/gertyhiler/project-harness) governs work inside a repository. [SkillsX](https://github.com/gertyhiler/skillsx) owns package installation and verification. Both integrations are optional.

WH does not choose the user's task, grant access, act as a sandbox, store credentials, mirror trackers, replace documentation, silently switch branches or deploy products. A branch ID can be a hint. Activity, MCP result caches and third-party indexes require separate experiments. No LLM, daemon, network service or external database is required for basic operation.

## Who owns the map

The CLI discovers observable facts. An optional agent studies public project entry points and proposes descriptions, edges and aliases. People resolve business terminology, trust and disputed ownership. Approval applies to the proposed map diff. Automatic scans preserve human annotations. All steps have a manual route. A working environment must survive a failed onboarding attempt.
