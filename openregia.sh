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
  update                                take a backup and move to the latest version;
                                        if it does not start, everything goes back
  start | stop | restart | status       turn on, turn off, restart, show status
  logs                                  follow the logs (Ctrl+C to quit)
  backup [--media]                      save a backup in ./backups (--media: music too)
  restore FILE                          put everything back as it was in that backup
  recovery-code                         make a new code that opens keys, passwords and
                                        encrypted backups if this server gets lost
  reset-password EMAIL                  choose a new password for a user
  bots on | off                         play the station in Telegram and Discord calls
  updates on | off                      update from the control panel, with a button
  uninstall                             stop everything; asks before deleting data

Install options: --version 1.0.0|latest|edge, --http-port N, --https-port N"
}

DOCKER=docker SAVED=
from_source() { [ -f Dockerfile ] && [ -d backend ]; }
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

# Downloads the files that come with a version: Compose, nginx and this very script.
fetch() {
  local v=$1 url t
  case "$v" in
    latest) url="https://github.com/$REPO/releases/latest/download/openregia-install.tar.gz" ;;
    edge) url="https://github.com/$REPO/archive/refs/heads/main.tar.gz" ;;
    *) url="https://github.com/$REPO/releases/download/v$v/openregia-install.tar.gz" ;;
  esac
  t=$(mktemp -d)
  curl -fsSL "$url" | tar -xz -C "$t" --strip-components=1 || die "Could not download version $v."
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
  local extra=(); if from_source; then extra=(--build); else dc pull; fi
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
  local before='' images='' id name
  if [ -n "$(dc ps -q --status running openregia)" ]; then
    say "Saving a backup of the data, without the music…"; cmd_backup
    images=$(dc ps -aq | xargs $DOCKER inspect -f '{{.Image}} {{.Config.Image}}' | grep "ghcr.io/branchscope/openregia" || true) # what is running now
  fi
  if from_source; then
    say "Source install: update with git pull; rebuilding what is here."
    up; dc up -d --force-recreate --wait nginx; finish; return
  fi
  local v; v=$(get OPENREGIA_VERSION)
  if [ -n "${1:-}" ] && [ "$v" != latest ] && [ "$v" != edge ]; then v=$1; fi # who follows "latest" goes on following it
  fetch "$v" keep; put OPENREGIA_VERSION "$v"
  if ! (up; dc up -d --force-recreate --wait nginx); then
    if [ -z "$images" ]; then rm -rf "$before"; exit 1; fi # it was not running before either
    say "
The new version did not start: going back to the one before."
    dc logs --tail 30 openregia || true
    cp -R "$before"/. .; rm -rf "$before"
    while read -r id name; do $DOCKER tag "$id" "$name"; done <<< "$images"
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
  [ -f "$f" ] || die "File $f not found"
  ask "Everything here will be replaced by the contents of $(basename "$f"). Continue?" || exit 1
  local n; n=$(basename "$f")
  dc stop openregia
  dc run --rm -T --entrypoint sh openregia -c 'cat > "/var/openregia/backups/$1"' sh "$n" < "$f"
  local ok=1 t=-T; [ ! -t 0 ] || t=-i # it may ask for the recovery code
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
    restart) need_docker; dc restart; finish ;;
    status) need_docker; dc ps ;;
    logs) need_docker; dc logs -f --tail 100 ;;
    backup) need_docker; shift; cmd_backup "$@" ;;
    restore) need_docker; shift; cmd_restore "$@" ;;
    recovery-code) need_docker; dc exec -T openregia openregia recovery-code ;;
    reset-password) need_docker; [ -n "${2:-}" ] || { usage; exit 1; }; dc exec openregia openregia reset-password "$2" ;;
    bots) cmd_bots "${2:-}" ;;
    updates) cmd_updates "${2:-}" ;;
    uninstall) cmd_uninstall ;;
    *) usage ;;
  esac
}
main "$@" # everything inside a function: the script can replace itself while updating
exit
