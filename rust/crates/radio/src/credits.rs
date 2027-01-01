//! Composer, label and ISRC: what collecting societies want to know and files often do not say. MusicBrainz, an open encyclopedia of music,
//! knows them for most published tracks.

use crate::encyclopedia::{Credit, Found, Recording, Release, piece, quoted, same, writers};
use crate::{App, Lookup, Noted, Result};
use data::Media;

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

    async fn credits_of(&self, m: &mut Media) -> Result<bool> {
        if m.title.is_empty() || m.artist.is_empty() || !(m.composer.is_empty() || m.label.is_empty() || m.isrc.is_empty()) {
            return Ok(false);
        }
        let artist = m.artists.first().unwrap_or(&m.artist);
        let query = if m.isrc.is_empty() { format!("recording:{} AND artist:{}", quoted(&m.title), quoted(artist)) } else { format!("isrc:{}", m.isrc) };
        let found: Found = self.ask_musicbrainz("/recording", &[("query", &query), ("limit", "10")]).await?;
        let Some(r) = pick(m, &found.recordings) else { return Ok(false) };
        let full: Recording = self.ask_musicbrainz(&format!("/recording/{}", piece(&r.id)), &[("inc", "isrcs work-rels work-level-rels artist-rels")]).await?;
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
            if let Some(best) = mine.or_else(|| r.releases.iter().find(|x| x.status == "Official")) {
                let rel: Release = self.ask_musicbrainz(&format!("/release/{}", piece(&best.id)), &[("inc", "labels")]).await?;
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

/// The recording that is certainly this one, or none: a wrong composer is worse than a missing one.
fn pick<'a>(m: &Media, l: &'a [Recording]) -> Option<&'a Recording> {
    let known = |n: &Credit| std::iter::once(&m.artist).chain(&m.artists).any(|a| same(a, &n.name));
    // With a different length it is another version.
    let long = |r: &Recording| r.length <= 0.0 || m.length <= 0.0 || (r.length / 1000.0 - m.length).abs() <= 12.0;
    l.iter().find(|r| (r.score >= 85 || r.length > 0.0) && same(&r.title, &m.title) && r.artists.iter().any(known) && long(r))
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
}
