#!/usr/bin/env bash
# A disk that stops answering must not stop the sound. BIN: the volume with the program.
export MSYS_NO_PATHCONV=1
here=$(cd "$(dirname "$0")" && (pwd -W 2>/dev/null || pwd)); W=$(cd "$here/../.." && (pwd -W 2>/dev/null || pwd)); N=omega-slow
clean() { docker rm -f -v $N-app $N-db $N-tool >/dev/null 2>&1; docker volume rm $N-lib >/dev/null 2>&1; docker network rm $N >/dev/null 2>&1; }
trap clean EXIT; clean; docker network create $N >/dev/null
docker run --rm -i -v $N-lib:/o omega-rust sh -c 'cat > /tmp/s.c && gcc -O1 -shared -fPIC -w -D_LARGEFILE64_SOURCE -o /o/stall.so /tmp/s.c -ldl && chmod a+rx /o/stall.so' < "$here/stall.c" || exit 1
docker run -d --name $N-db --network $N -e POSTGRES_USER=openregia -e POSTGRES_PASSWORD=openregia -e POSTGRES_DB=openregia postgres:17-alpine >/dev/null
docker run -d --init --cpus 2 --shm-size 512m --user 100:101 --name $N-app --network $N -e SETUP_CODE=off -e LD_PRELOAD=/lib-of-the-test/stall.so -v $N-lib:/lib-of-the-test:ro -v "${BIN:-omega-ci-bin}:/app:ro" -v "$W/frontend/dist:/app-web:ro" -e WEB_DIR=/app-web \
	-e "DATABASE_URL=postgres://openregia:openregia@$N-db:5432/openregia?sslmode=disable" -v "$W/locales:/app-locales:ro" -e LOCALES_DIR=/app-locales --entrypoint /app/openregia omega-base serve >/dev/null
docker run -d --init --name $N-tool --network $N -e "H=$N-app" -e ADMIN_PASS="$(head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n')" -e PYTHONPATH=/t -e PYTHONDONTWRITEBYTECODE=1 -v "$W/backend/livetest:/t:ro" -v "$here:/m:ro" -w /tmp omega-tool sleep infinity >/dev/null
try() { docker exec $N-tool python3 -u /m/stall.py "$@"; }
stop() { docker exec $N-app touch /dev/shm/stall; sleep 8; docker exec $N-app rm /dev/shm/stall; }
for _ in $(seq 1 60); do docker exec $N-app /app/openregia healthcheck >/dev/null 2>&1 && break; sleep 1; done
try set; sleep 40
echo "== in the middle of a track"; try listen track 22 & sleep 7; stop; wait
echo "== where a track ends"; try end; try listen change 20 & sleep .5; stop; wait
echo "== a live show"; try dj; try listen live 20 & sleep 5; stop; wait; sleep 16; try kept
docker logs $N-app 2>&1 | grep -v level=INFO | cut -c1-220 | tail -8
[ -z "$KEEP" ] || trap - EXIT
