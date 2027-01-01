//! Translates the texts the server shows to people.
//!
//! The code names each text with an id, and the texts live in `locales/<language>.json` at the root of the repository, shared
//! with the interface. Values are given by name, so every language can put them where it needs them:
//!
//! ```text
//! "the_playlist_name_has_n_tracks": "The playlist “{name}” has {n} tracks"
//! err!("the_playlist_name_has_n_tracks", "name" => p.name, "n" => n)
//! ```
//!
//! A text without a translation is shown in the fallback language of the file, then in English.

use regex::Regex;
use serde_json::Value;
use std::collections::HashMap;
use std::fmt::{self, Display};
use std::path::Path;
use std::sync::{Arc, LazyLock, RwLock};

/// Holds the language chosen in the interface, so that downloads and server-rendered pages follow it too.
pub const COOKIE: &str = "openregia-lang";
const MARK: &str = "i18n:";
const CLOCK: &str = "@clock";

struct Language {
    texts: HashMap<String, String>, // id → text
    fallback: String,
}

#[derive(Default)]
struct Texts {
    langs: HashMap<String, Language>,
    codes: Vec<String>,
    legacy: HashMap<String, String>, // English text → id: until version 1.1 the database kept the text
}

static TEXTS: LazyLock<RwLock<Arc<Texts>>> = LazyLock::new(|| RwLock::new(Arc::new(Texts { codes: vec!["en".into()], ..Default::default() })));
static HOLE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"\{(\w+)\}").unwrap());

fn texts() -> Arc<Texts> {
    TEXTS.read().unwrap().clone()
}

/// Reads the language files. A broken file is skipped.
pub fn load(dir: &Path) {
    let mut t = Texts { codes: vec!["en".into()], ..Default::default() };
    let mut files: Vec<_> = std::fs::read_dir(dir).into_iter().flatten().flatten().map(|e| e.path()).filter(|p| p.extension().is_some_and(|x| x == "json")).collect();
    files.sort();
    for f in files {
        let code = f.file_stem().unwrap_or_default().to_string_lossy().into_owned();
        let sections = std::fs::read(&f).map_err(|e| e.to_string()).and_then(|b| serde_json::from_slice::<serde_json::Map<String, Value>>(&b).map_err(|e| e.to_string()));
        let sections = match sections {
            Ok(s) => s,
            Err(e) => {
                tracing::warn!(file = %f.display(), err = e, "language file not readable");
                continue;
            }
        };
        let mut l = Language { texts: HashMap::new(), fallback: "en".into() };
        for (name, section) in sections {
            match section {
                Value::String(s) if name == "_fallback" => l.fallback = s,
                Value::Object(o) if !name.starts_with('_') => {
                    for (id, v) in o {
                        if let Value::String(s) = v // plural forms are only used by the interface
                            && !s.is_empty()
                        {
                            l.texts.insert(id, s);
                        }
                    }
                }
                _ => {}
            }
        }
        if !t.codes.contains(&code) {
            t.codes.push(code.clone());
        }
        t.langs.insert(code, l);
    }
    if let Some(en) = t.langs.get("en") {
        t.legacy = en.texts.iter().map(|(id, s)| (s.clone(), id.clone())).collect();
    }
    *TEXTS.write().unwrap() = Arc::new(t);
}

impl Texts {
    /// Looks for a text in a language and then in its fallbacks.
    fn find(&self, lang: &str, id: &str) -> Option<&str> {
        let mut lang = lang;
        for _ in 0..4 {
            let Some(l) = self.langs.get(lang) else { break };
            if let Some(s) = l.texts.get(id) {
                return Some(s);
            }
            if lang == "en" {
                break;
            }
            lang = &l.fallback;
        }
        self.langs.get("en")?.texts.get(id).map(String::as_str)
    }
}

/// The codes of the languages that are there.
pub fn codes() -> Vec<String> {
    texts().codes.clone()
}

/// The available language closest to the requested one.
pub fn matching(want: &str) -> Option<String> {
    let t = texts();
    let want = want.trim().split(';').next().unwrap_or_default();
    let known = |c: &str| t.codes.iter().any(|x| x == c).then(|| c.to_string());
    known(want).or_else(|| want.split_once('-').and_then(|(base, _)| known(base)))
}

/// The language of a request: explicit choice first, then the browser's.
pub fn choose(header: &str, query: &str, cookie: &str, accept: &str) -> String {
    [header, query, cookie].into_iter().find_map(matching).or_else(|| accept.split(',').find_map(matching)).unwrap_or_else(|| "en".into())
}

