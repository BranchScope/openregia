//! Turns the templates of the phone apps into the app of a station. The template of Android is a whole app, built once (see
//! `apps/android`): here it gets its name, its icon, the address of the station and a signature, without any tool of Android.

mod der;
mod fill;
mod icon;
mod ios;
mod sign;

pub use icon::{Icons, icons};
pub use sign::Key;

use serde_json::Value;
use std::io::{Cursor, Read, Write};
use zip::write::SimpleFileOptions;
use zip::{CompressionMethod, ZipArchive, ZipWriter};

const APK: &[u8] = include_bytes!("../../../../apps/android/template.apk");
const AAB: &[u8] = include_bytes!("../../../../apps/android/template.aab");
/// What the templates are: with other ones it is a new version of the app.
pub fn template() -> [&'static [u8]; 2] {
    [APK, AAB]
}

pub type Result<T> = std::result::Result<T, String>;

pub(crate) fn told(e: impl std::fmt::Display) -> String {
    e.to_string()
}

/// What makes an app the one of a station.
pub struct Look {
    /// What tells it from every other app in the world, such as `com.example.radio`. It can never change.
    pub id: String,
    pub name: String,
    pub version: i64,
    /// The number that Android compares.
    pub code: i64,
    pub icons: Icons,
    /// What the app reads when it opens: address, station, name, color, texts.
    pub about: Value,
}

impl Look {
    fn words(&self) -> Vec<(&'static str, String)> {
        vec![("app.openregia.PACKAGE", self.id.clone()), ("LABEL", self.name.clone()), ("VERSION", self.version.to_string())]
    }

    fn swap(&self, name: &str) -> Option<Vec<u8>> {
        Some(match name.rsplit('/').next()? {
            "icon_back.png" => self.icons.back.clone(),
            "icon_front.png" => self.icons.front.clone(),
            "icon.png" => self.icons.whole.clone(),
            "station.json" => self.about.to_string().into_bytes(),
            _ => return None,
        })
    }
}

/// Whether a text can tell an app from the others.
pub fn good_id(s: &str) -> bool {
    let part = |p: &str| p.starts_with(|c: char| c.is_ascii_lowercase()) && p.chars().all(|c| c.is_ascii_lowercase() || c.is_ascii_digit() || c == '_');
    s.len() <= 100 && s.split('.').count() >= 2 && s.split('.').all(part)
}

/// The one to start with, from the address of the station: `radio.example.com` and `demo` give `com.example.radio.demo`.
pub fn usual_id(host: &str, station: &str) -> String {
    let ours = host.is_empty() || !host.contains('.') || host.parse::<std::net::IpAddr>().is_ok() || host.contains(':');
    let host = if ours { "openregia.app" } else { host };
    let clean = |p: &str| {
        let p: String = p.to_lowercase().chars().map(|c| if c.is_ascii_alphanumeric() { c } else { '_' }).collect();
        if p.starts_with(|c: char| c.is_ascii_lowercase()) { p } else { format!("s{p}") }
    };
    host.rsplit('.').chain([station]).filter(|p| !p.is_empty()).map(clean).collect::<Vec<_>>().join(".")
}

fn files(template: &[u8]) -> Result<Vec<(String, Vec<u8>)>> {
    let mut z = ZipArchive::new(Cursor::new(template)).map_err(told)?;
    let mut out = vec![];
    for i in 0..z.len() {
        let mut f = z.by_index(i).map_err(told)?;
        let mut b = vec![];
        f.read_to_end(&mut b).map_err(told)?;
        out.push((f.name().map_err(told)?.into_owned(), b));
    }
    Ok(out)
}

fn pack(files: &[(String, Vec<u8>)]) -> Result<Vec<u8>> {
    let mut z = ZipWriter::new(Cursor::new(vec![]));
    for (name, b) in files {
        // Android wants to read the resources from the file as they are.
        let plain = name == "resources.arsc" || name.ends_with(".png");
        let how = if plain { CompressionMethod::Stored } else { CompressionMethod::Deflated };
        z.start_file(name, SimpleFileOptions::default().compression_method(how).with_alignment(4)).map_err(told)?;
        z.write_all(b).map_err(told)?;
    }
    Ok(z.finish().map_err(told)?.into_inner())
}

