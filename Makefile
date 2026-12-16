PY := .venv/bin/python
ifeq ($(OS),Windows_NT)
PY := .venv/Scripts/python.exe
endif
GATE := $(PY) scripts/checks/gate.py
.PHONY: help doctor setup worktree-setup dev stop fmt check test verify build clean
help:
	@echo "setup/worktree-setup: provision checkout venv from pinned dependencies"
	@echo "doctor: inspect setup | dev: inspect example | stop: no services"
	@echo "fmt: normalize schema JSON | check: validate docs, schemas and map"
	@echo "test: contract tests | verify: check then test"
	@echo "build: create dist/spec.zip | clean: remove dist/spec.zip only"
setup worktree-setup:
	uv venv --python 3.12 --allow-existing
	uv pip sync --require-hashes --python $(PY) scripts/checks/requirements.txt
doctor:
	@uv run --offline --python 3.12 python scripts/checks/gate.py doctor
dev fmt check test verify build clean:
	$(GATE) $@
stop:
	@echo "Stage 0 runs no services."
