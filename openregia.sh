#!/usr/bin/env bash
# OpenRegia: installa, aggiorna e gestisce la web radio su Linux e macOS.
# OpenRegia: install, update and manage your web radio on Linux and macOS.
# https://github.com/BranchScope/openregia
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
REPO=BranchScope/openregia
export MSYS_NO_PATHCONV=1 # Git Bash su Windows cambierebbe i percorsi dentro il contenitore

case "${LC_ALL:-${LC_MESSAGES:-${LANG:-}}}" in it*) IT=1 ;; *) IT= ;; esac
say() { if [ -n "$IT" ]; then printf '%s\n' "$1"; else printf '%s\n' "$2"; fi; }
die() { say "$@" >&2; exit 1; }
ask() { # domanda sì/no; senza terminale la risposta è no, salvo OPENREGIA_YES=1
  [ "${OPENREGIA_YES:-}" != 1 ] || return 0
  local a=; say "$1 [s/N]" "$2 [y/N]"; { read -r a < /dev/tty; } 2>/dev/null || true
  case "$a" in [sSyY]*) return 0 ;; *) return 1 ;; esac
}
usage() {
  say "Uso: ./openregia.sh COMANDO

  install [--domain radio.esempio.it]   installa OpenRegia in questa cartella
  update                                salva un backup e passa all'ultima versione
  start | stop | restart | status       accende, spegne, riavvia, mostra lo stato
  logs                                  mostra cosa succede (Ctrl+C per uscire)
  backup [--media]                      salva un backup in ./backups (--media: anche la musica)
  restore FILE                          riporta tutto a com'era in quel backup
  reset-password EMAIL                  sceglie una nuova password per un utente
  uninstall                             ferma tutto; chiede prima di cancellare i dati

Opzioni di install: --version 1.0.0|latest|edge, --http-port N, --https-port N" \
"Usage: ./openregia.sh COMMAND

  install [--domain radio.example.com]  install OpenRegia in this folder
  update                                take a backup and move to the latest version
  start | stop | restart | status       turn on, turn off, restart, show status
  logs                                  follow the logs (Ctrl+C to quit)
  backup [--media]                      save a backup in ./backups (--media: music too)
  restore FILE                          put everything back as it was in that backup
  reset-password EMAIL                  choose a new password for a user
  uninstall                             stop everything; asks before deleting data

Install options: --version 1.0.0|latest|edge, --http-port N, --https-port N"
}

DOCKER=docker
from_source() { [ -f Dockerfile ] && [ -d backend ]; }
get() { [ ! -f .env ] || sed -n "s/^$1=//p" .env | tail -1; }
put() { # scrive CHIAVE=valore in .env, al posto di quella che c'è
  local t; t=$(umask 077; mktemp ./.env.XXXXXX)
  k=$1 v=$2 awk 'BEGIN { k = ENVIRON["k"] "=" } index($0, k) == 1 { if (!n++) print k ENVIRON["v"]; next } { print } END { if (!n) print k ENVIRON["v"] }' .env > "$t"
  mv "$t" .env
}
random() { head -c "$1" /dev/urandom | od -An -tx1 | tr -d ' \n'; }

need_docker() {
  if ! command -v docker >/dev/null 2>&1; then
    [ "$(uname -s)" = Linux ] || die "Serve Docker Desktop: installalo da https://www.docker.com/products/docker-desktop e rilancia." "Docker Desktop is required: get it from https://www.docker.com/products/docker-desktop and run this again."
    ask "Docker non c'è. Lo installo con lo script ufficiale (get.docker.com)?" "Docker is missing. Install it with the official script (get.docker.com)?" || die "Installa Docker e rilancia: https://docs.docker.com/engine/install/" "Install Docker and run this again: https://docs.docker.com/engine/install/"
    local s; s=$(mktemp); curl -fsSL https://get.docker.com -o "$s"
    if [ "$(id -u)" = 0 ]; then sh "$s"; else sudo sh "$s"; fi
    rm -f "$s"
  fi
  if ! docker info >/dev/null 2>&1; then
    if [ "$(id -u)" != 0 ] && command -v sudo >/dev/null 2>&1 && sudo docker info >/dev/null 2>&1; then DOCKER="sudo docker"
    else die "Docker è installato ma non risponde: avvialo, oppure lancia lo script con sudo." "Docker is installed but not responding: start it, or run this script with sudo."; fi
  fi
  $DOCKER compose version >/dev/null 2>&1 || die "Manca Docker Compose v2: https://docs.docker.com/compose/install/linux/" "Docker Compose v2 is missing: https://docs.docker.com/compose/install/linux/"
}
dc() { $DOCKER compose "$@"; }

