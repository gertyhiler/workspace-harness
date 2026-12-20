# Contributing

Read the [code of conduct](CODE_OF_CONDUCT.md) and [support guide](SUPPORT.md). Use [private reporting](SECURITY.md#report-a-vulnerability) for security concerns.

## Propose a change

Search [existing issues](https://github.com/gertyhiler/workspace-harness/issues) first. For a change to the map format, CLI output or client integration, describe the intended behavior and compatibility impact before implementation. Use a focused branch. Keep fixtures synthetic and run checks with a disposable registry.

## Build and verify

Install Go 1.25+, Git and uv. GNU Make is optional on Windows. From the checkout root:

```sh
make setup
make doctor
make verify
make build
```

Native Windows or any shell with uv:

```text
go mod download
go vet ./...
go test ./...
go build -o dist/wh.exe ./cmd/wh
uv venv --python 3.12 --allow-existing
uv pip sync --require-hashes scripts/checks/requirements.txt
.\.venv\Scripts\python.exe scripts/checks/gate.py verify
.\.venv\Scripts\python.exe scripts/checks/gate.py build
```

On POSIX the equivalent interpreter is .venv/bin/python. Use a dedicated virtual environment for this checkout. Setup uses network for missing Go and Python packages. After setup the gate is offline. For an existing linked worktree run `make worktree-setup` there. It prepares independent dependencies and never copies credentials. The development target prints the CLI help. There is no long-running service. Clean removes named build outputs.

See [engineering standards](docs/CODING_STANDARDS.md) and [delivery](docs/workflows/delivery.md). Keep pilot-specific artifacts out of shared files. Verify before opening a change.

## Open a pull request

Describe the user-visible result, link the issue when available and list the checks you ran. Include a regression test for changed behavior. Update the relevant contract, example and both READMEs when a command changes. Call out any platform or client you could not exercise. Review the diff for personal data before pushing.
