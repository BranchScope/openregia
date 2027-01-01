#!/usr/bin/env bash
# Go commands inside Docker: nothing to install on your computer.  Usage: ./dev.sh go test ./...
export MSYS_NO_PATHCONV=1
root="$(cd "$(dirname "$0")" && (pwd -W 2>/dev/null || pwd))"
exec docker run --rm -v "$root/backend:/src" -v "$root/locales:/locales:ro" -v openregia-gomod:/go/pkg/mod -v openregia-gocache:/root/.cache/go-build ${DEV_ARGS} -w /src golang:trixie "$@"