# Scarica i file che accompagnano una versione: Compose, nginx e questo stesso script.
fetch() {
  local v=$1 url t
  case "$v" in
    latest) url="https://github.com/$REPO/releases/latest/download/openregia-install.tar.gz" ;;
    edge) url="https://github.com/$REPO/archive/refs/heads/main.tar.gz" ;;
    *) url="https://github.com/$REPO/releases/download/v$v/openregia-install.tar.gz" ;;
  esac
  t=$(mktemp -d)
  curl -fsSL "$url" | tar -xz -C "$t" --strip-components=1 || die "Non riesco a scaricare la versione $v." "Could not download version $v."
  mkdir -p nginx
  cp "$t/docker-compose.yml" "$t/.env.example" .
  cp "$t"/nginx/* nginx/
  chmod 755 nginx; chmod 644 nginx/* # nginx gira come utente senza privilegi e deve poterli leggere
  cp "$t/openregia.sh" openregia.sh.new && chmod +x openregia.sh.new && mv openregia.sh.new openregia.sh
  rm -rf "$t"
}

up() {
  local extra=(); if from_source; then extra=(--build); else dc pull; fi
  dc up -d --wait --remove-orphans ${extra[@]+"${extra[@]}"} || die "
Non è partito. Se qui sopra leggi «address already in use» o «port is already allocated», quella porta è di un altro programma: cambiala nel file .env e rilancia. Altrimenti guarda ./openregia.sh logs" "
It did not start. If you see \"address already in use\" or \"port is already allocated\" above, another program owns that port: change it in the .env file and try again. Otherwise look at ./openregia.sh logs"
}

address() { # come raggiungere questo server
  local port ip; port=$(get HTTP_PORT); port=${port:-80}; [ "$port" = 80 ] && port= || port=":$port"
  ip=$( (ip -4 route get 1.1.1.1 2>/dev/null || true) | sed -n 's/.* src \([0-9.]*\).*/\1/p')
  case "$ip" in ''|10.*|192.168.*|127.*|172.1[6-9].*|172.2[0-9].*|172.3[01].*) ip=localhost ;; esac
  echo "http://$ip$port"
}

finish() {
  local url dom port st; url=$(address); dom=$(get DOMAIN)
  echo
  port=$(get HTTP_PORT); st=$(curl -fsS "http://127.0.0.1:${port:-80}/api/status" 2>/dev/null || true)
  if [[ $st == *'"setup_done":false'* ]]; then
    say "OpenRegia è pronta. Crea il tuo account da qui:" "OpenRegia is ready. Create your account here:"
    echo; echo "    $url/configurazione?codice=$(get SETUP_CODE)"; echo
    say "Il codice nel link serve una volta sola: senza, nessuno può creare l'account al posto tuo." "The code in the link works once: without it nobody else can create the account."
  else
    say "OpenRegia è in funzione: $url" "OpenRegia is running: $url"
  fi
  if [ -n "$dom" ]; then
    say "Appena il DNS di $dom punta a questo server, il certificato arriva da solo e la radio passa a https://$dom" "As soon as the DNS of $dom points to this server, the certificate arrives by itself and your radio moves to https://$dom"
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
    [[ $domain =~ ^([a-z0-9-]+\.)+[a-z0-9-]+$ ]] || die "Scrivi solo il dominio, per esempio radio.esempio.it" "Write only the domain, for example radio.example.com"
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
  need_docker; [ -f .env ] || die "Qui OpenRegia non è installata: usa ./openregia.sh install" "OpenRegia is not installed here: use ./openregia.sh install"
  if [ -n "$(dc ps -q --status running openregia)" ]; then
    say "Salvo un backup dei dati, senza la musica…" "Saving a backup of the data, without the music…"; cmd_backup
  fi
  if from_source; then say "Installazione dal codice: aggiorna con git pull, poi ricostruisco quello che c'è." "Source install: update with git pull; rebuilding what is here."; else fetch "$(get OPENREGIA_VERSION)"; fi
  up; dc up -d --force-recreate --wait nginx; finish
}

