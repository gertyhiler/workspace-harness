#!/bin/sh
# Native Go test binary in an offline Linux container. Cross-build Windows too.
set -eu
mkdir -p dist
export CGO_ENABLED=0
GOOS=windows GOARCH=amd64 go build -o dist/wh.exe ./cmd/wh
GOOS=windows GOARCH=amd64 go test -c -o dist/tests.exe ./internal/app
arch=$(docker info --format '{{.Architecture}}')
case "$arch" in aarch64|arm64) arch=arm64;; x86_64) arch=amd64;; esac
GOOS=linux GOARCH="$arch" go test -c -o dist/linux-tests ./internal/app
GOOS=linux GOARCH="$arch" go build -o dist/wh-linux ./cmd/wh
docker run --rm --network none --entrypoint /tests -e STUDIO=/studio -e WH_TEST_BINARY=/wh -v "$PWD/dist/wh-linux:/wh:ro" -v "$PWD/examples/studio:/studio:ro" -v "$PWD/dist/linux-tests:/tests:ro" alpine/git:latest -test.v
