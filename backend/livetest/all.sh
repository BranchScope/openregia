#!/usr/bin/env bash
# Every live test, starting from an empty instance. It takes about ten minutes. Only some of them: ./all.sh t1 t4
cd "$(dirname "$0")" || exit 1
export MSYS_NO_PATHCONV=1
fresh() { docker restart -t 20 openregia-ci-app >/dev/null; for _ in $(seq 1 30); do docker exec openregia-ci-app /app/openregia healthcheck >/dev/null 2>&1 && break; sleep 1; done; sleep 3; }
docker rm -f openregia-ci-tool openregia-ci-sftp >/dev/null 2>&1
docker image inspect openregia-ci-tool >/dev/null 2>&1 || docker build -q -t openregia-ci-tool . >/dev/null
bash ci.sh || exit 1
export SFTP_PASS; SFTP_PASS=$(head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n')
docker run -d --name openregia-ci-sftp --network openregia-test atmoz/sftp "tester:$SFTP_PASS:1001:100:music" >/dev/null
bad=0
only="  "; tests=(t1 t2 t3 t4 t5 t6 t7 t8 t9 "t9.py restart" t10 t12 t13 t14 t15 t16 t19 t20 t21 t22 t23 t24 t26 t27 t28 t29 t30 t31 t32 t34 t35 t36 t37 t38 t39 t40 t41 t42 t43)
if [ $# -gt 0 ]; then only=" $* "; tests=(); for t in "$@"; do case $t in t17|t18|t33) ;; *) tests+=("$t") ;; esac; done; fi # these have several phases, below
for t in "${tests[@]}"; do
  [ "$t" = t1 ] || fresh
  docker rm -f openregia-ci-tool >/dev/null 2>&1
  echo "######## $t"
  case $t in *.py*) set -- $t ;; *) set -- "$t.py" ;; esac
  out=$(timeout 900 bash tool.sh "$@" 2>&1); echo "$out" | grep -v '^  ok'
  echo "$out" | grep -q '^--- .* 0 failed' || bad=1
done
# Backup and restore: in between, the server must be off, as the README says.
fresh; echo "######## t11"
a=$(bash tool.sh t11.py before); echo "$a" | grep -v '^  ok'; f=$(echo "$a" | sed -n 's/^FILE //p')
docker stop -t 20 openregia-ci-app >/dev/null
docker run --rm --network openregia-test -e DATABASE_URL='postgres://openregia:openregia@openregia-ci-db:5432/openregia?sslmode=disable' -v openregia-ci-bin:/app -v openregia-ci-data:/var/openregia --entrypoint /app/openregia openregia-base restore "/var/openregia/backups/$f" || bad=1
fresh; b=$(bash tool.sh t11.py after); echo "$b" | grep -v '^  ok'
[ "$(echo "$a$b" | grep -c '^--- .* 0 failed')" = 2 ] || bad=1
r=$(docker logs openregia-ci-app 2>&1 | grep -c 'DATA RACE\|unexpected error\|internal error\|^panic'); echo "data races or internal errors: $r"; [ "$r" = 0 ] || bad=1
if [ "$only" = "  " ] || [[ $only == *" t17 "* ]]; then # music on another server, which goes down and comes back
  fresh; echo "######## t17"
  for p in move down up; do
    [ $p = down ] && docker stop -t 2 openregia-ci-sftp >/dev/null
    [ $p = up ] && docker start openregia-ci-sftp >/dev/null && sleep 25
    out=$(timeout 600 bash tool.sh t17.py $p 2>&1); echo "$out" | grep -v '^  ok'; echo "$out" | grep -q '^--- .* 0 failed' || bad=1
  done
fi
if [ "$only" = "  " ] || [[ $only == *" t33 "* ]]; then # the database freezes
  fresh; echo "######## t33"
  (sleep 6; docker pause openregia-ci-db; sleep 50; docker unpause openregia-ci-db) >/dev/null &
  out=$(timeout 300 bash tool.sh t33.py 2>&1); echo "$out" | grep -v '^  ok'; echo "$out" | grep -q '^--- .* 0 failed' || bad=1; wait
fi
if [ "$only" = "  " ] || [[ $only == *" t18 "* ]]; then # a second server that takes over
  fresh; echo "######## t18"; bash spare.sh
  for p in join down up promote; do
    case $p in down|promote) docker stop -t 2 openregia-ci-app >/dev/null ;; up) docker start openregia-ci-app >/dev/null ;; esac
    out=$(timeout 600 bash tool.sh t18.py $p 2>&1); echo "$out" | grep -v '^  ok'; echo "$out" | grep -q '^--- .* 0 failed' || bad=1
  done
  bash spare.sh rm; docker start openregia-ci-app >/dev/null
fi
docker rm -f openregia-ci-sftp >/dev/null 2>&1
[ $bad = 0 ] && echo ALL GOOD || { echo THERE ARE FAILURES; exit 1; }
