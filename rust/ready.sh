#!/usr/bin/env bash
# What only the release of 2.0 does: it writes the number in the code, and takes away the server in Go. ./ready.sh 2.0.0
# The tests go on using one small program in Go, as a caller that somebody else wrote: backend/livetest/caller.
set -e
v=${1:?the version}
cd "$(dirname "$0")/.."
sed -i "s/^ARG VERSION=.*/ARG VERSION=$v/" Dockerfile
sed -i "s/^version = \".*-dev\"/version = \"$v\"/" rust/Cargo.toml
sed -i "s/^version = \"2.0.0-dev\"/version = \"$v\"/" rust/Cargo.lock
git rm -rq --ignore-unmatch backend/cmd backend/internal dev.sh check-liq.sh rust/ready.sh
node scripts/locales.mjs prune >/dev/null
git add -A Dockerfile locales rust/Cargo.toml rust/Cargo.lock
grep -q "^## $v\$" CHANGELOG.md || { echo "CHANGELOG.md says nothing about $v"; exit 1; }
