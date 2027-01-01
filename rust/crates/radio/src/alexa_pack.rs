//! What Amazon wants to publish a skill: who it is, and what people can say to it. The words are here and not among the texts of the
//! interface, because each language has rules of its own about them:
//! https://developer.amazon.com/docs/alexa/custom-skills/choose-the-invocation-name-for-a-custom-skill.html

use crate::engine::Engine;
use crate::{Result, clip, one_line, other, refuse, said};
use base::i18n;
use bytes::Bytes;
use data::{Alexa, Station};
use film::icon::icon;
use serde::Serialize;
use serde_json::{Map, Value, json};
use std::io::{Cursor, Write};
use zip::ZipWriter;
use zip::write::SimpleFileOptions;

/// The languages a skill can have.
pub const LANGUAGES: [&str; 8] = ["de", "en", "es", "fr", "it", "ja", "nl", "pt"];

/// The countries of each language that Alexa speaks.
pub(crate) fn countries(language: &str) -> &'static [&'static str] {
    match language {
        "de" => &["de-DE"],
        "en" => &["en-US", "en-GB", "en-AU", "en-CA", "en-IN"],
        "es" => &["es-ES", "es-MX", "es-US"],
        "fr" => &["fr-FR", "fr-CA"],
        "it" => &["it-IT"],
        "ja" => &["ja-JP"],
        "nl" => &["nl-NL"],
        "pt" => &["pt-BR"],
        _ => &[],
    }
}

/// The language closest to that of OpenRegia.
pub fn alexa_language(of: &str) -> &str {
    match of {
        l if LANGUAGES.contains(&l) => l,
        "nap" | "vec" => "it",
        l if l.starts_with("it") => "it",
        _ => "en",
    }
}

pub(crate) fn is_skill(id: &str) -> bool {
    id.strip_prefix("amzn1.ask.skill.").is_some_and(|s| s.len() == 36 && s.bytes().all(|b| b.is_ascii_hexdigit() || b == b'-'))
}

/// What people say once the skill is open, or in one breath together with its name.
struct Speech {
    play: &'static [&'static str],
    song: &'static [&'static str],
    /// For the page of the skill. {} is its name.
    examples: [&'static str; 3],
    /// Articles and prepositions: a name of two words can have none.
    small: &'static str,
    /// What opens a skill, and what Alexa answers to: no name can have them.
    never: &'static str,
}

