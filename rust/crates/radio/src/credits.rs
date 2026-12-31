//! Composer, label and ISRC: what collecting societies want to know and files often do not say. MusicBrainz, an open encyclopedia of music,
//! knows them for most published tracks. It accepts one question per second.

use crate::{App, Noted, Result, env, song_id};
use data::Media;
use serde::{Deserialize, Serialize, de::DeserializeOwned};
use std::collections::HashMap;
use std::sync::{LazyLock, Mutex};
use std::time::Duration;

static MUSICBRAINZ: LazyLock<String> = LazyLock::new(|| env("MUSICBRAINZ_URL", "https://musicbrainz.org/ws/2").trim_end_matches('/').into());

/// How a search is going.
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
    now: Mutex<HashMap<i64, Lookup>>, // by station
    turn: tokio::sync::Mutex<()>,     // one search at a time for the whole server
}

#[derive(Debug, Default, Deserialize)]
#[serde(default)]
struct Recording {
    id: String,
    score: i64,
    title: String,
    /// Milliseconds.
    length: Option<f64>,
    isrcs: Vec<String>,
    #[serde(rename = "artist-credit")]
    credit: Vec<Name>,
    releases: Vec<Release>,
    relations: Vec<Relation>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default)]
struct Name {
    name: String,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default)]
struct Release {
    id: String,
    title: String,
    status: Option<String>,
    #[serde(rename = "label-info")]
    labels: Vec<Label>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default)]
struct Label {
    label: Option<Name>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default)]
struct Relation {
    r#type: String,
    artist: Option<Name>,
    work: Option<Work>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default)]
struct Work {
    relations: Vec<Relation>,
}

impl App {
    pub fn credits_lookup(&self, station: i64) -> Lookup {
        self.lookups.now.lock().unwrap().get(&station).cloned().unwrap_or_default()
    }

    /// Fills in what is missing in these tracks, without touching what is already written. It returns at once.
    pub fn look_up_credits(&self, station: i64, media: Vec<i64>) {
        {
            let mut l = self.lookups.now.lock().unwrap();
            let l = l.entry(station).or_default();
            if l.running || media.is_empty() {
                return;
            }
            *l = Lookup { running: true, total: media.len(), ..Default::default() };
        }
        let a = self.arc();
        tokio::spawn(async move {
            let _turn = a.lookups.turn.lock().await;
            let change = |f: &dyn Fn(&mut Lookup)| f(a.lookups.now.lock().unwrap().entry(station).or_default());
            let mut wrong = 0;
            for id in media {
                let found = async {
                    match a.db.get::<Media>(id).await? {
                        Some(mut m) => a.credits_of(&mut m).await,
                        None => Ok(false),
                    }
                };
                let r = found.await;
                change(&|l| {
                    l.done += 1;
                    l.found += usize::from(matches!(r, Ok(true)));
                });
                match r {
                    Ok(_) => wrong = 0,
                    Err(e) => {
                        tracing::warn!(err = %e, "MusicBrainz");
                        wrong += 1;
                        if wrong >= 5 {
                            change(&|l| l.error = e.pack());
                            break;
                        }
                    }
                }
            }
            change(&|l| l.running = false);
        });
    }

    async fn ask_musicbrainz<T: DeserializeOwned>(&self, path: &str, q: &[(&str, &str)]) -> Result<T> {
        tokio::time::sleep(Duration::from_millis(1100)).await;
        let u = url::Url::parse_with_params(&format!("{}{path}", *MUSICBRAINZ), q.iter().copied().chain([("fmt", "json")])).map_err(crate::other)?;
        // They ask who is calling, with an address where to learn more.
        let who = format!("OpenRegia/{} ( https://github.com/BranchScope/openregia )", crate::VERSION);
        Ok(self.http.near.get(u).header("User-Agent", who).send().await?.error_for_status()?.json().await?)
    }

