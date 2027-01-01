#!/usr/bin/env bash
# The tests that want something done to the server meanwhile, and that all.sh leaves out.
#   ./run.sh -- hand.sh [t86 t92 t95 t96 full t101 t102 t103…]     on the copy that is up (see ci.sh)
export MSYS_NO_PATHCONV=1
cd "$(dirname "$0")" || exit 1
here=$(pwd -W 2>/dev/null || pwd); N=omega-ci${L:-} NET=omega-test${L:-}; bad=0
healthy() { for _ in $(seq 1 60); do docker exec "${1:-$N-app}" /app/openregia healthcheck >/dev/null 2>&1 && return; sleep 1; done; }
try() { timeout "${T:-900}" bash tool.sh "$@" > .hand.log 2>&1; cut -c1-"${WIDTH:-420}" .hand.log; grep -q "^--- .* 0 failed" .hand.log || bad=1; }
when() { (for _ in $(seq 1 900); do docker exec "$N-tool" test -f "$1" 2>/dev/null && { "${@:2}" >/dev/null; break; }; sleep .3; done) & } # does something when the test says so
limit() { docker exec "$N-app" sh -c "for p in /proc/[0-9]*; do prlimit --pid \${p#/proc/} --fsize=$1:unlimited; done" 2>/dev/null; } # a disk that takes nothing more
[ $# -gt 0 ] || set -- t86 t92 t95 t96 full t101 t102 t103
bash tool.sh t2.py | tail -1
for t in "$@"; do
	echo "=== $t"
	case $t in
	t86) bash spare.sh; try t86.py; bash spare.sh rm ;;
	t92) try t92.py
		when /tmp/t92.go docker restart -t 90 "$N-app"; try t92.py app; wait; healthy
		when /tmp/t92.go docker restart -t 20 "$N-db"; try t92.py db; wait; healthy ;;
	t95) try t95.py; try t95.py twice; when /tmp/t95.go docker restart -t 90 "$N-app"; try t95.py restart; wait; healthy ;;
	t96) try t96.py open; docker restart -t 90 "$N-app" >/dev/null; healthy; try t96.py back
		try t96.py open; docker kill "$N-app" >/dev/null; sleep 3; docker start "$N-app" >/dev/null; healthy; try t96.py back ;;
	full) try t96.py open; limit 0; try t96.py stop; limit unlimited; try t96.py back ;;
	t102) try t102.py public
		docker rm -f -v $N-tiny $N-tinydb >/dev/null 2>&1; docker volume rm $N-tiny >/dev/null 2>&1
		docker volume create --driver local --opt type=tmpfs --opt device=tmpfs --opt o=size=300m,uid=100,gid=101 $N-tiny >/dev/null
		docker run -d --name $N-tinydb --network "$NET" -e POSTGRES_USER=openregia -e POSTGRES_PASSWORD=openregia -e POSTGRES_DB=openregia postgres:17-alpine >/dev/null
		docker run -d --init --cpus 2 --user 100:101 --name $N-tiny --network "$NET" -e SETUP_CODE=off -e "DATABASE_URL=postgres://openregia:openregia@$N-tinydb:5432/openregia?sslmode=disable" -v $N-tiny:/var/openregia \
			$(docker inspect -f '{{range .Mounts}}{{if ne .Destination "/var/openregia"}}-v {{if .Name}}{{.Name}}{{else}}{{.Source}}{{end}}:{{.Destination}}:ro {{end}}{{end}}' "$N-app") -e WEB_DIR=/app-web -e LOCALES_DIR=/app-locales --entrypoint /app/openregia omega-base serve >/dev/null
		healthy $N-tiny; H=$N-tiny try t102.py disk; docker logs --tail 5 $N-tiny 2>&1 | cut -c1-300; docker rm -f -v $N-tiny $N-tinydb >/dev/null; docker volume rm $N-tiny >/dev/null ;;
	t103) SFTP_PASS=$(head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n'); export SFTP_PASS
		docker rm -f "$N-sftp" >/dev/null 2>&1; docker run -d --name "$N-sftp" --network "$NET" --network-alias openregia-ci-sftp atmoz/sftp "tester:$SFTP_PASS:1001:100:music" >/dev/null
		sleep 8; try t103.py; docker rm -f "$N-sftp" >/dev/null ;;
	*) try $t.py ;;
	esac
done
exit $bad