cmd_backup() {
  local f; f=$(dc exec -T openregia openregia backup ${1:+"$1"} | tr -d '\r' | sed -n 's/.*\(openregia-[a-z0-9_-]*\.tar\.gz\).*/\1/p' | tail -1)
  [ -n "$f" ] || die "Il backup non è riuscito: guarda ./openregia.sh logs" "The backup failed: look at ./openregia.sh logs"
  if ! (umask 077; mkdir -p backups; dc exec -T openregia cat "/var/openregia/backups/$f" > "backups/$f"); then
    rm -f "backups/$f"; die "Non riesco a copiare il backup in questa cartella." "Could not copy the backup into this folder."
  fi
  dc exec -T openregia rm -f "/var/openregia/backups/$f" # ora sta fuori dal contenitore
  say "Backup salvato in backups/$f" "Backup saved to backups/$f"
}

cmd_restore() {
  local f=${1:-}; [ -n "$f" ] || { usage; exit 1; }
  [ -f "$f" ] || die "Non trovo il file $f" "File $f not found"
  ask "Tutto quello che c'è adesso verrà sostituito dal contenuto di $(basename "$f"). Continuo?" "Everything here will be replaced by the contents of $(basename "$f"). Continue?" || exit 1
  local n; n=$(basename "$f")
  dc stop openregia
  dc run --rm -T --entrypoint sh openregia -c 'cat > "/var/openregia/backups/$1"' sh "$n" < "$f"
  local ok=1; dc run --rm -T openregia restore "/var/openregia/backups/$n" || ok=
  dc run --rm -T --entrypoint rm openregia -f "/var/openregia/backups/$n"
  dc up -d --wait
  [ -n "$ok" ] || die "Il ripristino non è riuscito." "The restore failed."
  finish
}

cmd_uninstall() {
  need_docker
  dc down --remove-orphans
  say "OpenRegia è ferma. I dati (musica, impostazioni, statistiche) ci sono ancora." "OpenRegia is stopped. Your data (music, settings, statistics) is still here."
  if OPENREGIA_YES='' ask "Vuoi cancellare anche i dati? Non si possono recuperare." "Delete the data too? It cannot be recovered."; then dc down -v; say "Dati cancellati." "Data deleted."; fi
}

main() {
  case "${1:-}" in
    install) shift; cmd_install "$@" ;;
    update) cmd_update ;;
    start) need_docker; dc up -d --wait; finish ;;
    stop) need_docker; dc stop ;;
    restart) need_docker; dc restart; finish ;;
    status) need_docker; dc ps ;;
    logs) need_docker; dc logs -f --tail 100 ;;
    backup) need_docker; shift; cmd_backup "$@" ;;
    restore) need_docker; shift; cmd_restore "$@" ;;
    reset-password) need_docker; [ -n "${2:-}" ] || { usage; exit 1; }; dc exec openregia openregia reset-password "$2" ;;
    uninstall) cmd_uninstall ;;
    *) usage ;;
  esac
}
main "$@" # tutto dentro una funzione: lo script può sostituire se stesso mentre aggiorna
exit
