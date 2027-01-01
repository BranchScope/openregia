#!/usr/bin/env bash
# Runs a command. If it fails, its last lines become a note on the page of the run, which anybody can read without signing in.
# TRIES=3: a server that gives its files to everybody may be tired for a moment.
log=$(mktemp)
for n in $(seq "${TRIES:-1}"); do
  [ "$n" = 1 ] || sleep 30
  "$@" 2>&1 | tee "$log"
  code=${PIPESTATUS[0]}
  [ "$code" != 0 ] || break
done
[ "$code" = 0 ] || {
  why=$(grep -aiE 'error|fail|panicked|denied|not found' "$log" | grep -avE 'Compiling|Downloaded| ok$|0 failed' | tail -n 12; echo ...; tail -n 15 "$log")
  why=${why//'%'/%25}; why=${why//$'\r'/}; echo "::error::${why//$'\n'/%0A}"
}
exit "$code"
