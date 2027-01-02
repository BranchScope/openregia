#!/usr/bin/env bash
# OpenRegia: install, update and manage your web radio on Linux and macOS.
# https://github.com/BranchScope/openregia
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
REPO=BranchScope/openregia
export MSYS_NO_PATHCONV=1 # Git Bash on Windows would rewrite the paths inside the container

say() { printf '%s\n' "$1"; }
die() { say "$@" >&2; exit 1; }
ask() { # yes/no question; without a terminal the answer is no, unless OPENREGIA_YES=1
  [ "${OPENREGIA_YES:-}" != 1 ] || return 0
  local a=; say "$1 [y/N]"; { read -r a < /dev/tty; } 2>/dev/null || true
  case "$a" in [yY]*) return 0 ;; *) return 1 ;; esac
}
usage() {
  say "Usage: ./openregia.sh COMMAND

  install [--domain radio.example.com]  install OpenRegia in this folder
  update [--unsigned]                   take a backup and move to the latest version;
                                        if it does not start, everything goes back
  start | stop | restart | status       turn on, turn off, restart, show status
  logs                                  follow the logs (Ctrl+C to quit)
  backup [--media]                      save a backup in ./backups (--media: music too)
  restore FILE                          put everything back as it was in that backup
  restore '2026-12-31 09:42'            go back to a moment of the continuous backup
  recovery-code                         make a new code that opens keys, passwords and
                                        encrypted backups if this server gets lost
  reset-password EMAIL                  choose a new password for a user
  bots on | off                         play the station in Telegram and Discord calls
  http3 on | off                        whoever changes network goes on listening (UDP port 443)
  updates on | off                      update from the control panel, with a button
  card on | off                         let the graphics card of this server make the live videos
  small on | off                        for a server with about 1 GB of memory
  database                              which PostgreSQL this is, and whether there is a newer one
  database update                       move to it: the old database stays until you say
  database back | forget                go back to the old one, or delete it
  uninstall                             stop everything; asks before deleting data

Install options: --version 1.8.0|latest|edge, --http-port N, --https-port N, --unsigned
Every version is signed: --unsigned installs one even if its signature can't be checked."
}

DOCKER=docker BEFORE='' IMAGES='' STARTED='' SAVED='' UNSIGNED='' CHECKED=''
COSIGN=ghcr.io/sigstore/cosign/cosign@sha256:14c59b6bf8c81a92558aef3628978860e0ca4997797cff8d1bb363d61266134d # v3.1.7: it checks the signatures
CARD_FILE=docker-compose.card.yml
NEWEST=18 # the PostgreSQL that "database update" moves to
from_source() { [ -f Dockerfile ] && [ -d backend ]; }
get() { # the value of a KEY, without the quotes and the carriage return that an editor may have left
  [ ! -f .env ] || sed -n "s/^$1=//p" .env | tail -1 | tr -d '\r' | sed -e 's/^"\(.*\)"$/\1/' -e "s/^'\(.*\)'\$/\1/"
}
put() { # writes KEY=value to .env, replacing the one already there
  local t; t=$(umask 077; mktemp ./.env.XXXXXX); cp -p .env "$t" # with sudo too, the file stays of who it is
  k=$1 v=$2 awk 'BEGIN { k = ENVIRON["k"] "=" } index($0, k) == 1 { if (!n++) print k ENVIRON["v"]; next } { print } END { if (!n) print k ENVIRON["v"] }' .env > "$t"
  mv "$t" .env
}
profile() { # turns an optional part of Compose on or off, leaving the others alone
  local l; l=$(get COMPOSE_PROFILES | tr ',' '\n' | { grep -vx "$1" || true; })
  [ "$2" != on ] || l="$l
$1"
  put COMPOSE_PROFILES "$(printf '%s\n' "$l" | sed '/^$/d' | paste -sd , -)"
}
random() { head -c "$1" /dev/urandom | od -An -tx1 | tr -d ' \n'; }

extra_file() { # extra_file FILE on|off: one more Compose file, next to those already in use
  local s l f x='' out; s=$(get COMPOSE_PATH_SEPARATOR); s=${s:-:}; l=$(get COMPOSE_FILE)
  for f in compose.override.yml compose.override.yaml docker-compose.override.yml docker-compose.override.yaml; do [ -n "$x" ] || [ ! -f "$f" ] || x="$s$f"; done
  x=docker-compose.yml$x # what Compose reads when nobody says anything
  out=$(printf '%s' "${l:-$x}" | tr "$s" '\n' | { grep -vxF "$1" || true; } | paste -sd "$s" -)
  [ "$2" != on ] || out=$out$s$1
  if [ "$out" != "$x" ]; then put COMPOSE_PATH_SEPARATOR "$s"; put COMPOSE_FILE "$out"; return; fi
  sed '/^COMPOSE_FILE=/d' .env > .env.new && cat .env.new > .env; rm -f .env.new
}

