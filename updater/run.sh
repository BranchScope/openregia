#!/usr/bin/env bash
# The helper behind the "Update" button of the control panel. It is the only part of OpenRegia that can touch Docker, and
# it has no door towards the network: it waits for a request in a folder shared with the panel. A version number does what
# ./openregia.sh update would do, "bots on" and "bots off" what ./openregia.sh bots would. Nothing else is accepted.
set -u
box=/updates
cd "$HERE" || exit 1
state() { printf '{"state":"%s","version":"%s"}' "$1" "$2" > "$box/state.new" && mv "$box/state.new" "$box/state"; }

if [ "${1:-}" = now ]; then # a container of its own: the helper itself is replaced during the update
  state running "$2"
  : > "$box/log"
  (while sleep 20; do touch "$box/log"; done) & beat=$!
  case "$2" in bots*) what=("bots" "${2#bots }") ;; *) what=("update" "$2") ;; esac
  OPENREGIA_YES=1 bash ./openregia.sh "${what[@]}" > "$box/log" 2>&1 </dev/null && r='done' || r='failed'
  kill $beat
  chown -R "$(stat -c %u:%g .)" docker-compose.yml .env .env.example nginx openregia.sh backups 2>/dev/null # as they were, not of root
  state $r "$2"
  exit
fi

trap exit TERM INT
while :; do
  touch "$box/alive"
  if [ -f "$box/request" ]; then
    v=$(head -c 40 "$box/request")
    if [[ $v =~ ^([0-9]+\.[0-9]+\.[0-9]+|bots\ (on|off))$ ]]; then
      state running "$v"
      docker run -d --rm --name openregia-updating --network host --volumes-from "$HOSTNAME" -e HERE="$HERE" \
        "$(docker inspect -f '{{.Image}}' "$HOSTNAME")" now "$v" > /dev/null 2> "$box/log" || state failed "$v"
    fi
    rm -f "$box/request"
  fi
  sleep 2 & wait $!
done
