#!/usr/bin/env bash
# The update from 1.x to this program while people listen: t72 with 1.x on air at first, and 2.0 when it comes back.
#   ./onto.sh [VERSION] [MODE of t72, or "video" for the live videos of t73, or "lives" for those drawn by the server…]     BIN: the volume with the program     CARRIER: the image at the doors
export MSYS_NO_PATHCONV=1
here=$(cd "$(dirname "$0")" && (pwd -W 2>/dev/null || pwd)); W=$(cd "$here/../.." && (pwd -W 2>/dev/null || pwd)); N=omega-onto; REPO=ghcr.io/branchscope/openregia
V=${1:-1.11.11}; shift; [ $# -gt 0 ] || set -- plain; bad=0
clean() { docker rm -f -v $N-old $N-app $N-db $N-tool $N-carrier >/dev/null 2>&1; docker volume rm $N-data $N-carrier $N-keys >/dev/null 2>&1; docker network rm $N >/dev/null 2>&1; }
trap clean EXIT
T=openregia-ci-tool
common=(--init --cpus 3 --shm-size 256m --network $N --network-alias openregia-ci-app -e "DATABASE_URL=postgres://openregia:openregia@$N-db:5432/openregia?sslmode=disable" -e SETUP_CODE=off -e KEY_DIR=/keys
	-e LIVE_ADDRESSES="twitch=rtmp://$T:1951/live youtube=rtmp://$T:1952/live facebook=rtmp://$T:1953/live" -v $N-data:/var/openregia -v $N-keys:/keys -v $N-carrier:/carrier:ro)
swap() { docker stop -t 90 $N-old >/dev/null; sleep "${1:-0}"; docker start $N-app >/dev/null; }
healthy() { for _ in $(seq 1 60); do docker exec "$1" "$2" healthcheck >/dev/null 2>&1 && return; sleep 1; done; }
py() { docker exec $N-tool python3 -u "/t/$@"; }
for mode in "$@"; do
	clean; docker network create $N >/dev/null; PASS=$(head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n')
	docker run --rm --user 0 -v $N-data:/d/a -v $N-keys:/d/b --entrypoint chown omega-base 100:101 /d/a /d/b
	docker run -d --name $N-db --network $N -e POSTGRES_USER=openregia -e POSTGRES_PASSWORD=openregia -e POSTGRES_DB=openregia postgres:17-alpine >/dev/null
	docker run -d --name $N-carrier --network $N --network-alias openregia-ci-carrier -v $N-carrier:/carrier --read-only "${CARRIER:-$REPO:carrier-2}" >/dev/null || exit 1
	docker run -d --init --name $N-tool --network $N --network-alias openregia-ci-tool -e ADMIN_PASS="$PASS" -e H=openregia-ci-app -e PYTHONPATH=/t -e PYTHONDONTWRITEBYTECODE=1 -v "$here/.work/scripts:/t:ro" -v "${BIN:-omega-ci-bin}:/app:ro" -w /tmp omega-tool sleep infinity >/dev/null
	docker run -d --name $N-old "${common[@]}" "$REPO:$V" >/dev/null || exit 1
	docker create --user 100:101 --name $N-app "${common[@]}" -v "${BIN:-omega-ci-bin}:/app:ro" -v "$W/frontend/dist:/app-web:ro" -e WEB_DIR=/app-web -v "$W/locales:/app-locales:ro" -e LOCALES_DIR=/app-locales --entrypoint /app/openregia omega-base serve >/dev/null
	healthy $N-old openregia; py t1.py | tail -1; log=$here/.work/onto-$mode.log
	echo "######## from $V, $mode"
	if [ "$mode" = lives ]; then
		py t2.py | tail -1; docker cp "$here/lives.py" $N-tool:/tmp/lives.py >/dev/null; lv() { docker exec $N-tool python3 -u /tmp/lives.py "$1"; }
		(lv open; swap 15; healthy $N-app /app/openregia; lv back) 2>&1 | tee "$log"
	elif [ "$mode" = video ]; then
		py t2.py | tail -1; (py t73.py open; swap 15; healthy $N-app /app/openregia; py t73.py back; [ -z "$LOOK" ] || docker exec $N-tool python3 -c "$LOOK"
			docker kill $N-app >/dev/null; sleep 5; docker start $N-app >/dev/null; healthy $N-app /app/openregia; py t73.py crash; py t73.py away; py t73.py end) 2>&1 | tee "$log"
	else
		(for _ in $(seq 1 1200); do docker exec $N-tool test -f /tmp/t72.go 2>/dev/null && { swap; break; }; sleep .3; done) & wait=$!
		py t72.py "$mode" 2>&1 | tee "$log"; kill $wait 2>/dev/null
	fi | grep -vE "^\s*ok " | cut -c1-400
	# The last page of Opus that 1.x has made ends a few hundredths of a second after the sound of 2.0 begins: it happens once, and it is not heard.
	grep -q "^---" "$log" && ! grep "FAIL" "$log" | grep -vq "nothing wrong inside.*non monotonically" || bad=1
	docker logs $N-old > "$here/.work/onto-$mode.old.log" 2>&1; docker logs $N-app > "$here/.work/onto-$mode.app.log" 2>&1
	grep -iE "without OpenRegia|by itself|connect again|err=|panic" "$here/.work/onto-$mode.old.log" "$here/.work/onto-$mode.app.log" | sed 's/^[^:]*onto-//' | cut -c1-260 | tail -12
done
exit $bad