need_docker() {
  if ! command -v docker >/dev/null 2>&1; then
    [ "$(uname -s)" = Linux ] || die "Docker Desktop is required: get it from https://www.docker.com/products/docker-desktop and run this again."
    ask "Docker is missing. Install it with the official script (get.docker.com)?" || die "Install Docker and run this again: https://docs.docker.com/engine/install/"
    local s; s=$(mktemp); curl -fsSL https://get.docker.com -o "$s"
    if [ "$(id -u)" = 0 ]; then sh "$s"; else sudo sh "$s"; fi
    rm -f "$s"
  fi
  if ! docker info >/dev/null 2>&1; then
    if [ "$(id -u)" != 0 ] && command -v sudo >/dev/null 2>&1 && sudo docker info >/dev/null 2>&1; then DOCKER="sudo docker"
    else die "Docker is installed but not responding: start it, or run this script with sudo."; fi
  fi
  $DOCKER compose version >/dev/null 2>&1 || die "Docker Compose v2 is missing: https://docs.docker.com/compose/install/linux/"
}
dc() { $DOCKER compose "$@"; }

# Every version is built and signed by the workflows of this repository on GitHub, with a certificate that says which one it was
# and for which version. https://docs.sigstore.dev
has_signature() { [ -z "$UNSIGNED" ] || return 1; case "$1" in 0.*|1.[0-7]|1.[0-7].*) return 1 ;; esac; } # they began with 1.8
proof() { # proof VERSION KIND THING... [-- FILE...]: asks Cosign; the files after -- are copied next to it
  local v=$1 kind=$2 ref id f ok=1 args=(); shift 2
  case "$v" in latest) ref='tags/v[0-9.]+' ;; edge) ref=heads/main ;; *) ref=tags/v$(printf %s "$v" | sed 's/[.]/[.]/g') ;; esac
  while [ $# -gt 0 ] && [ "$1" != -- ]; do args+=("$1"); shift; done; [ $# = 0 ] || shift
  id=$($DOCKER create --pull missing "$COSIGN" "$kind" --certificate-oidc-issuer https://token.actions.githubusercontent.com \
    --certificate-identity-regexp "^https://github[.]com/$REPO/[.]github/workflows/(image|release)[.]yml@refs/$ref\$" "${args[@]}") || return 1
  for f in "$@"; do chmod 644 "$f"; $DOCKER cp "$f" "$id:/$(basename "$f")" >/dev/null 2>&1 || ok=; done
  [ -z "$ok" ] || f=$($DOCKER start -a "$id" 2>&1) || { ok=; printf '%s\n' "$f" | tail -1 >&2; }
  $DOCKER rm "$id" >/dev/null
  [ -n "$ok" ]
}
WHY="Either somebody changed it on the way, or this computer can't reach the servers of Sigstore (tuf-repo-cdn.sigstore.dev). Try again later. If you know what you are doing, add --unsigned."
signed() { # are the images just downloaded the ones this repository built?
  local v i x d=(); v=$(get OPENREGIA_VERSION); v=${v:-latest}; [ -z "$CHECKED" ] && has_signature "$v" || return 0
  say "Checking the signatures…"
  for i in $(dc config --images | grep '^ghcr.io/branchscope/openregia:' | sort -u); do
    x=$($DOCKER image inspect -f '{{range .RepoDigests}}{{println .}}{{end}}' "$i" | grep '^ghcr.io/branchscope/openregia@') || return 1
    d+=("${x%%$'\n'*}")
  done
  proof "$v" verify "${d[@]}" || return 1
  CHECKED=1; $DOCKER rmi "$COSIGN" >/dev/null 2>&1 || true # it takes up room, and is needed once in a while
}

# Downloads the files that come with a version: Compose, nginx and this very script.
fetch() {
  local v=$1 url t b; command -v curl >/dev/null 2>&1 || die "curl is missing: install it and run this again."
  case "$v" in
    latest) url="https://github.com/$REPO/releases/latest/download/openregia-install.tar.gz" ;;
    edge) url="https://github.com/$REPO/archive/refs/heads/main.tar.gz" ;;
    *) url="https://github.com/$REPO/releases/download/v$v/openregia-install.tar.gz" ;;
  esac
  t=$(mktemp -d)
  curl -fsSL "$url" -o "$t/files.tar.gz" || die "Could not download version $v."
  if has_signature "$v" && [ "$v" != edge ]; then # that one is the repository itself, as it is now
    { curl -fsSL "$url.sigstore.json" -o "$t/files.json" && proof "$v" verify-blob --bundle /files.json /files.tar.gz -- "$t/files.json" "$t/files.tar.gz"; } ||
      die "The signature of version $v is not right: nothing was changed. $WHY"
  fi
  tar -xzf "$t/files.tar.gz" -C "$t" --strip-components=1 || die "Could not open version $v."
  if [ -n "${2:-}" ]; then # an update: keep what is about to be replaced, now that there is something to replace it with
    b=$(umask 077; mktemp -d ./.before.XXXXXX)
    cp -R docker-compose.yml .env nginx openregia.sh "$b/" || { rm -rf "$b" "$t"; die "There is no room for the new version: nothing was changed."; }
    BEFORE=$b
  fi
  mkdir -p nginx
  cp "$t/docker-compose.yml" "$t/.env.example" .
  cp "$t"/nginx/* nginx/; rm -f nginx/attesa.html # its name up to 1.0
  chmod 755 nginx; chmod 644 nginx/* # nginx runs as an unprivileged user and must be able to read them
  [ ! -f openregia.ps1 ] || cp "$t/openregia.ps1" .
  cp "$t/openregia.sh" openregia.sh.new && chmod +x openregia.sh.new && mv openregia.sh.new openregia.sh
  rm -rf "$t"
}

rise() { # after a stop: nginx noticed that the station was off, and Compose would not wait for somebody who is unwell
  if [ $# -gt 0 ]; then dc up -d --wait "$@"; else dc up -d && dc up -d --wait openregia; fi
}
raise() { # a card that is no longer there must not keep the station off the air
  rise "$@" && return
  [ -f "$CARD_FILE" ] && [[ $(get COMPOSE_FILE) == *"$CARD_FILE"* ]] && ! card_works || return 1
  extra_file "$CARD_FILE" off; rm -f "$CARD_FILE"
  say "The graphics card does not answer: going on without it. When it is back: ./openregia.sh card on" >&2
  rise "$@"
}

up() {
  local extra=(); if from_source; then extra=(--build); else dc pull; signed || die "The signature is not right: nothing was started. $WHY"; fi
  raise --remove-orphans ${extra[@]+"${extra[@]}"} || die "
It did not start. If you see \"address already in use\" or \"port is already allocated\" above, another program owns that port: change it in the .env file and try again. Otherwise look at ./openregia.sh logs"
}

address() { # how to reach this server
  local port ip; port=$(get HTTP_PORT); port=${port##*:}; port=${port:-80}; [ "$port" = 80 ] && port= || port=":$port"
  ip=$( (ip -4 route get 1.1.1.1 2>/dev/null || true) | sed -n 's/.* src \([0-9.]*\).*/\1/p')
  case "$ip" in ''|10.*|192.168.*|127.*|172.1[6-9].*|172.2[0-9].*|172.3[01].*) ip=localhost ;; esac
  echo "http://$ip$port"
}

