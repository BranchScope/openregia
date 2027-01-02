#!/usr/bin/env bash
# Runs one test: ./tool.sh t2.py   (H=openregia-test-app to use another instance, L=3 for copy number 3)
export MSYS_NO_PATHCONV=1
here=$(cd "$(dirname "$0")" && pwd); D=$(cd "$here" && (pwd -W 2>/dev/null || pwd)); N=openregia-ci${L:-}
docker ps -q -f "name=^$N-tool\$" | grep -q . || docker run -d --init --name "$N-tool" --network "openregia-test${L:-}" --network-alias openregia-ci-tool -v "$D:/t:ro" -v openregia-ci-bin:/app:ro -v "$N-bots:/bots:ro" -v "$N-updates:/updates" -w /tmp openregia-ci-tool sleep infinity >/dev/null
docker exec -e CI -e ADMIN_PASS="$(cat "$here/.pass${L:-}")" -e SFTP_PASS="${SFTP_PASS:-}" -e H="${H:-openregia-ci-app}" -e PYTHONPATH=/t -e PYTHONDONTWRITEBYTECODE=1 "$N-tool" python3 -u "/t/$1" "${@:2}"
