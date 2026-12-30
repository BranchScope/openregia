#!/usr/bin/env bash
# A second, empty server for the standby test (t18.py), with the program built by ci.sh.   ./spare.sh | ./spare.sh rm
export MSYS_NO_PATHCONV=1
W=$(cd "$(dirname "$0")/../.." && (pwd -W 2>/dev/null || pwd))
docker rm -f -v openregia-ci-spare openregia-ci-spare-db >/dev/null 2>&1; docker volume rm openregia-ci-spare >/dev/null 2>&1
[ "$1" = rm ] && exit 0
docker volume create openregia-ci-spare >/dev/null
docker run --rm --user 0 -v openregia-ci-spare:/d --entrypoint chown openregia-base 100:101 /d
docker run -d --name openregia-ci-spare-db --network openregia-test -e POSTGRES_USER=openregia -e POSTGRES_PASSWORD=openregia -e POSTGRES_DB=openregia postgres:17-alpine >/dev/null
docker run -d --init --user 100:101 --name openregia-ci-spare --network openregia-test -e DATABASE_URL='postgres://openregia:openregia@openregia-ci-spare-db:5432/openregia?sslmode=disable' -e CLOUDFLARE_API=http://openregia-ci-tool:5577 \
  -v openregia-ci-bin:/app -v openregia-ci-spare:/var/openregia -v "$W/frontend/dist:/app-web:ro" -e WEB_DIR=/app-web -v "$W/locales:/app-locales:ro" -e LOCALES_DIR=/app-locales -p 127.0.0.1:18093:8080 --entrypoint /app/openregia openregia-base serve >/dev/null
for i in $(seq 1 30); do docker exec openregia-ci-spare /app/openregia healthcheck >/dev/null 2>&1 && break; sleep 1; done
docker logs openregia-ci-spare 2>&1 | tail -1
