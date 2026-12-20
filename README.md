# Workspace Harness

Open a chat in a workspace with two hundred repositories. Ask “Which backend handles reservations?” The agent should know where to look, which checkout it is reading and how to prove the answer.

**[v0.10.0 · Early Access](https://github.com/gertyhiler/workspace-harness/releases/tag/v0.10.0)** · [Download and verify](docs/workflows/operator.md#install-the-cli). [Try the CLI](docs/workflows/operator.md) · [Install skills](docs/agents/README.md) · [Verification limits](docs/TESTING.md) · [Русская версия](README.ru.md)

Workspace Harness (WH) is an independent, offline-first Go CLI for navigating multiple workspaces and preparing the agent environment for each one. One integration per client serves every registered workspace. Existing repositories can stay untouched.

## See the design in a minute

Open the [studio map](examples/studio/.workspace-harness/workspace.yaml). Its default product has a [web app](examples/studio/.workspace-harness/projects/web.yaml) and a [reservation service](examples/studio/.workspace-harness/projects/booking.yaml). A second product shares one dependency. Compare the [expected contexts](examples/studio/README.md) from the root, a repository and a linked worktree.

To build and verify locally, install Go 1.25+, Git, Make and [uv](https://docs.astral.sh/uv/), then run:

```sh
make setup
make verify
make build
```

These commands test Go and build dist/wh and a deterministic specification archive. Python is only used for contributor checks. See [contributing](CONTRIBUTING.md) for native Windows commands.

See [local search history and opt-out](docs/workflows/operator.md#review-local-search-feedback) for lookup logging, retention and `wh suggestions`.

## Navigate

- [Goals and boundaries](docs/product.md) · [Roadmap and acceptance](ROADMAP.md)
- [Architecture](docs/ARCHITECTURE.md) · [Decisions](docs/adr/README.md) · [Glossary](docs/domain/README.md)
- [Configuration](docs/spec/config.md) · [Resolution](docs/spec/context.md) · [Agent environment](docs/spec/environment.md) · [CLI](docs/spec/cli.md)
- [Evidence and prior art](docs/research/README.md) · [Tests and benchmarks](docs/TESTING.md) · [Security](SECURITY.md)

Licensed under [MIT](LICENSE).
