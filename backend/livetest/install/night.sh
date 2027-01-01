#!/usr/bin/env bash
# The update by itself, all the way round and with real containers: a good version, one where the stations are not heard, one that does
# not start. It makes the images here, and plays the part of GitHub, of the registry, of Telegram and of the mail.
#   N=name PORT=18552 DIR=/a/folder/of/its/own bash night.sh [up|good|silent|dead|gone|rm]       all of them, if it is not told which
# It needs openregia-base, openregia-carrier and openregia-ci-tool, like ci.sh.
set -u
export MSYS_NO_PATHCONV=1
: "${N:?}" "${DIR:?}"; P=${PORT:-18552}; here=$(cd "$(dirname "$0")/../../.." && pwd); w() { (cd "$1" && (pwd -W 2>/dev/null || pwd)); }
case $N in openregia|openregia-ci*) echo "choose another name"; exit 1 ;; esac
R=127.0.0.1:$((P+5)); F=127.0.0.1:$((P+6)); mkdir -p "$DIR/www" "$DIR/radio"; W=$(w "$DIR"); ok=0; bad=0
check() { if eval "$2"; then ok=$((ok+1)); echo "  ok  $1"; else bad=$((bad+1)); echo "  FAIL $1"; fi; }
dc() { (cd "$DIR/radio" && docker compose "$@"); }
[ -s "$DIR/pass" ] || head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n' > "$DIR/pass"
tool() { docker run --rm --init --network "${N}_default" -v "$(w "$here/backend/livetest"):/t:ro" -e ADMIN_PASS="$(cat "$DIR/pass")" -e H=openregia -e PYTHONPATH=/t -e PYTHONDONTWRITEBYTECODE=1 -w /tmp -i openregia-ci-tool python3 -u "$@"; }
mine() { sed -e "s#ghcr.io/branchscope/openregia#$R/openregia#g" -e "s#https://github.com/\$REPO/releases/download#http://$F/dl#g" -e "s#^name: openregia\$#name: $N#" "$1"; } # the files of a version, which ask here and not on the internet

