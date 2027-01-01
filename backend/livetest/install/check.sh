#!/bin/bash
# t168. What openregia.sh looks at before an installation, on computers of every kind: they are all pretend ones.
#   docker run --rm --network none -v "$PWD:/src:ro" openregia-ci-tool bash /src/backend/livetest/install/check.sh
here=$(cd "$(dirname "$0")" && pwd); SCRIPT=${SCRIPT:-$here/../../../openregia.sh}; ok=0; bad=0
check() { if eval "$2"; then ok=$((ok+1)); echo "  ok  $1"; else bad=$((bad+1)); echo "  FAIL $1"; sed 's/^/      /' $ST/out; fi; }
# Each command answers as it was told last, and fails at what nobody told it.
X=$(mktemp); cat > $X <<'E'
#!/bin/bash
c=${0##*/}; echo "$c $*" >> $ST/log
while read -r f; do [[ "$*" != $(cat "$f") ]] || { cat "${f%.p}.o"; exit; }; done < <(ls -r $ST/$c.*.p 2>/dev/null)
exit 1
E
chmod +x $X
told=100; set_() { told=$((told+1)); printf '%s' "$2" > $ST/$1.$told.p; printf "$3" > $ST/$1.$told.o; }
memory() { printf "MemTotal: %s kB\nSwapTotal: %s kB\n" $(($1 * 1024)) $(($2 * 1024)) > $ST/proc/meminfo; }
free() { for f in $ST/$1.*.p; do [ "$(cat $f)" != "$2" ] || rm $f; done; }
new() {
  export ST=$(mktemp -d) PRETEND; PRETEND=$ST; DMI=$ST/sys/class/dmi/id; mkdir -p $DMI $ST/proc $ST/bin; memory 4000 0; for c in uname getconf systemd-detect-virt sysctl df ss ip getent curl docker sudo timedatectl; do cp $X $ST/bin/$c; done; D=$(mktemp -d)/radio; mkdir -p $D; cd $D; cp $SCRIPT openregia.sh; echo "== $1"
  set_ uname -m 'x86_64\n'; set_ uname -s 'Linux\n'; set_ getconf LONG_BIT '64\n'
  set_ df '*' 'Filesystem 1024-blocks Used Available Capacity Mounted\n/dev/sda1 80000000 1 60000000 1%% /\n'
  set_ ss '*' ''; set_ ip '-4 route get*' '1.1.1.1 via 203.0.113.1 dev eth0 src 203.0.113.7 uid 0\n'; set_ ip '-4 route show default' 'default via 203.0.113.1\n'
  set_ ip '-6 addr*' '    inet6 2001:db8::7/64 scope global\n'
  set_ curl '-sS*' ''; set_ curl '-sI*' "HTTP/1.1 301\r\nDate: $(LC_ALL=C date -u '+%a, %d %b %Y %H:%M:%S GMT')\r\n"
  set_ docker info ''; set_ docker 'compose version' ''; set_ docker 'version*' '29.0.1\n'; set_ docker '--version' 'Docker version 29\n'; set_ docker 'ps*' ''
  set_ getent 'ahostsv4*' '203.0.113.7 STREAM\n203.0.113.7 DGRAM\n'
}
go() { before=$(find . -type f -exec md5sum {} + | sort); PATH=$ST/bin:/usr/bin:/bin HOME=/home/x timeout 30 bash openregia.sh "$@" > $ST/out 2>&1 < /dev/null; code=$?; after=$(find . -type f -exec md5sum {} + | sort); }
says() { grep -qF -- "$1" $ST/out; }
taken() { set_ ss "*= :$1" "LISTEN 0 511 0.0.0.0:$1 0.0.0.0:* ${2:+users:((\"$2\",pid=1,fd=6))}\n"; }

new "an ordinary server"; go check --domain radio.example.com
check "it can be installed" '[ $code = 0 ] && ! says "[no]" && says "radio.example.com leads here" && says "Free ports: 80 443 8000 8001 2022"'
check "nothing has changed" '[ "$before" = "$after" ]'
check "of Docker it only asks" '! grep "^docker " $ST/log | grep -v "^docker info\|^docker version\|^docker --version\|^docker compose version\|^docker ps"'
check "and of the system too" '! grep -q "^sudo\|^timedatectl" $ST/log'
new "an old processor"; set_ uname -m 'i686\n'; go check; check "it says so" '[ $code = 1 ] && says "needs a 64-bit processor"'
new "a 32-bit system on a Raspberry Pi"; set_ uname -m 'aarch64\n'; set_ getconf LONG_BIT '32\n'; go check; check "it says what to install" '[ $code = 1 ] && says "the system has 32"'
new "OpenVZ"; set_ systemd-detect-virt '' 'openvz\n'; go check; check "Docker would not work" '[ $code = 1 ] && says "OpenVZ"'
new "little memory"; memory 480 0; go check; check "512 MB are too few" '[ $code = 1 ] && says "480 MB are too few"'; memory 960 0; go check; check "1 GB without swap: a warning" '[ $code = 0 ] && says "Add 1 GB of swap"'; memory 960 1024; go check; check "with swap it is fine" 'says "960 MB, enough for one station"'
new "the disk is almost full"; set_ df '*' 'F\n/dev/sda1 1 1 2000000 1%% /\n'; go check; check "it does not begin" '[ $code = 1 ] && says "Disk: 1 GB free"'
new "only IPv6"; free curl '-sS*'; free ip '-4 route show default'; free ip '-4 route get*'; set_ ip '-6 route*' 'default via fe80::1\n'; go check; check "it says why GitHub does not answer" '[ $code = 1 ] && says "only an IPv6 address"'
new "no network"; free curl '-sS*'; go check; check "it says so" '[ $code = 1 ] && says "github.com can'"'"'t be reached"'
new "the clock is an hour behind"; set_ curl '-sI*' "HTTP/1.1 301\r\nDate: $(LC_ALL=C date -u -d '+1 hour' '+%a, %d %b %Y %H:%M:%S GMT')\r\n"; go check; check "it says by how much" '[ $code = 0 ] && grep -q "wrong by \(3600\|3599\|3601\) seconds" $ST/out'
new "nginx is already here"; taken 80 nginx; go check; check "both ways out" '[ $code = 1 ] && says "another web server, nginx" && says "disable --now nginx" && says "--http-port 8080"'; go check --http-port 8080 --https-port 8443; check "with other ports it is fine" '[ $code = 0 ]'
new "another container has port 443"; taken 443 docker-proxy; set_ docker 'ps --filter publish=443*' 'traefik-1 shop\n'; go check; check "it says which" '[ $code = 1 ] && says "used by the container traefik-1"'
new "OpenRegia itself has the ports"; taken 80 docker-proxy; set_ docker 'ps --filter publish=80*' 'openregia-nginx-1 openregia\n'; go check; check "they are ours" '[ $code = 0 ] && says "Free ports: 80 443"'
new "port 2022 is taken, without knowing by whom"; taken 2022 ""; go check; check "how to choose another" '[ $code = 1 ] && says "SFTP_PORT=3022 ./openregia.sh install"'; SFTP_PORT=3022 go check; check "and it is enough" '[ $code = 0 ] && says " 3022"'
new "the domain leads elsewhere"; set_ getent 'ahostsv4*' '203.0.113.99 STREAM\n'; go check --domain radio.example.com; check "where it leads and where it should" 'says "leads to 203.0.113.99, and this server is 203.0.113.7"'
new "no record for the domain"; free getent 'ahostsv4*'; go check --domain radio.example.com; check "which one to add" 'says "type A with value 203.0.113.7"'
new "a forgotten AAAA record"; set_ getent 'ahostsv6*' '2001:db8::99 STREAM\n'; go check --domain radio.example.com; check "it says to delete it" 'says "type AAAA" && says "2001:db8::99"'; set_ getent 'ahostsv6*' '2001:db8::7 STREAM\n'; go check --domain radio.example.com; check "one that is right is left alone" '! says AAAA'
new "Cloudflare in front"; set_ getent 'ahostsv4*' '198.51.100.1 STREAM\n'; set_ curl '-sI --max-time 8*' 'HTTP/1.1 200\r\nServer: cloudflare\r\n'; go check --domain radio.example.com; check "the grey cloud" 'says "orange cloud"'
new "at home, behind a router"; set_ ip '-4 route get*' '1.1.1.1 dev eth0 src 192.168.1.20\n'; set_ curl '-s --max-time 8 https://1.1.1.1*' 'fl=1\nip=203.0.113.50\n'; go check; check "both addresses, and what to do" '[ $code = 0 ] && says "behind a router: from outside it is 203.0.113.50, from inside 192.168.1.20"'
new "Oracle"; echo OracleCloud.com > $DMI/chassis_asset_tag; set_ ip '-4 route get*' '1.1.1.1 dev eth0 src 10.0.0.5\n'; set_ curl '-s --max-time 8 https://1.1.1.1*' 'ip=203.0.113.50\n'; go check; check "its closed ports" 'says "a server of Oracle" && says "Security List" && ! says "behind a router"'
new "no Docker yet"; rm $ST/bin/docker; go check; check "it will be asked" '[ $code = 0 ] && says "Docker: missing"'
new "Podman"; set_ docker --version 'podman version 5\n'; go check; check "it says so" '[ $code = 1 ] && says Podman'
new "install: something is in the way"; taken 80 apache2; go install; check "it stops before changing anything" '[ $code = 1 ] && says "Nothing was changed" && [ "$before" = "$after" ] && ! grep -q "^docker \(pull\|create\|compose \(pull\|up\)\)" $ST/log'
new "install: no Docker, and a disk that is full"; rm $ST/bin/docker; set_ df '*' 'F\n/dev/sda1 1 1 2000000 1%% /\n'; OPENREGIA_YES=1 go install; check "Docker is not installed either" '[ $code = 1 ] && ! grep -q "get.docker.com\|^sudo" $ST/log'
new "install: without looking"; taken 80 apache2; go install --no-check --unsigned; check "it goes straight on" '! says "Looking at this computer" && says "Could not download"'
echo "--- $ok ok, $bad failed"; [ $bad = 0 ]
