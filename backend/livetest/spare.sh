#!/usr/bin/env bash
# A second, empty server for the standby tests (t18.py, t86.py), with the program built by ci.sh.   ./spare.sh | ./spare.sh rm   (L=3 for copy number 3)
export MSYS_NO_PATHCONV=1
W=$(cd "$(dirname "$0")/../.." && (pwd -W 2>/dev/null || pwd)); N=openregia-ci${L:-}-spare NET=openregia-test${L:-}
docker rm -f -v "$N" "$N-db" >/dev/null 2>&1; docker volume rm "$N" >/dev/null 2>&1
[ "${1:-}" = rm ] && exit 0
docker run --rm --user 0 -v "$N:/d" --entrypoint chown openregia-base 100:101 /d
docker run -d --name "$N-db" --network "$NET" --network-alias openregia-ci-spare-db -e POSTGRES_USER=openregia -e POSTGRES_PASSWORD=openregia -e POSTGRES_DB=openregia postgres:17-alpine >/dev/null
port=(); [ -n "${L:-}" ] || port=(-p 127.0.0.1:18093:8080)
docker run -d --init --user 100:101 --name "$N" --network "$NET" --network-alias openregia-ci-spare ${port[@]+"${port[@]}"} -e DATABASE_URL='postgres://openregia:openregia@openregia-ci-spare-db:5432/openregia?sslmode=disable' -e CLOUDFLARE_API=http://openregia-ci-tool:5577 \
  -e SETUP_CODE=off -v openregia-ci-bin:/app -v "$N:/var/openregia" -v "$W/frontend/dist:/app-web:ro" -e WEB_DIR=/app-web -v "$W/locales:/app-locales:ro" -e LOCALES_DIR=/app-locales --entrypoint /app/openregia openregia-base serve >/dev/null
for _ in $(seq 1 30); do docker exec "$N" /app/openregia healthcheck >/dev/null 2>&1 && break; sleep 1; done
docker logs "$N" 2>&1 | tail -1
