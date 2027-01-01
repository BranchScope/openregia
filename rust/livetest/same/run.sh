#!/usr/bin/env bash
# The same questions to the version of 1.x and to this one, on copies of the same installation: see same.py.
#   ./run.sh 1.10.3          IMAGE=… ./run.sh 1.10.3     an image of 2.0, instead of the program in the volume $BIN
#   AGAIN=1 ./run.sh 1.10.3  only asks 2.0 again, and compares
export MSYS_NO_PATHCONV=1
here=$(cd "$(dirname "$0")" && (pwd -W 2>/dev/null || pwd)); W=$(cd "$here/../../.." && (pwd -W 2>/dev/null || pwd))
V=${1:-1.10.3} N=omega-same REPO=ghcr.io/branchscope/openregia; NET=$N; WORK=$here/.work; mkdir -p "$WORK"
vols=(data keys certs bots updates carrier)
[ -f "$WORK/pass" ] && [ -n "$AGAIN" ] || (umask 077; head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n' > "$WORK/pass"); PASS=$(cat "$WORK/pass")

clean() { local v; docker rm -f -v $N-app $N-db $N-tool >/dev/null 2>&1; for v in "${vols[@]}"; do docker volume rm "$N-$v" >/dev/null 2>&1; done; docker network rm $NET >/dev/null 2>&1; }
healthy() { for _ in $(seq 1 90); do docker exec $N-app openregia healthcheck >/dev/null 2>&1 || docker exec $N-app /app/openregia healthcheck >/dev/null 2>&1 && return; sleep 1; done; docker logs --tail 20 $N-app; return 1; }
common() { echo --init --network $NET -e "DATABASE_URL=postgres://openregia:openregia@$N-db:5432/openregia?sslmode=disable" -e SETUP_CODE=$PASS -e KEY_DIR=/keys -e TZ=Europe/Rome -e FIND_PROGRAM_URL=http://openregia-ci-tool:9158/ \
	-e RELEASES_URL=http://openregia-ci-tool:9102/ -v $N-data:/var/openregia -v $N-keys:/keys -v $N-certs:/certs -v $N-bots:/bots -v $N-updates:/updates -v $N-carrier:/carrier; }
old() { docker run -d --cpus 2 --name $N-app --network-alias openregia-ci-app $(common) "$REPO:$V" >/dev/null; }
new() {
	if [ -n "$IMAGE" ]; then docker run -d --cpus 2 --name $N-app --network-alias openregia-ci-app $(common) "$IMAGE" >/dev/null
	else docker run -d --cpus 2 --user 100:101 --name $N-app --network-alias openregia-ci-app $(common) -v "${BIN:-omega-ci-bin}:/app:ro" -v "$W/frontend/dist:/app-web:ro" -e WEB_DIR=/app-web -v "$W/locales:/app-locales:ro" -e LOCALES_DIR=/app-locales \
		--entrypoint /app/openregia omega-base serve >/dev/null; fi
}
stop() { docker stop -t 40 $N-app >/dev/null 2>&1; docker logs $N-app > "$WORK/$1.log" 2>&1; docker rm -f $N-app >/dev/null 2>&1; }
tool() { docker exec -e ADMIN_PASS="$PASS" -e PYTHONPATH=/t -e PYTHONDONTWRITEBYTECODE=1 $N-tool python3 -u /m/same.py "$@"; }
whole() { docker run --rm --user 0 $(for x in "${vols[@]}"; do echo "-v $N-$x:/d/$x"; done) -v "$WORK:/w" --entrypoint sh omega-base -c "$1"; }
keep() { docker exec $N-db pg_dump -U openregia -Fc openregia > "$WORK/full.dump"; whole 'tar -C /d -cf /w/full.tar .'; }
back() { docker exec $N-db dropdb -U openregia --force openregia; docker exec $N-db createdb -U openregia openregia; docker exec -i $N-db pg_restore -U openregia -d openregia < "$WORK/full.dump"; whole 'rm -rf /d/*/* /d/*/.[a-z]*; tar -C /d -xpf /w/full.tar'; }

clean; docker network create $NET >/dev/null || exit 1
docker run -d --name $N-db --network $NET -e POSTGRES_USER=openregia -e POSTGRES_PASSWORD=openregia -e POSTGRES_DB=openregia postgres:17-alpine >/dev/null
docker run -d --init --name $N-tool --network $NET --network-alias openregia-ci-tool -v "$W/backend/livetest:/t:ro" -v "$here:/m" -w /tmp omega-tool sleep infinity >/dev/null
sleep 3
if [ -z "$AGAIN" ]; then
	whole 'chown 100:101 /d/*'; old && healthy && tool fill; stop fill; keep
	old && healthy && tool ask "/m/.work/$V.json"; stop "$V"
fi
back; new && healthy && tool ask /m/.work/new.json; stop new
tool compare "/m/.work/$V.json" /m/.work/new.json | tee "$WORK/differs.txt" | tail -${TAIL:-150}
[ -n "$KEEP" ] || clean
tail -1 "$WORK/differs.txt" | grep -q ", 0 failed"
