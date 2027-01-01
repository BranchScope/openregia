//! MusicBrainz, an open encyclopedia of music. It accepts one question per second, and on some days it is too busy to answer two out of
//! three: whoever asks waits for a turn, and asks again.

use crate::{App, Error, Result, env, refuse, song_id};
use base::note;
use serde::de::{DeserializeOwned, Deserializer};
use serde::{Deserialize, Serialize};
use std::collections::HashMap;
use std::sync::{LazyLock, Mutex};
use std::time::{Duration, Instant};

static MUSICBRAINZ: LazyLock<String> = LazyLock::new(|| env("MUSICBRAINZ_URL", "https://musicbrainz.org/ws/2").trim_end_matches('/').into());

/// Between two questions.
const TURN: Duration = Duration::from_millis(1100);

/// How a search for the credits is going.
#[derive(Clone, Debug, Default, Serialize)]
pub struct Lookup {
    pub running: bool,
    pub done: usize,
    pub total: usize,
    pub found: usize,
    pub error: String,
}

#[derive(Default)]
pub(crate) struct Lookups {
    /// By station.
    pub now: Mutex<HashMap<i64, Lookup>>,
    /// One search at a time for the whole server.
    pub turn: tokio::sync::Mutex<()>,
    /// One question at a time, whoever asks. When the last one was.
    pace: tokio::sync::Mutex<Option<Instant>>,
}

/// They write null where they know nothing.
fn known<'de, D: Deserializer<'de>, T: Deserialize<'de> + Default>(d: D) -> Result<T, D::Error> {
    Ok(Option::deserialize(d)?.unwrap_or_default())
}

#[derive(Clone, Debug, Default, Deserialize)]
#[serde(default)]
pub(crate) struct Recording {
    pub id: String,
    pub score: i64,
    pub title: String,
    /// Milliseconds.
    #[serde(deserialize_with = "known")]
    pub length: f64,
    #[serde(rename = "disambiguation", deserialize_with = "known")]
    pub about: String,
    #[serde(rename = "first-release-date", deserialize_with = "known")]
    pub first: String,
    pub genres: Vec<Genre>,
    pub isrcs: Vec<String>,
    #[serde(rename = "artist-credit")]
    pub artists: Vec<Credit>,
    pub releases: Vec<Release>,
    pub relations: Vec<Relation>,
}

#[derive(Clone, Debug, Default, Deserialize)]
#[serde(default)]
pub(crate) struct Genre {
    pub name: String,
    pub count: i64,
}

#[derive(Clone, Debug, Default, Deserialize)]
#[serde(default)]
pub(crate) struct Credit {
    pub name: String,
    #[serde(rename = "joinphrase", deserialize_with = "known")]
    pub join: String,
    pub artist: Named,
}

#[derive(Clone, Debug, Default, Deserialize)]
#[serde(default)]
pub(crate) struct Named {
    pub name: String,
    pub genres: Vec<Genre>,
}

#[derive(Clone, Debug, Default, Deserialize)]
#[serde(default)]
pub(crate) struct Release {
    pub id: String,
    pub title: String,
    #[serde(deserialize_with = "known")]
    pub status: String,
    #[serde(deserialize_with = "known")]
    pub date: String,
    #[serde(rename = "artist-credit")]
    pub artists: Vec<Credit>,
    #[serde(rename = "release-group")]
    pub group: Group,
    #[serde(rename = "label-info")]
    pub labels: Vec<Label>,
}

#[derive(Clone, Debug, Default, Deserialize)]
#[serde(default)]
pub(crate) struct Group {
    pub id: String,
    #[serde(rename = "primary-type", deserialize_with = "known")]
    pub kind: String,
    #[serde(rename = "secondary-types")]
    pub others: Vec<String>,
    #[serde(rename = "first-release-date", deserialize_with = "known")]
    pub first: String,
    pub genres: Vec<Genre>,
}

#[derive(Clone, Debug, Default, Deserialize)]
#[serde(default)]
pub(crate) struct Label {
    pub label: Option<Named>,
}

#[derive(Clone, Debug, Default, Deserialize)]
#[serde(default)]
pub(crate) struct Relation {
    pub r#type: String,
    pub artist: Option<Named>,
    pub work: Option<Work>,
}

#[derive(Clone, Debug, Default, Deserialize)]
#[serde(default)]
pub(crate) struct Work {
    pub relations: Vec<Relation>,
}

#[derive(Default, Deserialize)]
#[serde(default)]
pub(crate) struct Found {
    pub recordings: Vec<Recording>,
}

/// They ask who is calling, with an address where to learn more.
fn who() -> String {
    format!("OpenRegia/{} ( https://github.com/BranchScope/openregia )", crate::VERSION)
}