front() { # nginx reads its file again only if it is another one. Who is connected stays connected
  dc up -d --wait nginx || return 1
  if [ -n "${1:-}" ] && [ -n "$(dc ps -q http3 2>/dev/null)" ] && ! cmp -s "$1/nginx/http3.conf" nginx/http3.conf; then dc up -d --force-recreate http3 || true; fi
  [ -z "${1:-}" ] || ! cmp -s "$1/nginx/nginx.conf" nginx/nginx.conf || return 0
  dc config nginx | grep '^ *- nginx$' >/dev/null || { dc up -d --force-recreate --wait nginx; return; } # somebody starts it their own way
  dc exec -T nginx nginx -t -q && dc exec -T nginx nginx -s reload
}

finish() {
  local url dom port st; url=$(address); dom=$(get DOMAIN)
  echo
  # The domain already leads here: there is nothing left to say about it.
  if [ -n "$dom" ] && [[ $(curl -fsS --max-time 8 "https://$dom/api/status" 2>/dev/null || true) == *'"setup_done":'* ]]; then url="https://$dom"; dom=''; fi
  port=$(get HTTP_PORT); port=${port##*:}; st=$(curl -fsS "http://127.0.0.1:${port:-80}/api/status" 2>/dev/null || true)
  if [[ $st == *'"setup_done":false'* ]]; then
    say "OpenRegia is ready. Create your account here:"
    echo; echo "    $url/setup?code=$(get SETUP_CODE)"; echo
    say "The code in the link works once: without it nobody else can create the account."
  else
    say "OpenRegia is running: $url"
  fi
  if [ -n "$dom" ]; then
    say "As soon as the DNS of $dom points to this server, the certificate arrives by itself and your radio moves to https://$dom"
  fi
}

alone() { # without its .env a new installation would take over the one that is already here, and lock it out of its own data
  local p=${COMPOSE_PROJECT_NAME:-openregia} id dir=''
  $DOCKER volume inspect "${p}_db" >/dev/null 2>&1 || $DOCKER volume inspect "${p}_db$NEWEST" >/dev/null 2>&1 || return 0
  id=$($DOCKER ps -aq --filter "label=com.docker.compose.project=$p" | sed -n 1p)
  [ -z "$id" ] || dir=$($DOCKER inspect -f '{{index .Config.Labels "com.docker.compose.project.working_dir"}}' "$id")
  [ -z "$dir" ] || [ "$dir" = "$PWD" ] || die "OpenRegia is already installed on this computer, in $dir: go there and use ./openregia.sh update. To move it here, copy that whole folder, .env included."
  die "The data of an OpenRegia installed earlier is still on this computer, but its .env file, which has the password of the database, is not in this folder. Copy it here and run this again. To start over without that data: docker volume rm $($DOCKER volume ls -q --filter "label=com.docker.compose.project=$p" | paste -sd ' ' -)"
}

moved() { # the button of the control panel works on this folder, wherever it is now
  case "$(get HERE)" in ''|"$PWD") return 0 ;; /*) put HERE "$PWD"; put HERE_INSIDE "$PWD" ;; esac
}

cmd_install() {
  local domain='' version='' http='' https='' zone
  while [ $# -gt 0 ]; do
    case "$1" in
      --domain) domain=${2:?}; shift 2 ;;
      --version) version=${2:?}; version=${version#v}; shift 2 ;;
      --http-port) http=${2:?}; shift 2 ;;
      --https-port) https=${2:?}; shift 2 ;;
      --unsigned) UNSIGNED=1; shift ;;
      *) usage; exit 1 ;;
    esac
  done
  if [ -n "$domain" ]; then
    [[ $domain =~ ^([a-z0-9-]+\.)+[a-z0-9-]+$ ]] || die "Write only the domain, for example radio.example.com"
  fi
  need_docker; [ -f .env ] || alone
  version=${version:-$(get OPENREGIA_VERSION)}; version=${version:-latest}
  from_source || fetch "$version"
  if [ ! -f .env ]; then
    (umask 077; cp .env.example .env); chmod 600 .env
    put POSTGRES_PASSWORD "$(random 24)"; put SETUP_CODE "$(random 8)"
    zone=$(cat /etc/timezone 2>/dev/null || readlink /etc/localtime) || zone=''; zone=${zone##*/zoneinfo/} # Debian 13 and Fedora only have the link
    [[ ! $zone =~ ^[A-Z][A-Za-z0-9_+/-]*$ ]] || put TZ "$zone"
    if from_source; then put COMPOSE_PATH_SEPARATOR ":"; put COMPOSE_FILE docker-compose.yml:docker-compose.build.yml; fi
  fi
  put OPENREGIA_VERSION "$version"
  [ -z "$domain" ] || put DOMAIN "$domain"
  [ -z "$http" ] || put HTTP_PORT "$http"
  [ -z "$https" ] || put HTTPS_PORT "$https"
  if ! grep -q "^SMALL=" .env && [ "$(memory)" ] && [ "$(memory)" -lt 1500 ] && ask "This server has $(memory) MB of memory. Use the settings for small servers? You can go back with ./openregia.sh small off"; then put SMALL 1; fi
  up; finish
}

