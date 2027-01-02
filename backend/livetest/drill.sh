#!/bin/bash
# The plug is pulled in the middle of a fire drill: nothing of it may be left.   drill.sh NAME "command that runs a test"   (drill.sh ag-app "bash try.sh")
export MSYS_NO_PATHCONV=1 # Git Bash would take the paths of the container for its own
n=$1; ok=0; bad=0; say() { if eval "$2"; then echo "  ok   $1"; ok=$((ok+1)); else echo "  FAIL  $1"; bad=$((bad+1)); fi; }
inside() { docker exec "$n" sh -c "$1"; }
# the [l] keeps this very command out of the count
copies() { inside 'for p in /proc/[0-9]*; do tr "\0" " " < $p/cmdline 2>/dev/null | grep -a "fire-dril[l]\|/tmp/dril[l]/" ; done' | grep -c .; }
$2 t167.py half || bad=$((bad+1))
say "the copy is running" '[ "$(copies)" -gt 1 ]'
# what the copy was told: of the real station, nothing
own=$(inside 'for p in /proc/[0-9]*; do if grep -aq "DATA_DIR=/var/openregia/tmp/drill" $p/environ 2>/dev/null; then tr "\0" "\n" < $p/environ; fi; done' | sort -u)
real=$(docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$n" | sed -n 's/^DATABASE_URL=.*@\([^/?]*\).*/\1/p')
say "it does not know where the real database is" '[ -n "$own" ] && [ -n "$real" ] && ! grep -qF "$real" <<< "$own"'
say "nor the address of anything outside" '! grep -v "127\.0\.0\.1" <<< "$own" | grep -E "https?://|tcp://|rtmp://"'
docker kill "$n" >/dev/null; docker start "$n" >/dev/null; for _ in $(seq 60); do inside "/app/openregia healthcheck" >/dev/null 2>&1 && break; sleep 1; done
say "no program is left" '[ "$(copies)" = 0 ]'; say "and no folder" '! inside "ls -d /var/openregia/tmp/drill" >/dev/null 2>&1'
$2 t167.py after || bad=$((bad+1))
echo "--- $ok ok, $bad failed"; [ $bad = 0 ]
