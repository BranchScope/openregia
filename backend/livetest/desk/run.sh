#!/usr/bin/env bash
# The desk of the Studio in a real browser, and what arrives on air from it:  ./run.sh t141.mjs
#   NET=network H=host of the program, ADMIN_PASS=password of the administrator. Without them, those of ci.sh.
# The browser is the one of the video of the README: scripts/showcase/Dockerfile.
export MSYS_NO_PATHCONV=1
here=$(cd "$(dirname "$0")" && pwd); D=$(cd "$here" && (pwd -W 2>/dev/null || pwd)); R=$(cd "$here/../../.." && (pwd -W 2>/dev/null || pwd))
docker image inspect openregia-showcase >/dev/null 2>&1 || docker build -q -t openregia-showcase "$R/scripts/showcase" >/dev/null || exit 1
NET=${NET:-openregia-test}
docker run --rm --init --name "$NET-desk" --network "$NET" --cpus 4 -e SHARE -e CI -e H="${H:-openregia-ci-app}" -e ADMIN_PASS="${ADMIN_PASS:-$(cat "$here/../.pass")}" -v "$D:/s/desk:ro" --entrypoint node openregia-showcase "/s/desk/$1" "${@:2}"