fn speech(language: &str) -> Speech {
    match language {
        "it" => Speech {
            play: &["metti la radio", "fai partire la radio", "accendi la radio", "fammi sentire la radio", "fammi sentire la diretta"],
            song: &[
                "cosa c'è in onda",
                "che cosa c'è in onda",
                "che canzone è questa",
                "che canzone è",
                "come si chiama questa canzone",
                "chi canta",
                "cosa stai suonando",
                "chi c'è in onda",
            ],
            examples: ["Alexa, apri {}", "Alexa, chiedi a {} cosa c'è in onda", "Alexa, chiedi a {} che canzone è questa"],
            small: "il lo la i gli le uno una un l' un' a ad di da in con su per tra fra al allo alla ai agli alle del dello della dei degli delle dal dalla nel nella sul sulla mio mia tuo tua nostro nostra",
            never: "avvia lancia apri apriamo comincia inizia usa gioca accedi chiedi domanda riproduci alexa amazon echo computer applicazione app skill",
        },
        "de" => Speech {
            play: &["spiel das radio", "mach das radio an", "schalte das radio ein", "spiel den livestream"],
            song: &["was läuft gerade", "was gerade läuft", "welches lied ist das", "wie heißt dieses lied", "wer singt da", "wer singt"],
            examples: ["Alexa, öffne {}", "Alexa, frage {} was gerade läuft", "Alexa, frage {} wie heißt dieses lied"],
            small: "der die das dem den ein eine einen einem einer an auf für über in im am bei mit nach von vom zu zum zur aus",
            never: "öffne starte spiele spiel frage frag dass mit nach ob von und alexa amazon echo computer anwendung app skill",
        },
        "es" => Speech {
            play: &["pon la radio", "enciende la radio", "pon la emisora", "quiero escuchar la radio"],
            song: &["qué está sonando", "qué suena", "qué canción es esta", "cómo se llama esta canción", "quién canta", "quién está en el aire"],
            examples: ["Alexa, abre {}", "Alexa, pregunta a {} qué está sonando", "Alexa, pregunta a {} qué canción es esta"],
            small: "el la los las un una unos unas para a de del al en con por",
            never: "correr comenzar iniciar poner jugar usar abrir decir habilitar abre inicia usa pregunta lanza alexa amazon echo computadora ordenador aplicación app skill",
        },
        "fr" => Speech {
            play: &["mets la radio", "allume la radio", "lance la radio", "je veux écouter la radio", "mets le direct"],
            song: &[
                "ce qui passe à l'antenne",
                "qu'est-ce qui passe",
                "quelle est cette chanson",
                "comment s'appelle cette chanson",
                "qui chante",
                "qui est à l'antenne",
            ],
            examples: ["Alexa, ouvre {}", "Alexa, demande à {} ce qui passe à l'antenne", "Alexa, demande à {} quelle est cette chanson"],
            small: "le la les l' un une des du de d' pour sur avec à au aux en dans par",
            never: "démarre joue ouvre active lance commence utilise demande alexa amazon echo ordinateur appli application app skill",
        },
        "nl" => Speech {
            play: &["zet de radio aan", "speel de radio", "ik wil naar de radio luisteren"],
            song: &["wat er nu speelt", "wat speelt er nu", "welk nummer is dit", "welk nummer dit is", "hoe heet dit nummer", "wie zingt dit"],
            examples: ["Alexa, open {}", "Alexa, vraag {} wat er nu speelt", "Alexa, vraag {} welk nummer dit is"],
            small: "de het een van voor in op met aan bij naar uit door over",
            never: "open start vraag speel begin gebruik alexa amazon echo computer applicatie app skill",
        },
        "pt" => Speech {
            play: &["toca a rádio", "liga a rádio", "coloca a rádio", "quero ouvir a rádio"],
            song: &["o que está tocando", "que música é essa", "qual é o nome dessa música", "quem está cantando", "quem está no ar"],
            examples: ["Alexa, abrir {}", "Alexa, perguntar para {} o que está tocando", "Alexa, perguntar para {} que música é essa"],
            small: "o a os as um uma uns umas para por de do da dos das em no na com",
            never: "começar iniciar abrir perguntar abra inicie pergunte usar tocar alexa amazon echo computador aplicativo app skill",
        },
        "ja" => Speech {
            play: &["ラジオをかけて", "ラジオを流して", "ラジオを聞かせて", "放送を流して"],
            song: &["何が流れているか", "今何が流れている", "この曲は何", "この曲の名前を教えて", "誰が歌っている"],
            examples: ["アレクサ、{}を開いて", "アレクサ、{}で何が流れているか", "アレクサ、{}でこの曲の名前を教えて"],
            small: "",
            never: "アレクサ アマゾン エコー スキル アプリ コンピューター",
        },
        _ => Speech {
            play: &["play the radio", "play the station", "play the live stream", "turn on the radio", "start the radio"],
            song: &["what is playing", "what's playing", "what is on air", "what song is this", "what is this song", "who is singing", "who is this", "who is on air"],
            examples: ["Alexa, open {}", "Alexa, ask {} what is playing", "Alexa, ask {} what song is this"],
            small: "the a an for to of about up by at off with in on from",
            never: "run start play resume use launch ask open tell load begin enable to from in using with about for that by if and whether alexa amazon echo computer skill app",
        },
    }
}

