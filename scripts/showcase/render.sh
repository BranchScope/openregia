#!/usr/bin/env bash
# Draws the video at the top of the README: wide and tall, in English and in Italian.
#   scripts/showcase/render.sh OUT_DIR [en|it|"en it"] [wide|tall|"wide tall"]
# For the channel, with only the news of a release, and a picture of each one:
#   ONLY=intro,guests,shows,outro TAGLINE="What’s new in 1.5.0" scripts/showcase/render.sh OUT_DIR en post
# Everything happens in a container without network. The pictures of the themes are in looks/, the words in en.json and it.json.
set -euo pipefail
here=$(cd "$(dirname "$0")" && (pwd -W 2>/dev/null || pwd))
root=$(cd "$here/../.." && (pwd -W 2>/dev/null || pwd))
mkdir -p "$1"
out=$(cd "$1" && (pwd -W 2>/dev/null || pwd))
export MSYS_NO_PATHCONV=1
docker build -q -t openregia-showcase "$here" >/dev/null
for lang in ${2:-en it}; do
  for shape in ${3:-wide tall}; do
    docker run --rm --network none --user 0 --shm-size 1g -v "$here:/showcase:ro" -v "$root/frontend/dist/assets:/fonts:ro" -v "$out:/out" \
      -e JOBS="${JOBS:-4}" -e ONLY -e TAGLINE -e FPS openregia-showcase bash /showcase/inside.sh "$lang" "$shape"
  done
done
