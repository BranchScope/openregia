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
  updates on | off                      update from the control panel, with a button
  wifi on NAME [PASSWORD] | off         this computer makes a Wi-Fi of its own, and whoever
                                        joins it finds the radio at http://radio.lan
                                        (--address radio.example.com: there too)
  uninstall                             stop everything; asks before deleting data

Install options: --version 1.8.0|latest|edge, --http-port N, --https-port N, --unsigned
Every version is signed: --unsigned installs one even if its signature can't be checked."
}

DOCKER=docker SAVED='' UNSIGNED='' CHECKED=''
COSIGN=ghcr.io/sigstore/cosign/cosign@sha256:14c59b6bf8c81a92558aef3628978860e0ca4997797cff8d1bb363d61266134d # v3.1.7: it checks the signatures
from_source() { [ -f Dockerfile ] && [ -d frontend ]; }
get() { [ ! -f .env ] || sed -n "s/^$1=//p" .env | tail -1; }
put() { # writes KEY=value to .env, replacing the one already there
  local t; t=$(umask 077; mktemp ./.env.XXXXXX)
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
  local v=$1 url t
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
    before=$(umask 077; mktemp -d ./.before.XXXXXX); cp -R docker-compose.yml .env nginx openregia.sh "$before/"
  fi
  mkdir -p nginx
  cp "$t/docker-compose.yml" "$t/.env.example" .
  cp "$t"/nginx/* nginx/; rm -f nginx/attesa.html # its name up to 1.0
  chmod 755 nginx; chmod 644 nginx/* # nginx runs as an unprivileged user and must be able to read them
  [ ! -f openregia.ps1 ] || cp "$t/openregia.ps1" .
  cp "$t/openregia.sh" openregia.sh.new && chmod +x openregia.sh.new && mv openregia.sh.new openregia.sh
  rm -rf "$t"
}

up() {
  local extra=(); if from_source; then extra=(--build); else dc pull; signed || die "The signature is not right: nothing was started. $WHY"; fi
  dc up -d --wait --remove-orphans ${extra[@]+"${extra[@]}"} || die "
It did not start. If you see \"address already in use\" or \"port is already allocated\" above, another program owns that port: change it in the .env file and try again. Otherwise look at ./openregia.sh logs"
}

address() { # how to reach this server
  local port ip; port=$(get HTTP_PORT); port=${port:-80}; [ "$port" = 80 ] && port= || port=":$port"
  ip=$( (ip -4 route get 1.1.1.1 2>/dev/null || true) | sed -n 's/.* src \([0-9.]*\).*/\1/p')
  case "$ip" in ''|10.*|192.168.*|127.*|172.1[6-9].*|172.2[0-9].*|172.3[01].*) ip=localhost ;; esac
  echo "http://$ip$port"
}