    async fn credits_of(&self, m: &mut Media) -> Result<bool> {
        if m.title.is_empty() || m.artist.is_empty() || !(m.composer.is_empty() || m.label.is_empty() || m.isrc.is_empty()) {
            return Ok(false);
        }
        #[derive(Deserialize)]
        struct Found {
            #[serde(default)]
            recordings: Vec<Recording>,
        }
        let artist = m.artists.first().unwrap_or(&m.artist);
        let query = if m.isrc.is_empty() { format!("recording:{} AND artist:{}", quoted(&m.title), quoted(artist)) } else { format!("isrc:{}", m.isrc) };
        let found: Found = self.ask_musicbrainz("/recording", &[("query", &query), ("limit", "10")]).await?;
        let Some(r) = pick(m, &found.recordings) else { return Ok(false) };
        let id = |s: &str| percent_encoding::utf8_percent_encode(s, percent_encoding::NON_ALPHANUMERIC).to_string();
        let full: Recording = self.ask_musicbrainz(&format!("/recording/{}", id(&r.id)), &[("inc", "isrcs work-rels work-level-rels artist-rels")]).await?;
        let mut new = vec![];
        if m.composer.is_empty() {
            m.composer = writers(&full.relations).join(", ");
            new.extend((!m.composer.is_empty()).then_some("composer"));
        }
        if m.isrc.is_empty()
            && let Some(code) = full.isrcs.into_iter().next()
        {
            m.isrc = code;
            new.push("isrc");
        }
        if m.label.is_empty() {
            let mine = r.releases.iter().find(|x| !m.album.is_empty() && same(&x.title, &m.album));
            if let Some(best) = mine.or_else(|| r.releases.iter().find(|x| x.status.as_deref() == Some("Official"))) {
                let rel: Release = self.ask_musicbrainz(&format!("/release/{}", id(&best.id)), &[("inc", "labels")]).await?;
                if let Some(l) = rel.labels.into_iter().next().and_then(|l| l.label).filter(|l| !l.name.is_empty() && !l.name.starts_with('[')) {
                    m.label = l.name;
                    new.push("label");
                }
            }
        }
        if new.is_empty() {
            return Ok(false);
        }
        self.db.update(m, &new).await.noted("the credits of a track");
        Ok(true)
    }
}

fn quoted(s: &str) -> String {
    format!("\"{}\"", s.replace('\\', "\\\\").replace('"', "\\\""))
}

/// Compares two texts ignoring case, punctuation and what stands between brackets.
fn same(a: &str, b: &str) -> bool {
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

/// The recording that is certainly this one, or none: a wrong composer is worse than a missing one.
fn pick<'a>(m: &Media, l: &'a [Recording]) -> Option<&'a Recording> {
    let known = |n: &Name| std::iter::once(&m.artist).chain(&m.artists).any(|a| same(a, &n.name));
    // With a different length it is another version.
    let long = |r: &Recording| r.length.is_none_or(|l| l <= 0.0 || m.length <= 0.0 || (l / 1000.0 - m.length).abs() <= 12.0);
    l.iter().find(|r| r.score >= 85 && same(&r.title, &m.title) && r.credit.iter().any(known) && long(r))
}

/// Who wrote the music and the words, in the order they come.
fn writers(l: &[Relation]) -> Vec<String> {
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
    fn only_the_right_recording_is_taken() {
        let l: Vec<Recording> = serde_json::from_value(json!([
            {"id": "live", "score": 100, "title": "Azzurro (live)", "length": 330000, "artist-credit": [{"name": "Adriano Celentano"}]},
            {"id": "cover", "score": 98, "title": "Azzurro", "length": 221000, "artist-credit": [{"name": "Somebody Else"}]},
            {"id": "right", "score": 96, "title": "Azzurro", "length": 221000, "artist-credit": [{"name": "Adriano Celentano"}]},
            {"id": "weak", "score": 40, "title": "Azzurro", "length": null, "artist-credit": [{"name": "Adriano Celentano"}]}
        ]))
        .unwrap();
        let m = Media { title: "AZZURRO".into(), artist: "Adriano Celentano".into(), length: 223.0, ..Default::default() };
        assert_eq!(pick(&m, &l).unwrap().id, "right");
        assert!(pick(&Media { artist: "Nobody".into(), ..m.clone() }, &l).is_none());
        assert!(pick(&m, &l[3..]).is_none(), "too weak to be sure");
    }

    #[test]
    fn writers_come_in_order_and_once() {
        let l: Vec<Relation> = serde_json::from_value(json!([{"type": "producer", "artist": {"name": "X"}}, {"type": "performance", "work": {"relations": [
            {"type": "lyricist", "artist": {"name": "Vito Pallavicini"}}, {"type": "composer", "artist": {"name": "Paolo Conte"}}, {"type": "composer", "artist": {"name": "Paolo Conte"}}]}}]))
        .unwrap();
        assert_eq!(writers(&l), ["Paolo Conte", "Vito Pallavicini"]);
    }
}
