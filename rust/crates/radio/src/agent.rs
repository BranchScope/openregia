//! Which program, on which computer: read from what players say of themselves. The names are the ones the statistics have always
//! had, so the rules are those of github.com/mileusna/useragent (MIT), with the players of the radios added.

use crate::text::clip;

#[derive(Clone, Debug, Default, PartialEq)]
pub struct Agent {
    pub client: String,
    pub os: String,
    pub device: &'static str,
}

const PLAYERS: [&str; 23] = [
    "VLC",
    "Winamp",
    "foobar2000",
    "iTunes",
    "AppleCoreMedia",
    "TuneIn",
    "RadioDroid",
    "ExoPlayer",
    "Lavf",
    "mpv",
    "MPlayer",
    "Kodi",
    "AIMP",
    "Clementine",
    "Audacious",
    "BASS",
    "GStreamer",
    "NSPlayer",
    "Squeezebox",
    "stagefright",
    "VSaudio",
    "curl",
    "Wget",
];

/// Reads a `User-Agent`.
/// The speakers and the televisions that say who they are. Many also call themselves a browser.
const ROOMS: [(&str, &str, &str); 9] = [
    ("crkey", "Chromecast", "tv"),
    ("google-cast", "Chromecast", "tv"),
    ("(apple tv", "Apple TV", "tv"),
    ("appletv", "Apple TV", "tv"),
    ("homepod", "HomePod", "speaker"),
    ("audioaccessory", "HomePod", "speaker"),
    ("alexa", "Alexa", "speaker"),
    ("sonos", "Sonos", "speaker"),
    ("roku", "Roku", "tv"),
];

pub fn agent(s: &str) -> Agent {
    if s.is_empty() {
        return Agent { device: "other", ..Default::default() };
    }
    let u = read(s);
    let device = match () {
        () if u.bot => "bot",
        () if u.mobile || u.tablet => "mobile",
        () if u.desktop => "desktop",
        () => "other",
    };
    let low = s.to_lowercase();
    // A program that searches the web was called Alexa too.
    if let Some((_, client, device)) = ROOMS.iter().find(|r| !u.bot && low.contains(r.0)) {
        let device = if low.contains("speaker") { "speaker" } else { device };
        return Agent { client: client.to_string(), os: u.os.into(), device };
    }
    let client = match PLAYERS.iter().find(|p| !s.contains("Mozilla/") && low.contains(&p.to_lowercase())) {
        Some(p) => p.to_string(),
        None => clip(&u.name, 60).into(),
    };
    Agent { client, os: u.os.into(), device }
}

#[derive(Default)]
struct Read {
    name: String,
    os: &'static str,
    mobile: bool,
    tablet: bool,
    desktop: bool,
    bot: bool,
}

#[derive(Default)]
struct Words {
    list: Vec<(String, String)>,
    url: bool,
}

const BOTH: [&str; 2] = ["Mobile", "Mobile Safari"];
/// Too common to be the name of a program.
const COMMON: [&str; 17] = [
    "Chrome",
    "Firefox",
    "Safari",
    "Version",
    "Mobile",
    "Mobile Safari",
    "Mozilla",
    "AppleWebKit",
    "Windows NT",
    "Windows Phone OS",
    "Android",
    "Macintosh",
    "Linux",
    "GSA",
    "CrOS",
    "Tablet",
    "OpenHarmony",
];

impl Words {
    fn get(&self, k: &str) -> &str {
        self.list.iter().find(|x| x.0 == k).map_or("", |x| &x.1)
    }

    fn has(&self, k: &str) -> bool {
        self.list.iter().any(|x| x.0 == k)
    }

    fn any(&self, l: &[&str]) -> bool {
        l.iter().any(|k| self.has(k))
    }

    fn best(&self, with_version: bool) -> String {
        let good = |x: &&(String, String)| !COMMON.contains(&&*x.0) && !x.0.starts_with(|c: char| c.is_ascii_digit());
        let mut found = self.list.iter().find(|x| good(x) && !x.1.is_empty());
        if found.is_none() && !with_version {
            found = self.list.iter().find(good);
        }
        found.map_or(String::new(), |x| x.0.clone())
    }

