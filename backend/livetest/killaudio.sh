# killaudio.sh NAME : the audio engine of that copy dies without a word, as when it crashes
docker exec "$1" sh -c 'for p in /proc/[0-9]*; do if grep -aq "^liquidsoap" $p/cmdline 2>/dev/null; then kill -9 ${p#/proc/}; fi; done'
