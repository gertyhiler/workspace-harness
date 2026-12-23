# Operator guide · 0.18.0

Build with Go 1.25+ and have Git on PATH. Use a stable binary location before installing hooks. Keep a separate Git repository for each shared map. Check the [format](../spec/config.md) and review source, paths, knowledge pointers and origins before binding it. Separate copies can be bound to different roots. Only the innermost registered root applies.

## Install the CLI

Download the archive for your operating system and CPU from [v0.18.0](https://github.com/gertyhiler/workspace-harness/releases/tag/v0.18.0) along with `SHA256SUMS`. Use amd64 for Intel or AMD x86-64 and arm64 for Apple Silicon or Linux ARM64. The archives contain an unsigned binary, the MIT license and a synthetic studio example. Git is required for repository operations. No hooks or schedules are installed by extracting the archive.

For example, on Apple Silicon run these commands in the download directory after checking that the destination does not contain another `wh` installation.

```sh
archive=wh_0.18.0_darwin_arm64.tar.gz
grep "  $archive$" SHA256SUMS | shasum -a 256 -c - &&
  mkdir -p wh-demo && tar -xzf "$archive" -C wh-demo &&
  mkdir -p "$HOME/.local/bin" &&
  install -m 755 wh-demo/wh "$HOME/.local/bin/wh"
"$HOME/.local/bin/wh" --version
```

On Linux select the matching Linux archive and use `sha256sum -c -`. For Windows amd64 compare `Get-FileHash .\wh_0.18.0_windows_amd64.zip -Algorithm SHA256` with the matching line in SHA256SUMS before extracting. The Windows build is experimental. Client integration and Task Scheduler have not been verified on Windows.

To try the extracted example on macOS or Linux, change to the extracted directory and run:

```sh
export WH_HOME="$(mktemp -d)"
./wh attach examples/studio/.workspace-harness examples/studio
./wh resolve booking --cwd examples/studio
unset WH_HOME
```

## Upgrade from 0.10.0

Existing maps work unchanged. Update the CLI on each machine before adding [group or project overrides](../spec/config.md#worktree-roots). Run `wh workspaces --json` and check `wh resolve ID --cwd ROOT --json` for each affected project. Remove the new group and project fields before reverting to an older reader.

## Upgrade from 0.9.0

Existing maps remain compatible. For Homebrew installations run `brew update`, then `brew upgrade gertyhiler/tap/wh` and check `wh --version`. Restart clients and check hook trust. The startup message now includes selected project metadata within 2048 bytes. Human-readable resolve output is compact. Use `--json` for scripts. Review [local search history and opt-out](#review-local-search-feedback) before use.

## Try it without client changes

Run from the WH checkout. This uses a disposable local registry. The fixture already contains the portable map. Git repositories in the example are placeholders, so doctor should report missing checkouts.

```sh
go build -o dist/wh ./cmd/wh
export WH_HOME="$(mktemp -d)"
dist/wh attach examples/studio/.workspace-harness examples/studio
dist/wh context --cwd examples/studio
dist/wh resolve 'сайт студии' --cwd examples/studio
dist/wh resolve backend --cwd examples/studio
dist/wh context --cwd examples/studio/services/reservations
dist/wh scan --cwd examples/studio
dist/wh doctor --cwd examples/studio
unset WH_HOME
```

The site is web. Backend returns booking and billing with exit 4. The reservations view contains a pointer to the lifecycle note. The agent should read it only when relevant. Run each line separately in a shell that stops on nonzero status. Discard the temporary registry when finished.

PowerShell equivalent for the first lookup in a fresh shell:

```powershell
go build -o dist/wh.exe ./cmd/wh
$env:WH_HOME = Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString())
./dist/wh.exe attach examples/studio/.workspace-harness examples/studio
./dist/wh.exe resolve frontend --cwd examples/studio
Remove-Item Env:WH_HOME
```

## Adopt a workspace

- Start with `wh init ROOT` and review `wh discover --cwd ROOT`. Write one YAML per group and project. Use `wh scan` from ROOT after worktree or map changes. This updates cached observations and verified external worktree bindings. The resolver reads the live map. Missing, moved and unmapped repositories require operator reconciliation.
- Alternatively use `wh attach MAP ROOT` with a trusted local directory. For a reviewed HTTPS Git URL use `wh clone URL ROOT` for a new directory or `wh attach URL ROOT` for an existing one. Both clone only the map to .workspace-harness. An invalid clone is retained for inspection, unbound. Review future map changes in that checkout before merging.
- From ROOT inspect `wh bootstrap`. Only `wh bootstrap --apply` clones missing projects using an optional credential-free HTTPS `origin` on each project. Skips existing checkouts, refuses conflicts and may complete partially. Inspect each result before retrying. Git authentication and URL rewriting follow local Git configuration.
- `wh refresh ID --dry-run` previews a fetch. `wh refresh ID` updates remote-tracking branches only after matching the configured origin. Without ID it tries all projects. No checkout, pull, pruning or cleanliness assumption. `wh doctor` compares local HEAD with the local upstream and includes the last recorded successful transfer when available. A timestamp cannot prove a branch is still current.
- `wh schedule install` previews daily local scans using launchd, systemd user timers or Windows Task Scheduler. Add `--refresh` to include remote fetches. Repeat with `--apply` only for the desired scope. Jobs require the same user, registry environment and Git on PATH. Custom shell-only variables may be absent. A changed map digest blocks execution until reinstallation. Preview `wh schedule remove` then use `--apply` before moving a root or binary. If the scheduler fails inspect the reported receipt and native job state before retrying.

## Connect the client

Startup includes a bounded map of responsibilities, the workspace root, the active checkout and the configured worktree root. Start navigation with WH. On a miss use ordinary repository discovery. Use `wh context` for instructions, worktree policy pointers and primary warnings. Use `wh resolve QUERY`, `wh projects` and `wh dependencies ID` for discovery. Remove duplicate legacy context emitters after checking parity. Keep unrelated hooks.

Preview `wh adapter install codex` or `wh adapter install opencode`. Review the reported path, back up the client configuration locally and repeat with `--apply`. Restart and review native hook trust. Check the emitted workspace in a new session from root, a checkout and outside all roots. In Codex review /hooks. OpenCode uses the server context plugin. One installation per client home covers all registered roots. A hook provides navigation only. For removal replace install with remove and follow the same preview and apply steps.

## Scope a capability

Put requests in capabilities.yaml beside workspace.yaml. This example makes a role available at the root and in one project.

```yaml
capabilities:
  - id: inspector
    client: opencode
    kind: role
    version: v1
    targets: [workspace, "project:web"]
```

1. Run `wh sync --dry-run --json` in each intended scope. Exit 5 on missing trust includes the approval ID and local trust_file. Review each source manually. Keep authority and credentials outside the map.
2. Prepare a dedicated absolute directory containing only inspector.md in native role format. For Codex use inspector.toml. For a local stdio MCP use server.json with an absolute executable in command and a non-secret string array in args. For skills point to the installed [SkillsX](../agents/README.md) package directory. WH checks its registry and invokes skillsx verify. Only reviewed non-secret files belong in these directories. Profiles and journals retain copies.
3. Run `wh fingerprint DIR --json`. Merge the approval into the local JSON object at trust_file using the exact printed ID and digest. For example `{"workspace/opencode/role/inspector@v1":{"source":"/absolute/role","sha256":"REPLACE"}}`. Project approval uses a separate key. The digest pins descriptor bytes. Executable versions and their dependencies require independent verification.
4. Repeat preview, then `wh sync --json`. Keep the journal ID. Verify a zero-change preview. Start `wh launch opencode` or `wh launch codex` from that directory. WH selects OPENCODE_CONFIG_DIR or a separate CODEX_HOME. Codex may need separate sign-in. WH never copies authentication files. Inspect visible inventory after restart and compare an unrelated scope. Client-global settings, project-native tools and the process environment may remain visible. Managed scopes are not a sandbox.
5. Use `wh sync --rollback ID` in the same scope to revert the latest unchanged managed transaction. On drift, compare manually and preserve user edits. To retire a capability remove the request, preview and sync each affected scope. Remove scheduled jobs and hooks before retiring a binding. Back up the registry before manually removing its entry.

Review the [pilot protocol](pilots.md) before activating any real workspace.

## Keep primary checkouts current

Use trusted repositories only. Keep task branches and edits in linked worktrees. Run `wh main pin /absolute/path/to/first /absolute/path/to/second`, inspect the full list and repeat with `--apply`. Optionally prepare a private, trusted `main.gitconfig` alongside the bindings before pinning for fetch-only credential helper selection. Its digest is pinned too. Never store credentials there. Use the normal user configuration paths visible to the scheduler.

Review `wh main all --json`, then use `wh main all --apply` during an idle period. Verify each row. Resolve divergence, blocked files or missing access manually. Use `wh main install --apply` for daily maintenance. Run `wh main remove --apply` before changing the list or removing the binary. Deleting the local main policy after removal disables inspections and startup warnings. Removing the schedule does not undo fast-forwards.

## Project registration and Fish

Run `wh add --help` for the interactive and scripted [project commands](../spec/cli.md#project-lifecycle-08). Use `wh remove ID` for recoverable removal. Review the printed checkout and map paths before confirming.

Homebrew installs Fish completions. For a standalone install, run these commands in Fish and start a fresh shell:

```fish
mkdir -p ~/.config/fish/completions
wh completion fish > ~/.config/fish/completions/wh.fish
```

The script supplies command and flag suggestions without reading private maps or contacting remotes.

## Review local search feedback

Run `wh suggestions` or `wh suggestions --json` inside the workspace. Review the spelling, active project, groups and follow-ups before editing an alias. Suggestions are advisory and never mutate the map.

- WH records `resolve` and successful explicit project `context` lookups in daily JSONL files under `$XDG_STATE_HOME/workspace-harness/search/<workspace-key>/` (default `~/.local/state/workspace-harness/search/`). Windows and `WH_HOME` follow [state locations](../spec/config.md). The key separates workspace roots and IDs. No home-relative fallback to a repository.
- Events include UTC time, active project, groups, command, result, match scope and kind when available, candidate count and selected project. Query text is limited to short project terms. Paths, URLs, common credential forms and long inputs are excluded from the query field. Avoid sensitive terms. Set `WH_QUERY_LOG=0` for sessions that must not write search history. Logging is best-effort and may be unavailable in a read-only sandbox. Hooks and bare `wh context` do not log.
- A session key is derived from `WH_SESSION_ID`, otherwise `CODEX_THREAD_ID`. Use a unique ID per interactive session. Without one only counts are available. A follow-up is the next recorded project selection in that session within five minutes from the same active project and groups. WH cannot see a repository opened solely with shell tools.
- Three misses (no match or suggestion) for the same term and context surface in the report. At least two follow-ups must agree with no conflicting target to suggest an alias destination. A follow-up is a hint, not proof of intent.
- New files use mode 0600 on Unix. WH reads the latest 30 UTC calendar days and expires older daily files on the next logged lookup for that workspace. To forget a workspace's search history, remove only its dated JSONL files. No telemetry is transmitted.

## Checkout inputs and Git worktrees

Follow the [adoption, recovery and removal guide](worktree.md) for version 0.12.