/// Tells what is wrong with the name people would say to open the skill.
pub(crate) fn check_name(name: &str, language: &str) -> Result<()> {
    if !(2..=50).contains(&name.chars().count()) {
        refuse!("alexa_name_length");
    }
    let w = speech(language);
    let all: Vec<&str> = name.split_whitespace().collect();
    for x in &all {
        let mut letters: Vec<char> = x.chars().filter(|c| !matches!(c, '\'' | '’')).collect();
        if letters.len() == 2 && letters[1] == '.' {
            letters.pop(); // u. c. m.
        }
        for c in letters {
            match c {
                c if c.is_numeric() => refuse!("alexa_name_numbers"),
                'ー' => {}
                c if language == "ja" && !japanese(c) => refuse!("alexa_name_japanese"),
                c if !letter(c) => refuse!("alexa_name_letters"),
                _ => {}
            }
        }
    }
    let mut never = w.never.split(' ');
    if language == "ja" {
        // No spaces between the words.
        return never.find(|x| name.contains(x)).map_or(Ok(()), |x| Err(said!("alexa_name_forbidden", "word" = x)));
    }
    if let Some(x) = never.find(|x| all.contains(x)) {
        refuse!("alexa_name_forbidden", "word" = x);
    }
    if all.len() < 2 {
        refuse!("alexa_name_two_words");
    }
    if all.len() == 2 && w.small.split(' ').any(|x| all.contains(&x)) {
        refuse!("alexa_name_two_real_words");
    }
    Ok(())
}

fn letter(c: char) -> bool {
    c.is_alphabetic() || unicode_normalization::char::is_combining_mark(c)
}

fn japanese(c: char) -> bool {
    matches!(c, '\u{3005}' | '\u{3007}' | '\u{3041}'..='\u{3096}' | '\u{309d}'..='\u{309f}' | '\u{30a1}'..='\u{30fa}' | '\u{30fd}'..='\u{30ff}'
        | '\u{31f0}'..='\u{31ff}' | '\u{3400}'..='\u{4dbf}' | '\u{4e00}'..='\u{9fff}' | '\u{f900}'..='\u{faff}' | '\u{ff66}'..='\u{ff9d}' | '\u{20000}'..='\u{3ffff}')
}

/// Proposes a name from that of the station, or nothing when it takes a person: "Radio 105" has to be written as it is said.
pub fn alexa_guess(station: &str, language: &str) -> String {
    let plain: String = station.replace('’', "'").chars().map(|c| if letter(c) || c.is_numeric() || c == '\'' { c } else { ' ' }).collect();
    let mut s = plain.to_lowercase().split_whitespace().collect::<Vec<_>>().join(" ");
    if language != "ja" && !s.is_empty() && !s.contains(' ') {
        s = format!("radio {s}");
    }
    if check_name(&s, language).is_err() { String::new() } else { s }
}

/// What Alexa has to understand, in one language.
fn model(name: &str, language: &str) -> Value {
    let w = speech(language);
    let mut l = vec![json!({"name": "PlayRadioIntent", "slots": [], "samples": w.play}), json!({"name": "WhatsPlayingIntent", "slots": [], "samples": w.song})];
    for x in [
        "Pause",
        "Resume",
        "Stop",
        "Cancel",
        "Help",
        "Fallback",
        "NavigateHome",
        "Next",
        "Previous",
        "Repeat",
        "StartOver",
        "ShuffleOn",
        "ShuffleOff",
        "LoopOn",
        "LoopOff",
    ] {
        l.push(json!({"name": format!("AMAZON.{x}Intent"), "samples": []}));
    }
    json!({"interactionModel": {"languageModel": {"invocationName": name, "intents": l, "types": []}}})
}

/// What the form of Amazon asks, for whoever fills it in by hand.
#[derive(Serialize)]
pub struct AlexaTexts {
    pub locales: &'static [&'static str],
    pub name: String,
    pub summary: String,
    pub about: String,
    pub examples: Vec<String>,
    pub keywords: Vec<String>,
    pub testing: String,
}