finish() {
  local url dom port st; url=$(address); dom=$(get DOMAIN)
  echo
  # The domain already leads here: there is nothing left to say about it.
  if [ -n "$dom" ] && [[ $(curl -fsS --max-time 8 "https://$dom/api/status" 2>/dev/null || true) == *'"setup_done":'* ]]; then url="https://$dom"; dom=''; fi
  port=$(get HTTP_PORT); st=$(curl -fsS "http://127.0.0.1:${port:-80}/api/status" 2>/dev/null || true)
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

cmd_install() {
  local domain='' version='' http='' https=''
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
  need_docker
  version=${version:-$(get OPENREGIA_VERSION)}; version=${version:-latest}
  from_source || fetch "$version"
  if [ ! -f .env ]; then
    (umask 077; cp .env.example .env); chmod 600 .env
    put POSTGRES_PASSWORD "$(random 24)"; put SETUP_CODE "$(random 8)"
    [ -r /etc/timezone ] && put TZ "$(cat /etc/timezone)"
    if from_source; then put COMPOSE_PATH_SEPARATOR ":"; put COMPOSE_FILE docker-compose.yml:docker-compose.build.yml; fi
  fi
  put OPENREGIA_VERSION "$version"
  [ -z "$domain" ] || put DOMAIN "$domain"
  [ -z "$http" ] || put HTTP_PORT "$http"
  [ -z "$https" ] || put HTTPS_PORT "$https"
  up; finish
}

cmd_update() {
  need_docker; [ -f .env ] || die "OpenRegia is not installed here: use ./openregia.sh install"
  local before='' images='' id name a new=''
  for a in "$@"; do if [ "$a" = --unsigned ]; then UNSIGNED=1; else new=$a; fi; done
  if [ -n "$(dc ps -q --status running openregia)" ]; then
    say "Saving a backup of the data, without the music…"; cmd_backup
    images=$(dc ps -aq | xargs $DOCKER inspect -f '{{.Image}} {{.Config.Image}}' | grep "ghcr.io/branchscope/openregia" || true) # what is running now
  fi
  if from_source; then
    say "Source install: update with git pull; rebuilding what is here."
    up; dc up -d --force-recreate --wait nginx; finish; return
  fi
  local v; v=$(get OPENREGIA_VERSION)
  if [ -n "$new" ] && [ "$v" != latest ] && [ "$v" != edge ]; then v=$new; fi # who follows "latest" goes on following it
  fetch "$v" keep; put OPENREGIA_VERSION "$v"
  back() { # the files and the images of the version before
    cp -R "$before"/. .; rm -rf "$before"
    [ -z "$images" ] || while read -r id name; do $DOCKER tag "$id" "$name"; done <<< "$images"
  }
  if ! dc pull || ! signed; then back; die "The new version was not installed, and nothing was changed. $WHY"; fi
  if ! (up; dc up -d --force-recreate --wait nginx); then
    if [ -z "$images" ]; then rm -rf "$before"; exit 1; fi # it was not running before either
    say "
The new version did not start: going back to the one before."
    dc logs --tail 30 openregia || true
    back
    dc up -d --wait --remove-orphans || true
    [ -z "$SAVED" ] || (OPENREGIA_YES=1 cmd_restore "$SAVED") # the new version may have changed the data
    dc up -d --force-recreate --wait nginx
    die "OpenRegia is back as it was before the update. Tell us what happened: https://github.com/$REPO/issues"
  fi
  rm -rf "$before"
  while read -r id name; do # the old images take up a lot of room
    [ -z "$id" ] || [ -n "$($DOCKER ps -aq --filter "ancestor=$id")" ] || $DOCKER rmi "$id" >/dev/null 2>&1 || true
  done <<< "$images"
  finish
}

cmd_backup() {
  local f; f=$(dc exec -T openregia openregia backup ${1:+"$1"} | tr -d '\r' | sed -n -e 's/.*\(openregia-[a-z0-9_-]*\.tar\.gz\.age\).*/\1/p' -e t -e 's/.*\(openregia-[a-z0-9_-]*\.tar\.gz\).*/\1/p' | tail -1)
  [ -n "$f" ] || die "The backup failed: look at ./openregia.sh logs"
  if ! (umask 077; mkdir -p backups; dc exec -T openregia cat "/var/openregia/backups/$f" > "backups/$f"); then
    rm -f "backups/$f"; die "Could not copy the backup into this folder."
  fi
  dc exec -T openregia rm -f "/var/openregia/backups/$f" # it now lives outside the container
  SAVED=backups/$f; say "Backup saved to $SAVED"
}

cmd_restore() {
  local f=${1:-}; [ -n "$f" ] || { usage; exit 1; }
  local ok=1 t=-T; [ ! -t 0 ] || t=-i # it may ask for the recovery code
  if [ ! -f "$f" ] && [[ $f =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}\ [0-9]{2}:[0-9]{2}$ ]]; then
    ask "Settings, playlists, schedule and statistics will go back to $f. Continue?" || exit 1
    dc stop openregia
    dc run --rm "$t" -e RECOVERY_CODE openregia restore "$f" || ok=
    dc up -d --wait
    [ -n "$ok" ] || die "Nothing was changed."
    finish; return
  fi
  [ -f "$f" ] || die "File $f not found"
  ask "Everything here will be replaced by the contents of $(basename "$f"). Continue?" || exit 1
  local n; n=$(basename "$f")
  dc stop openregia
  dc run --rm -T --entrypoint sh openregia -c 'cat > "/var/openregia/backups/$1"' sh "$n" < "$f"
  dc run --rm "$t" -e RECOVERY_CODE openregia restore "/var/openregia/backups/$n" || ok=
  dc run --rm -T --entrypoint rm openregia -f "/var/openregia/backups/$n"
  dc up -d --wait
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

cmd_wifi() { # a network of its own, without the internet: whoever joins it finds the radio
  local dns=/etc/NetworkManager/dnsmasq-shared.d/openregia.conf do='' how=${1:-} name='' password='' usual='' n
  [ $# = 0 ] || shift
  while [ $# -gt 0 ]; do
    case "$1" in
      --address) usual=${2:-}; shift ;;
      *) if [ -z "$name" ]; then name=$1; else password=$1; fi ;;
    esac
    shift
  done
  command -v nmcli >/dev/null 2>&1 || die "This needs Linux with NetworkManager, like Raspberry Pi OS."
  [ "$(id -u)" = 0 ] || do=sudo
  case "$how" in
    on)
      [ -n "$name" ] || { usage; exit 1; }
      [ -z "$password" ] || [ ${#password} -ge 8 ] || die "The password of a Wi-Fi has at least 8 characters."
      case "$usual" in *[!a-zA-Z0-9.-]*) die "Only the name, like radio.example.com" ;; esac
      # Who joins asks this computer for every name: these are its own.
      $do mkdir -p "${dns%/*}"; for n in radio.lan $usual; do printf 'address=/%s/10.42.0.1\n' "$n"; done | $do tee "$dns" >/dev/null
      $do nmcli connection delete openregia-wifi >/dev/null 2>&1 || true
      set -- type wifi ifname '*' con-name openregia-wifi autoconnect yes ssid "$name" wifi.mode ap wifi.band bg ipv4.method shared ipv4.addresses 10.42.0.1/24 ipv6.method disabled
      [ -z "$password" ] || set -- "$@" wifi-sec.key-mgmt wpa-psk wifi-sec.psk "$password"
      $do nmcli connection add "$@" connection.autoconnect-priority 10 >/dev/null
      $do nmcli connection up openregia-wifi >/dev/null || die "The Wi-Fi does not start. Is the country of the Wi-Fi set? On a Raspberry Pi: sudo raspi-config, Localisation, WLAN Country."
      say "The Wi-Fi \"$name\" is on, also after a restart. Whoever joins it opens http://radio.lan$([ -z "$usual" ] || echo " or https://$usual")." ;;
    off) $do nmcli connection delete openregia-wifi >/dev/null 2>&1 || true; $do rm -f "$dns"; say "The Wi-Fi is off." ;;
    *) usage; exit 1 ;;
  esac
}