back() { # the files and the images of the version before; the data too, once the new one has been started
  local id name f t='' b=$BEFORE; BEFORE=''
  if [ -n "$STARTED" ] && [ -z "$IMAGES" ]; then rm -rf "$b"; return; fi # it was not running before either
  for f in docker-compose.yml .env openregia.sh; do mv "$b/$f" "$f"; done # a full disk has no room for a copy
  t=$(mktemp -d) && cp -R nginx "$t/" || true # what nginx may be using now
  cp -R "$b/nginx" . || mv "$b"/nginx/* nginx/ # written over, not replaced: nginx is reading these very files
  rm -rf "$b"
  [ -z "$IMAGES" ] || while read -r id name; do $DOCKER tag "$id" "$name"; done <<< "$IMAGES"
  [ -n "$STARTED" ] || { rm -rf "$t"; return 0; }
  dc up -d --wait --remove-orphans || true
  [ -z "$SAVED" ] || (OPENREGIA_YES=1 cmd_restore "$SAVED") || say "The data could not be put back by itself: ./openregia.sh restore $SAVED" # the new version may have changed it
  front "${t:-/}" || dc up -d --force-recreate --wait nginx # replaced, it would refuse everybody for some seconds
  rm -rf "$t"
}

heard() { # the new version listens to the stations that were on air. It waits for the end of the track that people are hearing
  say "Listening to the stations…"; dc exec -T openregia openregia heard
}

cuts() { # the version that has arrived brings another carrier, and replacing it closes the connections it keeps
  local id was new; id=$(dc ps -q carrier 2>/dev/null); [ -n "$id" ] || return 1
  was=$($DOCKER inspect -f '{{.Config.Image}}' "$id"); new=$(sed -n 's/^ *image:.*:\(carrier-[0-9]*\) *$/\1/p' docker-compose.yml)
  [ -n "$new" ] && [ "${was##*:}" != "$new" ]
}

cmd_update() {
  need_docker; [ -f .env ] || die "OpenRegia is not installed here: use ./openregia.sh install"
  local id name a new='' alone=''
  for a in "$@"; do case "$a" in --unsigned) UNSIGNED=1 ;; --by-itself) alone=1 ;; *) new=$a ;; esac; done # by itself: OpenRegia asked for it at night
  if [ -n "$(dc ps -q --status running openregia)" ]; then
    say "Saving a backup of the data, without the music…"; cmd_backup
    IMAGES=$(dc ps -aq | xargs $DOCKER inspect -f '{{.Image}} {{.Config.Image}}' | grep "ghcr.io/branchscope/openregia" || true) # what is running now
  fi
  if from_source; then
    say "Source install: update with git pull; rebuilding what is here."
    up; front; finish; return
  fi
  local v f follows=''; v=$(get OPENREGIA_VERSION); f=$(get OPENREGIA_FOLLOWS)
  [ "${f#*@}" != "$v" ] || v=${f%@*} # an update by itself had chosen the number
  if [ -n "$alone" ]; then [ "$v" != latest ] || follows="latest@$new"; v=$new # this one and no other, even if a newer one came out meanwhile
  elif [ -n "$new" ] && [ "$v" != latest ] && [ "$v" != edge ]; then v=$new; fi # who follows "latest" goes on following it
  # Ctrl+C, a full disk, a connection to the server that drops: an update either arrives at its end or leaves everything as it was.
  trap 'exit 130' INT TERM HUP
  trap '[ -z "$BEFORE" ] || { { say "The update stopped halfway: going back to the version before." >&2; } || true; back; }' EXIT
  moved; fetch "$v" keep; put OPENREGIA_VERSION "$v"; [ -z "$follows" ] || put OPENREGIA_FOLLOWS "$follows"
  if ! dc pull; then back; die "The new version did not arrive whole, and nothing was changed. The reason is above: no room left on the disk, perhaps, or no network."; fi
  if ! signed; then back; die "The new version was not installed, and nothing was changed. $WHY"; fi
  if cuts; then
    say "
This update also replaces the part that keeps the connections: this once, listeners, live shows and calls stop for a few seconds. From here on they no longer will."
    a=$(dc exec -T openregia openregia on-air 2>/dev/null | tr -d '\r' | awk 'sub(/^live: /, "") { printf "%s%s", s, $0; s = ", " }' || true)
    if [ -z "$alone" ] && [ -n "$a" ] && ! ask "Somebody is live now on $a. Update anyway?"; then
      back; say "Nothing was changed: run this again when the live is over."; exit 1
    fi
  fi
  # What takes long is done now, while the version before is still on air. If it fails, the new version does it when it starts.
  if [ -n "$IMAGES" ]; then say "Getting ready: the radio is still on air…"; dc run --rm --no-deps -T openregia prepare || true; fi
  STARTED=1; a="The new version did not start"
  if ! (up; front "$BEFORE") || { [ -n "$alone" ] && a="Not every station is heard with the new version" && ! heard; }; then
    if [ -z "$IMAGES" ]; then back; exit 1; fi
    say "
$a: going back to the one before."
    dc logs --tail 30 openregia || true
    back
    say "OpenRegia is back as it was before the update. Tell us what happened: https://github.com/$REPO/issues" >&2
    exit 3 # for updater/run.sh: it was tried, and it does not work here
  fi
  BEFORE=''; rm -rf ./.before.* # those of an update that a power cut interrupted too
  while read -r id name; do # the old images take up a lot of room
    [ -z "$id" ] || [ -n "$($DOCKER ps -aq --filter "ancestor=$id")" ] || $DOCKER rmi "$id" >/dev/null 2>&1 || true
  done <<< "$IMAGES"
  finish
}

cmd_backup() {
  local f; f=$({ dc exec -T openregia openregia backup ${1:+"$1"} || true; } | tr -d '\r' | sed -n -e 's/.*\(openregia-[a-z0-9_-]*\.tar\.gz\.age\).*/\1/p' -e t -e 's/.*\(openregia-[a-z0-9_-]*\.tar\.gz\).*/\1/p' | tail -1)
  [ -n "$f" ] || die "The backup failed: look at ./openregia.sh logs"
  if ! (umask 077; mkdir -p backups; dc exec -T openregia cat "/var/openregia/backups/$f" > "backups/$f"); then
    rm -f "backups/$f"; dc exec -T openregia rm -f "/var/openregia/backups/$f" || true
    die "Could not copy the backup into this folder: is there room on the disk?"
  fi
  dc exec -T openregia rm -f "/var/openregia/backups/$f" # it now lives outside the container
  SAVED=backups/$f; say "Backup saved to $SAVED"
}

