#!/usr/bin/env bash
# Throwaway instance for the automated tests, separate from the one you look at in the browser.
#   ./ci.sh            build and start from scratch (visible at http://localhost:18090)
#   ./ci.sh keep       build and keep the data
#   ./ci.sh build      build and nothing else
#   L=3 ./ci.sh start  start from scratch copy number 3, without building: all.sh keeps several of them, each in a network of its own
export MSYS_NO_PATHCONV=1
here=$(cd "$(dirname "$0")" && pwd); W=$(cd "$here/../.." && (pwd -W 2>/dev/null || pwd)); N=openregia-ci${L:-} NET=openregia-test${L:-}
if [ "${1:-}" != start ]; then
  docker run --rm -v "$W/backend:/src" -v openregia-gomod:/go/pkg/mod -v openregia-gocache:/root/.cache/go-build -v openregia-ci-bin:/out -w /src golang:trixie sh livetest/build.sh ${RACE:+-race} || exit 1
  { [ -n "${BASE:-}" ] || docker build -q --target base -t openregia-base "$W" >/dev/null; } && docker build -q -f "$W/carrier/Dockerfile" -t openregia-carrier "$W" >/dev/null || exit 1
  [ "${1:-}" = build ] && exit 0
fi
docker network inspect "$NET" >/dev/null 2>&1 || docker network create "$NET" >/dev/null || exit 1
docker rm -f "$N-app" "$N-carrier" >/dev/null 2>&1
own() { docker run --rm --user 0 $(for v in "$@"; do echo "-v $N-$v:/d/$v"; done) --entrypoint chown openregia-base 100:101 $(for v in "$@"; do echo "/d/$v"; done); }
if [ "${1:-}" != keep ]; then
  (umask 077; head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n' > "$here/.pass${L:-}") # password of the test administrator: admin@example.test
  docker rm -f -v "$N-db" >/dev/null 2>&1; docker volume rm "$N-data" >/dev/null 2>&1
  docker run -d --name "$N-db" --network "$NET" --network-alias openregia-ci-db -e POSTGRES_USER=openregia -e POSTGRES_PASSWORD=openregia -e POSTGRES_DB=openregia postgres:17-alpine >/dev/null
fi
own data bots updates # what is shared with the program, the bots and the updater
docker run -d --name "$N-carrier" --network "$NET" --network-alias openregia-ci-carrier --network-alias carrier -v "$N-carrier:/carrier" --read-only openregia-carrier >/dev/null || exit 1
port=(); [ -n "${L:-}" ] || port=(-p 127.0.0.1:18090:8080)
T=openregia-ci-tool # the pretend services of the tests: the same name in every network
docker run -d --init --user 100:101 --name "$N-app" --network "$NET" --network-alias openregia --network-alias openregia-ci-app ${port[@]+"${port[@]}"} \
  -e FIND_PROGRAM_URL=http://openregia-ci-tool:9158/ -e DATABASE_URL='postgres://openregia:openregia@openregia-ci-db:5432/openregia?sslmode=disable' \
  -e SETUP_CODE=off -v openregia-ci-bin:/app -v "$N-data:/var/openregia" -v "$N-bots:/bots" -v "$N-updates:/updates" -v "$N-carrier:/carrier:ro" \
  -v "$W/frontend/dist:/app-web:ro" -e WEB_DIR=/app-web -v "$W/locales:/app-locales:ro" -e LOCALES_DIR=/app-locales \
  -e ACME_DIRECTORY=http://$T:9164/ -e LRCLIB_URL=http://$T:9099 -e PUSH_HOSTS=http://$T:9101 -e RELEASES_URL=http://$T:9102/ -e FILES_URL=http://$T:9102/%s/docker-compose.yml -e TELEGRAM_API=http://$T:9103 \
  -e LIVE_ADDRESSES="twitch=rtmp://$T:1951/live youtube=rtmp://$T:1952/live facebook=rtmp://$T:1953/live" -e SPEECH_URL=http://$T:9109/ -e ALEXA_CERTS=http://$T:9110/ \
  -e TWITCH_CHAT=tcp://$T:9106 -e YOUTUBE_API=http://$T:9107/ -e GOOGLE_AUTH=http://$T:9107/auth/ -e YOUTUBE_UPLOAD=http://$T:9107/upload/ -e KICK_API=http://$T:9108/ -e RADIO_BROWSER_URL=http://$T:9182 -e CLOCK_URL=http://$T:9105 -e MUSICBRAINZ_URL=http://$T:9104/ws/2 -e COVER_ART_URL=http://$T:9104/caa -e ACOUSTID_URL=http://$T:9104/acoustid \
  --entrypoint /app/openregia openregia-base serve >/dev/null || exit 1
for _ in $(seq 1 60); do docker exec "$N-app" /app/openregia healthcheck >/dev/null 2>&1 && exit 0; sleep 1; done
docker logs --tail 5 "$N-app"; exit 1
