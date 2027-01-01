#!/bin/sh
# Three browsers on three different lines listen together, and the three sounds are recorded side by side.
#   N=name NET=network APP=host:port STATION=short [SECONDS_=90] [KINDS="chrome chrome firefox"] sh run.sh
# The lines: a good one; 40 ms and one packet in a hundred lost; 90 ms with 25 of jitter, two in a hundred lost, 1.5 Mbit/s.
export MSYS_NO_PATHCONV=1
here=$(cd "$(dirname "$0")" && (pwd -W 2>/dev/null || pwd))
: "${N:?}" "${NET:?}" "${APP:?}" "${STATION:?}"
SEC=${SECONDS_:-90}
CODE=$(date +%s | tail -c 7)
end() { docker rm -f $N-card $N-line1 $N-line2 $N-line3 $N-ear1 $N-ear2 $N-ear3 >/dev/null 2>&1; docker volume rm $N-card >/dev/null 2>&1; }
end
docker build -q -t $N-ears "$here" >/dev/null || exit 1
docker run -d --name $N-card -v $N-card:/card --user root $N-ears sh -c '
  chmod 777 /card; exec pulseaudio --system=false -n --exit-idle-time=-1 --disallow-exit=1 \
  -L "module-native-protocol-unix auth-anonymous=1 socket=/card/s" \
  -L "module-null-sink sink_name=six rate=44100 channels=6 channel_map=front-left,front-right,rear-left,rear-right,front-center,lfe" \
  -L "module-remap-sink sink_name=e1 master=six channels=2 remix=no master_channel_map=front-left,front-right channel_map=front-left,front-right" \
  -L "module-remap-sink sink_name=e2 master=six channels=2 remix=no master_channel_map=rear-left,rear-right channel_map=front-left,front-right" \
  -L "module-remap-sink sink_name=e3 master=six channels=2 remix=no master_channel_map=front-center,lfe channel_map=front-left,front-right"' >/dev/null
i=0
for line in "delay 2ms" "delay 20ms 5ms loss 1%" "delay 45ms 12ms loss 2% rate 1500kbit"; do
  i=$((i + 1))
  docker run -d --name $N-line$i --network $NET --cap-add NET_ADMIN $N-ears sh -c "tc qdisc add dev eth0 root netem $line; exec socat TCP-LISTEN:80,fork,reuseaddr,nodelay TCP:$APP,nodelay" >/dev/null
done
sleep 2
i=0
for kind in ${KINDS:-chrome chrome firefox}; do
  i=$((i + 1))
  docker run -d --name $N-ear$i --network $NET --shm-size 1g -v $N-card:/card -e PULSE_SERVER=unix:/card/s -e PULSE_SINK=e$i -e HOME=/tmp $N-ears node ear.mjs $kind "http://$N-line$i/$STATION/together?with=$CODE" $((SEC + 60)) >/dev/null
  sleep 5 # not all at the same time
done
sleep "${WARM:-35}"
docker exec -e PULSE_SERVER=unix:/card/s $N-card sh -c "timeout $SEC parec -d six.monitor --format=s16le --rate=44100 --channels=6 --channel-map=front-left,front-right,rear-left,rear-right,front-center,lfe > /tmp/x; python3 far.py /tmp/x"
for i in 1 2 3; do echo "ear $i: $(docker logs $N-ear$i 2>&1 | sort | uniq -c | sort -rn | head -5 | tr '\n' ';')"; done
[ -n "$KEEP" ] || end