again() { # from here on the station is off: whatever happens, it goes back on air
  trap 'exit 130' INT TERM HUP
  trap '{ say "Interrupted: starting the station again." >&2; } || true; rise' EXIT
}

cmd_restore() {
  local f=${1:-}; [ -n "$f" ] || { usage; exit 1; }
  local ok=1 t=-T; [ ! -t 0 ] || t=-i # it may ask for the recovery code
  if [ ! -f "$f" ] && [[ $f =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}\ [0-9]{2}:[0-9]{2}$ ]]; then
    ask "Settings, playlists, schedule and statistics will go back to $f. Continue?" || exit 1
    again; dc stop openregia
    dc run --rm "$t" -e RECOVERY_CODE openregia restore "$f" || ok=
    trap - EXIT; rise
    [ -n "$ok" ] || die "Nothing was changed."
    finish; return
  fi
  [ -f "$f" ] || die "File $f not found"
  ask "Everything here will be replaced by the contents of $(basename "$f"). Continue?" || exit 1
  local n; n=$(basename "$f")
  again; dc stop openregia
  if dc run --rm -T --entrypoint sh openregia -c 'mkdir -p /var/openregia/backups && cat > "/var/openregia/backups/$1"' sh "$n" < "$f"; then
    dc run --rm "$t" -e RECOVERY_CODE openregia restore "/var/openregia/backups/$n" || ok=
  else ok=; say "The backup could not be copied inside: is there room on the disk?" >&2; fi
  dc run --rm -T --entrypoint rm openregia -f "/var/openregia/backups/$n" || true
  trap - EXIT; rise
  [ -n "$ok" ] || die "The restore failed."
  finish
}

cmd_bots() {
  need_docker; [ -f .env ] || die "OpenRegia is not installed here: use ./openregia.sh install"
  case "${1:-}" in
    on) profile bots on; up; say "The bots are on. Set them up in your station, under Integrations > Calls." ;;
    off) dc --profile bots rm -sf bots; profile bots off; say "The bots are off. Their settings are still here." ;;
    *) usage; exit 1 ;;
  esac
}

cmd_http3() { # on its own, and not with the rest: if the port is taken nobody else has to notice
  need_docker; [ -f .env ] || die "OpenRegia is not installed here: use ./openregia.sh install"
  case "${1:-}" in
    on)
      if ! dc --profile http3 up -d --wait --no-deps http3; then
        dc --profile http3 rm -sf http3; die "HTTP/3 did not start, and everything else goes on as before. If you see \"address already in use\" above, another program, a VPN perhaps, owns that UDP port."
      fi
      profile http3 on; say "HTTP/3 is running. Open UDP port 443 in the firewall too, and turn the switch on under System > Settings." ;;
    off) dc --profile http3 rm -sf http3; profile http3 off; say "HTTP/3 is off: the browsers go on with HTTP/2." ;;
    *) usage; exit 1 ;;
  esac
}

