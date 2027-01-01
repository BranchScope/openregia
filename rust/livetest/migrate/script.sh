#!/usr/bin/env bash
# The same move done by openregia.sh, as people do it: from a command, from the button of the control panel, and back. And an update to
# something that does not start, after which everything must be as before.
#   IMAGE=omega-image ./script.sh 1.10.2       IMAGE: the image of 2.0, built from this folder
# It happens inside a Docker of its own (docker:dind), so nothing that runs on this computer is touched. What is not published yet comes
# from here: the program "docker" of the test skips the download and the signature of 2.0.0, and "curl" hands over the installation files.
set -e
export MSYS_NO_PATHCONV=1
here=$(cd "$(dirname "$0")" && (pwd -W 2>/dev/null || pwd)); W=$(cd "$here/../../.." && (pwd -W 2>/dev/null || pwd))
from=${1:-1.10.2}; IMAGE=${IMAGE:-omega-image}; D=omega-dind
inside() { docker exec -i -w /srv/radio -e OPENREGIA_YES=1 $D "$@"; }
trap 'docker rm -f -v $D >/dev/null 2>&1' EXIT
docker rm -f -v $D >/dev/null 2>&1 || true
docker run -d --privileged --cpus "${CPUS:-4}" --memory "${MEMORY:-5g}" --name $D docker:29-dind >/dev/null
for _ in $(seq 1 60); do docker exec $D docker info >/dev/null 2>&1 && break; sleep 1; done
docker exec $D sh -c 'apk add -q bash curl jq python3 && mkdir -p /srv/radio /shims /new/openregia /new/broken'
docker save "$IMAGE" | docker exec -i $D docker load -q
docker exec $D docker tag "$IMAGE" ghcr.io/branchscope/openregia:2.0.0
printf 'FROM alpine\nHEALTHCHECK --interval=2s --retries=3 --start-period=5s CMD false\nENTRYPOINT ["sleep","inf"]\n' | docker exec -i $D docker build -q -t ghcr.io/branchscope/openregia:2.0.1 - # it never becomes healthy
docker exec -i $D sh -c 'cat > /shims/docker && chmod +x /shims/docker' <<'S'
#!/bin/sh
# "docker", for a version that nobody published yet.
new() { grep -q '^OPENREGIA_VERSION=2\.' /srv/radio/.env; }
case "$*" in
  "compose pull"*) new && exit 0 ;;
  *'create --pull missing'*cosign*refs/tags/v2*) exec /usr/local/bin/docker create alpine true ;;
  *.RepoDigests*) new && echo "ghcr.io/branchscope/openregia@sha256:0" && exit 0 ;;
  *"rmi "*cosign*) exit 0 ;;
esac
exec /usr/local/bin/docker "$@"
S
docker exec -i $D sh -c 'cat > /shims/curl && chmod +x /shims/curl' <<'S'
#!/bin/sh
# "curl", which finds the installation files of 2.x in /new.
for a; do case "$a" in https://github.com/*/releases/download/v2.*) there=$a ;; esac; [ "$last" = -o ] && to=$a; last=$a; done
[ -n "$there" ] || exec /usr/bin/curl "$@"
case "$there" in *.sigstore.json) echo '{}' > "$to" ;; *) cp /new/files.tar.gz "$to" ;; esac
S
(cd "$W" && tar -c docker-compose.yml .env.example nginx openregia.sh openregia.ps1 LICENSE) | docker exec -i $D sh -c 'tar -x -C /new/openregia && tar -czf /new/files.tar.gz -C /new openregia'
# The updater runs in a container: it needs the same two programs. The one of 2.0 is built from here.
updater() { docker exec -i $D sh -c "cat > /tmp/D && docker build -q -t ghcr.io/branchscope/openregia:updater-$1 -f /tmp/D /" ; }
tar -c -C "$W/updater" . | docker exec -i $D sh -c 'mkdir -p /new/updater && tar -x -C /new/updater && docker build -q -t updater-new /new/updater'

