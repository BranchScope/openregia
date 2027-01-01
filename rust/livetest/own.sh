#!/usr/bin/env bash
# The tests that only 2.0 has, on the instance that ./run.sh -- ci.sh start leaves running.
# KILL: it dies. USR1: it is asked to begin again, and nothing else does. STOP: for twelve seconds it does nothing at all.
export MSYS_NO_PATHCONV=1
here=$(cd "$(dirname "$0")" && pwd); cp "$here/own.py" "$here/.work/scripts/own.py"; cd "$here/.work/scripts" || exit 1
N=omega-ci; try() { bash tool.sh own.py "$@" 2>&1; }
pid() { docker exec $N-app sh -c 'for p in /proc/[0-9]*; do [ "$(cat $p/comm 2>/dev/null)" = control ] && echo ${p#/proc/}; done; true' | sed -n 1p; }
docker exec $N-tool rm -f /tmp/enough /tmp/ready 2>/dev/null
try look; try listen > /dev/null & l=$!
sleep 6
for how in KILL USR1 STOP; do
	p=$(pid); [ -n "$p" ] || { echo "--- 0 ok, 1 failed (no control process)"; break; }
	echo "== $how to the control process"
	if [ $how = STOP ]; then docker exec $N-app sh -c "kill -STOP $p"; sleep 12; docker exec $N-app sh -c "kill -CONT $p"; else docker exec $N-app sh -c "kill -$how $p"; fi
	sleep 1; try back
done
docker exec $N-tool touch /tmp/enough; wait $l; try heard