cmd_updates() {
  need_docker; [ -f .env ] || die "OpenRegia is not installed here: use ./openregia.sh install"
  case "${1:-}" in
    on)
      from_source && die "This copy is built from its source: update it with git pull, then ./openregia.sh update"
      put HERE "$PWD"; put HERE_INSIDE "$PWD"; profile updates on; up
      say "Now you can update from the control panel, under System > Updates." ;;
    off) dc --profile updates rm -sf updater; profile updates off; say "The button is off: update with ./openregia.sh update" ;;
    *) usage; exit 1 ;;
  esac
}

card_works() { # does Docker hand the card over? The same image as OpenRegia, so nothing is downloaded
  local a=(); [[ $(cat "$CARD_FILE" 2>/dev/null) != *nvidia* ]] || a=(--gpus all)
  [[ $(cat "$CARD_FILE" 2>/dev/null) != */dev/dri* ]] || a+=(--device /dev/dri)
  $DOCKER run --rm "${a[@]}" --entrypoint true "$(dc config --images | grep -v -e postgres -e nginx -e carrier -e bots -e updater | sed -n 1p)" >/dev/null
}

cmd_card() {
  need_docker; [ -f .env ] || die "OpenRegia is not installed here: use ./openregia.sh install"
  local g nvidia='' dri=''
  case "${1:-}" in
    on)
      ! nvidia-smi -L >/dev/null 2>&1 || nvidia=1
      ! ls /dev/dri/renderD* >/dev/null 2>&1 || dri=1
      [ -n "$nvidia$dri" ] || die "There is no graphics card that Docker can use here: neither nvidia-smi nor /dev/dri answers. Install the driver of your card and run this again. The videos go on as before."
      g=$({ stat -c %g /dev/dri/renderD* /dev/dri/card* 2>/dev/null || true; } | sort -u | sed 's/.*/"&"/' | paste -sd , -) # who may use it
      (umask 022; {
        say "# Written by ./openregia.sh card on: it hands the graphics card of this server to OpenRegia. ./openregia.sh card off takes it away.
services:
  openregia:"
        [ -z "$nvidia" ] || say "    environment: { NVIDIA_DRIVER_CAPABILITIES: \"video,compute,utility\" }
    deploy: { resources: { reservations: { devices: [{ driver: nvidia, count: all, capabilities: [gpu] }] } } }"
        [ -z "$dri" ] || say "    devices: [\"/dev/dri:/dev/dri\"]
    group_add: [$g]"
      } > "$CARD_FILE")
      if ! card_works; then
        rm -f "$CARD_FILE"; extra_file "$CARD_FILE" off
        die "Docker cannot hand the card over, and nothing was changed. For an NVIDIA card install the NVIDIA Container Toolkit and run this again: https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/latest/install-guide.html"
      fi
      extra_file "$CARD_FILE" on; raise
      say "OpenRegia can use the graphics card. Now turn it on in the control panel, under Integrations > Live video." ;;
    off) extra_file "$CARD_FILE" off; rm -f "$CARD_FILE"; raise; say "The processor makes the videos again." ;;
    *) usage; exit 1 ;;
  esac
}

memory() { awk '/^MemTotal/ { print int($2 / 1024) }' /proc/meminfo 2>/dev/null || true; } # in MB

cmd_small() {
  need_docker; [ -f .env ] || die "OpenRegia is not installed here: use ./openregia.sh install"
  case "${1:-}" in
    on) put SMALL 1 ;;
    off) put SMALL '' ;;
    *) usage; exit 1 ;;
  esac
  raise; dc restart db; raise # the database divides the memory when it starts
  if [ "$1" = off ]; then say "OpenRegia uses the memory it likes again."; return; fi
  say "OpenRegia now keeps within a small server. What each feature costs is under System > Server status."
  [ "$(awk '/^SwapTotal/ { print $2 }' /proc/meminfo 2>/dev/null)" != 0 ] || say "This server has no swap, which helps when something needs more memory for a moment. To add 1 GB:
  sudo fallocate -l 1G /swapfile && sudo chmod 600 /swapfile && sudo mkswap /swapfile && sudo swapon /swapfile
  echo '/swapfile none swap sw 0 0' | sudo tee -a /etc/fstab"
}

# The same questions for two databases: if the answers are the same nothing got lost.
COUNTS="SELECT 'SELECT ' || quote_literal(c.oid::regclass) || ', count(*) FROM ' || c.oid::regclass FROM pg_class c WHERE relkind = 'r' AND relnamespace = 'public'::regnamespace ORDER BY relname \\gexec
SELECT 'indexes', count(*) FROM pg_indexes WHERE schemaname = 'public';
SELECT 'constraints', contype, count(*) FROM pg_constraint WHERE connamespace = 'public'::regnamespace AND contype <> 'n' GROUP BY 2 ORDER BY 2;
SELECT 'triggers', count(*) FROM pg_trigger WHERE NOT tgisinternal;
SELECT 'functions', count(*) FROM pg_proc WHERE pronamespace = 'public'::regnamespace;
SELECT sequencename, last_value FROM pg_sequences ORDER BY 1;"
size_of() { # bytes, for people
  awk -v n="$1" 'BEGIN { split("KB MB GB TB", u, " "); i = 0; do { n /= 1024; i++ } while (n >= 1024 && i < 4); printf n < 10 ? "%.1f %s" : "%.0f %s", n, u[i] }'
}
volume() { echo "$(dc config | sed -n 's/^name: *//p' | sed -n 1p)_$1"; } # as Docker calls it

