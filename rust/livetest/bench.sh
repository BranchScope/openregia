#!/usr/bin/env bash
# What 1.x and 2.0 ask of the same computer for the same work, each with everything it installs (nginx, database, carrier):
#   IMAGE=omega-image ./bench.sh 1.10.3        AZURA=1 adds AzuraCast. Nothing else should be running meanwhile.
set -e
export MSYS_NO_PATHCONV=1
here=$(cd "$(dirname "$0")" && (pwd -W 2>/dev/null || pwd)); W=$(cd "$here/../.." && (pwd -W 2>/dev/null || pwd)); old=${1:-1.10.3}; N=omega-bench; IMAGE=${IMAGE:-omega-image}; T=${T:-120}
tmp="$here/.work/bench"; mkdir -p "$tmp"; key=$(head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n'); api=${key:0:16}:$key${key:0:8}
project() { docker compose -p "$N-$1" --project-directory "$tmp/$1" -f "$tmp/$1/docker-compose.yml" -f "$tmp/$1/here.yml" "${@:2}"; }
clean() ( set +e; for v in old new; do [ ! -d "$tmp/$v" ] || project $v down -v >/dev/null 2>&1; done; docker rm -f -v $N-azura >/dev/null 2>&1; docker network rm $N-azura >/dev/null 2>&1; docker volume rm $N-azura-db $N-azura-st >/dev/null 2>&1; true )
tool() { docker run --rm --network "$1" --ulimit nofile=65536:65536 -e ADMIN_PASS="$key" -e PYTHONPATH=/t -e PYTHONDONTWRITEBYTECODE=1 -v $N-music:/music -v "$W/backend/livetest:/t:ro" -v "$here/bench.py:/bench.py:ro" omega-tool python3 /bench.py "${@:2}"; }
clean; trap '[ -n "$KEEP" ] || clean' EXIT
docker volume create $N-music >/dev/null; docker network create $N-azura >/dev/null; tool $N-azura music
for v in old new; do
	rm -rf "$tmp/$v"; mkdir -p "$tmp/$v"
	if [ $v = old ]; then curl -fsSL "https://github.com/BranchScope/openregia/releases/download/v$old/openregia-install.tar.gz" | tar -xz --strip-components=1 -C "$tmp/$v"; i=ghcr.io/branchscope/openregia:$old
	else cp -r "$W/docker-compose.yml" "$W/nginx" "$tmp/$v/"; i=$IMAGE; fi
	printf 'POSTGRES_PASSWORD=%s\nSETUP_CODE=off\n' "$key" > "$tmp/$v/.env"
	printf 'services:\n  nginx: { ports: !reset [] }\n  openregia: { ports: !reset [], image: "%s" }\n  carrier: { ports: !reset [] }\n' "$i" > "$tmp/$v/here.yml"
	project $v up -d --wait 2>&1 | tail -1; tool $N-${v}_default setup openregia
done
U=http://nginx:8080/listen/measure/radio.mp3
if [ -n "$AZURA" ]; then
	docker run -d --name $N-azura --network $N-azura --ulimit nofile=65536:65536 -v $N-azura-db:/var/lib/mysql -v $N-azura-st:/var/azuracast/stations -v $N-music:/music:ro -e APPLICATION_ENV=production -e MYSQL_PASSWORD="$key" -e MYSQL_RANDOM_ROOT_PASSWORD=yes \
		-e INIT_ADMIN_EMAIL=admin@example.test -e INIT_ADMIN_PASSWORD="$key" -e INIT_ADMIN_API_KEY="$api" -e INIT_BASE_URL=http://localhost -e INIT_MUSIC_PATH=/music ghcr.io/azuracast/azuracast:stable >/dev/null
	until [ "$(docker exec $N-azura curl -s -o /dev/null -w '%{http_code}' http://localhost/api/status 2>/dev/null)" = 200 ]; do sleep 1; done
	docker exec $N-azura azuracast_cli azuracast:setup:fixtures 2>&1 | tail -1
	az() { docker exec $N-azura curl -s -X "$1" -H "X-API-Key: $api" -H 'Content-Type: application/json' ${3:+-d "$3"} "http://localhost/api$2" | head -c 90; echo; }
	az PUT /admin/station/1 '{"enable_hls":false,"backend_config":{"crossfade_type":"normal","crossfade":2}}'; az DELETE /station/1/mount/2; az PUT /station/1/mount/1 '{"autodj_bitrate":192}'; az POST /station/1/restart
fi
who() { case $1 in azura) echo $N-azura ;; *) docker ps -a --format '{{.Names}}' | grep "^$N-$1-" ;; esac; }
read_() { for c in $(who "$1"); do docker exec "$c" sh -c 'head -1 /sys/fs/cgroup/cpu.stat; echo mem $(($(cat /sys/fs/cgroup/memory.current)-$(grep ^inactive_file /sys/fs/cgroup/memory.stat|cut -d" " -f2)))' 2>/dev/null || docker run --rm --pid "container:$c" --cgroupns "host" --privileged alpine sh -c 'g=/sys/fs/cgroup$(cut -d: -f3 /proc/1/cgroup); head -1 $g/cpu.stat; echo mem $(($(cat $g/memory.current)-$(grep ^inactive_file $g/memory.stat|cut -d" " -f2)))'; done; }
# Where the processor went, container by container.
part() { paste <(who "$v" | sed "s/^$N-$v-//; s/-1\$//") <(echo "$a" | awk "/usage_usec/{print \$2}") <(echo "$b" | awk "/usage_usec/{print \$2}") | awk -v t=$((t1-t0)) "{printf \" %s %.1f%%\",\$1,(\$3-\$2)*100000/t}"; }
meas() { a=$(read_ "$1"); t0=$(date +%s%N); sleep "$2"; b=$(read_ "$1"); t1=$(date +%s%N); u() { echo "$1" | awk '/usage_usec/{s+=$2}END{printf "%.0f",s}'; }; awk "BEGIN{printf \"cpu %.1f%%  memory %.0f MB\n\",($(u "$b")-$(u "$a"))*1000/($t1-$t0)*100,$(echo "$b" | awk '/mem/{s+=$2}END{printf "%.0f",s}')/1048576}"; part; }
net() { [ "$1" = azura ] && echo "$N-azura" || echo "$N-${1}_default"; }
url() { [ "$1" = azura ] && echo http://$N-azura/listen/azuratest_radio/radio.mp3 || echo $U; }
all="old new ${AZURA:+azura}"; for v in $all; do docker stop -t 30 $(who $v) >/dev/null; done; sleep 10
for v in $all; do
	name=$v; [ $v = old ] && name=$old; [ $v = new ] && name=2.0; net=$(net $v); url=$(url $v); echo "== $name"
	# The wait begins inside a container that is already there, so that its own start does not count. It gives up on a name after a second:
	# Docker takes four to eight to say that a container is not there yet, and that is what would be measured.
	for k in 1 2 3; do
		docker rm -f $N-wait >/dev/null 2>&1 || true; docker run -d --name $N-wait --network "$net" --dns-opt timeout:1 --dns-opt attempts:1 -v "$here/bench.py:/bench.py:ro" omega-tool python3 /bench.py air "$url" >/dev/null; sleep 2
		t=$(date +%s%N); docker start $(who $v) >/dev/null; docker wait $N-wait >/dev/null; echo "    on air after $(( ($(date +%s%N)-t)/1000000 )) ms"; docker rm $N-wait >/dev/null; [ $k = 3 ] || { sleep 5; docker stop -t 30 $(who $v) >/dev/null; sleep 3; }
	done
	sleep 90; echo "    nobody listening: $(meas $v "$T")"
	for n in 500 2000; do tool "$net" crowd "$url" $n $((T+40)) & sleep 30; echo "    $n listeners: $(meas $v "$T")"; wait $!; sleep 10; done
	docker stop -t 30 $(who $v) >/dev/null; sleep 5
done