ok=0; bad=0; check() { if [ "$2" = "$3" ]; then ok=$((ok+1)); echo "  ok  $1"; else bad=$((bad+1)); echo "  FAIL  $1: \"$2\" instead of \"$3\""; fi; }
jq() { docker exec -i $D jq "$@"; }
api() { inside curl -sS -b /tmp/jar -c /tmp/jar -H 'X-OpenRegia: 1' -H 'Content-Type: application/json' "$@"; }
version() { api http://localhost/api/system | jq -r .version; }
air() { for _ in $(seq 1 40); do api http://localhost/api/public/demo/nowplaying | jq -e '.online and .now' >/dev/null 2>&1 && break; sleep 1; done; inside timeout 5 curl -sS http://localhost/listen/demo/radio.mp3 2>/dev/null | wc -c | awk '{print ($1 > 40000)}'; }
same() { api http://localhost/api/stations/demo/playlists | jq -Sc '[.[] | {name, num_songs, weight}]'; api http://localhost/api/stations/demo/streamers | jq -Sc '[.[] | {username, display_name}]'; }
P='PATH=/shims:$PATH'

echo "== $from, as its users installed it"
docker exec -w /srv/radio $D sh -c "curl -fsSL https://github.com/BranchScope/openregia/releases/download/v$from/openregia-install.tar.gz | tar -xz --strip-components=1"
inside bash openregia.sh install --version "$from" | tail -2
pw=$(head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n'); code=$(inside sed -n 's/^SETUP_CODE=//p' .env)
api -d "{\"name\":\"T\",\"email\":\"t@example.test\",\"password\":\"$pw\",\"demo\":true,\"code\":\"$code\"}" http://localhost/api/setup >/dev/null
api -d '{"username":"movingdj","password":"secret-of-the-dj","display_name":"Môving DJ","is_active":true}' http://localhost/api/stations/demo/streamers >/dev/null
check "it is there" "$(version)" "$from"; check "on air" "$(air)" 1; was=$(same)

echo "== with a command"
inside bash -c "$P bash openregia.sh update 2.0.0" | tail -4
check "2.0.0" "$(version)" 2.0.0; check "on air" "$(air)" 1; check "the same playlists and DJs" "$(same)" "$was"
check "the backup of the script" "$(inside sh -c 'ls backups | grep -c "^openregia-"')" 1
check "and the one of 2.0" "$(inside docker compose exec -T openregia sh -c 'ls /var/openregia/backups | grep -c "^before-2-"' | tr -d '\r')" 1

echo "== to something that does not start"
inside bash -c "$P timeout 400 bash openregia.sh update 2.0.1" 2>&1 | tail -4 || true
check "everything is as before" "$(version)" 2.0.0; check "on air" "$(air)" 1; check "the same playlists and DJs" "$(same)" "$was"

echo "== back to $from"
inside bash openregia.sh update "$from" | tail -3
check "$from again" "$(version)" "$from"; check "on air" "$(air)" 1; check "the same playlists and DJs" "$(same)" "$was"

echo "== with the button of the control panel"
inside docker pull -q "ghcr.io/branchscope/openregia:updater-$from" >/dev/null
printf "FROM ghcr.io/branchscope/openregia:updater-$from\nCOPY shims /shims\nCOPY new/files.tar.gz /new/files.tar.gz\nENV PATH=/shims:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin\n" | updater "$from"
printf "FROM updater-new\nCOPY shims /shims\nENV PATH=/shims:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin\n" | updater 2.0.0
# The updater of the old version is the published one with the two programs of the test in it: it has no signature any more.
inside bash -c "sed -i 's/dc pull; signed/true; true/' openregia.sh; bash openregia.sh updates on" | tail -1
inside docker compose exec -T openregia sh -c "printf 2.0.0 > /updates/request" # what the button does: it is one of the live tests
state() { api http://localhost/api/system/updates 2>/dev/null | jq -r .state 2>/dev/null; }
for _ in $(seq 1 120); do [ "$(version 2>/dev/null) $(state)" = "2.0.0 done" ] && break; sleep 3; done # nginx is the last to be replaced
check "2.0.0" "$(version)" 2.0.0; check "on air" "$(air)" 1; check "the same playlists and DJs" "$(same)" "$was"
check "the page knows that it went well" "$(state)" "done"
echo "--- $ok ok, $bad failed"; [ $bad = 0 ]
