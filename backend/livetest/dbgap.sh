#!/bin/bash
# The database of a trial copy goes away and comes back while t198.py listens.   dbgap.sh NAME-db "command that runs a test" [stop|pause] [seconds…]
export MSYS_NO_PATHCONV=1; set -o pipefail # Git Bash would take the paths of the container for its own
$2 t198.py "${@:3}" | while IFS= read -r l; do
  echo "$l"; case $l in "@ "*) docker ${l#@ } "$1" >/dev/null ;; esac # what the test asks for: stop, start, pause, unpause
done
