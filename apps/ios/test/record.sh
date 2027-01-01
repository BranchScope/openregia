#!/usr/bin/env bash
# Keeps what a real server answers, for station.py: record.sh SERVER PASSWORD FOLDER PORT
set -eo pipefail
S=http://$1; P=$2; D=$3; jar=$(mktemp); H=(-sSf -b "$jar" -c "$jar" -H 'X-OpenRegia: 1' -H 'Content-Type: application/json')
mkdir -p "$D/answers/api/public/demo"; cp -r frontend/dist "$D/web"; rm "$D/web/index.html"
curl "${H[@]}" -o /dev/null "$S/api/auth/login" -d "{\"email\":\"admin@example.test\",\"password\":\"$P\"}"
curl "${H[@]}" -o /dev/null -X PUT "$S/api/settings" -d "{\"base_url\":\"http://localhost:$4\"}"
curl "${H[@]}" -o /dev/null -X PUT "$S/api/stations/demo/app" -d '{"name":"Radio Uno","package":"com.example.radio.demo","is_enabled":true}'
curl "${H[@]}" -o "$D/project.zip" "$S/api/stations/demo/app/iphone.zip"
curl -sSf -H 'Accept-Language: en' "$S/demo" > "$D/page.html"
for p in api/public/demo api/public/demo/nowplaying api/public/demo/podcasts api/public/demo/schedule api/public/demo/shows api/public/stations api/status; do curl -sS "$S/$p" > "$D/answers/$p.json"; done
docker run --rm --entrypoint ffmpeg omega-tool -v error -y -f lavfi -i "sine=f=440:r=44100" -t 60 -b:a 128k -write_xing 0 -id3v2_version 0 -f mp3 - > "$D/sound.mp3"
