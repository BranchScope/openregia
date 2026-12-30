#!/usr/bin/env bash
# Throwaway instance for the automated tests, separate from the one you look at in the browser.
#   ./ci.sh            build and start from scratch (visible at http://localhost:18090)
#   ./ci.sh keep       build and keep the data
export MSYS_NO_PATHCONV=1
W=$(cd "$(dirname "$0")/../.." && (pwd -W 2>/dev/null || pwd))
docker run --rm -v "$W/backend:/src" -v openregia-gomod:/go/pkg/mod -v openregia-gocache:/root/.cache/go-build -v openregia-ci-bin:/out -w /src golang:trixie go build ${RACE:+-race} -o /out/openregia ./cmd/openregia || exit 1
docker build -q --target base -t openregia-base "$W" >/dev/null || exit 1
docker network inspect openregia-test >/dev/null 2>&1 || docker network create openregia-test >/dev/null
docker rm -f openregia-ci-app >/dev/null 2>&1
docker run --rm --user 0 -v openregia-ci-bots:/d --entrypoint chown openregia-base 100:101 /d # the secret of the bots
docker run --rm --user 0 -v openregia-ci-updates:/d --entrypoint chown openregia-base 100:101 /d
if [ "$1" != keep ]; then
  (umask 077; head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n' > "$(dirname "$0")/.pass") # password of the test administrator: admin@example.test
  docker rm -f -v openregia-ci-db >/dev/null 2>&1; docker volume rm openregia-ci-data >/dev/null 2>&1
  docker volume create openregia-ci-data >/dev/null
  docker run --rm --user 0 -v openregia-ci-data:/d --entrypoint chown openregia-base 100:101 /d
  docker run -d --name openregia-ci-db --network openregia-test -e POSTGRES_USER=openregia -e POSTGRES_PASSWORD=openregia -e POSTGRES_DB=openregia postgres:17-alpine >/dev/null
fi
docker run -d --init --user 100:101 --name openregia-ci-app --network openregia-test --network-alias openregia -e DATABASE_URL='postgres://openregia:openregia@openregia-ci-db:5432/openregia?sslmode=disable' \
  -v openregia-ci-bin:/app -v openregia-ci-data:/var/openregia -v openregia-ci-bots:/bots -v openregia-ci-updates:/updates -v "$W/frontend/dist:/app-web:ro" -e WEB_DIR=/app-web -v "$W/locales:/app-locales:ro" -e LOCALES_DIR=/app-locales -e LRCLIB_URL=http://openregia-ci-tool:9099 -e PUSH_HOSTS=http://openregia-ci-tool:9101 -e RELEASES_URL=http://openregia-ci-tool:9102/ -e TELEGRAM_API=http://openregia-ci-tool:9103 -e LIVE_ADDRESSES="twitch=rtmp://openregia-ci-tool:1951/live youtube=rtmp://openregia-ci-tool:1952/live facebook=rtmp://openregia-ci-tool:1953/live" -e SPEECH_URL=http://openregia-ci-tool:9109/ -e TWITCH_CHAT=tcp://openregia-ci-tool:9106 -e YOUTUBE_API=http://openregia-ci-tool:9107/ -e KICK_API=http://openregia-ci-tool:9108/ -e CLOCK_URL=http://openregia-ci-tool:9105 -e MUSICBRAINZ_URL=http://openregia-ci-tool:9104/ws/2 -p 127.0.0.1:18090:8080 --entrypoint /app/openregia openregia-base serve >/dev/null
for i in $(seq 1 30); do docker exec openregia-ci-app /app/openregia healthcheck >/dev/null 2>&1 && break; sleep 1; done
docker logs openregia-ci-app 2>&1 | tail -2
