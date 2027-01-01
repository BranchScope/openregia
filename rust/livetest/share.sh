#!/usr/bin/env bash
# Two servers that share the listeners, and the second takes over: on the instance that ./run.sh -- ci.sh start leaves running.
export MSYS_NO_PATHCONV=1
here=$(cd "$(dirname "$0")" && pwd); cp "$here/new.py" "$here/.work/scripts/new.py"; cd "$here/.work/scripts" || exit 1
N=omega-ci; try() { echo "== $1"; bash tool.sh new.py share "$1" 2>&1; }
bash spare.sh >/dev/null; try join; try share
try down & t=$!; sleep 8; docker stop -t 2 $N-app >/dev/null; wait $t
try up & t=$!; sleep 8; docker start $N-app >/dev/null; wait $t
bash spare.sh rm