cmd_database() {
  need_docker; [ -f .env ] || die "OpenRegia is not installed here: use ./openregia.sh install"
  local now old at; now=$(get POSTGRES_VERSION); now=${now:-17}; old=$(get POSTGRES_BEFORE)
  case "${1:-}" in
    '')
      say "The database is PostgreSQL $now, $(size_of "$(dc exec -T db psql -qtAU openregia -c 'SELECT pg_database_size(current_database())')")."
      [ "$now" -ge "$NEWEST" ] || say "To move to PostgreSQL $NEWEST: ./openregia.sh database update"
      [ -z "$old" ] || say "The one of before, PostgreSQL ${old%%@*}, is still here as it was on ${old##*@}. Go back to it: ./openregia.sh database back. Delete it: ./openregia.sh database forget" ;;
    update)
      [ "$now" -lt "$NEWEST" ] || { say "The database is already PostgreSQL $now, the newest that OpenRegia uses."; return; }
      database_update "$now" ;;
    back)
      [ -n "$old" ] || die "There is no old database to go back to."
      ask "The database goes back to how it was on ${old##*@}: what happened since then is lost. Continue?" || exit 1
      cmd_backup; again; dc stop openregia db; at=$(get POSTGRES_DATA)
      put POSTGRES_VERSION "${old%%@*}"; old=${old#*@}; put POSTGRES_DATA "${old%@*}"; put POSTGRES_BEFORE ''
      trap - EXIT; raise; $DOCKER volume rm "$(volume "${at%%:*}")" >/dev/null || true
      say "The database is PostgreSQL $(get POSTGRES_VERSION) again. What was there a moment ago is in $SAVED" ;;
    forget)
      [ -n "$old" ] || die "There is no old database to delete."
      OPENREGIA_YES='' ask "Delete the old database, PostgreSQL ${old%%@*}? It cannot be recovered." || exit 1
      old=${old#*@}; at=$(get POSTGRES_DATA); at=${at:-db:}; [ "${old%%:*}" != "${at%%:*}" ] || die "That is the database in use: nothing was deleted."
      $DOCKER volume rm "$(volume "${old%%:*}")" >/dev/null; put POSTGRES_BEFORE ''; say "Deleted." ;;
    *) usage; exit 1 ;;
  esac
}

