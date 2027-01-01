#!/usr/bin/env bash
# Builds the iPhone app of a station as OpenRegia gives it, and runs it in the simulator with the make-believe station of station.py.
#   phone.sh FOLDER PORT   (the folder comes from record.sh)
set -eo pipefail
D=$1; PORT=$2; here=$(cd "$(dirname "$0")" && pwd); A=com.example.radio.demo; L=/tmp/iphone.txt
mkdir -p /tmp/project && unzip -qo "$D/project.zip" -d /tmp/project
phone=$(xcrun simctl list devices available -j | python3 -c 'import json,sys; l=[d for k,v in sorted(json.load(sys.stdin)["devices"].items()) if "iOS" in k for d in v if d["name"].startswith("iPhone")]; print(l[-1]["udid"])')
xcodebuild -version
# For the simulator, and for a real phone without signing it.
xcodebuild build -quiet -project /tmp/project/Station.xcodeproj -scheme Station -destination 'generic/platform=iOS' -derivedDataPath /tmp/real CODE_SIGNING_ALLOWED=NO
echo "  ok   it builds for a phone"
xcodebuild build -quiet -project /tmp/project/Station.xcodeproj -scheme Station -destination "id=$phone" -derivedDataPath /tmp/built
app=/tmp/built/Build/Products/Debug-iphonesimulator/Station.app
[ "$(plutil -extract CFBundleIdentifier raw $app/Info.plist)" = $A ] && [ "$(plutil -extract CFBundleDisplayName raw $app/Info.plist)" = "Radio Uno" ]
echo "  ok   with its name and its id"

python3 "$here/station.py" "$D" "$PORT" > $L 2>&1 & station=$!
trap 'kill $station 2> /dev/null; echo "---- what the station saw"; tail -60 $L' EXIT
xcrun simctl boot "$phone"; xcrun simctl bootstatus "$phone" > /dev/null
xcrun simctl install "$phone" $app
xcrun simctl launch "$phone" $A
wait_for() { # text, seconds, what it means
	for _ in $(seq "$2"); do grep -q "$1" $L && { echo "  ok   $3"; return; }; sleep 1; done
	echo "  FAIL $3"; xcrun simctl io "$phone" screenshot /tmp/iphone.png > /dev/null 2>&1
	xcrun simctl spawn "$phone" log show --last 3m --predicate 'process == "Station"' --style compact 2> /dev/null | tail -60; exit 1
}
wait_for "PAGE agent .*OpenRegiaApp/" 90 "the page opens, and knows where it is"
wait_for "PAGE page" 60 "the button to listen is there"
wait_for "LISTENS AppleCoreMedia" 60 "it is the phone that plays, not the page"
wait_for "PAGE plays" 60 "the page knows it is playing"
wait_for "PAGE goes on" 60 "it goes on"
wait_for "PAGE stops" 60 "a tap stops it"
wait_for "PAGE to the background" 90 "it plays again"
xcrun simctl io "$phone" screenshot /tmp/iphone.png > /dev/null 2>&1
n=$(grep -c "LEFT after" $L || true)
xcrun simctl launch "$phone" com.apple.Preferences > /dev/null; sleep 40
[ "$(grep -c "LEFT after" $L || true)" = "$n" ] && echo "  ok   with another app in front the radio goes on" || { echo "  FAIL it stopped in the background"; exit 1; }
xcrun simctl launch "$phone" $A > /dev/null; sleep 3
xcrun simctl spawn "$phone" launchctl list | grep -q "$A" && echo "  ok   still there"
grep -q "PAGE ERROR\|PAGE GAVE UP" $L && { echo "  FAIL errors in the page"; exit 1; }
echo "--- all good"
