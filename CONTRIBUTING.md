# Contributing

The current deliverable is a spec package. Install Git and uv. GNU Make is optional on Windows. From the checkout root:

```sh
make setup
make doctor
make verify
make build
```

Native Windows or any shell with uv:

```text
uv venv --python 3.12 --allow-existing
uv pip sync --require-hashes scripts/checks/requirements.txt
.\.venv\Scripts\python.exe scripts/checks/gate.py verify
.\.venv\Scripts\python.exe scripts/checks/gate.py build
```

On POSIX the equivalent interpreter is .venv/bin/python. Use a dedicated virtual environment for this checkout. Setup uses network for missing Python packages. After setup the gate is offline. For an existing linked worktree run `make worktree-setup` there. It prepares independent dependencies and never copies credentials. The development target prints the example inventory. There is no long-running service. Clean only removes the design archive.

See [engineering standards](docs/CODING_STANDARDS.md) and [delivery](docs/workflows/delivery.md). Keep pilot-specific artifacts out of shared files. Verify before opening a change.
