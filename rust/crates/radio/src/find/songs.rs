//! Songs found outside: which of them is the one that was wanted.

use regex::Regex;
use serde::{Deserialize, Deserializer, Serialize};
use serde_json::Value;
use std::sync::LazyLock;
use unicode_normalization::UnicodeNormalization;
use unicode_normalization::char::is_combining_mark;

/// A track somewhere outside.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Song {
    pub id: String,
    pub title: String,
    #[serde(deserialize_with = "or_none")]
    pub artists: Vec<String>,
    pub album: String,
    /// 0 when it is not known.
    pub seconds: f64,
    pub cover: String,
    pub explicit: bool,
    /// Of the file, when it is known before taking it: FLAC, MP3.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub kind: String,
    #[serde(skip_serializing_if = "none")]
    pub kbps: i64,
    /// The page that tells what may be done with it.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub license: String,
}

fn none(n: &i64) -> bool {
    *n == 0
}

fn or_none<'a, D: Deserializer<'a>>(d: D) -> Result<Vec<String>, D::Error> {
    Ok(Option::deserialize(d)?.unwrap_or_default())
}

/// What a link holds: a playlist, an album or a track alone.
#[derive(Clone, Debug, Default, Serialize)]
pub struct List {
    /// playlist, album, track
    pub kind: String,
    pub name: String,
    pub cover: String,
    pub songs: Vec<Song>,
    /// The page shows only the first ones.
    pub cut: bool,
}

/// How sure `best` must be to go on without asking anybody.
pub const ENOUGH: f64 = 0.75;

/// Which of the songs found is the wanted one, and how sure it is, from 0 to 1.
pub fn best(want: &Song, found: &[Song]) -> Option<(usize, f64)> {
    let mut best: Option<(usize, f64)> = None;
    for (i, s) in found.iter().enumerate() {
        let x = alike(want, s);
        if x > best.map_or(0.0, |b| b.1) {
            best = Some((i, x));
        }
    }
    best
}

/// Compares the words of the title, the artists and the length. A cover, a live or a sped-up version has the same title: the artist and
/// the length tell them apart.
pub fn alike(a: &Song, b: &Song) -> f64 {
    let title = shared(&words(plain(&a.title)), &words(plain(&b.title)));
    let pairs = a.artists.iter().flat_map(|x| b.artists.iter().map(move |y| shared(&words(x), &words(y))));
    let who = pairs.fold(0.0, f64::max);
    let long = if a.seconds > 0.0 && b.seconds > 0.0 {
        (1.0 - ((a.seconds - b.seconds).abs() - 2.0).max(0.0) / 18.0).max(0.0)
    } else {
        0.6 // nobody says how long it is
    };
    const VERSIONS: [&str; 11] = ["live", "remix", "karaoke", "instrumental", "acoustic", "slowed", "sped", "nightcore", "cover", "demo", "8d"];
    let (one, two) = (words(&a.title), words(&b.title));
    let has = |l: &[String], v: &str| l.iter().any(|w| w == v);
    let others = VERSIONS.iter().filter(|v| has(&one, v) != has(&two, v)).count(); // one of them is another version
    title * (0.4 + 0.35 * who + 0.25 * long) * 0.7f64.powi(others as i32)
}

/// A title without what comes after it: "(feat. somebody)", "- Remastered 2011", "[Official Video]".
pub fn plain(title: &str) -> &str {
    static TAIL: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"(?i) (\(|\[|- |feat\.? |ft\. ).*$").unwrap());
    let end = TAIL.find(title).map(|m| m.start()).filter(|n| *n > 0).unwrap_or(title.len());
    title[..end].trim()
}

/// The words of a text, without accents and signs.
fn words(s: &str) -> Vec<String> {
    let mut out = String::new();
    for c in s.to_lowercase().nfd() {
        match c {
            c if c.is_alphanumeric() => out.push(c),
            c if is_combining_mark(c) || matches!(c, '\'' | '’') => {}
            _ => out.push(' '),
        }
    }
    out.split_whitespace().map(String::from).collect()
}

/// How many words two texts have in common, from 0 to 1.
fn shared(a: &[String], b: &[String]) -> f64 {
    if a.is_empty() || b.is_empty() {
        return 0.0;
    }
    let (mut rest, mut both) = (b.to_vec(), 0);
    for x in a {
        if let Some(i) = rest.iter().position(|y| y == x) {
            rest.swap_remove(i);
            both += 1;
        }
    }
    2.0 * both as f64 / (a.len() + b.len()) as f64
}

// ---------------------------------------------------------------- answers

/// A piece of an answer. It never fails: what is not there is empty.
pub trait Node {
    fn at(&self, path: &[&str]) -> &Value;
    fn list(&self) -> &[Value];
    fn text(&self) -> &str;
    fn num(&self) -> f64;
    /// Every piece with that name, however deep it is.
    fn all<'a>(&'a self, name: &str) -> Vec<&'a Value>;
}

impl Node for Value {
    fn at(&self, path: &[&str]) -> &Value {
        path.iter().fold(self, |v, k| v.get(k).unwrap_or(&Value::Null))
    }
    fn list(&self) -> &[Value] {
        self.as_array().map_or(&[], |l| l)
    }
    fn text(&self) -> &str {
        self.as_str().unwrap_or_default()
    }
    fn num(&self) -> f64 {
        self.as_f64().unwrap_or_default()
    }
    fn all<'a>(&'a self, name: &str) -> Vec<&'a Value> {
        match self {
            Value::Array(l) => l.iter().flat_map(|v| v.all(name)).collect(),
            Value::Object(m) => match m.get(name) {
                Some(v) => vec![v],
                None => m.values().flat_map(|v| v.all(name)).collect(),
            },
            _ => vec![],
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_right_one() {
        let song = |title: &str, artists: &[&str], seconds: f64| Song {
            title: title.into(),
            artists: artists.iter().map(|s| s.to_string()).collect(),
            seconds,
            ..Default::default()
        };
        let want = song("Così sia (feat. The Quays) - Remastered 2011", &["Lina Rossi"], 221.0);
        let found = [
            song("Cosi sia (Live)", &["Lina Rossi"], 260.0),
            song("Così sia", &["Karaoke Kings"], 221.0),
            song("Così Sia", &["Lina Rossi", "The Quays"], 222.0),
            song("Another song", &["Lina Rossi"], 221.0),
        ];
        let (i, sure) = best(&want, &found).unwrap();
        assert!(i == 2 && sure >= 0.95, "{i} {sure}");
        for i in [0, 1, 3] {
            assert!(alike(&want, &found[i]) < ENOUGH, "{}: too sure", found[i].title);
        }
        assert_eq!(best(&want, &[]), None);
    }
}
