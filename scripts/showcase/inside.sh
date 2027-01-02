#!/usr/bin/env bash
# The part of render.sh that runs in the container.
set -euo pipefail
lang=$1 shape=$2 tmp=$(mktemp -d)
draw() { node /s/render.mjs "$@"; }
draw scenes "$lang" "$shape" "$tmp/scenes.json"
frames=$(node -p "Math.round(require('$tmp/scenes.json').length * ${FPS:-30})")
step=$(((frames + JOBS - 1) / JOBS))
waits=()
for ((i = 0; i < JOBS; i++)); do
  to=$(((i + 1) * step))
  draw part "$lang" "$shape" $((i * step)) $((to < frames ? to : frames)) "$tmp/$i.mkv" &
  waits+=($!)
  echo "file '$tmp/$i.mkv'" >>"$tmp/list"
done
for w in "${waits[@]}"; do wait "$w"; done
for say in "$lang" "$lang-natural"; do
  ffmpeg -v error -y -i "/showcase/voice/$say.mp3" -ac 1 -ar 44100 -c:a pcm_s16le -fflags +bitexact -map_metadata -1 "$tmp/$say.wav"
done
node /showcase/music.mjs "$tmp/scenes.json" "$tmp/music.wav" "voice=1.2=$tmp/$lang.wav" "natural=0.7=$tmp/$lang-natural.wav"
film() { # the quality asked for, then what the sound wants
  ffmpeg -v error -y -f concat -safe 0 -i "$tmp/list" -i "$tmp/music.wav" -c:v libx264 -preset slower -tune animation -pix_fmt yuv420p "$@"
}
sound=(-af loudnorm=I=-15:TP=-1.5:LRA=11 -ar 48000 -c:a aac -b:a 112k -shortest -movflags +faststart "/out/$lang-$shape.mp4")
if [ "$shape" = post ]; then film -crf "${CRF:-27}" "${sound[@]}"; fi
# The tour is always heavier than that with a fixed quality, and jsDelivr, which the README points to, does not serve more than 20 MB: its weight is decided before
if [ "$shape" != post ] || [ "$(stat -c %s "/out/$lang-$shape.mp4")" -gt 20000000 ]; then
  rate=$(node -p "Math.floor(19300000 * 8 / require('$tmp/scenes.json').length - 118000)")
  film -b:v "$rate" -pass 1 -passlogfile "$tmp/pass" -an -f null -
  film -b:v "$rate" -pass 2 -passlogfile "$tmp/pass" "${sound[@]}"
fi
if [ "$shape" = post ]; then
  mkdir -p /out/stills
  draw stills "$lang" post /out/stills 0.88
  exit
fi
# The one that moves by itself in the README: no sound and fewer frames. AVIF makes it ten times lighter than a GIF. The still
# picture is for whoever does not want movement, and for old browsers. With the usual 35 frames of lag libaom 3 stops at the end of some videos.
width=$([ "$shape" = tall ] && echo 720 || echo 1280)
ffmpeg -v error -y -i "/out/$lang-$shape.mp4" -an -vf "fps=15,scale=$width:-2:flags=lanczos" -c:v libaom-av1 -crf "${AVIF_CRF:-38}" -cpu-used 6 -lag-in-frames 25 -row-mt 1 -threads "${THREADS:-$JOBS}" "/out/$lang-$shape.avif"
ffmpeg -v error -y -ss 4 -i "/out/$lang-$shape.mp4" -frames:v 1 -vf "scale=$width:-2:flags=lanczos" -c:v libwebp -quality 85 "/out/$lang-$shape.webp"
ls -l "/out/$lang-$shape".*