    /// After "Android" comes the name of the device: it must not look like the one of a program.
    fn drop_device(&mut self) {
        let Some(i) = self.list.iter().position(|x| x.0 == "Android") else { return };
        let Some(d) = self.list.get(i + 1).map(|x| x.0.clone()) else { return };
        let b = d.as_bytes();
        let known = [
            "Chrome",
            "Firefox",
            "Safari",
            "Opera Mini",
            "Presto",
            "Version",
            "Mobile",
            "Mobile Safari",
            "Mozilla",
            "AppleWebKit",
            "Windows NT",
            "Windows Phone OS",
            "Android",
            "Macintosh",
            "Linux",
            "CrOS",
        ];
        if b.len() == 2 || b.len() == 5 && b[2] == b'-' || known.contains(&&*d) {
            return;
        }
        if d.to_lowercase().contains("tablet") {
            self.list[i + 1].0 = "Tablet".into();
        } else {
            self.list.remove(i + 1);
        }
    }
}

fn read(s: &str) -> Read {
    let mut w = words(s);
    let mut u = Read::default();
    if w.has("Android") {
        u.os = "Android";
        u.tablet = s.to_lowercase().contains("tablet");
        w.drop_device();
    } else if w.has("iPhone") {
        (u.os, u.mobile) = ("iOS", true);
    } else if w.has("iPad") {
        (u.os, u.tablet) = ("iOS", true);
    } else if w.has("Windows NT") {
        (u.os, u.desktop) = ("Windows", true);
    } else if w.has("Windows Phone OS") {
        (u.os, u.mobile) = ("Windows Phone", true);
    } else if w.has("Macintosh") {
        (u.os, u.desktop) = ("macOS", true);
    } else if w.has("Linux") {
        (u.os, u.desktop) = ("Linux", true);
    } else if w.has("FreeBSD") {
        (u.os, u.desktop) = ("FreeBSD", true);
    } else if w.has("CrOS") {
        (u.os, u.desktop) = ("ChromeOS", true);
    } else if w.has("BlackBerry") {
        (u.os, u.mobile) = ("BlackBerry", true);
    } else if w.has("OpenHarmony") {
        (u.os, u.mobile) = ("Harmony", true);
    }
    let phone = w.any(&BOTH);
    let small = u.os == "Android" || u.os == "iOS";
    // What it is called in there, what we call it, and whether it is a program that nobody listens with.
    let named = [("OPR", "Opera"), ("OPT", "Opera Touch"), ("OPiOS", "Opera"), ("CriOS", "Chrome"), ("FxiOS", "Firefox")];
    let later = [
        ("EdgiOS", "Edge", false),
        ("Edge", "Edge", false),
        ("Edg", "Edge", false),
        ("EdgA", "Edge", false),
        ("bingbot", "Bingbot", false),
        ("YandexBot", "YandexBot", true),
        ("YandexAdNet", "YandexAdNet", true),
        ("SamsungBrowser", "Samsung Browser", false),
        ("HeadlessChrome", "Headless Chrome", true),
    ];
    if w.has("Googlebot") {
        (u.name, u.bot, u.mobile) = ("Googlebot".into(), true, phone);
    } else if w.any(&["GoogleProber", "GoogleProducer"]) {
        (u.name, u.bot) = (w.best(false), true);
    } else if w.has("Bytespider") {
        (u.name, u.bot, u.mobile) = ("Bytespider".into(), true, w.has("Mobile Safari"));
    } else if w.has("Applebot") {
        (u.name, u.bot, u.mobile, u.os) = ("Applebot".into(), true, phone, "");
    } else if !w.get("Opera Mini").is_empty() {
        (u.name, u.mobile) = ("Opera Mini".into(), true);
    } else if let Some((_, name)) = named.iter().find(|x| !w.get(x.0).is_empty()) {
        (u.name, u.mobile) = (name.to_string(), phone);
    } else if !w.get("Firefox").is_empty() {
        (u.name, u.mobile, u.tablet) = ("Firefox".into(), w.has("Mobile"), w.has("Tablet"));
    } else if !w.get("Vivaldi").is_empty() {
        u.name = "Vivaldi".into();
    } else if w.has("MSIE") {
        u.name = "Internet Explorer".into();
    } else if let Some((k, name, bot)) = later.iter().find(|x| !w.get(x.0).is_empty()) {
        (u.name, u.mobile, u.bot) = (name.to_string(), phone, *bot);
        if *k == "SamsungBrowser" {
            u.os = "Android";
        }
    } else if w.any(&["AdsBot-Google-Mobile", "Mediapartners-Google", "AdsBot-Google"]) {
        (u.name, u.bot, u.mobile) = ("Google Ads Bot".into(), true, small);
    } else if w.has("Yahoo Ad monitoring") {
        (u.name, u.bot, u.mobile) = ("Yahoo Ad monitoring".into(), true, small);
    } else if w.has("XiaoMi") {
        if w.get("XiaoMi").starts_with("MiuiBrowser") {
            (u.name, u.mobile) = ("Miui Browser".into(), true);
        }
    } else if w.any(&["FBAN", "FB_IAB"]) {
        u.name = "Facebook App".into();
    } else if w.list.iter().any(|x| x.0.starts_with("Instagram")) {
        u.name = "Instagram App".into();
    } else if w.has("BytedanceWebview") {
        u.name = "TikTok App".into();
    } else if !w.get("HuaweiBrowser").is_empty() {
        (u.name, u.mobile) = ("Huawei Browser".into(), phone);
    } else if w.has("BlackBerry") {
        u.name = "BlackBerry".into();
    } else if w.has("NetFront") {
        (u.name, u.mobile) = ("NetFront".into(), true);
    } else if w.has("Chrome") {
        u.name = if w.has("Safari") { w.best(true) } else { String::new() };
        if u.name.is_empty() {
            (u.name, u.mobile) = ("Chrome".into(), phone);
        }
    } else if w.has("Brave Chrome") {
        (u.name, u.mobile) = ("Chrome".into(), phone);
    } else if w.has("Safari") {
        (u.name, u.mobile) = ("Safari".into(), phone);
    } else if u.os == "Android" && !w.get("Version").is_empty() {
        (u.name, u.mobile) = ("Android browser".into(), true);
    } else {
        u.name = Some(w.best(false)).filter(|n| !n.is_empty()).unwrap_or_else(|| s.into());
        u.bot = u.name.to_lowercase().contains("bot");
        u.mobile |= phone;
    }
    if u.os == "Android" {
        u.mobile = true;
    }
    if u.tablet {
        u.mobile = false;
    }
    u.bot |= ["Twitterbot", "facebookexternalhit", "facebookcatalog"].contains(&&*u.name) || w.url;
    u
}

