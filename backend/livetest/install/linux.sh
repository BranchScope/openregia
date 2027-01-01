#!/bin/bash
# Installing, updating, restoring when something goes wrong: a full disk, Ctrl+C, no network. Docker is a pretend one.
#   docker run --rm --network none -v "$PWD:/src:ro" openregia-ci-tool bash /src/backend/livetest/install/linux.sh
here=$(cd "$(dirname "$0")" && pwd); SCRIPT=${SCRIPT:-$here/../../../openregia.sh}
export PATH=$here/bin:$PATH OPENREGIA_YES=1; ok=0; bad=0
check() { if eval "$2"; then ok=$((ok+1)); echo "  ok  $1"; else bad=$((bad+1)); echo "  FAIL $1"; sed 's/^/      /' $ST/out | tail -4; fi; }
mkdir -p /n/o/nginx; cp $SCRIPT /n/o/openregia.sh; echo "# NEW" | tee /n/o/docker-compose.yml /n/o/nginx/nginx.conf /n/o/nginx/waiting.html /n/o/.env.example >/dev/null; tar -C /n -czf /new.tar.gz o
new() { export ST=$(mktemp -d); D=$(mktemp -d)/"my radio"; mkdir -p "$D/nginx"; cd "$D"; cp $SCRIPT openregia.sh; echo "# old" | tee docker-compose.yml nginx/nginx.conf nginx/waiting.html >/dev/null; printf 'POSTGRES_PASSWORD=secret\nOPENREGIA_VERSION=latest\nHTTP_PORT=8080\n' > .env; chmod 600 .env; echo on > $ST/radio; echo b > b.tar.gz; echo "== $1"; }
go() { timeout 20 bash openregia.sh "$@" > $ST/out 2>&1 < /dev/null; code=$?; }
# Ctrl+C: the signal goes to the whole group, as from a keyboard
stop() { setsid env --default-signal=INT bash openregia.sh "${@:2}" > $ST/out 2>&1 < /dev/null & p=$!; for _ in $(seq 100); do [ ! -f $ST/reached ] || break; sleep .1; done; sleep .3; kill -$1 -- -$p; wait $p; code=$?; }
untouched() { grep -q old docker-compose.yml && grep -q old nginx/nginx.conf && grep -q secret .env && [ -z "$(ls -d .before.* 2>/dev/null)" ]; }
new "restore: the disk is full"; touch $ST/fail-cat; go restore b.tar.gz; check "the station is on again" '[ "$(cat $ST/radio)" = on ] && [ $code != 0 ]'; check "it says why" 'grep -q "room on the disk" $ST/out'
new "restore: Ctrl+C at the question"; touch $ST/slow-restore; stop INT restore b.tar.gz; check "the station is on again" '[ "$(cat $ST/radio)" = on ]'
new "restore: the connection to the server drops"; touch $ST/slow-restore; stop HUP restore b.tar.gz; check "the station is on again" '[ "$(cat $ST/radio)" = on ]'
new "restore: all well"; go restore b.tar.gz; check "it works, and starts once" '[ $code = 0 ] && [ "$(grep -c "compose up" $ST/log)" = 1 ]'
new "update: all well"; echo "HERE=/old/place" >> .env; echo "HERE_INSIDE=/old/place" >> .env; mkdir .before.old; go update --unsigned; check "the new files, nothing left behind" '[ $code = 0 ] && grep -q NEW docker-compose.yml && grep -q secret .env && [ -z "$(ls -d .before.* 2>/dev/null)" ]'; check "the button follows the folder" 'grep -qx "HERE=$PWD" .env && grep -qx "HERE_INSIDE=$PWD" .env'
new "update: no network"; touch $ST/fail-net; go update --unsigned; check "nothing changed" '[ $code != 0 ] && untouched'
new "update: the disk fills up while it downloads"; touch $ST/fail-pull; go update --unsigned; check "nothing changed" '[ $code != 0 ] && untouched'; check "it does not blame the signature" '! grep -q Sigstore $ST/out'
new "update: Ctrl+C while it downloads"; touch $ST/slow-pull; stop INT update --unsigned; check "the files are those of before" untouched; check "the images too" 'grep -q "^tag sha256:old" $ST/log'
new "update: the terminal closes while it downloads"; touch $ST/slow-pull; stop HUP update --unsigned; check "the files are those of before" untouched
new "update: Ctrl+C while the new version starts"; touch $ST/slow-up; (sleep 2; rm $ST/slow-up) & stop INT update --unsigned; check "back to the version before, on air" 'untouched && [ "$(cat $ST/radio)" = on ] && [ "$(cat $ST/with)" = 0 ]'
new "update: the new version does not start"; touch $ST/fail-up; go update --unsigned; check "the files are those of before" untouched
new "update by itself: all well"; go update --by-itself 1.7.9; check "that version, and it goes on following latest" '[ $code = 0 ] && grep -qx OPENREGIA_VERSION=1.7.9 .env && grep -qx OPENREGIA_FOLLOWS=latest@1.7.9 .env && grep -q "openregia heard" $ST/log'; go update --unsigned; check "the next one by hand is the latest" '[ $code = 0 ] && grep -qx OPENREGIA_VERSION=latest .env'; sed -i s/=latest$/=1.7.5/ .env; go update; check "who chose a number stays there" '[ $code = 0 ] && grep -qx OPENREGIA_VERSION=1.7.5 .env'
new "update by itself: a station is not heard"; touch $ST/fail-heard; go update --by-itself 1.7.9; check "back to the version before, and it says so" 'untouched && [ $code = 3 ] && [ "$(cat $ST/with)" = 0 ] && grep -qx OPENREGIA_VERSION=latest .env && grep -q "^compose run.* restore " $ST/log'
new "update: a long list of settings does not restart nginx"; n=0; for i in 1 2 3 4 5 6; do go update --unsigned; echo "# old" > nginx/nginx.conf; [ ! -f $ST/recreated ] || n=1; done; check "who is listening stays connected" '[ $n = 0 ]'
new "backup: it fails"; touch $ST/fail-backup; go backup; check "it says so" '[ $code != 0 ] && grep -q "The backup failed" $ST/out'
new "backup: no room for the copy"; touch $ST/fail-copy; go backup; check "none is left, inside or outside" '[ -z "$(ls backups)" ] && grep -q "openregia rm -f /var/openregia/backups/" $ST/log'
new "install: another one is on this computer"; rm .env; cp docker-compose.yml .env.example; touch $ST/volume; echo /srv/radio > $ST/other; go install --unsigned; check "it is left alone" '[ $code != 0 ] && ! grep -q "compose up" $ST/log && grep -q "in /srv/radio" $ST/out'
new "install: the data of an old one, without its .env"; rm .env; cp docker-compose.yml .env.example; touch $ST/volume; go install --unsigned; check "it says what is missing" '[ $code != 0 ] && ! grep -q "compose up" $ST/log && grep -q "its .env file" $ST/out'
new "install: the first time"; rm .env; rm -f /etc/timezone; ln -sf ../usr/share/zoneinfo/Europe/Rome /etc/localtime; go install --unsigned; check "it starts, with a password" '[ $code = 0 ] && grep -q "^POSTGRES_PASSWORD=[0-9a-f]\{48\}$" .env && [ "$(stat -c %a .env)" = 600 ]'; check "on the time of this computer, where only the link says it" 'grep -qx TZ=Europe/Rome .env'
new "install: where a file says the time zone"; rm .env; echo America/New_York > /etc/timezone; go install --unsigned; check "on that time" 'grep -qx TZ=America/New_York .env'
new "install: nothing says the time zone"; rm .env; rm -f /etc/timezone /etc/localtime; go install --unsigned; check "it starts all the same, without one" '[ $code = 0 ] && ! grep -q "^TZ=" .env'
new "restart: nothing is on"; echo off > $ST/radio; go restart; check "it starts" '[ $code = 0 ] && [ "$(cat $ST/radio)" = on ]'
new "restart: on"; go restart; check "the carrier and nginx stay" 'grep -qx "compose restart openregia postgres" $ST/restarted'
new "HTTP/3: all well"; go http3 on; check "only that container starts, and it stays on" '[ $code = 0 ] && grep -qx "compose --profile http3 up -d --wait --no-deps http3" $ST/log && ! grep -q "^compose up" $ST/log && grep -qx COMPOSE_PROFILES=http3 .env'; go http3 off; check "and off" '[ $code = 0 ] && grep -qx COMPOSE_PROFILES= .env'
new "HTTP/3: the port is taken"; touch $ST/fail-http3; go http3 on; check "nothing else changes, and the next update does not trip on it" '[ $code != 0 ] && ! grep -q http3 .env && [ "$(cat $ST/radio)" = on ] && grep -q "rm -sf http3" $ST/log'
new "an .env written on Windows"; printf 'POSTGRES_PASSWORD="secret"\r\nOPENREGIA_VERSION="latest"\r\nHTTP_PORT=127.0.0.1:8080\r\n' > .env; go start; check "the address is right" 'grep -q "http://[a-z0-9.]*:8080$" $ST/out && ! grep -q "127.0.0.1:8080:\|127.0.0.1127" $ST/out'; go update --unsigned; check "and it updates" '[ $code = 0 ]'
new "sudo and then without"; chown 1000:1000 .env; go update --unsigned; check ".env stays of who it was" '[ "$(stat -c %u:%a .env)" = 1000:600 ]'
echo "--- $ok ok, $bad failed"; [ $bad = 0 ]
