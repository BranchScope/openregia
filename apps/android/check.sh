#!/usr/bin/env bash
# Looks at the apps made by the tests of rust/crates/app with the tools of Android: whether a phone and Google Play would take them.
#   APPS=… cargo test -p app; docker run --rm -v "$PWD/apps/android:/src" -v openregia-app:/tools -v …:/apps eclipse-temurin:21-jdk bash /src/check.sh /apps
set -eo pipefail
T=${TOOLS:-/tools}; A=$1; W=$(mktemp -d)
get() { # address, name, fingerprint
	[ -s "$T/$2" ] || { curl -fsSL -o "$T/$2.new" "$1" && mv "$T/$2.new" "$T/$2"; }
	echo "$3  $T/$2" | sha256sum -c --quiet
}
get https://dl.google.com/android/maven2/com/android/tools/build/apksig/9.5.3/apksig-9.5.3.jar apksig.jar 7ae2e5980c77d853e3513074ee7c822bbdcdcde1668889d17faa7fe8bc8aa821
get https://github.com/google/bundletool/releases/download/1.18.3/bundletool-all-1.18.3.jar bundletool.jar a099cfa1543f55593bc2ed16a70a7c67fe54b1747bb7301f37fdfd6d91028e29

cat > "$W/Check.java" <<'J'
import com.android.apksig.ApkVerifier;
import java.io.File;

class Check {
    public static void main(String[] a) throws Exception {
        for (String s : a) {
            ApkVerifier.Result r = new ApkVerifier.Builder(new File(s)).build().verify();
            r.getAllErrors().forEach(e -> System.out.println("  " + e));
            System.out.println(s + ": signature " + (r.isVerified() && r.isVerifiedUsingV2Scheme() ? "good" : "NOT GOOD"));
            if (!r.isVerified()) System.exit(1);
        }
    }
}
J
java -cp "$T/apksig.jar" "$W/Check.java" "$A/demo.apk"
B=$("$T/aapt2" dump badging "$A/demo.apk"); echo "$B" | sed -n '1p;/^application-label:/p;/launchable/p'
grep -q "name='com.example.radio.demo' versionCode='531204' versionName='3'" <<< "$B"
jarsigner -verify "$A/demo.aab" > "$W/jar.txt" || { cat "$W/jar.txt"; exit 1; }; grep -q "jar verified" "$W/jar.txt"; echo "$A/demo.aab: signature good"
java -jar "$T/bundletool.jar" validate --bundle "$A/demo.aab" > /dev/null
# What Google Play does with it: the app of each phone.
java -jar "$T/bundletool.jar" build-apks --bundle "$A/demo.aab" --output "$W/all.apks" --mode universal --aapt2 "$T/aapt2" > /dev/null
(cd "$W" && jar xf all.apks universal.apk); "$T/aapt2" dump badging "$W/universal.apk" | grep -q "name='com.example.radio.demo' versionCode='531204'"
echo "Google's own tool makes an app out of it"; rm -rf "$W"
