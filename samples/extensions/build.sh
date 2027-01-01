#!/usr/bin/env bash
# Makes the packages of these extensions in dist/, each with the tools of its own language, inside Docker:  ./build.sh [name…]
set -e
export MSYS_NO_PATHCONV=1
here=$(cd "$(dirname "$0")" && (pwd -W 2>/dev/null || pwd)); cd "$here"; mkdir -p dist
with() { docker run --rm -v "$here:/w" -w "/w/$1" "${@:2}"; }
[ $# -gt 0 ] || set -- clean-titles earthquakes jingle-record
for n in "$@"; do
	if [ -f "$n/Cargo.toml" ]; then
		with "$n" -e CARGO_TARGET_DIR=/tmp/t "${RUST:-rust:1-slim}" sh -c 'rustup -q target add wasm32-wasip1 && cargo build -q --release --target wasm32-wasip1 && cp /tmp/t/wasm32-wasip1/release/program.wasm .'
	elif [ -f "$n/go.mod" ]; then
		with "$n" -e GOOS=wasip1 -e GOARCH=wasm golang:1.26-alpine go build -trimpath -ldflags='-s -w' -o program.wasm .
	else
		# Javy puts an engine for JavaScript and the program together: https://github.com/bytecodealliance/javy
		with "$n" node:26-bookworm-slim sh -c 'npx -y esbuild main.ts --bundle --format=esm --target=es2022 --outfile=/tmp/main.js --log-level=warning && node ../javy.mjs /tmp/javy && /tmp/javy build -o program.wasm /tmp/main.js'
	fi
	rm -f "dist/$n.zip"
	with "$n" alpine sh -c "apk add -q zip && zip -q -9 ../dist/$n.zip extension.json program.wasm"
	ls -l "dist/$n.zip" | awk '{print $5, $NF}'
done
