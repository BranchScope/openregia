#!/usr/bin/env bash
# Every live test, on several copies of OpenRegia at the same time, each with its own database and network.
#   ./all.sh              every test            ./all.sh t4 t9        only these
#   LANES=4 ./all.sh      how many copies; without it, as many as the computer can take, up to 10
#   PART=3/16 ./all.sh   the third of sixteen parts that take about the same time: .github/workflows/round.yml gives one to each computer
# It prints what went wrong and one last line. The full output of each test stays in the folder .results
cd "$(dirname "$0")" || exit 1
export MSYS_NO_PATHCONV=1
R=.results; mkdir -p $R; rm -f $R/*.log $R/errors*.txt $R/done $R/again; : > $R/done; : > $R/again; started=$SECONDS
all=(t3 t4 t5 t6 t7 t8 t9 t9.restart t10 t11 t12 t13 t14 t15 t16 t17 t18 t19 t20 t21 t22 t23 t24 t25 t26 t27 t28 t29 t30 t31 t32 t33 t34 t35 t36 t37 t38 t39 t40 t41 t42 t43 t44 t45 t46 t47 t48 t49 t50 t51 t52 t53 t54 t55 t56 t57 t58 t59 t60 t61 t62 t63 t64 t65 t66 t67 t68 t69 t70 t71 t72 t73 t74 t75 t76 t77 t78 t79 t80 t81 t82 t83 t84 t85 t86 t87 t88 t89 t90 t91 t92 t93 t94 t95 t96 t97 t99 t100 t101 t102 t103 t104 t105 t106 t108 t109 t110 t111 t112 t113 t114 t115 t116 t117 t118 t119 t120 t121 t122 t123 t124 t125 t126 t127 t128 t129 t130 t131 t132 t133 t134 t135 t136 t137 t138 t139 t140 t141 t142 t143 t144 t145 t147 t148 t149 t150 t151 t152 t153 t154 t155 t156 t157 t158 t159 t160 t161 t162 t163 t164 t165 t166 t167 t168 t169 t170 t191 t192 t193 t193.b t193.c t194 t195 t196 t197 t198)
alone=" t37 t38 t43 t44 t45 t51 t53 t59 t61 t64 t70 t72 t73 t75 t141 t142 t143 t159 t161 t162 t193 t193.b t193.c t194 t195 t196 t198 " # they measure video frame by frame, or bring the whole server back in time: nothing else may run meanwhile
[ $# -gt 0 ] && all=("$@")
together="t25 t48 t69|t141 t142 t143|t18 t86" # they need the same big thing around them: in the same part
if [ -n "${PART:-}" ]; then
  mapfile -t all < <(printf '%s\n' "${all[@]}" | awk -v part="$PART" -v together="$together" '
    BEGIN { split(part, p, "/"); while ((getline l < "seconds.txt") > 0) { split(l, x, " "); sec[x[1]] = x[2] }
      g = split(together, t, "|"); for (i = 1; i <= g; i++) { k = split(t[i], x, " "); for (j = 1; j <= k; j++) of[x[j]] = "g" i } }
    { name[NR] = $1; u = ($1 in of) ? of[$1] : $1; unit[NR] = u; if (!(u in sum)) list[++n] = u; sum[u] += ($1 in sec ? sec[$1] : 120) + 15 }
    END { for (i = 1; i <= n; i++) { best = ""; for (k = 1; k <= n; k++) if (!(list[k] in put) && (best == "" || sum[list[k]] > sum[best])) best = list[k] # the longest first, where there is less
        m = 1; for (k = 2; k <= p[2]; k++) if (load[k] + 0 < load[m] + 0) m = k; put[best] = m; load[m] += sum[best] }
      for (i = 1; i <= NR; i++) if (put[unit[i]] == p[1]) print name[i] }')
  echo "part $PART: ${all[*]}"; [ -n "${DRY:-}" ] && exit 0
fi
first=" t53 t72 t73 t61 t66 t32 t54 t63 t68 t65 t19 t93 t94 t87 t88 t89 t95 t29 t84 t62 t118 t144 t149 t50 t134 " # the carrier, the calls, the lives, updates and HLS: if they are broken, we know at once

docker image inspect openregia-ci-tool >/dev/null 2>&1 || docker build -q -t openregia-ci-tool . >/dev/null
[ -n "${READY:-}" ] || bash ci.sh build || exit 1 # READY: somebody has already built everything
SFTP_PASS=$(head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n'); export SFTP_PASS

box() { docker run --rm --entrypoint cat openregia-base /proc/loadavg /proc/meminfo | awk -v n="$(docker info -f '{{.NCPU}}')" 'NR==1{l=$1} /^MemAvailable/{print int(l*100/n), int($2/1024)}'; } # load (100: every core busy), free MB
if [ -z "${LANES:-}" ]; then
  read -r _ free < <(box); LANES=$(( (free - 2500) / 800 )); [ $LANES -gt 10 ] && LANES=10; [ $LANES -lt 1 ] && LANES=1
fi

took() { awk -v t="$1" '$1==t{print $2}' .times 2>/dev/null | tail -1; } # seconds, the last time it ran
queue=$(for t in "${all[@]}"; do [[ $alone == *" $t "* ]] || [ "$t" = t1 ] || [ "$t" = t2 ] && continue; s=$(took "$t" | grep . || echo 100); if [[ $first == *" $t "* ]]; then echo "0 $s $t"; else echo "1 -$s $t"; fi; done | sort -k1,1n -k2,2n | cut -d' ' -f3) # those of "first" ahead, the short ones before; then the long ones first
echo "$queue" > $R/queue
take() { # the next test of the queue
  until mkdir $R/lock 2>/dev/null; do sleep .2; done
  t=$(head -1 $R/queue); sed -i 1d $R/queue; rmdir $R/lock; [ -n "$t" ]
}

healthy() { for _ in $(seq 1 60); do docker exec "$N-app" /app/openregia healthcheck >/dev/null 2>&1 && return; sleep 1; done; }
fresh() { docker restart -t 20 "$N-app" >/dev/null; healthy; sleep 3; docker rm -f "$N-tool" >/dev/null 2>&1; }
calm() { [ -n "${CI:-}" ] && return; local l m; for _ in $(seq 1 60); do read -r l m < <(box); [ "${l:-0}" -lt 80 ] && [ "${m:-9999}" -gt 1500 ] && return; sleep 5; done; } # the computer is still somebody's
try() { timeout "${T:-900}" bash tool.sh "$@" 2>&1; }
during() { # FILE "COMMAND" TEST...: the test runs, and when it leaves that file the command does
  local a f=$1 what=$2; shift 2; docker exec "$N-tool" rm -f "$f" 2>/dev/null
  ( for _ in $(seq 1 1200); do docker exec "$N-tool" test -f "$f" 2>/dev/null && { $what >/dev/null; break; }; sleep .5; done ) & a=$!
  try "$@"; kill $a 2>/dev/null; wait $a 2>/dev/null
}

one() { # one test, with what it needs around it
  local a f p
  case $1 in
    t9|t9.restart|t17|t103) docker rm -f "$N-sftp" >/dev/null 2>&1; docker run -d --name "$N-sftp" --network "openregia-test$L" --network-alias openregia-ci-sftp atmoz/sftp "tester:$SFTP_PASS:1001:100:music" >/dev/null 2>&1
      for _ in $(seq 60); do docker logs "$N-sftp" 2>&1 | grep -q 'Server listening' && break; sleep .5; done ;; # the first time it makes its keys
  esac
  case $1 in
    t9.restart) try t9.py restart ;;
    t11) # backup and restore: in between, the server must be off, as the README says
      a=$(try t11.py before); echo "$a"; f=$(echo "$a" | sed -n 's/^FILE //p'); docker stop -t 20 "$N-app" >/dev/null
      docker run --rm --network "openregia-test$L" -e DATABASE_URL='postgres://openregia:openregia@openregia-ci-db:5432/openregia?sslmode=disable' -v openregia-ci-bin:/app -v "$N-data:/var/openregia" --entrypoint /app/openregia openregia-base restore "/var/openregia/backups/$f" || echo "--- 0 ok, 1 failed"
      docker start "$N-app" >/dev/null; healthy; sleep 3; try t11.py after ;; # the same box: it remembers how things were
    t17) # music on another server, which goes down and comes back
      try t17.py move; docker stop -t 2 "$N-sftp" >/dev/null; try t17.py down; docker start "$N-sftp" >/dev/null; sleep 25; try t17.py up ;;
    t72) # an update while people listen: when the test says so, the program is replaced
      for p in plain demand sounds sounds-demand; do during /tmp/t72.go "docker restart -t 90 $N-app" t72.py $p; done ;;
    t194) # an update for everybody else: who listens, who reads a page, who writes in the control panel. Then a crash, a long absence, and the carrier itself
      docker exec "$N-tool" rm -f /tmp/t194.go 2>/dev/null
      ( while sleep .2; do w=$(docker exec "$N-tool" sh -c 'cat /tmp/t194.go && rm /tmp/t194.go' 2>/dev/null)
          case $w in swap) bash swap.sh "$N-app" ;; kill) bash swap.sh "$N-app" kill ;; carrier) bash swap.sh "$N-carrier" ;; away) docker stop -t 90 "$N-app"; sleep 14; docker start "$N-app" ;; esac >/dev/null
        done ) & a=$!
      try t194.py; kill $a; wait $a 2>/dev/null ;;
    t196) # the same for who watches a live: each time the container is replaced, as an update does, or falls
      for p in "update times=3 keep" "crash keep" "update quality=$([ -n "${CI:-}" ] && echo 720 || echo 1080) codec=hevc far"; do # the four processors of GitHub do not make a second 1080p in HEVC in time
        docker exec "$N-tool" rm -f /tmp/t196.go 2>/dev/null; ( while sleep .3; do w=$(docker exec "$N-tool" sh -c 'cat /tmp/t196.go && rm /tmp/t196.go' 2>/dev/null); [ -z "$w" ] || bash swap.sh "$N-app" "$w"; done ) & a=$!
        try t196.py $p; kill $a; wait $a 2>/dev/null
      done ;;
    t198) # the database goes away for a minute, then it is there and says nothing
      for p in "stop 60" "pause 60"; do T=700 timeout 700 bash dbgap.sh "$N-db" "bash tool.sh" $p 2>&1; docker unpause "$N-db" >/dev/null 2>&1; docker start "$N-db" >/dev/null; healthy; done ;;
    t81) for p in plain sounds; do try t81.py $p; done ;;
    t92) try t92.py; during /tmp/t92.go "docker restart -t 20 $N-app" t92.py app; healthy; during /tmp/t92.go "docker restart -t 20 $N-db" t92.py db; healthy ;;
    t118) for p in mp3 vorbis opus flac browser rtmp; do during /tmp/t118.go "bash killaudio.sh $N-app" t118.py $p; done; try t118.py noise ;;
    t95) try t95.py; during /tmp/t95.go "docker restart -t 90 $N-app" t95.py restart; healthy; try t95.py twice ;;
    t96) for p in "restart -t 90" kill; do try t96.py open; docker $p "$N-app" >/dev/null; docker start "$N-app" >/dev/null; healthy; try t96.py back; done ;;
    t86) bash spare.sh; try t86.py; bash spare.sh rm ;;
    t18) # a second server that takes over
      bash spare.sh
      for p in join down up promote; do
        case $p in down|promote) docker stop -t 2 "$N-app" >/dev/null ;; up) docker start "$N-app" >/dev/null ;; esac
        try t18.py $p
      done
      bash spare.sh rm; docker start "$N-app" >/dev/null; healthy ;;
    t49) # what is encrypted: the database as a thief would see it, the key that gets lost, backups on a server that never saw it
      local key="docker run --rm --user 0 -v $N-data:/d --entrypoint sh openregia-base -c" db="docker exec $N-db pg_dump -U openregia --data-only openregia"
      run49() { docker run --rm --network "openregia-test$L" -v "$(cd ../.. && (pwd -W 2>/dev/null || pwd))/locales:/app-locales:ro" -e LOCALES_DIR=/app-locales -e RECOVERY_CODE="$1" -e DATABASE_URL='postgres://openregia:openregia@openregia-ci-db:5432/openregia?sslmode=disable' -v openregia-ci-bin:/app -v "$N-data:/var/openregia" --entrypoint /app/openregia openregia-base restore "/var/openregia/backups/$2" 2>&1; }
      a=$(try t49.py fill); echo "$a"; f=$(echo "$a" | sed -n 's/^FILE //p'); p=$(echo "$a" | sed -n 's/^CODE //p')
      $db | docker exec -i "$N-tool" sh -c 'cat > /tmp/dump.sql'; try t49.py raw
      docker stop -t 20 "$N-app" >/dev/null; $key 'rm -rf /d/secret' # the key is lost, the database is not
      docker exec "$N-db" psql -qU openregia -c "UPDATE users SET totp_secret = totp_secret" >/dev/null; docker start "$N-app" >/dev/null; healthy; try t49.py lost
      docker stop -t 20 "$N-app" >/dev/null; docker exec "$N-db" psql -qU openregia -c "UPDATE live_videos SET key = 'typed-by-an-old-version'" >/dev/null; docker start "$N-app" >/dev/null; healthy
      $db | docker exec -i "$N-tool" sh -c 'cat > /tmp/dump.sql'; try t49.py old
      docker stop -t 20 "$N-app" >/dev/null; $key 'rm -rf /d/secret; cp "/d/backups/$0" /d/backups/bad.tar.gz.age; printf XXXX | dd of=/d/backups/bad.tar.gz.age bs=1 seek=15000 conv=notrunc 2>/dev/null' "$f"
      $key 'cd /tmp && printf "%s\\n" "SELECT 1;" "\! touch /var/openregia/broken-in" > database.sql && tar czf /d/backups/hostile.tar.gz database.sql && chmod 644 /d/backups/hostile.tar.gz' # a stranger's file
      { echo "without: $(run49 '' "$f" | tail -1)"; echo "wrong: $(run49 'AAAA-BBBB' "$f" | tail -1)"; echo "damaged: $(run49 "$p" bad.tar.gz.age | tail -1)"; echo "hostile: $(run49 '' hostile.tar.gz | tail -1)"; echo "left: $($key 'ls /d')" | tr '\n' ' '; echo; } | tee -a /dev/stderr | docker exec -i "$N-tool" sh -c 'cat > /tmp/restores'
      docker start "$N-app" >/dev/null; healthy; try t49.py untouched; docker stop -t 20 "$N-app" >/dev/null
      run49 "$p" "$f" || echo "--- 0 ok, 1 failed"; docker start "$N-app" >/dev/null; healthy; try t49.py restored ;;
    t25|t48|t69) # the synthetic voice lives with the bots; the natural ones are 400 MB, downloaded once for all the runs
      local keep="docker run --rm --user 0 -v $N-data:/d -v openregia-ci-voices:/v --entrypoint sh openregia-base -c"
      docker build -q -t openregia-bots:test ../../bots >/dev/null
      [ "$1" = t69 ] && $keep 'mkdir -p /d/voices /v/st3 && cp -r /v/st3 /d/voices/ && chown -R 100:101 /d/voices'
      docker run -d --name "$N-voice" --network "openregia-test$L" --read-only --tmpfs /tmp:mode=1777 --cap-drop ALL -v "$N-bots:/bots:ro" openregia-bots:test >/dev/null
      try "$1.py"; docker rm -f "$N-voice" >/dev/null; [ "$1" = t69 ] && $keep 'cp -u /d/voices/st3/* /v/st3/' ;;
    t195) # the calls of Telegram and Discord, with their real program: the container is replaced as an update does, then it crashes
      docker build -q -t openregia-bots:test ../../bots >/dev/null; try t195.py open
      docker run -d --init --name "$N-calls" --network "openregia-test$L" --read-only --tmpfs /out:mode=1777 --tmpfs /tmp:mode=1777 --cap-drop ALL -v "$N-bots:/bots:ro" -v "$(pwd -W 2>/dev/null || pwd)/install:/pretend:ro" --entrypoint python openregia-bots:test /pretend/calls.py >/dev/null
      try t195.py ready
      for p in "" kill; do
        bash swap.sh "$N-app" "$p"; healthy; sleep 40; docker exec "$N-tool" rm -rf /tmp/out
        docker exec "$N-calls" tar c -C / out 2>/dev/null | docker exec -i "$N-tool" tar x -C /tmp; try t195.py look "$([ "$p" = kill ] && echo crash || echo update)"
      done
      try t195.py end; docker rm -f "$N-calls" >/dev/null ;;
    t115|t116) # a voice that says notes, in the place of the real one: it only has to look downloaded
      docker run --rm --user 0 -v "$N-data:/d" --entrypoint sh openregia-base -c 'mkdir -p /d/voices; for f in en_US-joe-medium.onnx en_US-joe-medium.onnx.json; do [ -e /d/voices/$f ] || : > /d/voices/$f; done; chown -R 100:101 /d/voices'
      try "$1.py"; docker run --rm --user 0 -v "$N-data:/d" --entrypoint find openregia-base /d/voices -size 0 -delete ;;
    t53) # an update, then a crash, with the lives on
      try t53.py open; docker stop -t 90 "$N-app" >/dev/null; sleep 15; docker start "$N-app" >/dev/null; healthy; try t53.py back
      docker kill "$N-app" >/dev/null; sleep 5; docker start "$N-app" >/dev/null; healthy; try t53.py crash; try t53.py end
      sql53() { docker exec "$N-db" psql -qtAU openregia -c "$1"; } # the power goes away for three hours while somebody listens
      docker kill "$N-app" >/dev/null; sql53 "DELETE FROM vitals; INSERT INTO vitals (moment, samples, cpu, cpu_max, stolen, memory, late, holes, silent, dropped) VALUES (now() - interval '3 hours', 1, 0, 0, 0, 0, 0, 0, 0, 0);
        INSERT INTO listeners (station_id, hash, device, started_at) VALUES (1, 'power-cut', 'desktop', now() - interval '3 hours 10 minutes')"
      docker start "$N-app" >/dev/null; healthy; a=$(sql53 "SELECT round(extract(epoch FROM ended_at - started_at) / 60) FROM listeners WHERE hash = 'power-cut'"); sql53 "DELETE FROM listeners WHERE hash = 'power-cut'"
      if [ "$a" = 20 ]; then echo "  ok  hours without power are not listening"; else echo "  FAIL  hours without power are not listening ($a minutes)"; fi
      docker stop -t 20 "$N-app" "$N-db" >/dev/null; docker start "$N-app" >/dev/null; sleep 5; docker start "$N-db" >/dev/null; a=$SECONDS; healthy; a=$((SECONDS - a)) # the computer turns on, and the database is the last one ready
      if [ "$a" -lt 15 ]; then echo "  ok  it waits for a database that starts later"; else echo "  FAIL  it waits for a database that starts later ($a s)"; fi ;;
    t73) # lives in HEVC and AV1: an update, a crash, and the computer that goes away
      try t73.py open; docker stop -t 90 "$N-app" >/dev/null; sleep 15; docker start "$N-app" >/dev/null; healthy; try t73.py back
      docker kill "$N-app" >/dev/null; sleep 5; docker start "$N-app" >/dev/null; healthy; try t73.py crash; try t73.py away; try t73.py end ;;
    t52) # the sound stops three times
      try t52.py; for _ in 1 2 3; do docker exec "$N-app" sh -c 'for p in /proc/[0-9]*; do [ "$(cat $p/comm 2>/dev/null)" = liquidsoap ] && kill -STOP "${p#/proc/}" && sleep 2.5 && kill -CONT "${p#/proc/}"; done'; sleep 4; done; try t52.py holes ;;
    t57) # a month of listening, made up
      a=$(try t57.py new); echo "$a"; read -r _ st pl sto <<< "$(echo "$a" | grep '^STATION ')"
      docker exec -i "$N-db" psql -qU openregia -v ON_ERROR_STOP=1 -v station="$st" -v playlist="$pl" -v storage="$sto" < t57.sql
      try t57.py advice ;;
    t78) # two months of a station, made up
      a=$(try t78.py new); echo "$a"; read -r _ st pl ev sto shop rival _ <<< "$(echo "$a" | grep '^STATION ')"
      docker exec -i "$N-db" psql -qU openregia -v ON_ERROR_STOP=1 -v station="$st" -v playlist="$pl" -v evening="$ev" -v storage="$sto" -v shop="$shop" -v rival="$rival" < t78.sql
      T=600 during /tmp/t78.go "docker restart -t 20 $N-app" t78.py month; healthy ;;
    t33) # the database freezes
      (sleep 6; docker pause "$N-db"; sleep 50; docker unpause "$N-db") >/dev/null & T=300 try t33.py; wait $! ;;
    t59|t61) try "$1.py"; try "$1.py" far ;; # made by the server, then by a computer somewhere else
    t193*) # the search of the settings, in a real browser: a third of them at a time
      case $1 in t193) a=1/3 ;; t193.b) a=2/3 ;; *) a=3/3 ;; esac
      SHARE=$a NET="openregia-test$L" H=openregia-ci-app ADMIN_PASS="$(cat ".pass$L")" timeout 900 bash desk/run.sh t193.mjs 2>&1 ;;
    t141|t142|t143) # the desk of the Studio, in a real browser; the points of a track have a part that needs none
      [ "$1" = t142 ] && try t142.py
      NET="openregia-test$L" H=openregia-ci-app ADMIN_PASS="$(cat ".pass$L")" timeout 900 bash desk/run.sh "$1.mjs" 2>&1 ;;
    t134) T=1700 try t134.py ;; # it may have to wait for the hour to begin
    t154) T=900 try t154.py ;; # the letters leave slowly on purpose
    t159) # the plugin in a real WordPress
      NET="openregia-test$L" H=openregia-ci-app ADMIN_PASS="$(cat ".pass$L")" SITES=1 timeout 900 bash wordpress/run.sh 2>&1 ;;
    t167) try t167.py; bash drill.sh "$N-app" "bash tool.sh"; healthy ;; # a fire drill, and another with the plug pulled halfway
    t168) docker run --rm --network none -v "$(cd ../.. && (pwd -W 2>/dev/null || pwd)):/src:ro" openregia-ci-tool bash /src/backend/livetest/install/check.sh 2>&1 ;; # before an installation: needs no copy
    t170) bash home.sh up "openregia-test$L" "$N" >/dev/null; try t170.py ha; bash home.sh down "$N" ;; # a real Mosquitto and a real Home Assistant
    *) try "$1.py" ;;
  esac
}
run() { # one test and its result: name, ok, failed, seconds
  local s=$SECONDS f=$R/$1${2:-}.log bad; one "$1" > "$f"
  docker rm -f "$N-sftp" >/dev/null 2>&1
  awk -v t="$1" -v s=$((SECONDS - s)) '/^Traceback/{bad++} /^--- /{ok+=$2; bad+=$4; n++} END{print t, ok+0, n?bad+0:1, s}' "$f" > "$f.sum"
  cat "$f.sum" >> $R/done; read -r _ _ bad _ < "$f.sum"; rm "$f.sum"
  [ "$bad" = 0 ]
}
errors() { docker logs "$N-app" 2>&1 | grep 'DATA RACE\|unexpected error\|internal error\|^panic' -A12 > "$R/errors$L.txt"; }
open() { export L; N=openregia-ci$L; docker rm -f "$N-tool" >/dev/null 2>&1; bash ci.sh start > $R/start$L.log 2>&1 && run t1 "-$L" && { run t2 "-$L" || run t2 "-$L"; } || { echo "copy ${L:-0}: it did not start, see $R"; return 1; }; }
close() {
  errors; [ -z "$L" ] && return # the first copy stays, to look at it
  docker rm -f -v "$N-app" "$N-db" "$N-tool" "$N-carrier" >/dev/null 2>&1; docker volume rm "$N-data" "$N-bots" "$N-updates" "$N-carrier" >/dev/null 2>&1; docker network rm "openregia-test$L" >/dev/null 2>&1; rm -f ".pass$L"
}
again_now() { # a test that failed is tried again at once, in the same copy: we know sooner whether it is real
  cp "$R/$1.log" "$R/$1.first.log"; calm; fresh
  if run "$1"; then echo "$1 failed, passed when tried again at once:"; grep FAIL "$R/$1.first.log" | cut -c1-300 | head -3
  else echo "######## $1 FAILS TWICE"; why() { grep 'FAIL\|Traceback' -A3 "$1" | cut -c1-400 | head -12; }; echo "the first time:"; why "$R/$1.first.log"; echo "the second:"; why "$R/$1.log"; echo "$1" >> $R/again; fi # and once more at the end, alone
}
lane() {
  L=$1; if [ -z "$L" ] && [ -n "$opened" ]; then export L; N=openregia-ci; else open || return; fi
  while take; do
    [ "$t" = t134 ] && [ -s $R/queue ] && [ "$(date -u +%-M)" -gt 35 ] && { echo t134 >> $R/queue; continue; } # it has to begin in the first half of an hour, or it waits for the next one
    calm; fresh; run "$t" || again_now "$t"
  done
  [ -z "$L" ] || close
}

[ "$LANES" -gt "$(grep -c . $R/queue)" ] && LANES=$(grep -c . $R/queue); [ $LANES -lt 1 ] && LANES=1
echo "$LANES copies"
ahead() { calm; fresh; run "$1" || again_now "$1"; }
opened=; solo=(); for t in t53 t72 t73 t61 "${all[@]}"; do [[ $alone == *" $t "* && " ${all[*]} " == *" $t "* && " ${solo[*]} " != *" $t "* ]] && solo+=("$t"); done
if [[ " ${solo[*]} " == *" t53 "* ]]; then L=''; open && { opened=1; ahead t53; }; solo=("${solo[@]:1}"); fi # an update with the lives on, before everything else
for i in $(seq 1 $((LANES - 1))); do lane "$i" & sleep 4; done; lane ""; wait
export L=''; N=openregia-ci
for t in "${solo[@]}"; do ahead "$t"; done
bad=0
for t in $(sort -u $R/again); do # once more, with the computer all for itself
  [ "$LANES" = 1 ] && { bad=1; continue; } # it already had it, both times
  calm; fresh; cp "$R/$t.log" "$R/$t.first.log"
  if run "$t"; then echo "$t failed among the others, passed alone:"; grep FAIL "$R/$t.first.log" | cut -c1-300 | head -3
  else bad=1; echo "######## $t FAILED TWICE"; grep 'FAIL\|Traceback' -A3 "$R/$t.log" | cut -c1-400 | head -20; [ -s "$R/$t.log" ] || echo "no output"; fi
done
for t in "${all[@]}"; do grep -q "^$t " $R/done || { bad=1; echo "######## $t did not run"; }; done
close
r=$(cat $R/errors*.txt | grep -c 'DATA RACE\|unexpected error\|internal error\|^panic'); [ "$r" = 0 ] || { bad=1; echo "data races or internal errors: $r"; cat $R/errors*.txt | head -30 | cut -c1-300; }
{ cat .times 2>/dev/null; awk '{print $1, $4}' $R/done; } | awk '{t[$1]=$2} END{for(k in t) print k, t[k]}' > .times.new && mv .times.new .times
awk -v m=$(((SECONDS - started) / 60)) '{ok+=$2; s+=$4} END{printf "%d tests, %d checks, %d minutes (%d one after the other)\n", NR, ok, m, s/60}' $R/done
[ $bad = 0 ] && echo ALL GOOD || { echo THERE ARE FAILURES; exit 1; }
