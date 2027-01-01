#!/usr/bin/env bash
# Makes the two templates of the Android app, template.apk and template.aab, which OpenRegia turns into the app of a station.
# It takes no Android SDK: only free tools, from the repositories they are published in. In a container with Java:
#   docker run --rm -v "$PWD/apps/android:/src" -v openregia-app:/tools eclipse-temurin:21-jdk bash /src/build.sh
set -eo pipefail
T=${TOOLS:-/tools}; W=$(mktemp -d); cd "$(dirname "$0")"
get() { # address, name, fingerprint
	[ -s "$T/$2" ] || { curl -fsSL -o "$T/$2.new" "$1" && mv "$T/$2.new" "$T/$2"; }
	echo "$3  $T/$2" | sha256sum -c --quiet
}
G=https://dl.google.com/android/maven2/com/android/tools
get $G/build/aapt2/9.5.3-16666295/aapt2-9.5.3-16666295-linux.jar aapt2.jar fa1014cb1431622d292ef55ba870e75882ea19987bec541698b912f446a2d08f
get $G/r8/9.6.3/r8-9.6.3.jar r8.jar 1b6a1ae2e088c7821256c71e1e5df7b0d0b1e4ed397bede779bfe116754895ac
get https://repo1.maven.org/maven2/org/robolectric/android-all/16-robolectric-13921718/android-all-16-robolectric-13921718.jar android.jar 8b74a0a137330658d2f33f0dc715d42734f74ba8b2d7014fc2e95aa40d3f682d
[ -x "$T/aapt2" ] || (cd "$T" && jar xf aapt2.jar aapt2 && chmod +x aapt2)

"$T/aapt2" compile --dir res -o "$W/res.zip"
mkdir -p "$W"/{gen,classes,dex,apk,aab}
link() { "$T/aapt2" link -I "$T/android.jar" --manifest AndroidManifest.xml -A assets --auto-add-overlay "$@" "$W/res.zip"; }
link -o "$W/apk.zip" --java "$W/gen" --custom-package org.openregia.app
link -o "$W/aab.zip" --proto-format
javac -nowarn -Xlint:-options --release 11 -encoding UTF-8 -classpath "$T/android.jar" -d "$W/classes" java/*.java "$W"/gen/org/openregia/app/R.java
cat > "$W/keep.pro" <<-'P'
	-keep class org.openregia.app.Main { <init>(); }
	-keep class org.openregia.app.Radio { <init>(); }
	-dontwarn **
	-dontobfuscate
P
java -cp "$T/r8.jar" com.android.tools.r8.R8 --release --min-api 24 --lib "$T/android.jar" --lib "$JAVA_HOME" --pg-conf "$W/keep.pro" --output "$W/dex" $(find "$W/classes" -name '*.class')

# Always the same bytes from the same sources: the order is fixed, and so is the time.
pack() { (cd "$1" && find . -type f -exec touch -d '2020-01-01 00:00:00 UTC' {} + && TZ=UTC jar --create --file "$2" --no-manifest --date=2020-01-01T00:00:00Z $(find . -type f | sed 's|^\./||' | LC_ALL=C sort)); }
(cd "$W/apk" && jar xf "$W/apk.zip" && cp "$W/dex/classes.dex" .)
(cd "$W/aab" && jar xf "$W/aab.zip" && mkdir -p base/manifest base/dex && mv AndroidManifest.xml base/manifest/ && mv res resources.pb assets base/ && cp "$W/dex/classes.dex" base/dex/)
# What the format asks for: the version of the tool it follows (1.18.3), and nothing else.
printf '\x0a\x08\x12\x061.18.3' > "$W/aab/BundleConfig.pb"
pack "$W/apk" "$PWD/template.apk"; pack "$W/aab" "$PWD/template.aab"
rm -rf "$W"; ls -l template.*