cmd_uninstall() {
  need_docker
  dc --profile bots --profile updates down --remove-orphans
  say "OpenRegia is stopped. Your data (music, settings, statistics) is still here."
  if OPENREGIA_YES='' ask "Delete the data too? It cannot be recovered."; then dc --profile bots --profile updates down -v; say "Data deleted."; fi
}

main() {
  case "${1:-}" in
    install) shift; cmd_install "$@" ;;
    update) shift; cmd_update "$@" ;;
    start) need_docker; dc up -d --wait; finish ;;
    stop) need_docker; dc stop ;;
    restart) need_docker; dc ps --services | grep -vx carrier | xargs $DOCKER compose restart; finish ;; # the carrier keeps the lives on air
    status) need_docker; dc ps ;;
    logs) need_docker; dc logs -f --tail 100 ;;
    backup) need_docker; shift; cmd_backup "$@" ;;
    restore) need_docker; shift; cmd_restore "$@" ;;
    recovery-code) need_docker; dc exec -T openregia openregia recovery-code ;;
    reset-password) need_docker; [ -n "${2:-}" ] || { usage; exit 1; }; dc exec openregia openregia reset-password "$2" ;;
    bots) cmd_bots "${2:-}" ;;
    updates) cmd_updates "${2:-}" ;;
    wifi) shift; cmd_wifi "$@" ;;
    uninstall) cmd_uninstall ;;
    *) usage ;;
  esac
}
main "$@" # everything inside a function: the script can replace itself while updating
exit