/// Changes when the pictures do: Amazon keeps the old ones as long as the address stays the same.
pub(crate) fn look(st: &Station) -> String {
    let all = [&st.name, &st.branding.accent, &st.branding.logo].into_iter().flat_map(|s| s.bytes());
    format!("{:x}", all.fold(0x811c_9dc5u32, |h, b| (h ^ b as u32).wrapping_mul(0x0100_0193)))
}

impl Engine {
    pub fn alexa_texts(&self, x: &Alexa) -> AlexaTexts {
        let (st, l) = (self.st(), &*x.locale);
        let name = [("station", st.name.clone())];
        let mut about = i18n::t(l, "alexa_about", &name);
        let own = st.description.trim();
        if !own.is_empty() {
            about = format!("{}\n\n{about}", clip(own, 3000));
        }
        let mut keywords: Vec<String> = ["radio", "live", "music"].map(Into::into).into();
        let genre = one_line(&st.genre).to_lowercase();
        if !genre.is_empty() && genre.len() < 30 && !keywords.contains(&genre) {
            keywords.push(genre);
        }
        AlexaTexts {
            locales: countries(l),
            name: clip(&one_line(&st.name), 50).into(),
            summary: clip(&i18n::t(l, "alexa_summary", &name), 160).into(),
            about,
            examples: speech(l).examples.map(|s| s.replace("{}", &x.name)).into(),
            keywords,
            testing: i18n::t("en", "alexa_testing", &[("name", x.name.clone())]),
        }
    }

    /// The skill in the form that Amazon wants, as a zip.
    pub async fn alexa_package(&self) -> Result<Vec<u8>> {
        let x = self.st().alexa.clone();
        if x.name.is_empty() || countries(&x.locale).is_empty() {
            refuse!("alexa_first_the_name");
        }
        let at = self.alexa_url();
        if !crate::alexa_can_open(&at) {
            refuse!("alexa_needs_a_domain_with_https");
        }
        let t = self.alexa_texts(&x);
        let page = json!({"name": t.name, "summary": t.summary, "description": t.about, "examplePhrases": t.examples, "keywords": t.keywords,
            "smallIconUri": "file://assets/images/icon-108.png", "largeIconUri": "file://assets/images/icon-512.png"});
        let locales: Map<String, Value> = t.locales.iter().map(|l| (l.to_string(), page.clone())).collect();
        // What the skill does with the data of people is for its owner to declare, not for us.
        let skill = json!({"manifest": {
            "manifestVersion": "1.0",
            "apis": {"custom": {"endpoint": {"uri": at, "sslCertificateType": "Trusted"}, "interfaces": [{"type": "AUDIO_PLAYER"}]}},
            "publishingInformation": {"category": "STREAMING_SERVICE", "distributionMode": "PUBLIC", "isAvailableWorldwide": true,
                "testingInstructions": t.testing, "locales": locales}}});
        let tools = json!({"askcliResourcesVersion": "2020-03-31", "profiles": {"default": {"skillMetadata": {"src": "./skill-package"}}}});
        let mut files =
            vec![("ask-resources.json".to_string(), serde_json::to_vec_pretty(&tools)?), ("skill-package/skill.json".into(), serde_json::to_vec_pretty(&skill)?)];
        let words = serde_json::to_vec_pretty(&model(&x.name, &x.locale))?;
        files.extend(t.locales.iter().map(|l| (format!("skill-package/interactionModels/custom/{l}.json"), words.clone())));
        for n in [108, 512] {
            files.push((format!("skill-package/assets/images/icon-{n}.png"), self.icon(n, n).await?));
        }
        let mut z = ZipWriter::new(Cursor::new(vec![]));
        for (name, b) in files {
            z.start_file(name, SimpleFileOptions::default()).map_err(other)?;
            z.write_all(&b)?;
        }
        Ok(z.finish().map_err(other)?.into_inner())
    }

