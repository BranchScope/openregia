#!/usr/bin/env bash
# Comandi Node dentro Docker: sul PC non serve installare nulla.  Uso: ./fe.sh npm run build
# Sviluppo dal vivo su http://localhost:5173 (usa il gestionale già acceso):  FE_ARGS="-p 5173:5173" ./fe.sh npm run dev
export MSYS_NO_PATHCONV=1
root="$(cd "$(dirname "$0")" && (pwd -W 2>/dev/null || pwd))"
exec docker run --rm -e OPENREGIA_API="${OPENREGIA_API:-http://host.docker.internal}" -v "$root/frontend:/src" -v openregia-node-modules:/src/node_modules ${FE_ARGS} -w /src node:lts-alpine "$@"
