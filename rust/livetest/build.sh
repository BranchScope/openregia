#!/usr/bin/env bash
# The program, and the two that the tests need around it, in the volume where the tests look for them.
set -e
export MSYS_NO_PATHCONV=1
here=$(cd "$(dirname "$0")" && pwd)
W=$(cd "$here/../.." && (pwd -W 2>/dev/null || pwd))
docker run --rm -v "$W/backend:/src" -v openregia-gomod:/go/pkg/mod -v openregia-gocache:/root/.cache/go-build -v omega-ci-bin:/out -w /src --cpus 6 golang:1.27-trixie \
	sh -c '[ -e /out/caller ] && [ -e /out/old-video ] || { sh livetest/build.sh && rm /out/openregia; }'
# A numbered version: what is in progress never looks for a newer one.
OMEGA_ARGS="-v omega-ci-bin:/out -e OPENREGIA_VERSION=2.0.0" "$here/../dev.sh" sh -c "cargo build -p openregia ${PROFILE:+--profile $PROFILE} && install /target/${PROFILE:-debug}/openregia /out/openregia.new && mv /out/openregia.new /out/openregia"
