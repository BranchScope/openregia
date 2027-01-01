#!/usr/bin/env bash
# The sound of 1.x and of 2.0 on the same music: ./run.sh 1.10.2
export MSYS_NO_PATHCONV=1
here=$(cd "$(dirname "$0")" && (pwd -W 2>/dev/null || pwd)); W=$(cd "$here/../../.." && (pwd -W 2>/dev/null || pwd)); v=${1:-1.10.2}; N=omega-cmp
clean() { docker rm -f -v $N-old $N-new $N-db1 $N-db2 $N-tool >/dev/null 2>&1; docker network rm $N >/dev/null 2>&1; }
clean; docker network create $N >/dev/null
for i in 1 2; do docker run -d --name $N-db$i --network $N -e POSTGRES_USER=openregia -e POSTGRES_PASSWORD=openregia -e POSTGRES_DB=openregia postgres:17-alpine >/dev/null; done
docker run -d --init --cpus 2 --name $N-old --network $N -e SETUP_CODE=off -e "DATABASE_URL=postgres://openregia:openregia@$N-db1:5432/openregia?sslmode=disable" "ghcr.io/branchscope/openregia:$v" >/dev/null
docker run -d --init --cpus 2 --user 100:101 --name $N-new --network $N -e SETUP_CODE=off -e "DATABASE_URL=postgres://openregia:openregia@$N-db2:5432/openregia?sslmode=disable" -v "${BIN:-omega-mig-bin}:/app:ro" -v "$W/frontend/dist:/app-web:ro" -e WEB_DIR=/app-web \
	-v "$W/locales:/app-locales:ro" -e LOCALES_DIR=/app-locales --entrypoint /app/openregia omega-base serve >/dev/null
printf "FROM omega-tool\nRUN pip install -q --no-cache-dir numpy\n" | docker build -q -t omega-tool-numpy - >/dev/null || exit 1 # the calculations on the sound
docker run -d --init --name $N-tool --network $N -v "$W/backend/livetest:/t:ro" -v "$here:/m:ro" -w /tmp omega-tool-numpy sleep infinity >/dev/null
sleep 20; docker exec -e ADMIN_PASS="$(head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n')" -e PYTHONPATH=/t -e PYTHONDONTWRITEBYTECODE=1 $N-tool python3 -u /m/compare.py $N-old $N-new
[ -n "$KEEP" ] || clean