/// The app that a phone installs.
pub fn apk(look: &Look, key: &Key) -> Result<Vec<u8>> {
    let mut l = files(APK)?;
    for (name, b) in &mut l {
        match &**name {
            "AndroidManifest.xml" => *b = fill::manifest(b, &look.words(), look.code)?,
            "resources.arsc" => fill::resources(b, &look.id)?,
            n => *b = look.swap(n).unwrap_or_else(|| std::mem::take(b)),
        }
    }
    sign::apk(&pack(&l)?, key)
}

/// The same for Google Play, which makes the apps of every phone out of it.
pub fn aab(look: &Look, key: &Key) -> Result<Vec<u8>> {
    let mut l = files(AAB)?;
    for (name, b) in &mut l {
        match &**name {
            "base/manifest/AndroidManifest.xml" | "base/resources.pb" => *b = fill::message(b, &look.words(), look.code)?,
            n => *b = look.swap(n).unwrap_or_else(|| std::mem::take(b)),
        }
    }
    sign::aab(&mut l, key)?;
    pack(&l)
}

/// The project of the iPhone app, for who has a subscription with Apple.
pub fn ios(look: &Look) -> Result<Vec<u8>> {
    pack(&ios::project(look)?)
}

#[cfg(test)]
mod tests {
    use super::*;

    pub(crate) fn look() -> Look {
        let about = serde_json::json!({"address": "https://radio.example.com", "station": "demo", "name": "Radio Città", "color": "#101418", "texts": {}});
        Look { id: "com.example.radio.demo".into(), name: "Radio Città \"1\"".into(), version: 3, code: 531_204, icons: icons(&[], "#e4572e").unwrap(), about }
    }

    #[test]
    fn ids() {
        assert_eq!(usual_id("radio.example.com", "demo"), "com.example.radio.demo");
        assert_eq!(usual_id("192.168.1.5", "my-radio"), "app.openregia.my_radio");
        assert_eq!(usual_id("localhost", "80s"), "app.openregia.s80s");
        assert!(good_id("com.example.radio") && !good_id("radio") && !good_id("com.Example.x") && !good_id("com..x") && !good_id("com.1.x"));
    }

    /// Writes the two files where `apps/android/check.sh` looks at them with the tools of Android.
    #[test]
    fn filled_and_signed() {
        let key = Key::new("Radio Città").unwrap();
        let (a, b) = (apk(&look(), &key).unwrap(), aab(&look(), &key).unwrap());
        assert_eq!(a, apk(&look(), &Key::read(&key.private, &key.certificate).unwrap()).unwrap(), "the same key makes the same app");
        let names = |b: &[u8]| files(b).unwrap().into_iter().map(|f| f.0).collect::<Vec<_>>();
        assert_eq!(names(&a), names(APK));
        assert!(names(&b).iter().any(|n| n == "META-INF/STATION.RSA"));
        for (_, b) in files(&a).unwrap().iter().chain(&files(&b).unwrap()) {
            let wide: Vec<u8> = "PACKAGE".encode_utf16().flat_map(u16::to_le_bytes).collect();
            assert!(!b.windows(7).any(|w| w == b"PACKAGE") && !b.windows(14).any(|w| w == wide), "a word of the template is still there");
        }
        let p = ios::project(&look()).unwrap();
        for (n, b) in &p {
            let marks = ["@NAME@", "@ID@", "@CODE@", "@VERSION@", "@HTTP@", "@MICROPHONE@"];
            assert!(!marks.iter().any(|m| String::from_utf8_lossy(b).contains(m)), "{n}");
        }
        let text = |f: &str| String::from_utf8_lossy(&p.iter().find(|x| x.0 == f).unwrap().1).into_owned();
        assert!(text("App/Info.plist").contains("<string>Radio Città \"1\"</string>") && text("App/Info.plist").contains("<false/>\n\t</dict>"));
        assert!(text("Station.xcodeproj/project.pbxproj").contains("= \"com.example.radio.demo\";"));
        if let Ok(to) = std::env::var("APPS") {
            std::fs::write(format!("{to}/demo.apk"), a).unwrap();
            std::fs::write(format!("{to}/demo.aab"), b).unwrap();
            std::fs::write(format!("{to}/demo-iphone.zip"), ios(&look()).unwrap()).unwrap();
        }
    }
}
