#!/usr/bin/env bash
# HTTP/3 with the real Compose file: the command that turns it on, what the header says, a taken port, and how long a page takes to
# open on a bad line compared with HTTP/2.
#   N=name DIR=/a/folder/of/its/own bash http3.sh [up|try|button|measure|move|rm]
# It needs openregia-base, openregia-carrier and openregia-ci-tool, like ci.sh.
set -u
export MSYS_NO_PATHCONV=1
: "${N:?}" "${DIR:?}"; P=${PORT:-18560}; here=$(cd "$(dirname "$0")/../../.." && pwd); w() { (cd "$1" && (pwd -W 2>/dev/null || pwd)); }
case $N in openregia|openregia-ci*) echo "choose another name"; exit 1 ;; esac
mkdir -p "$DIR/radio"; W=$(w "$DIR"); ok=0; bad=0
check() { if eval "$2"; then ok=$((ok+1)); echo "  ok  $1"; else bad=$((bad+1)); echo "  FAIL $1"; fi; }
dc() { (cd "$DIR/radio" && docker compose "$@"); }
script() { (cd "$DIR/radio" && OPENREGIA_YES=1 bash openregia.sh "$@"); }
[ -s "$DIR/pass" ] || head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n' > "$DIR/pass"
tool() { docker run --rm --init --network "${N}_default" -v "$(w "$here/backend/livetest"):/t:ro" -e ADMIN_PASS="$(cat "$DIR/pass")" -e H=openregia -e PYTHONPATH=/t -e PYTHONDONTWRITEBYTECODE=1 -w /tmp -i openregia-ci-tool python3 -u "$@"; }