/// A text in a language.
pub fn t(lang: &str, id: &str, args: &[(&str, String)]) -> String {
    let all = texts();
    let s = all.find(lang, id).unwrap_or(id);
    if args.is_empty() {
        return s.to_string();
    }
    HOLE.replace_all(s, |c: &regex::Captures| args.iter().find(|(n, _)| *n == &c[1]).map(|(_, v)| show(lang, v)).unwrap_or_else(|| c[0].to_string())).into_owned()
}

// ---------------------------------------------------------------- errors

/// An error written for people. The values may be notes, translated with it.
#[derive(Clone, Debug, PartialEq)]
pub struct Message {
    pub id: String,
    pub args: Vec<(&'static str, String)>,
}

/// Builds an error for people: `err("the_name_is_taken", &[("name", name)])`.
pub fn err(id: &str, args: &[(&'static str, &dyn Display)]) -> Message {
    Message { id: id.to_string(), args: args.iter().map(|(n, v)| (*n, v.to_string())).collect() }
}

impl Message {
    pub fn say(&self, lang: &str) -> String {
        let args: Vec<_> = self.args.iter().map(|(n, v)| (*n, v.clone())).collect();
        t(lang, &self.id, &args)
    }

    /// A string that can be stored and translated when read.
    pub fn pack(&self) -> String {
        let args: Vec<(&'static str, &dyn Display)> = self.args.iter().map(|(n, v)| (*n, v as &dyn Display)).collect();
        note(&self.id, &args)
    }
}

impl Display for Message {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        f.write_str(&self.say("en"))
    }
}

impl std::error::Error for Message {}

// ---------------------------------------------------------------- texts kept in the database

/// Packs the id of a text and its values into a string that can be stored and translated when read.
pub fn note(id: &str, args: &[(&'static str, &dyn Display)]) -> String {
    if args.is_empty() && id.starts_with(MARK) {
        return id.to_string();
    }
    let mut list = vec![id.to_string()];
    for (n, v) in args {
        list.push(n.to_string());
        list.push(v.to_string());
    }
    format!("{MARK}{}", serde_json::to_string(&list).unwrap_or_default())
}

/// Writes a time of day (HH:MM) the way each language does: 2:30 PM or 14:30.
pub fn clock(hhmm: &str) -> String {
    format!("{MARK}[\"{CLOCK}\",\"{hhmm}\"]")
}

/// Translates a string written by `note`. Any other string is returned as it is.
pub fn show(lang: &str, s: &str) -> String {
    let Some(raw) = s.strip_prefix(MARK) else { return s.to_string() };
    let list: Vec<String> = match serde_json::from_str(raw) {
        Ok(l) => l,
        Err(_) => return s.to_string(),
    };
    let Some((id, rest)) = list.split_first() else { return s.to_string() };
    if id == CLOCK && rest.len() == 1 {
        return time_of_day(lang, &rest[0]);
    }
    let all = texts();
    if all.find("en", id).is_none()
        && let Some(known) = all.legacy.get(id)
    {
        // written by version 1.1: values in the order of the English text
        let args: Vec<_> = HOLE.captures_iter(id).zip(rest).map(|(c, v)| (c.get(1).unwrap().as_str(), v.clone())).collect();
        return t(lang, known, &args);
    }
    let args: Vec<_> = rest.chunks_exact(2).map(|p| (p[0].as_str(), p[1].clone())).collect();
    t(lang, id, &args)
}

fn time_of_day(lang: &str, hhmm: &str) -> String {
    let Some((h, m)) = hhmm.split_once(':').and_then(|(h, m)| Some((h.parse::<u32>().ok()?, m))) else { return hhmm.to_string() };
    if lang != "en" {
        return format!("{h:02}:{m}");
    }
    format!("{}:{m} {}", if h % 12 == 0 { 12 } else { h % 12 }, if h < 12 { "AM" } else { "PM" })
}

/// Translates the strings written by `note` inside an encoded JSON document.
pub fn json(lang: &str, doc: Vec<u8>) -> Vec<u8> {
    const START: &[u8] = b"\"i18n:[";
    let find = |from: usize| doc[from..].windows(START.len()).position(|w| w == START).map(|i| from + i);
    let Some(mut i) = find(0) else { return doc };
    let mut out = Vec::with_capacity(doc.len() + 256);
    let mut done = 0;
    loop {
        let mut end = i + 1;
        while end < doc.len() && doc[end] != b'"' {
            end += if doc[end] == b'\\' { 2 } else { 1 };
        }
        let Some(s) = doc.get(i..=end).and_then(|b| serde_json::from_slice::<String>(b).ok()) else { break };
        out.extend_from_slice(&doc[done..i]);
        out.extend(serde_json::to_vec(&show(lang, &s)).unwrap_or_default());
        done = end + 1;
        match find(done) {
            Some(next) => i = next,
            None => break,
        }
    }
    out.extend_from_slice(&doc[done..]);
    out
}

/// Tells whether a language writes 1,5 instead of 1.5.
pub fn decimal_comma(lang: &str) -> bool {
    !matches!(lang.split('-').next().unwrap_or_default(), "en" | "zh" | "ja" | "ko" | "hi" | "th" | "he")
}

#[cfg(test)]
mod tests {
    use super::*;

    // One test only: the texts are the same for the whole process.
    #[test]
    fn translate() {
        let dir = std::env::temp_dir().join(format!("i18n-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        for (name, text) in [
            (
                "en.json",
                r#"{"_name": "English", "a": {"hello": "Hello", "a_before_b": "{a} before {b}", "empty": "Empty", "because_why": "Because {why}", "until_time": "Until {time}"}, "b": {"n_tracks": {"one": "{n} track", "other": "{n} tracks"}}}"#,
            ),
            ("xx.json", r#"{"_name": "X", "a": {"hello": "Ahoy", "a_before_b": "{b} after {a}", "empty": "", "because_why": "Coz {why}"}}"#),
            ("zz.json", r#"{"_name": "Z", "_fallback": "xx", "a": {"a_before_b": "{a}, {b}"}}"#),
            ("it.json", r#"{"_name": "I"}"#),
            ("pt-BR.json", r#"{"_name": "P"}"#),
            ("yy.json", "broken"),
        ] {
            std::fs::write(dir.join(name), text).unwrap();
        }
        load(&dir);
        std::fs::remove_dir_all(&dir).unwrap();
        let a = |list: &[(&'static str, &str)]| list.iter().map(|(n, v)| (*n, v.to_string())).collect::<Vec<_>>();
        for (got, want) in [
            (t("xx", "hello", &[]), "Ahoy"),
            (t("en", "hello", &[]), "Hello"),
            (t("xx", "empty", &[]), "Empty"),
            (t("zz", "hello", &[]), "Ahoy"),
            (t("zz", "empty", &[]), "Empty"),
            (t("??", "hello", &[]), "Hello"),
            (t("xx", "unknown", &a(&[("x", "5")])), "unknown"),
            (t("xx", "a_before_b", &a(&[("a", "1"), ("b", "{a}")])), "{a} after 1"),
            (show("xx", &note("because_why", &[("why", &note("hello", &[]))])), "Coz Ahoy"),
            (show("en", &note("because_why", &[("why", &7)])), "Because 7"),
            (show("xx", "written by someone"), "written by someone"),
            (show("xx", r#"i18n:["Because {why}","rain"]"#), "Coz rain"), // stored by version 1.1
            (show("xx", r#"i18n:["{a} before {b}","1","2"]"#), "2 after 1"),
            (err("until_time", &[("time", &clock("14:05"))]).to_string(), "Until 2:05 PM"),
            (show("en", &clock("14:05")), "2:05 PM"),
            (show("it", &clock("14:05")), "14:05"),
        ] {
            assert_eq!(got, want);
        }
        let doc = serde_json::to_vec(&serde_json::json!([note("because_why", &[("why", &"\"5\"")]), {"b": note("hello", &[])}, "plain", 1])).unwrap();
        assert_eq!(String::from_utf8(json("xx", doc)).unwrap(), r#"["Coz \"5\"",{"b":"Ahoy"},"plain",1]"#);
        for (header, query, cookie, accept, want) in [
            ("", "", "", "", "en"),
            ("", "", "", "de-DE,de;q=0.9,it;q=0.5", "it"),
            ("", "", "en", "it", "en"),
            ("it", "", "en", "en", "it"),
            ("", "it", "en", "en", "it"),
            ("", "", "", "pt-BR", "pt-BR"),
            ("", "", "../../etc", "it-IT", "it"),
        ] {
            assert_eq!(choose(header, query, cookie, accept), want);
        }
    }
}
