#!/usr/bin/env bash
# The tests that only 2.0 has, on the instance that ./run.sh -- ci.sh start leaves running.
export MSYS_NO_PATHCONV=1
here=$(cd "$(dirname "$0")" && pwd); cp "$here/own.py" "$here/.work/scripts/own.py"; cd "$here/.work/scripts" || exit 1
N=omega-ci; try() { bash tool.sh own.py "$@" 2>&1; }
pid() { docker exec $N-app sh -c 'for p in /proc/[0-9]*; do tr "\0" " " < $p/cmdline 2>/dev/null | grep -q "$0" && echo ${p#/proc/}; done' "$1" | head -1; }
docker exec $N-tool rm -f /tmp/enough /tmp/ready 2>/dev/null
try look; try listen > /dev/null & l=$!
sleep 6
for how in KILL TERM STOP; do
	p=$(pid ' control'); [ -n "$p" ] || { echo "--- 0 ok, 1 failed (no control process)"; break; }
	echo "== $how to the control process"
	if [ $how = STOP ]; then docker exec $N-app kill -STOP "$p"; sleep 12; docker exec $N-app kill -CONT "$p"; else docker exec $N-app kill -$how "$p"; fi
	sleep 1; try back
done
docker exec $N-tool touch /tmp/enough; wait $l; try heard
