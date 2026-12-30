#!/usr/bin/env bash
# Runs one test: ./tool.sh t2.py   (H=openregia-test-app to use another instance)
export MSYS_NO_PATHCONV=1
D=$(cd "$(dirname "$0")" && (pwd -W 2>/dev/null || pwd))
docker ps -q -f name=openregia-ci-tool | grep -q . || docker run -d --init --name openregia-ci-tool --network openregia-test -v "$D:/t:ro" -v openregia-ci-bots:/bots:ro -v openregia-ci-updates:/updates -w /tmp openregia-ci-tool sleep infinity >/dev/null
docker exec -e ADMIN_PASS="$(cat "$(dirname "$0")/.pass")" -e SFTP_PASS="${SFTP_PASS:-}" -e H="${H:-openregia-ci-app}" -e PYTHONPATH=/t -e PYTHONDONTWRITEBYTECODE=1 openregia-ci-tool python3 -u "/t/$@"
