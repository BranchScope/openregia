#!/usr/bin/env bash
# A radio in a backpack: it leaves, it is the radio by itself, it comes back. On the instance that ./run.sh -- ci.sh start leaves running.
export MSYS_NO_PATHCONV=1
here=$(cd "$(dirname "$0")" && pwd); cp "$here/new.py" "$here/.work/scripts/new.py"; cd "$here/.work/scripts" || exit 1
N=omega-ci; try() { # without the phase before, the next ones say nothing
  echo "== $1"; bash tool.sh new.py backpack "$1" 2>&1 | tee "$1.log"; ! grep -q "FAIL\|Traceback" "$1.log" || { [ -n "${KEEP:-}" ] || bash spare.sh rm; exit 1; }
}
bash spare.sh >/dev/null; try pack
n=$(docker exec $N-spare-db psql -U openregia -Atc "SELECT count(*) FROM webhooks WHERE config::text <> '\"\"' AND config IS NOT NULL" openregia); [ "$n" = 0 ] && echo "  ok  the keys of outside did not come along" || echo "  FAIL $n keys of outside"
try out; try hole
docker stop -t 2 $N-app >/dev/null; docker stop -t 5 $N-spare >/dev/null; sleep 3; docker start $N-spare >/dev/null; for _ in $(seq 30); do docker exec $N-spare /app/openregia healthcheck >/dev/null 2>&1 && break; sleep 1; done
try alone; docker start $N-app >/dev/null; for _ in $(seq 30); do docker exec $N-app /app/openregia healthcheck >/dev/null 2>&1 && break; sleep 1; done
try back; sent=$(sed -n 's,^SENT ,,p' back.log)
sql() { docker exec $N-db psql -U openregia -Atc "$1" openregia; }
[ "$(sql "SELECT count(*) FROM song_histories WHERE away AND started_at > now() - interval '1 hour' AND id > (SELECT coalesce(max(id),0) - $sent FROM song_histories WHERE away)")" -le "$sent" ] \
  && [ "$(sql "SELECT count(*) FROM (SELECT 1 FROM song_histories WHERE away GROUP BY station_id, started_at HAVING count(*) > 1) x")" = 0 ] && echo "  ok  each track once" || echo "  FAIL some tracks are there twice"
[ -n "${KEEP:-}" ] || bash spare.sh rm
