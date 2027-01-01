#!/usr/bin/env bash
# From every version of 1.x to this one, and back. Each old version is installed from its published image, filled with a bit of
# everything, opened by 2.0 on the same volumes, compared, and then opened again by the version it came from.
#   ./run.sh                 every version            ./run.sh 1.0.0 1.10.2        only these
#   IMAGE=… ./run.sh         an image of 2.0, instead of the program in the volume $BIN
export MSYS_NO_PATHCONV=1
here=$(cd "$(dirname "$0")" && (pwd -W 2>/dev/null || pwd)); W=$(cd "$here/../../.." && (pwd -W 2>/dev/null || pwd))
N=omega-mig; NET=$N; REPO=ghcr.io/branchscope/openregia; WORK=${WORK:-$here/.work}; mkdir -p "$WORK"
all=("$@"); [ $# -gt 0 ] || all=(1.0.0 1.0.1 1.1.1 1.2.0 1.3.0 1.4.4 1.5.1 1.6.4 1.7.1 1.8.3 1.9.1 1.10.0 1.10.2 1.11.14 1.12.1 1.13.0)
vols=(data keys certs bots updates carrier)

clean() { local v; docker rm -f -v $N-app $N-db $N-tool >/dev/null 2>&1; for v in "${vols[@]}"; do docker volume rm "$N-$v" >/dev/null 2>&1; done; }
healthy() { for _ in $(seq 1 90); do docker exec $N-app openregia healthcheck >/dev/null 2>&1 || docker exec $N-app /app/openregia healthcheck >/dev/null 2>&1 && return; sleep 1; done; docker logs --tail 20 $N-app; return 1; }
common() { echo --init --network $NET -e "DATABASE_URL=postgres://openregia:openregia@$N-db:5432/openregia?sslmode=disable" -e SETUP_CODE=$PASS -e KEY_DIR=/keys -e TZ=Europe/Rome \
	-v $N-data:/var/openregia -v $N-keys:/keys -v $N-certs:/certs -v $N-bots:/bots -v $N-updates:/updates -v $N-carrier:/carrier; }
old() { docker run -d --cpus 2 --name $N-app --network-alias openregia-ci-app $(common) "$REPO:$1" >/dev/null; } # the version that was there
new() {
	if [ -n "$IMAGE" ]; then docker run -d --cpus 2 --name $N-app --network-alias openregia-ci-app $(common) "$IMAGE" >/dev/null
	else docker run -d --cpus 2 --user 100:101 --name $N-app --network-alias openregia-ci-app $(common) -v "${BIN:-omega-mig-bin}:/app:ro" -v "$W/frontend/dist:/app-web:ro" -e WEB_DIR=/app-web -v "$W/locales:/app-locales:ro" -e LOCALES_DIR=/app-locales \
		--entrypoint /app/openregia omega-base serve >/dev/null; fi
}
stop() { docker stop -t 40 $N-app >/dev/null; docker logs $N-app > "$WORK/$1.log" 2>&1; docker rm -f $N-app >/dev/null; }
tool() { docker exec -e ADMIN_PASS="$PASS" -e PYTHONPATH=/t:/m -e PYTHONDONTWRITEBYTECODE=1 $N-tool python3 -u /m/migrate.py "$@"; }

one() {
	local v=$1 f; echo "######## $v"
	clean; docker network inspect $NET >/dev/null 2>&1 || docker network create $NET >/dev/null
	docker image inspect "$REPO:$v" >/dev/null 2>&1 || { docker pull -q "$REPO:$v" >/dev/null || return 1; mine=$v; }
	PASS=$(head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n')
	docker run -d --name $N-db --network $NET -e POSTGRES_USER=openregia -e POSTGRES_PASSWORD=openregia -e POSTGRES_DB=openregia postgres:17-alpine >/dev/null
	docker run --rm --user 0 $(for x in "${vols[@]}"; do echo "-v $N-$x:/d/$x"; done) --entrypoint chown omega-base 100:101 $(for x in "${vols[@]}"; do echo "/d/$x"; done)
	docker run -d --init --name $N-tool --network $NET --network-alias openregia-ci-tool -v "$W/backend/livetest:/t:ro" -v "$here:/m:ro" -w /tmp omega-tool sleep infinity >/dev/null
	sleep 3
	old "$v" && healthy && tool fill "$v" || return 1
	stop "$v-1-old"
	docker exec $N-db pg_dump -U openregia openregia > "$WORK/$v.sql" # to look at it if something goes wrong
	new && healthy || { stop "$v-2-new"; return 1; }
	tool check "$v"
	docker exec $N-db psql -U openregia -Atc "SELECT CASE WHEN recording_id IS NULL THEN '--- 0 ok, 1 failed: the episode does not know its recording' ELSE '--- 1 ok, 0 failed' END FROM episodes WHERE title = 'The boxes, live'" openregia
	docker restart -t 40 $N-app >/dev/null; healthy; tool again "$v"
	f=$(docker exec $N-app sh -c 'ls /var/openregia/backups | grep ^before-2-' | head -1); echo "  backup from before: ${f:-NONE}"; [ -n "$f" ] || echo "--- 0 ok, 1 failed"
	stop "$v-2-new"
	# The way back: as it is, for the versions that know how secrets are kept, and from the backup for the others.
	if ! printf '1.8.0\n%s\n' "$v" | sort -VC; then
		docker run --rm $(common) "$REPO:$v" restore "/var/openregia/backups/$f" || echo "--- 0 ok, 1 failed"
	fi
	old "$v"; healthy && tool back "$v"; stop "$v-3-back"
	[ "$mine" != "$v" ] || docker rmi "$REPO:$v" >/dev/null # they are big
}

for v in "${all[@]}"; do one "$v" 2>&1 | tee "$WORK/$v.txt"; done
clean; docker network rm $NET >/dev/null 2>&1
awk '/^######## /{v=$2; seen[v]=1} /^--- /{ok[v]+=$2; bad[v]+=$4; n[v]++} END{b=0; for(v in seen){printf "%-7s %d ok, %d failed%s\n", v, ok[v], bad[v], n[v]<4?" (interrupted)":""; if(bad[v]||n[v]<4) b=1}; exit b}' $(printf "$WORK/%s.txt " "${all[@]}") && echo ALL GOOD || { echo THERE ARE FAILURES; exit 1; }