up() {
  docker run --rm --cpus 6 -v "$(w "$here/backend"):/src" -v openregia-gomod:/go/pkg/mod -v openregia-gocache:/root/.cache/go-build -v "$W:/out" -w /src golang:trixie go build -o /out/openregia ./cmd/openregia || exit 1
  rm -rf "$DIR/web" "$DIR/locales"; cp -R "$here/frontend/dist" "$DIR/web"; cp -R "$here/locales" "$DIR/locales"
  printf 'FROM openregia-base\nCOPY openregia /usr/local/bin/openregia\nCOPY web /app/web\nCOPY locales /app/locales\nENV CERT_DIR=/certs\nHEALTHCHECK --interval=60s --start-interval=2s --start-period=60s --timeout=6s CMD ["openregia", "healthcheck"]\nENTRYPOINT ["openregia"]\nCMD ["serve"]\n' > "$DIR/Dockerfile"
  docker build -q -t "$N-app" "$W" >/dev/null && docker build -q -t "$N-ears" "$(w "$here/backend/livetest/together")" >/dev/null || exit 1
  sed -e "s#ghcr.io/branchscope/openregia:carrier-2#openregia-carrier#; s#ghcr.io/branchscope/openregia:\${OPENREGIA_VERSION:-latest}#$N-app#; s#^name: openregia\$#name: $N#" "$here/docker-compose.yml" > "$DIR/radio/docker-compose.yml"
  printf 'services:\n  openregia:\n    environment:\n      PUBLIC_HTTP3_PORT: "443"\n' > "$DIR/radio/docker-compose.override.yml" # the port on this computer is another one
  sed 's#^signed() {#signed() { return 0; }; before() {#' "$here/openregia.sh" > "$DIR/radio/openregia.sh"; rm -rf "$DIR/radio/nginx"; cp -R "$here/nginx" "$DIR/radio/"
  { echo "POSTGRES_PASSWORD=$(cat "$DIR/pass")"; echo "SETUP_CODE=off"; echo "HTTP_PORT=127.0.0.1:$P"; echo "HTTPS_PORT=127.0.0.1:$((P+1))"; echo "STREAM_PORT=127.0.0.1:$((P+2))"; echo "SHOUTCAST_PORT=127.0.0.1:$((P+3))"; echo "SFTP_PORT=127.0.0.1:$((P+4))"; } > "$DIR/radio/.env"
  dc up -d --wait || exit 1
  # The domain leads to a container that hands everything over: this is where the line gets worse.
  docker run -d --init --name "$N-line" --network "${N}_default" --network-alias radio.test --cap-add NET_ADMIN --sysctl net.ipv4.ip_forward=1 "$N-ears" sleep infinity >/dev/null
  for t in t1.py t2.py; do tool /t/$t 2>&1 | grep "FAIL\|^---"; done
  docker run --rm --user 100:101 -v "${N}_certs:/certs" --entrypoint sh "$N-ears" -c 'cd /tmp && openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 89 -subj /CN=radio.test -addext subjectAltName=DNS:radio.test -keyout k -out c 2>/dev/null && openssl ec -in k -out e 2>/dev/null && cat e c > /certs/radio.test && openssl x509 -in c -pubkey -noout | openssl pkey -pubin -outform der | openssl dgst -sha256 -binary | base64' > "$DIR/spki"
  doors
  tool - <<'P'
from lib import *
c=admin(); c.put("/api/settings",{"https_domain":"radio.test","force_https":True}); e=time.time()+40
while time.time()<e and not (c.get("/api/settings").get("cert") or {}).get("expires"): time.sleep(2)
x=c.get("/api/settings")["cert"]; check("the certificate is there",x.get("expires"),x)
c.put("/api/stations/1",{"enable_hls":True})
P
}
doors() { # the addresses change when a container is made again
  local a b; a=$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$(dc ps -q nginx)"); b=$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$(dc --profile http3 ps -q http3)" 2>/dev/null)
  docker exec "$N-line" sh -c "iptables -t nat -F; iptables -t nat -A PREROUTING -p tcp --dport 443 -j DNAT --to $a:8443; iptables -t nat -A PREROUTING -p tcp --dport 80 -j DNAT --to $a:8080; [ -z '$b' ] || iptables -t nat -A PREROUTING -p udp --dport 443 -j DNAT --to $b:8443; iptables -t nat -A POSTROUTING -j MASQUERADE; conntrack -F 2>/dev/null"
}
state() { tool - <<P
from lib import *
c=admin(); h=c.get("/api/system/http3"); print("   ",h); $1
done(); sys.exit(1 if failed else 0)
P
}
header() { docker run --rm --network "${N}_default" openregia-ci-tool curl -sk -o /dev/null -D - https://radio.test/demo | tr -d '\r' | grep -i '^alt-svc' ; }

try() {
  check "nothing is said about it at first" '[ -z "$(header)" ]'
  check "and there is no container" '[ -z "$(dc --profile http3 ps -q http3)" ]'
  state 'check("off",not h["on"] and h["domain"],h); h=c.post("/api/system/http3",{"on":True}); check("on, but nobody is there",h["on"] and not h["here"] and not h["open"],h)'
  check "the browsers are not sent there" '[ "$(header)" = "alt-svc: clear" ] || [ -z "$(header)" ]'
  docker run -d --rm --name "$N-thief" -p "127.0.0.1:$((P+1)):9/udp" openregia-ci-tool sleep 120 >/dev/null
  check "a taken port: the command says so" '! script http3 on > "$DIR/out" 2>&1 && grep -q "everything else goes on as before" "$DIR/out"'
  check "and nothing else changed" '[ -z "$(dc --profile http3 ps -aq http3)" ] && ! grep -q "http3" "$DIR/radio/.env" && [ -n "$(dc ps -q --status running nginx)" ]'
  docker rm -f "$N-thief" >/dev/null
  check "with the port free it starts" 'script http3 on > "$DIR/out" 2>&1 && grep -q "COMPOSE_PROFILES=.*http3" "$DIR/radio/.env"'
  state 'check("it is there, but the port is closed outside",h["here"] and not h["open"],h)'
  doors
  state 'check("now it is open",h["here"] and h["open"],h)'
  echo "    $(header)"
  check "the browsers are told" 'header | grep -q "h3=\":443\"; ma=86400"'
  docker run --rm --network "${N}_default" --shm-size 1g -e HOME=/tmp "$N-ears" node open.mjs https://radio.test/demo "$(cat "$DIR/spki")" 0 x listen 15
}
button() { # the same switch, where the helper of the updates is there to do it
  local inside=$W/radio; case "$inside" in [A-Z]:*) inside=/run/desktop/mnt/host/$(printf %s "${inside%%:*}" | tr A-Z a-z)${inside#*:} ;; esac
  docker build -q -t "$N-updater" "$(w "$here/updater")" >/dev/null || exit 1
  sed -i "s#ghcr.io/branchscope/openregia:updater-.*#$N-updater#" "$DIR/radio/docker-compose.yml"
  printf '%s\n' "HERE=$W/radio" "HERE_INSIDE=$inside" "COMPOSE_PROJECT_NAME=$N" >> "$DIR/radio/.env"; script http3 off >/dev/null 2>&1; dc --profile updates up -d --no-deps updater >/dev/null 2>&1; sleep 8
  for on in True False; do
    state "h=c.post('/api/system/http3',{'on':$on}); e=time.time()+90
while time.time()<e:
    h=c.get('/api/system/http3')
    if h['state'] not in ('running','asked') and h['here']==$on: break
    time.sleep(3)
check('the helper: on=$on',h['button'] and h['here']==$on and h['state']!='failed',h)"
    [ $? = 0 ] && ok=$((ok+1)) || bad=$((bad+1))
    check "  and the container agrees" '[ "$on" = True ] && [ -n "$(dc --profile http3 ps -q --status running http3)" ] || { [ "$on" = False ] && [ -z "$(dc --profile http3 ps -aq http3)" ]; }'
  done
}
measure() { # the same page with each, taking turns
  doors
  # Or a lost packet of TCP would be a whole burst of them, and HTTP/2 would look better than it is.
  for c in "$(dc ps -q nginx)" "$(dc --profile http3 ps -q http3)" "$N-line"; do docker run --rm --network "container:$c" --cap-add NET_ADMIN "$N-ears" ethtool -K eth0 tso off gso off gro off >/dev/null 2>&1; done
  for line in ${LINES_:+"$LINES_"} "rate 20mbit delay 20ms" "rate 10mbit delay 40ms 8ms loss 1%" "rate 10mbit delay 40ms 8ms loss 3%"; do # with a rate the packets keep their order, as on a real line
    docker exec "$N-line" sh -c "tc qdisc del dev eth0 root 2>/dev/null; tc qdisc add dev eth0 root netem $line"; echo "== $line, each way"
    for how in h2 h3 h2 h3; do docker run --rm --network "${N}_default" --shm-size 1g -e HOME=/tmp "$N-ears" node open.mjs https://radio.test/demo "$(cat "$DIR/spki")" "${TIMES:-25}" $how; done
  done
  docker exec "$N-line" tc qdisc del dev eth0 root
}
move() { # the listener comes from another address all of a sudden. Nobody says that the old connection is over, unless TOLD=1
  local net; net=$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$N-line" | cut -d. -f1-3)
  for how in h2 h3; do
    docker exec "$N-line" ip addr del "$net.200/32" dev eth0 2>/dev/null; docker exec "$N-line" iptables -F FORWARD; doors
    docker run -d --name "$N-phone" --network "${N}_default" --shm-size 1g -e HOME=/tmp "$N-ears" node open.mjs https://radio.test/demo "$(cat "$DIR/spki")" 0 $how listen 60 >/dev/null
    sleep 30; docker exec "$N-line" sh -c "ip addr add $net.200/32 dev eth0; iptables -t nat -D POSTROUTING -j MASQUERADE; iptables -t nat -A POSTROUTING -j SNAT --to $net.200; [ '${TOLD:-}' ] || iptables -A FORWARD -p tcp --tcp-flags RST RST -j DROP; conntrack -F" 2>/dev/null
    docker wait "$N-phone" >/dev/null; echo "== $how"; docker logs "$N-phone"; docker rm "$N-phone" >/dev/null
  done
}
remove() { docker rm -f "$N-line" "$N-thief" "$N-phone" >/dev/null 2>&1; dc --profile http3 --profile updates down -v >/dev/null 2>&1; docker rmi "$N-app" "$N-ears" "$N-updater" >/dev/null 2>&1; }
case "${1:-}" in up|try|button|measure|move) $1 ;; rm) remove; exit ;; *) up; try; measure; move; button ;; esac
echo "--- $ok ok, $bad failed"; [ $bad = 0 ]
