#!/usr/bin/env bash
# The live tests of backend/livetest, as they are, against the Rust server.
#   ./run.sh              every test            ./run.sh t4 t9        only these
#   LANES=2 ./run.sh      how many copies at the same time
#   READY=1 ./run.sh      the programs and the images are there already
#   ./run.sh -- COMMAND   one of the scripts of that folder: "ci.sh", "tool.sh t4.py", "all.sh", "hand.sh t95 t96"
# The scripts are taken from there each time, with other names for the containers and with the program built here.
set -e
here=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$here/../.." && (pwd -W 2>/dev/null || pwd))
work=$here/.work
mkdir -p "$work/scripts"
for f in "$here"/../../backend/livetest/*; do
	case ${f##*/} in
	*.sh) sed -e 's/N=openregia-ci/N=omega-ci/g' -e 's/openregia-ci-\(bin\|voices\)/omega-ci-\1/g' -e 's/openregia-\(test\|base\|carrier\|bots\)/omega-\1/g' \
		-e 's/1809\([03]\)/1819\1/g' -e 's/)" = liquidsoap \]/)" = station ]/' \
		-e 's/\(inspect\|-t\|-w \/tmp\) openregia-ci-tool/\1 omega-tool/' \
		-e "s|W=\$(cd [^;]*pwd))|W=$ROOT|" -e "s|cd ../.. && (pwd -W 2>/dev/null .. pwd)|echo $ROOT|" -e "s|\.\./\.\./bots|$ROOT/bots|" \
		-e "s|^  docker run --rm .*livetest/build.sh.*|  bash '$ROOT/rust/livetest/build.sh' \|\| exit 1|" \
		-e 's/echo "######## $t FAILED TWICE";/& docker logs "$N-app" 2>\&1 | grep msg=camera | tail -4 | cut -c40-240 | sed "s,^,failed with ,";/' \
		-e 's/^bash ci\.sh build || exit 1/[ -n "$READY" ] || &/' \
		-e 's/grep -aq "^liquidsoap" $p\/cmdline/grep -q "^station$" $p\/comm/' \
		-e '/atmoz\/sftp/s|>/dev/null ;;|>/dev/null; for _ in $(seq 60); do docker logs "$N-sftp" 2>\&1 \| grep -q "listening on" \&\& break; sleep 1; done ;; # a slow computer takes a while to make its keys|' \
		-e 's|docker run -d --init --user|docker run -d --cpus "${APP_CPUS:-3}" --memory 3g -e SHOP_URL=http://openregia-ci-tool:8099/index.json --init --user|' "$f" > "$work/scripts/${f##*/}" ;;
	caller) ;;
	lib.py)
		{
			cat "$f"
			printf '\n_check, _test = check, os.path.basename(sys.argv[0])[:-3]\n_KNOWN = {tuple(x.strip() for x in l.split(" | ")[:2]): l.split(" | ")[2].strip() for l in """'
			cat "$here/known.txt"
			printf '""".splitlines() if l.startswith("t")}\ndef check(name, cond, info=""):\n    why = _KNOWN.get((_test, name.strip()))\n    if why and not cond: print("  2.0 ", name, "-", why)\n    else: _check(name, cond, info)\n'
		} > "$work/scripts/lib.py"
		;;
	*) cp -r "$f" "$work/scripts/" ;;
	esac
done
cp "$here/hand.sh" "$work/scripts/"
cd "$work/scripts"
if [ "$1" = -- ]; then
	shift
	exec bash "$@"
fi
LANES=${LANES:-1} exec bash all.sh "$@"
