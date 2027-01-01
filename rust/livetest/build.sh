#!/usr/bin/env bash
# The programs, in the volume where the tests look for them.
set -e
export MSYS_NO_PATHCONV=1
here=$(cd "$(dirname "$0")" && pwd)
W=$(cd "$here/../.." && (pwd -W 2>/dev/null || pwd))
# What calls the station in the tests is the one of 1.x: another program than ours has to understand it.
docker run --rm -v "$W/backend:/src" -v openregia-gomod:/go/pkg/mod -v openregia-gocache:/root/.cache/go-build -v omega-ci-bin:/out -w /src --cpus "${CPUS:-6}" golang:1.27-trixie \
	sh -c '[ -e /out/caller ] || { sh livetest/build.sh && rm -r /out/openregia /out/old-video /out/programs; }'
# The one for the computers of people: for this system, and one more.
docker image inspect omega-cross >/dev/null 2>&1 || docker build -q --target cross -t omega-cross "$W" >/dev/null
docker run --rm --cpus "${CPUS:-6}" --memory "${MEMORY:-5g}" -v "$W:/src" -v omega-cargo:/usr/local/cargo/registry -v omega-target:/target -v omega-ci-bin:/out \
	-e CARGO_TARGET_DIR=/target/cross -e CARGO_TERM_COLOR=never -e CARGO_PROFILE_RELEASE_LTO=thin -w /src/rust omega-cross sh -ec '
	here=linux-$(uname -m | sed "s/x86_64/amd64/;s/aarch64/arm64/")
	[ -e /out/old-video ] || { OPENREGIA_VERSION=0.0.1 ./programs.sh /tmp/old "$here" && gunzip </tmp/old/openregia-video-$here.gz >/out/old-video && chmod +x /out/old-video; }
	OPENREGIA_VERSION=2.0.0 ./programs.sh /out/programs "$here" windows-amd64'
# A numbered version: what is in progress never looks for a newer one.
OMEGA_ARGS="-v omega-ci-bin:/out -e OPENREGIA_VERSION=2.0.0" "$here/../dev.sh" sh -c "cargo build -p openregia ${PROFILE:+--profile $PROFILE} && install /target/${PROFILE:-debug}/openregia /out/openregia.new && mv /out/openregia.new /out/openregia"
