PY := .venv/bin/python
ifeq ($(OS),Windows_NT)
PY := .venv/Scripts/python.exe
endif
GATE := $(PY) scripts/checks/gate.py
.PHONY: help doctor setup worktree-setup dev stop fmt check test verify build clean
help:
	@echo "setup/worktree-setup: provision checkout venv from pinned dependencies"
	@echo "doctor: inspect setup | dev: CLI help | stop: no services"
	@echo "fmt: normalize schema JSON | check: validate docs, schemas and map"
	@echo "test: contract tests | verify: check then test"
	@echo "build: compile wh and create dist/spec.zip | clean: remove known build outputs"
setup worktree-setup:
	go mod download
	uv venv --python 3.12 --allow-existing
	uv pip sync --require-hashes --python $(PY) scripts/checks/requirements.txt
doctor:
	@uv run --offline --python 3.12 python scripts/checks/gate.py doctor
dev:
	go run ./cmd/wh --help
fmt:
	go fmt ./...
	$(GATE) fmt
check:
	go vet ./...
	$(GATE) check
test:
	go test ./...
	$(GATE) test
verify:
	$(MAKE) check
	$(MAKE) test
build:
	go build -trimpath -o dist/wh ./cmd/wh
	$(GATE) build
clean:
	$(GATE) $@
stop:
	@echo "WH runs no services."
