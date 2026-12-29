#!/usr/bin/env bash
# Generates every variant of the audio configuration and has Liquidsoap validate them.
set -e
cd "$(dirname "$0")"; export MSYS_NO_PATHCONV=1
out="$( (pwd -W 2>/dev/null || pwd) )/.liq-check"; mkdir -p .liq-check; rm -f .liq-check/*.liq
DEV_ARGS="-v $out:/liqout -e LIQ_OUT=/liqout" ./dev.sh go test -count=1 ./internal/liq
docker run --rm -v "$out:/l" --entrypoint bash savonet/liquidsoap:v2.4.7 -c 'touch /tmp/e.m3u; bad=0; for f in /l/*.liq; do if liquidsoap --check $f > /tmp/o 2>&1; then echo "ok  $(basename $f)"; else echo "ERROR $(basename $f)"; grep -A14 Error /tmp/o; bad=1; fi; done; exit $bad'
