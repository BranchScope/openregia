//! The project of the iPhone app, with the name, the icon and the address of the station. Apple wants an app to be built with its own
//! tools and signed by who has a subscription: this is everything that comes before.

use crate::{Look, Result};

macro_rules! files {
    ($($f:literal)*) => { [$(($f, include_str!(concat!("../../../../apps/ios/", $f)))),*] };
}

const FILES: [(&str, &str); 11] = files! {
    "README.md" "Station.xcodeproj/project.pbxproj" ".github/workflows/build.yml" "App/Info.plist" "App/Main.swift" "App/Station.swift" "App/Page.swift"
    "App/Radio.swift" "App/Car.swift" "App/Assets.xcassets/Contents.json" "App/Assets.xcassets/AppIcon.appiconset/Contents.json"
};
/// Why the app asks for the microphone.
const MICROPHONE: &str = "the_app_uses_the_microphone_for_voice_messages";

fn in_xml(s: &str) -> String {
    s.replace('&', "&amp;").replace('<', "&lt;").replace('>', "&gt;")
}

pub fn project(look: &Look) -> Result<Vec<(String, Vec<u8>)>> {
    let texts = look.about["texts"].as_object();
    let why = |l: &str| texts.and_then(|t| t.get(l)).and_then(|t| t[MICROPHONE].as_str()).unwrap_or("To record the voice messages you send to the studio.");
    let fill = |name: &str, s: &str| {
        let mark = |k: &str, v: &str| if name.ends_with(".plist") { (format!("@{k}@"), in_xml(v)) } else { (format!("@{k}@"), v.to_string()) };
        let http = look.about["address"].as_str().is_some_and(|a| a.starts_with("http:"));
        let all = [
            mark("NAME", &look.name),
            mark("ID", &look.id.replace('_', "-")), // the only sign that Apple does not take
            mark("VERSION", &look.version.to_string()),
            mark("CODE", &look.code.to_string()),
            mark("MICROPHONE", why("en")),
            mark("HTTP", if http { "true" } else { "false" }),
        ];
        all.iter().fold(s.to_string(), |s, (k, v)| s.replace(k, v))
    };
    let mut l: Vec<_> = FILES.iter().map(|(n, s)| (n.to_string(), fill(n, s).into_bytes())).collect();
    l.push(("App/station.json".into(), look.about.to_string().into_bytes()));
    l.push(("App/Assets.xcassets/AppIcon.appiconset/icon.png".into(), look.icons.big.clone()));
    for lang in texts.into_iter().flat_map(|t| t.keys()) {
        let s = why(lang).replace('\\', "\\\\").replace('"', "\\\"");
        l.push((format!("App/{lang}.lproj/InfoPlist.strings"), format!("NSMicrophoneUsageDescription = \"{s}\";\n").into_bytes()));
    }
    Ok(l)
}
