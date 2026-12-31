#!/usr/bin/env bash
# Node commands inside Docker: nothing to install on your computer.  Usage: ./fe.sh npm run build
# Live development on http://localhost:5173 (uses the OpenRegia already running):  FE_ARGS="-p 5173:5173" ./fe.sh npm run dev
export MSYS_NO_PATHCONV=1
root="$(cd "$(dirname "$0")" && (pwd -W 2>/dev/null || pwd))"
exec docker run --rm -e OPENREGIA_API="${OPENREGIA_API:-http://host.docker.internal}" -v "$root/frontend:/src/frontend" -v "$root/locales:/src/locales" -v "$root/scripts:/src/scripts" -v "$root/backend:/src/backend" -v "$root/rust:/src/rust" -v openregia-node-modules:/src/frontend/node_modules ${FE_ARGS} -w /src/frontend node:lts-alpine "$@"