fn ignored(s: &str) -> bool {
    matches!(s, "KHTML, like Gecko" | "U" | "compatible" | "Mozilla" | "WOW64" | "en" | "en-us" | "en-gb" | "ru-ru" | "Browser")
}

/// "Windows NT 10.0" is a name and a version.
fn split(s: &str) -> (String, String) {
    if let Some((name, last)) = s.rsplit_once(' ') {
        match name {
            "Linux" | "Windows NT" | "Windows Phone OS" | "MSIE" | "Android" | "OpenHarmony" => return (name.into(), last.into()),
            "CrOS x86_64" | "CrOS aarch64" | "CrOS armv7l" => return ("CrOS".into(), name[5..].into()),
            _ => {}
        }
    }
    (s.into(), String::new())
}

fn words(s: &str) -> Words {
    let mut out = Words::default();
    let (mut name, mut value) = (Vec::new(), Vec::new());
    let (mut slash, mut url) = (false, false);
    let b = s.as_bytes();
    let text = |b: &[u8]| String::from_utf8_lossy(b).trim().to_string();
    macro_rules! add {
        () => {
            let word = text(&name);
            // The address of who made it stays there until the end, as in the library.
            if !name.is_empty() && !ignored(&word) && url {
                out.url = true;
            } else {
                if !name.is_empty() && !ignored(&word) {
                    out.list.push(if value.is_empty() { split(&word) } else { (word, text(&value)) });
                }
                name.clear();
                value.clear();
                (slash, url) = (false, false);
            }
        };
    }
    for (i, &c) in b.iter().enumerate() {
        let next = b.get(i + 1);
        match c {
            b')' | b';' | b'(' | b'[' | b']' => {
                add!();
            }
            b':' => {
                if name.ends_with(b"http") || name.ends_with(b"https") {
                    name.push(c);
                } else if next.is_some_and(|n| *n != b' ') {
                    name.push(b' ');
                }
            }
            b' ' if slash => {
                add!();
            }
            _ if slash => value.push(c),
            b'/' if !url => {
                if next == Some(&b'/') && (name.ends_with(b"http:") || name.ends_with(b"https:")) {
                    name.push(c);
                    url = true;
                } else if ignored(&String::from_utf8_lossy(&name)) {
                    name.clear();
                } else {
                    slash = true;
                }
            }
            _ => name.push(c),
        }
    }
    add!();
    let _ = (slash, url);
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn programs() {
        let a = |s: &str| {
            let a = agent(s);
            (a.client, a.os, a.device)
        };
        let is = |c: &str, o: &str, d| (c.to_string(), o.to_string(), d);
        assert_eq!(
            a("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36"),
            is("Chrome", "Windows", "desktop")
        );
        assert_eq!(
            a("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36 Edg/130.0"),
            is("Edge", "Windows", "desktop")
        );
        assert_eq!(
            a("Mozilla/5.0 (Linux; Android 14; SM-G991B) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Mobile Safari/537.36"),
            is("Chrome", "Android", "mobile")
        );
        assert_eq!(
            a("Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1"),
            is("Safari", "iOS", "mobile")
        );
        assert_eq!(
            a("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Safari/605.1.15"),
            is("Safari", "macOS", "desktop")
        );
        assert_eq!(a("Mozilla/5.0 (X11; Linux x86_64; rv:128.0) Gecko/20100101 Firefox/128.0"), is("Firefox", "Linux", "desktop"));
        assert_eq!(a("Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"), is("Googlebot", "", "bot"));
        assert_eq!(a("VLC/3.0.20 LibVLC/3.0.20"), is("VLC", "", "other"));
        assert_eq!(a("curl/8.5.0"), is("curl", "", "other"));
        assert_eq!(a("AppleCoreMedia/1.0.0.21F90 (iPhone; U; CPU OS 17_5_1 like Mac OS X; en_us)"), is("AppleCoreMedia", "iOS", "mobile"));
        assert_eq!(a("Dalvik/2.1.0 (Linux; U; Android 13; Pixel 7 Build/TQ3A)"), is("Dalvik", "Android", "mobile"));
        assert_eq!(a(""), is("", "", "other"));
        let cast = "Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36 CrKey/1.56.500000 DeviceType/AndroidTV";
        assert_eq!(a(cast), is("Chromecast", "Android", "tv"));
        for (s, client, device) in [
            ("AppleCoreMedia/1.0.0.21L227 (Apple TV; U; CPU OS 17_2 like Mac OS X; en_us)", "Apple TV", "tv"),
            ("AppleCoreMedia/1.0.0.21L227 (HomePod; U; CPU OS 17_2 like Mac OS X; it_it)", "HomePod", "speaker"),
            ("Alexa Lavf/58.29", "Alexa", "speaker"),
            ("Linux UPnP/1.0 Sonos/79.1", "Sonos", "speaker"),
        ] {
            let a = agent(s);
            assert_eq!((&*a.client, a.device), (client, device), "{s}");
        }
        assert_eq!(agent("ia_archiver (+http://www.alexa.com/site/help/webmasters; crawler@alexa.com)").device, "bot");
    }
}
