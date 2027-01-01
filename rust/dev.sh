#!/bin/sh
# Runs a command where the Rust server is built, with limits: ./dev.sh cargo test
set -e
here=$(cd "$(dirname "$0")/.." && (pwd -W 2>/dev/null || pwd))
docker image inspect omega-rust >/dev/null 2>&1 || docker build -q -t omega-rust -f "$here/rust/dev.Dockerfile" "$here" >/dev/null
MSYS_NO_PATHCONV=1 exec docker run --rm --init --cpus "${CPUS:-4}" --memory "${MEMORY:-5g}" $OMEGA_ARGS \
	-v "$here:/src" -v omega-cargo:/usr/local/cargo/registry -v omega-target:/target -e CARGO_TARGET_DIR=/target -e CARGO_TERM_COLOR=never omega-rust "$@"
