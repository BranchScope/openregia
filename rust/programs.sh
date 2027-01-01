#!/bin/sh
# Builds openregia-video for the computers of people: ./programs.sh FOLDER [SYSTEM...]. It runs in the stage "cross" of the Dockerfile.
set -e
to=$1
shift
[ $# -gt 0 ] || set -- windows-amd64 darwin-arm64 darwin-amd64 linux-amd64 linux-arm64
mkdir -p "$to"
for s in "$@"; do
	case $s in
	windows-amd64) t=x86_64-pc-windows-gnu end=.exe ;;
	darwin-arm64) t=aarch64-apple-darwin end= ;;
	darwin-amd64) t=x86_64-apple-darwin end= ;;
	linux-amd64) t=x86_64-unknown-linux-musl end= ;; # it runs on every Linux
	linux-arm64) t=aarch64-unknown-linux-musl end= ;;
	*) echo "$s?" >&2 && exit 1 ;;
	esac
	# The Macs want a signature, which the linker puts: touching the program afterwards would break it.
	case $s in darwin-*) strip=none ;; *) strip=symbols ;; esac
	CARGO_PROFILE_RELEASE_STRIP=$strip CARGO_PROFILE_RELEASE_LTO=${CARGO_PROFILE_RELEASE_LTO:-fat} CARGO_PROFILE_RELEASE_CODEGEN_UNITS=1 \
		cargo zigbuild --release --locked -p helper --target "$t"
	gzip -9 -n <"${CARGO_TARGET_DIR:-target}/$t/release/openregia-video$end" >"$to/openregia-video-$s.gz"
done
