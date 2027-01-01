#!/usr/bin/env bash
# Makes drive.apk, which plays the part of a car in the tests. Like ../build.sh, whose tools it takes:
#   docker run --rm -v "$PWD/apps/android:/src" -v openregia-app:/tools eclipse-temurin:21-jdk bash /src/test/build.sh
set -eo pipefail
T=${TOOLS:-/tools}; W=$(mktemp -d); cd "$(dirname "$0")"
sign=https://dl.google.com/android/maven2/com/android/tools/build/apksig/9.5.3/apksig-9.5.3.jar
[ -s "$T/apksig.jar" ] || { curl -fsSL -o "$T/apksig.new" $sign && mv "$T/apksig.new" "$T/apksig.jar"; }
echo "7ae2e5980c77d853e3513074ee7c822bbdcdcde1668889d17faa7fe8bc8aa821  $T/apksig.jar" | sha256sum -c --quiet
javac -nowarn -Xlint:-options --release 11 -encoding UTF-8 -classpath "$T/android.jar" -d "$W/classes" Drive.java
java -cp "$T/r8.jar" com.android.tools.r8.D8 --min-api 24 --lib "$T/android.jar" --lib "$JAVA_HOME" --output "$W" $(find "$W/classes" -name '*.class')
"$T/aapt2" link -I "$T/android.jar" --manifest AndroidManifest.xml -o "$W/drive.zip"
jar uf "$W/drive.zip" -C "$W" classes.dex
keytool -genkeypair -keystore "$W/key" -storepass android -alias a -keyalg RSA -dname CN=test -validity 30 2> /dev/null
cat > "$W/Sign.java" <<'J'
import com.android.apksig.*;
import java.io.*;
import java.security.*;
import java.security.cert.X509Certificate;
import java.util.List;

class Sign {
    public static void main(String[] a) throws Exception {
        KeyStore k = KeyStore.getInstance(new File(a[0]), "android".toCharArray());
        var who = new ApkSigner.SignerConfig.Builder("test", (PrivateKey) k.getKey("a", "android".toCharArray()), List.of((X509Certificate) k.getCertificate("a"))).build();
        new ApkSigner.Builder(List.of(who)).setInputApk(new File(a[1])).setOutputApk(new File(a[2])).build().sign();
    }
}
J
java -cp "$T/apksig.jar" "$W/Sign.java" "$W/key" "$W/drive.zip" drive.apk
rm -rf "$W"; ls -l drive.apk
