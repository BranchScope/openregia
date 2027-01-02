#!/usr/bin/env bash
# The names and the signatures of the images, for the workflows. What an image is called depends only on where GitHub is working
# from, which is what openregia.sh looks at when it checks a signature: nobody can ask for a name from the wrong place.
#   images.sh version           the version written inside
#   images.sh missing           "carrier=1" and "bots=1", for those of the two that have to be built
#   images.sh ready             the images that the checks of next/1.2.3 prepared for this very commit: "main=sha256:… bots=…", or nothing
#   images.sh publish IMAGES    joins the two processors ("main=sha256:… main=sha256:… bots=…"), signs and gives the names
set -euo pipefail
image=${IMAGE:-ghcr.io/branchscope/openregia}
case "$GITHUB_REF" in
  refs/tags/v*) version=${GITHUB_REF#refs/tags/v} names="$version latest" ;;
  refs/heads/main) version=edge names=edge ;;
  refs/heads/next/*) version=${GITHUB_REF#refs/heads/next/} names='' ;; # not its turn yet: only the release looks for it
  *) echo "Nothing is published from $GITHUB_REF" >&2; exit 1 ;;
esac
again() { "$@" || { sleep 20; "$@"; } || { sleep 60; "$@"; }; } # the registry stumbles now and then
digest() { docker buildx imagetools inspect "$image:$1" --format '{{.Manifest.Digest}}' 2>/dev/null; }
named() { [ "$1" = main ] && echo "$2" || echo "$1-$2"; } # openregia:1.2.3, openregia:bots-1.2.3 and openregia:updater-1.2.3

# The carrier keeps the lives on air while OpenRegia is updated, and the bots keep the calls: their images can't change at every
# version. Each has a number of its own, and is built when that number is new. When the code changes and the number doesn't, this
# stops here. The bots go on having the name of every version too, for who still asks for it.
declare -A number=(
  [carrier]=carrier-$(sed -n 's/^const Protocol = //p' backend/internal/carry/wire.go)
  [bots]=$(sed -n 's#^    image: .*/openregia:\(calls-[0-9]*\)$#\1#p' docker-compose.yml)
) code=(
  [carrier]=$(git ls-files -s -- carrier backend/cmd/carrier backend/internal/carry backend/internal/flv backend/internal/guard backend/internal/visitor ':!*_test.go' | sha256sum | cut -c1-12)
  [bots]=$(git ls-files -s -- bots ':!bots/test_*' | sha256sum | cut -c1-12)
)
there() { # there carrier|bots: is it there?
  local n=${number[$1]} c=${code[$1]}
  grep -q "openregia:${n:-nothing}\$" docker-compose.yml || { echo "docker-compose.yml asks for another image: $1" >&2; exit 1; }
  digest "$n" >/dev/null || return 1
  digest "$n-$c" >/dev/null || { echo "The code of the image $1 changed: $n needs the next number, in docker-compose.yml (and in backend/internal/carry/wire.go for the carrier)" >&2; exit 1; }
}

case "$1" in
  version) echo "version=$version" ;;
  missing) for k in carrier bots; do there $k || echo "$k=1"; done ;;

  ready) # the signature says which workflow made it, from which branch and commit: it is given only after all the checks
    kinds="main updater"; for k in carrier bots; do there $k || kinds+=" $k"; done; out=
    for k in $kinds; do
      d=$(digest "$(named "$k" "next-$version")") || { echo "$k was not prepared" >&2; exit 0; }
      cosign verify --certificate-oidc-issuer https://token.actions.githubusercontent.com \
        --certificate-identity "https://github.com/$GITHUB_REPOSITORY/.github/workflows/image.yml@refs/heads/next/$version" \
        --certificate-github-workflow-sha "$GITHUB_SHA" -a "image=$k" "$image@$d" >/dev/null || { echo "$k was prepared for another commit" >&2; exit 0; }
      out+="$k=$d "
    done
    echo "images=$out" ;;

  publish)
    declare -A parts=() whole=()
    for x in $2; do parts[${x%%=*}]+=" $image@${x#*=}"; done
    for k in carrier bots; do if there $k; then unset "parts[$k]"; whole[$k]=$(digest "${number[$k]}"); fi; done
    for k in carrier bots updater main; do # people find the new images only at the end, when they are all there and signed
      [ -z "${whole[$k]:-}" ] || continue
      read -ra p <<< "${parts[$k]:-}"; t=$(named "$k" "next-$version")
      case ${#p[@]} in
        1) whole[$k]=${p[0]#*@} ;; # ready
        2) again docker buildx imagetools create -t "$image:$t" "${p[@]}"; whole[$k]=$(again digest "$t") ;;
        *) echo "The image $k is missing" >&2; exit 1 ;;
      esac
      raw=$(again docker buildx imagetools inspect --raw "$image@${whole[$k]}")
      for a in amd64 arm64; do grep -q "\"architecture\": *\"$a\"" <<< "$raw" || { echo "The image $k is not there for $a" >&2; exit 1; }; done
    done
    # Signed without a key that could be stolen: GitHub vouches for this workflow, and openregia.sh refuses anything else.
    for k in carrier bots updater main; do again cosign sign --yes -a "image=$k" "$image@${whole[$k]}"; done
    [ -n "$names" ] || exit 0
    for k in carrier bots; do
      [ -n "${parts[$k]:-}" ] || continue
      for t in "${number[$k]}-${code[$k]}" "${number[$k]}"; do again docker buildx imagetools create -t "$image:$t" "$image@${whole[$k]}"; done
    done
    # The same version for what lives next to it. The main one comes last: whoever sees it finds the others too.
    for k in bots updater main; do
      for v in $names; do again docker buildx imagetools create -t "$image:$(named "$k" "$v")" "$image@${whole[$k]}"; done
    done ;;
esac