image() { # image VERSION [what is wrong with it]
  docker run --rm --cpus 6 -v "$(w "$here/backend"):/src" -v openregia-gomod:/go/pkg/mod -v openregia-gocache:/root/.cache/go-build -v "$W:/out" -w /src golang:trixie go build -ldflags "-X openregia/internal/core.Version=$1" -o /out/openregia ./cmd/openregia || exit 1
  { echo "FROM openregia-base"; echo "COPY openregia /usr/local/bin/openregia"; echo "COPY web /app/web"; echo "COPY locales /app/locales"; echo "ENV CERT_DIR=/certs"
    case "${2:-}" in silent) echo 'USER root'; echo 'RUN p=$(command -v liquidsoap) && mv $p $p.real && printf "#!/bin/sh\ncase \"\$*\" in *--check*) exit 0 ;; esac\nsleep 2; exit 1\n" > $p && chmod 755 $p'; echo 'USER liquidsoap' ;; dead) echo 'ENV DATABASE_URL_BROKEN=1' ;; esac
    echo 'HEALTHCHECK --interval=60s --start-interval=2s --start-period=60s --timeout=6s --retries=3 CMD ["openregia", "healthcheck"]'
    if [ "${2:-}" = dead ]; then echo 'ENTRYPOINT ["sh", "-c", "sleep 1; exit 1"]'; else echo 'ENTRYPOINT ["openregia"]'; fi; echo 'CMD ["serve"]'; } > "$DIR/Dockerfile"
  rm -rf "$DIR/web" "$DIR/locales"; cp -R "$here/frontend/dist" "$DIR/web"; cp -R "$here/locales" "$DIR/locales"
  docker build -q -t "$R/openregia:$1" "$W" >/dev/null && docker push -q "$R/openregia:$1" >/dev/null || exit 1
  docker tag "$N-updater" "$R/openregia:updater-$1"; docker push -q "$R/openregia:updater-$1" >/dev/null
  local t; t=$(mktemp -d); mkdir -p "$t/o/nginx" "$DIR/www/dl/v$1"; files "$t/o"; tar -C "$t" -czf "$DIR/www/dl/v$1/openregia-install.tar.gz" o; rm -rf "$t"
}
files() { # the files of a version, in a folder
  mine "$here/docker-compose.yml" | sed "s#^      KEY_DIR: /keys.*#&\n      RELEASES_URL: http://files:8000/releases.json\n      TELEGRAM_API: http://files:8000#" > "$1/docker-compose.yml"
  mine "$here/openregia.sh" > "$1/openregia.sh"; cp "$here/.env.example" "$1/"; cp "$here"/nginx/* "$1/nginx/"
}
out() { # out VERSION...: what is on "GitHub"
  local l=; for v in "$@"; do l="$l,{\"tag_name\":\"v$v\",\"name\":\"OpenRegia $v\",\"body\":\"- one\",\"html_url\":\"https://github.com/x/$v\",\"published_at\":\"2027-01-01T10:00:00Z\"}"; done; echo "[${l#,}]" > "$DIR/www/releases.json"
}

up() {
  docker run -d --name "$N-registry" -p "$R:5000" registry:2 >/dev/null; docker run -d --init --name "$N-files" -p "$F:8000" -v "$W/www:/www" -v "$(w "$here/backend/livetest/install"):/s:ro" openregia-ci-tool python3 -u /s/outside.py >/dev/null
  docker build -q -t "$N-updater" "$(w "$here/updater")" >/dev/null || exit 1
  docker tag openregia-carrier "$R/openregia:carrier-2"; docker push -q "$R/openregia:carrier-2" >/dev/null
  image 1.7.0; out 1.7.0; mkdir -p "$DIR/radio/nginx"; files "$DIR/radio"
  local inside; inside=$(w "$DIR/radio"); case "$inside" in [A-Z]:*) inside=/run/desktop/mnt/host/$(printf %s "${inside%%:*}" | tr A-Z a-z)${inside#*:} ;; esac
  printf '%s\n' "COMPOSE_PROJECT_NAME=$N" POSTGRES_PASSWORD=secret SETUP_CODE=off "TZ=${TZ_OF:-UTC}" OPENREGIA_VERSION=latest "HTTP_PORT=127.0.0.1:$P" "HTTPS_PORT=127.0.0.1:$((P+1))" "STREAM_PORT=127.0.0.1:$((P+2))" "SHOUTCAST_PORT=127.0.0.1:$((P+3))" "SFTP_PORT=127.0.0.1:$((P+4))" COMPOSE_PROFILES=updates "HERE=$(w "$DIR/radio")" "HERE_INSIDE=$inside" > "$DIR/radio/.env"
  docker tag "$R/openregia:1.7.0" "$R/openregia:latest"; docker tag "$N-updater" "$R/openregia:updater-latest"; docker push -q "$R/openregia:latest" >/dev/null; docker push -q "$R/openregia:updater-latest" >/dev/null
  dc up -d --wait || exit 1
  docker network connect --alias files "${N}_default" "$N-files"
  for t in t1 t2; do tool "/t/$t.py" 2>&1 | grep "FAIL\|^---"; done
  tool /t/install/night.py set
}
turn() { # turn VERSION RESULT: waits for the night to come, with somebody listening
  dc exec -T openregia sh -c "[ ! -f /updates/night.json ] || sed -i 's/\"at\":\"20[0-9][0-9]/\"at\":\"2020/' /updates/night.json" # it was another night
  rm -f "$DIR/www/heard.txt"; docker rm -f "$N-ear" >/dev/null 2>&1
  docker run -d --init --name "$N-ear" --network "${N}_default" -v "$(w "$here/backend/livetest/install"):/s:ro" openregia-ci-tool python3 -u /s/night.py ear >/dev/null; sleep 5
  local began; began=$(date +%s); tool /t/install/night.py wait "$1" "$2"; check "$2: it ended as it should" '[ $? = 0 ]'; echo "    $(( $(date +%s) - began )) s"; docker stop -t 3 "$N-ear" >/dev/null; docker logs "$N-ear" 2>&1 | tail -3 | sed 's/^/    /'
  docker exec "$N-files" cat /tmp/told.txt | tail -40 | sed 's/^/    | /'; docker exec "$N-files" sh -c ': > /tmp/told.txt'
}
version() { docker inspect -f '{{.Config.Image}}' "$(dc ps -q openregia)"; }

good() { image 1.7.1; out 1.7.1 1.7.0; turn 1.7.1 heard; check "1.7.1 is on" '[[ $(version) = *:1.7.1 ]]'; check "who followed latest goes on following it" 'grep -qx "OPENREGIA_FOLLOWS=latest@1.7.1" "$DIR/radio/.env"'; }
silent() { image 1.7.2 silent; out 1.7.2 1.7.1; turn 1.7.2 back; check "1.7.1 is on again" '[[ $(version) = *:1.7.1 ]]'; check "its files too" 'grep -qx OPENREGIA_VERSION=1.7.1 "$DIR/radio/.env" && [ -z "$(ls -d "$DIR"/radio/.before.* 2>/dev/null)" ]'; }
dead() { image 1.7.3 dead; out 1.7.3 1.7.2 1.7.1; turn 1.7.3 back; check "1.7.1 is on again" '[[ $(version) = *:1.7.1 ]]'; }
gone() { out 1.7.4 1.7.1; turn 1.7.4 missing; check "1.7.1 is still on" '[[ $(version) = *:1.7.1 ]]'; }
remove() {
  docker rm -f "$N-ear" "$N-files" "$N-registry" "$N-updating" >/dev/null 2>&1; [ ! -f "$DIR/radio/docker-compose.yml" ] || dc --profile updates --profile bots down -v --remove-orphans
  docker images --format '{{.Repository}}:{{.Tag}}' | grep -e "^$R/" -e "^$N-updater:" | xargs -r docker rmi >/dev/null; docker volume ls -q | grep "^${N}_" | xargs -r docker volume rm >/dev/null
}
for x in ${1:-up good silent dead gone rm}; do case $x in up|good|silent|dead|gone) echo "== $x"; $x ;; rm) remove ;; esac; done
echo "--- $ok ok, $bad failed"; [ $bad = 0 ]
