#!/bin/bash
# A real Mosquitto and a real Home Assistant for t170.py, on the network of a copy.   home.sh up NETWORK NAME | home.sh down NAME   (L=… for the alias, as in ci.sh)
case "$1" in
  up) docker run -d --name "$3-mqtt" --network "$2" --network-alias openregia-ci-mqtt eclipse-mosquitto:2 sh -c 'mosquitto_passwd -b -c /tmp/p radio "t170 sample"; mosquitto_passwd -b /tmp/p house "t170 house"; chown mosquitto /tmp/p; printf "listener 1883\npassword_file /tmp/p\n" > /tmp/c; exec mosquitto -c /tmp/c' >/dev/null
    docker run -d --name "$3-ha" --network "$2" --network-alias openregia-ci-ha --cpus 2 homeassistant/home-assistant:stable >/dev/null ;;
  down) docker rm -f -v "$2-mqtt" "$2-ha" >/dev/null 2>&1 ;;
esac
