#!/usr/bin/env bash
# Replaces the container of a program with a new one, as an update does: another image, the same place.
#   ./swap.sh CONTAINER          it has the time to say goodbye       ./swap.sh CONTAINER kill   it falls without a word
export MSYS_NO_PATHCONV=1
N=$1; c() { docker inspect -f "$1" "$N"; }
image=$(c '{{.Config.Image}}'); base=${image%%:*}
case $image in *:next) next=$base:again ;; *) next=$base:next ;; esac
docker tag "$image" "$next" || exit 1
mapfile -t env < <(c '{{range .Config.Env}}{{println .}}{{end}}' | grep .); mapfile -t binds < <(c '{{range .HostConfig.Binds}}{{println .}}{{end}}' | grep .)
mapfile -t cmd < <(c '{{range .Config.Cmd}}{{println .}}{{end}}' | grep .); mapfile -t alias < <(c '{{range .NetworkSettings.Networks}}{{range .Aliases}}{{println .}}{{end}}{{end}}' | grep . | grep -v "^${N}\$" | grep -Ev '^[0-9a-f]{12}$')
mapfile -t ports < <(c '{{range $p, $l := .HostConfig.PortBindings}}{{range $l}}{{.HostIp}}:{{.HostPort}}:{{$p}}{{println}}{{end}}{{end}}' | grep .)
args=(-d --init --name "$N" --network "$(c '{{.HostConfig.NetworkMode}}')" --user "$(c '{{.Config.User}}')" --shm-size "$(c '{{.HostConfig.ShmSize}}')" --entrypoint "$(c '{{index .Config.Entrypoint 0}}')")
for x in "${env[@]}"; do args+=(-e "$x"); done; for x in "${binds[@]}"; do args+=(-v "$x"); done; for x in "${alias[@]}"; do args+=(--network-alias "$x"); done; for x in "${ports[@]}"; do args+=(-p "$x"); done
if [ "${2:-}" = kill ]; then docker kill "$N" >/dev/null; else docker stop -t 90 "$N" >/dev/null; fi
[ -z "${LOGS:-}" ] || docker logs "$N" >>"$LOGS" 2>&1
docker rm "$N" >/dev/null && docker run "${args[@]}" "$next" "${cmd[@]}" >/dev/null