/// The status a service answered with, when that is what went wrong. 0: it was something else.
pub(crate) fn code_of(e: &Error) -> u16 {
    let Error::Said(m) = e else { return 0 };
    let code = || m.args.iter().find(|a| a.0 == "code").and_then(|a| a.1.parse().ok());
    if m.id == "the_service_answered_with_status_code" { code().unwrap_or(0) } else { 0 }
}

/// Why the details of a track were not found. What these services write when they cannot answer is a page for a browser.
pub fn why_not(e: Error) -> String {
    match code_of(&e) {
        0 => e.pack(),
        code => note("the_service_is_busy", &[("code", &code)]),
    }
}

impl App {
    /// Sends one question, and tells which status came back when it is not a good one.
    pub(crate) async fn question(&self, r: reqwest::RequestBuilder) -> Result<Vec<u8>> {
        let r = r.header("User-Agent", who()).send().await?;
        let code = r.status().as_u16();
        let b = crate::outside::body(r, 16 << 20).await?;
        if code >= 300 {
            let text = crate::clip(&crate::one_line(&String::from_utf8_lossy(&b)), 200).to_string();
            refuse!("the_service_answered_with_status_code", "code" = code, "text" = text);
        }
        Ok(b)
    }

    /// Asks one question when it is time to. When the service is busy it waits a little and asks again, up to six times.
    pub(crate) async fn patiently(&self, ask: impl Fn() -> reqwest::RequestBuilder) -> Result<Vec<u8>> {
        let mut wait = Duration::from_millis(1500);
        loop {
            let r = {
                let mut last = self.lookups.pace.lock().await;
                if let Some(t) = *last {
                    tokio::time::sleep(TURN.saturating_sub(t.elapsed())).await;
                }
                let r = self.question(ask()).await;
                *last = Some(Instant::now());
                r
            };
            let busy = matches!(r.as_ref().err().map_or(0, code_of), 429 | 503);
            if !busy || wait > Duration::from_secs(30) {
                return r;
            }
            tokio::time::sleep(wait).await;
            wait *= 2;
        }
    }

    pub(crate) async fn ask_musicbrainz<T: DeserializeOwned>(&self, path: &str, q: &[(&str, &str)]) -> Result<T> {
        let u = url::Url::parse_with_params(&format!("{}{path}", *MUSICBRAINZ), q.iter().copied().chain([("fmt", "json")])).map_err(crate::other)?;
        Ok(serde_json::from_slice(&self.patiently(|| self.http.near.get(u.clone())).await?)?)
    }
}

/// One of their numbers, as a piece of an address.
pub(crate) fn piece(s: &str) -> String {
    const ODD: percent_encoding::AsciiSet = percent_encoding::NON_ALPHANUMERIC.remove(b'-').remove(b'_').remove(b'.').remove(b'~');
    percent_encoding::utf8_percent_encode(s, &ODD).to_string()
}

pub(crate) fn quoted(s: &str) -> String {
    format!("\"{}\"", s.replace('\\', "\\\\").replace('"', "\\\""))
}

/// Compares two texts ignoring case, punctuation and what stands between brackets.
pub(crate) fn same(a: &str, b: &str) -> bool {
    let plain = |s: &str| {
        let mut s = s;
        for c in [" (", " [", " - "] {
            if let Some(i) = s.find(c).filter(|i| *i > 0) {
                s = &s[..i];
            }
        }
        song_id("", s)
    };
    plain(a) == plain(b)
}

/// Who wrote the music and the words, in the order they come.
pub(crate) fn writers(l: &[Relation]) -> Vec<String> {
    let mut out: Vec<String> = vec![];
    for kind in ["composer", "writer", "lyricist"] {
        for w in l.iter().flat_map(|r| std::iter::once(r).chain(r.work.iter().flat_map(|w| &w.relations))) {
            if let Some(a) = w.artist.as_ref().filter(|a| w.r#type == kind && !a.name.is_empty() && !out.contains(&a.name)) {
                out.push(a.name.clone());
            }
        }
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    #[test]
    fn writers_come_in_order_and_once() {
        let l: Vec<Relation> = serde_json::from_value(json!([{"type": "producer", "artist": {"name": "X"}}, {"type": "performance", "work": {"relations": [
            {"type": "lyricist", "artist": {"name": "Vito Pallavicini"}}, {"type": "composer", "artist": {"name": "Paolo Conte"}}, {"type": "composer", "artist": {"name": "Paolo Conte"}}]}}]))
        .unwrap();
        assert_eq!(writers(&l), ["Paolo Conte", "Vito Pallavicini"]);
    }

    #[test]
    fn what_a_busy_service_says() {
        let e = crate::said!("the_service_answered_with_status_code", "code" = 503, "text" = "<html>");
        assert_eq!(code_of(&e), 503);
        assert_eq!(why_not(e), note("the_service_is_busy", &[("code", &503)]));
        assert_eq!(code_of(&Error::Missing), 0);
    }
}