minutes() { [ "$1" = 1 ] && echo "a minute" || echo "$1 minutes"; }
database_update() {
  local image=postgres:$NEWEST-alpine from net vol size free data a b; to='' secret=''; vol=$(volume "db$NEWEST")
  dc exec -T openregia test -x "/usr/lib/postgresql/$NEWEST/bin/pg_dump" || die "This version of OpenRegia does not know PostgreSQL $NEWEST yet: run ./openregia.sh update first."
  if $DOCKER volume inspect "$vol" >/dev/null 2>&1; then # the power went, or somebody killed this script: the settings never pointed to it
    ask "There is already a PostgreSQL $NEWEST here that OpenRegia does not use, perhaps from a try that stopped halfway. Delete it and begin again?" || exit 1
    $DOCKER rm -f -v "$vol-copy" >/dev/null 2>&1 || true; $DOCKER volume rm "$vol" >/dev/null || die "The volume $vol could not be deleted: nothing was changed."
  fi
  from=$(dc ps -q db); net=$($DOCKER inspect -f '{{range $k, $v := .NetworkSettings.Networks}}{{println $k}}{{end}}' "$from" | sed -n 1p)
  size=$(dc exec -T db psql -qtAU openregia -c 'SELECT pg_database_size(current_database())')
  free=$(dc exec -T db df -Pk /var/lib/postgresql/data | awk 'NR == 2 { print $4 }')
  [ "$free" -gt $((size / 1024 * 3 / 2 + 300000)) ] || die "There is no room for two databases: this one weighs $(size_of "$size"), and $(size_of $((free * 1024))) are free. Nothing was changed."
  say "The database, $(size_of "$size"), is copied into a new PostgreSQL $NEWEST. It takes about $(minutes $((size / 1024 / 1024 / 1200 + 1))) on a fast disk.
Meanwhile the control panel and the pages do not open. Who is listening goes on for the first minutes, then the station is silent until it ends: choose a quiet hour."
  ask "Start now?" || exit 1
  $DOCKER pull -q "$image" >/dev/null || die "PostgreSQL $NEWEST could not be downloaded: nothing was changed."
  cmd_backup
  trap 'exit 130' INT TERM HUP
  trap '{ say "It stopped halfway: nothing was changed, and the station goes on with the database it had." >&2; } || true; rm -f "$secret"; [ -z "$to" ] || $DOCKER rm -f -v "$to" >/dev/null; $DOCKER volume rm "$vol" >/dev/null 2>&1 || true; rise' EXIT
  secret=$(umask 077; mktemp); printf 'POSTGRES_USER=openregia\nPOSTGRES_DB=openregia\nPOSTGRES_PASSWORD=%s\n' "$(get POSTGRES_PASSWORD)" > "$secret"
  $DOCKER volume create --label "com.docker.compose.project=$(volume '' | sed 's/_$//')" --label "com.docker.compose.volume=db$NEWEST" "$vol" >/dev/null
  # Until it is finished nobody waits for the disk: if the power goes, the old one is there.
  to=$($DOCKER run -d --name "$vol-copy" --network "$net" --shm-size 256m --env-file "$secret" -v "$vol:/var/lib/postgresql" "$image" -c fsync=off -c full_page_writes=off -c wal_level=minimal -c max_wal_senders=0 -c max_wal_size=4GB)
  rm -f "$secret"
  for _ in $(seq 1 60); do ! $DOCKER exec "$to" pg_isready -qh 127.0.0.1 -U openregia || break; sleep 1; done
  dc stop openregia; say "Copying…"
  $DOCKER exec -i "$to" bash -euo pipefail -s "${from:0:12}" <<'IN'
export PGPASSWORD=$POSTGRES_PASSWORD PGUSER=openregia PGDATABASE=openregia PGOPTIONS='-c client_min_messages=warning'
pour() { psql -qX -v ON_ERROR_STOP=1 "$@" >/dev/null; }
pg_dump -h "$1" --section=pre-data | pour
pg_dump -h "$1" --section=data | pour
pg_dump -h "$1" -Fc --section=post-data -f /tmp/after
pg_restore -j "$(($(nproc) < 4 ? $(nproc) : 4))" --exit-on-error -d openregia /tmp/after
vacuumdb -q --analyze -j 2
# What somebody set by hand in the old one, if the new one has it too.
psql -h "$1" -qtAX -c "SELECT format('ALTER SYSTEM SET %I = %L', name, setting) FROM pg_file_settings WHERE sourcefile LIKE '%postgresql.auto.conf' AND applied" | while read -r q; do psql -qX -c "$q" || true; done
IN
  a=$(printf '%s\n' "$COUNTS" | $DOCKER exec -i "$from" psql -qtAX -U openregia openregia); b=$(printf '%s\n' "$COUNTS" | $DOCKER exec -i "$to" psql -qtAX -U openregia openregia)
  [ "$a" = "$b" ] && [ -n "$a" ] || { diff <(say "$a") <(say "$b") | head -20 >&2; die "The two databases are not the same."; }
  say "Compared: $(say "$a" | grep -c '|') counts, all the same."
  $DOCKER stop -t 120 "$to" >/dev/null; $DOCKER run --rm --entrypoint sync "$image"; $DOCKER rm -v "$to" >/dev/null
  trap - EXIT
  data=$(get POSTGRES_DATA); data=${data:-db:/var/lib/postgresql/data}
  put POSTGRES_VERSION "$NEWEST"; put POSTGRES_DATA "db$NEWEST:/var/lib/postgresql"; put POSTGRES_BEFORE "$1@$data@$(date '+%Y-%m-%d %H:%M')" # last: what is written there can be deleted
  if ! rise; then
    dc logs --tail 20 db >&2 || true
    put POSTGRES_BEFORE ''; put POSTGRES_VERSION "$1"; put POSTGRES_DATA "$data"; rise
    $DOCKER volume rm "$vol" >/dev/null || true
    die "OpenRegia did not start with the new database, and went back to the one it had."
  fi
  finish
  say "The database is now PostgreSQL $NEWEST. The old one is still here: when you are sure, ./openregia.sh database forget"
}

cmd_uninstall() {
  need_docker
  dc --profile bots --profile http3 --profile updates down --remove-orphans
  say "OpenRegia is stopped. Your data (music, settings, statistics) is still here."
  if OPENREGIA_YES='' ask "Delete the data too? It cannot be recovered."; then dc --profile bots --profile http3 --profile updates down -v; say "Data deleted."; fi
}

main() {
  case "${1:-}" in
    install) shift; cmd_install "$@" ;;
    update) shift; cmd_update "$@" ;;
    start) need_docker; moved; raise; finish ;;
    stop) need_docker; dc stop ;;
    restart) # not the carrier, nginx and the bots, which keep listeners, lives and calls connected
      need_docker
      if [ -n "$(dc ps -q openregia)" ]; then dc ps --services | grep -vx -e carrier -e nginx -e http3 -e bots | xargs $DOCKER compose restart; front; else raise; fi
      finish ;;
    status) need_docker; dc ps ;;
    logs) need_docker; dc logs -f --tail 100 ;;
    backup) need_docker; shift; cmd_backup "$@" ;;
    restore) need_docker; shift; cmd_restore "$@" ;;
    recovery-code) need_docker; dc exec -T openregia openregia recovery-code ;;
    reset-password) need_docker; [ -n "${2:-}" ] || { usage; exit 1; }; dc exec openregia openregia reset-password "$2" ;;
    bots) cmd_bots "${2:-}" ;;
    http3) cmd_http3 "${2:-}" ;;
    updates) cmd_updates "${2:-}" ;;
    card) cmd_card "${2:-}" ;;
    small) cmd_small "${2:-}" ;;
    database) cmd_database "${2:-}" ;;
    uninstall) cmd_uninstall ;;
    *) usage ;;
  esac
}
main "$@" # everything inside a function: the script can replace itself while updating
exit
