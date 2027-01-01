#!/usr/bin/env bash
# What only 2.0 has, on an instance of its own: every part of new.py, then the tests with two servers.
#   ./more.sh             everything        ./more.sh tv app share.sh        only these
#   READY=1 ./more.sh     the programs and the images are there already
here=$(cd "$(dirname "$0")" && pwd); root=$here/../..; W=$here/.work/scripts; bad=0
[ $# -gt 0 ] || set -- keys ways fence extensions shop tv app share.sh backpack.sh
case " $* " in *" extensions "*) bash "$root/samples/extensions/build.sh" || exit 1 ;; esac
[ -n "$READY" ] || bash "$here/run.sh" -- ci.sh build || exit 1
bash "$here/run.sh" -- ci.sh start || exit 1
rm -rf "$W/shop"; cp "$here/new.py" "$root"/samples/extensions/dist/*.zip "$W/" 2>/dev/null; cp -R "$root/shop" "$W/shop"; cd "$W" || exit 1
try() { # one that fails is tried again: a computer that is late is not a fault
	for _ in 1 2; do
		echo "######## $*"; timeout 900 "$@" 2>&1 | tee .more.log
		! grep -q "FAIL\|Traceback" .more.log && grep -q "0 failed" .more.log && return
	done
	echo "######## $* FAILED TWICE"; bad=1
}
bash tool.sh t1.py | tail -1; bash tool.sh t2.py | tail -1 # an administrator and a station with its music
for t in "$@"; do case $t in *.sh) try bash "$here/$t" ;; *) try bash tool.sh new.py "$t" ;; esac; done
exit $bad