    async fn icon(&self, w: i32, h: i32) -> Result<Vec<u8>> {
        let st = self.st();
        let logo = (!st.branding.logo.is_empty()).then(|| self.app.brand_path(&st, "logo"));
        let draw = move || {
            let mut b = Cursor::new(vec![]);
            let logo = logo.and_then(|p| film::open(&p));
            icon(&st.name, film::color(&st.branding.accent), logo.as_deref(), w, h).write_to(&mut b, image::ImageFormat::Png).map_err(other)?;
            Ok(b.into_inner())
        };
        tokio::task::spawn_blocking(draw).await.map_err(other)?
    }

    /// What the devices with a screen show. Each one is drawn once.
    pub async fn alexa_picture(&self, name: &str) -> Result<Option<Bytes>> {
        let (w, h) = match name {
            "icon.png" => (512, 512),
            "background.png" => (1024, 640),
            _ => return Ok(None),
        };
        let key = format!("{} {name} {}", self.id, look(&self.st()));
        let mut pics = self.app.alexa.pics.lock().await;
        if let Some(b) = pics.get(&key) {
            return Ok(Some(b.clone()));
        }
        let b = Bytes::from(self.icon(w, h).await?);
        if pics.len() > 20 {
            pics.clear();
        }
        pics.insert(key, b.clone());
        Ok(Some(b))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    const NAMES: &[(&str, &str, bool)] = &[
        ("radio example", "it", true),
        ("radio città futura", "it", true),
        ("la radio", "it", false),
        ("la radio di bari", "it", true),
        ("radio", "it", false),
        ("radio 105", "it", false),
        ("apri radio example", "it", false),
        ("alexa radio", "it", false),
        ("radio skill", "en", false),
        ("the station", "en", false),
        ("joe's radio", "en", true),
        ("u. c. m. radio", "en", true),
        ("rock and roll", "en", false),
        ("radio @home", "en", false),
        ("play music now", "en", false),
        ("radio münchen", "de", true),
        ("der sender", "de", false),
        ("ラジオ 東京", "ja", true),
        ("radio tokyo", "ja", false),
        ("アレクサラジオ", "ja", false),
        ("radio radio radio radio radio radio radio radio radio radio", "en", false),
        ("", "en", false),
        ("радио волна", "en", true),
    ];

    #[test]
    fn names_that_amazon_takes() {
        for (name, l, good) in NAMES {
            assert_eq!(check_name(name, l).is_ok(), *good, "{name:?} in {l}");
        }
        for (station, name) in [
            ("Radio Example", "radio example"),
            ("RADIO  Città-Futura!", "radio città futura"),
            ("Kiss", "radio kiss"),
            ("Radio 105", ""),
            ("Joe’s Radio", "joe's radio"),
            ("", ""),
        ] {
            assert_eq!(alexa_guess(station, "it"), name);
        }
    }

    /// Letters only, and the same sentence never means two things.
    #[test]
    fn what_people_can_say() {
        for l in LANGUAGES {
            let w = speech(l);
            let all: Vec<&str> = w.play.iter().chain(w.song).copied().collect();
            assert!(w.play.len() >= 3 && w.song.len() >= 3 && !countries(l).is_empty(), "{l}");
            for (i, s) in all.iter().enumerate() {
                assert!(!all[..i].contains(s), "{l}: {s} twice");
                assert!(s.chars().all(|c| letter(c) || " '-ー".contains(c)) && *s == s.to_lowercase(), "{l}: {s}");
            }
            // They have to end with one of the sentences.
            assert!(w.examples[1..].iter().all(|x| all.iter().any(|s| x.ends_with(s))), "{l}");
            let m = model("radio example", l).to_string();
            assert!(["Pause", "Resume", "Stop", "Cancel", "Help"].iter().all(|n| m.contains(&format!("AMAZON.{n}Intent"))));
        }
    }
}
