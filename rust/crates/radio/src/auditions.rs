//! The listening test. What leaves the server is a file of ten seconds, cut once: the track itself has no address on the public page.

use crate::now::Cover;
use crate::{App, Engine, Error, Result, base_name, ext, other, refuse, token};
use data::{Audition, Media, Time};
use serde::Serialize;
use std::path::PathBuf;
use std::time::Duration;
use tokio::sync::Mutex;
use tokio::time::timeout;

pub const SECONDS: f64 = 10.0;
/// Open together: more than that nobody hears.
pub const MOST: usize = 10;
/// Votes: with less than this nothing is said.
const FEW: i64 = 10;
/// The single votes stay for some days after the test, the totals for good.
const KEPT: i64 = 30;

/// What can be honestly said of some votes: few when there are too few of them, yes or no when most people would still say so if many others
/// voted (95 times out of 100, as for the error of a poll), split otherwise.
pub fn verdict(yes: i64, no: i64) -> &'static str {
    const Z: f64 = 1.96;
    let n = (yes + no) as f64;
    if yes + no < FEW {
        return "few";
    }
    let p = yes as f64 / n;
    let (middle, error) = (p + Z * Z / 2.0 / n, Z * (p * (1.0 - p) / n + Z * Z / 4.0 / n / n).sqrt());
    let of = |v: f64| v / (1.0 + Z * Z / n);
    match (of(middle - error), of(middle + error)) {
        (low, _) if low > 0.5 => "yes",
        (_, high) if high < 0.5 => "no",
        _ => "split",
    }
}

/// A track of the test, as the public page knows it: nothing that leads to the whole of it, and no count of votes.
#[derive(Clone, Debug, Serialize)]
pub struct PublicAudition {
    pub id: i64,
    pub title: String,
    pub artist: String,
    pub art: String,
    pub clip: String,
}

fn title_of(m: &Media) -> String {
    if m.title.is_empty() { base_name(&m.path).trim_end_matches(ext(&m.path)).into() } else { m.title.clone() }
}

impl Engine {
    /// Those that the public page shows now. None: the station does not ask.
    pub async fn auditions(&self) -> Result<Option<Vec<PublicAudition>>> {
        let st = self.st();
        if !st.audition.enabled {
            return Ok(None);
        }
        let sql = format!("WHERE station_id = $1 AND open ORDER BY id LIMIT {MOST}");
        let l: Vec<Audition> = self.app.db.all(&sql, &[&self.id]).await?;
        let ids: Vec<i64> = l.iter().map(|x| x.media_id).collect();
        let ms: Vec<Media> = self.app.db.all("WHERE id = ANY($1)", &[&ids]).await?;
        let base = format!("/api/public/{}", st.short_name);
        let show = |x: &Audition| {
            let m = ms.iter().find(|m| m.id == x.media_id)?;
            let (art, clip) = (self.app.art_url(&st, Some(&Cover::from(m))), format!("{base}/auditions/{}", x.clip));
            Some(PublicAudition { id: x.id, title: title_of(m), artist: m.artist.clone(), art, clip })
        };
        Ok(Some(l.iter().filter_map(show).collect()))
    }

    /// Keeps the vote of somebody: a second one takes the place of the first.
    pub async fn vote_audition(&self, id: i64, who: &str, likes: bool) -> Result<()> {
        let there = self.st().audition.enabled && self.app.db.count::<Audition>("WHERE station_id = $1 AND open AND id = $2", &[&self.id, &id]).await? > 0;
        if !there {
            refuse!("this_listening_test_is_over");
        }
        let sql = "INSERT INTO audition_votes (audition_id, ip_hash, likes, created_at) VALUES ($1, $2, $3, now()) ON CONFLICT (audition_id, ip_hash) DO UPDATE SET likes = excluded.likes";
        self.app.db.run(sql, &[&id, &who, &likes]).await?;
        Ok(())
    }
}

impl App {
    /// Where the ten seconds could begin: where somebody starts to sing, when that is known, or a third of the way in.
    pub async fn passage_of(&self, m: &Media) -> Result<f64> {
        let from = self.singing_of(m).await?.at.unwrap_or(m.length / 3.0);
        Ok(from.min(m.length - SECONDS).max(0.0).floor())
    }

    /// The file with the ten seconds. It is made the first time, and again on a server that comes from a copy.
    pub async fn audition_clip(&self, x: &Audition) -> Result<PathBuf> {
        static CUTTING: Mutex<()> = Mutex::const_new(()); // one at a time
        let to = self.path("auditions").join(format!("{}.mp3", x.clip));
        if to.exists() {
            return Ok(to);
        }
        let _one = CUTTING.lock().await;
        if to.exists() {
            return Ok(to);
        }
        let m = self.db.get::<Media>(x.media_id).await?.ok_or(Error::Missing)?;
        let src = self.driver(m.storage_id).await?.local(&m.path).await?;
        tokio::fs::create_dir_all(self.path("auditions")).await?;
        let gain = m.loudness.map_or(0.0, |l| (-16.0 - l).clamp(-24.0, 12.0));
        let tmp = self.path("auditions").join(format!("{}.{}.mp3", x.clip, token(4)));
        let cut = timeout(Duration::from_secs(60), files::effects::passage(&src, &tmp, x.start, SECONDS, gain)).await;
        if let Err(e) = cut.map_err(other).and_then(|r| Ok(r?)) {
            let _ = tokio::fs::remove_file(&tmp).await;
            tracing::warn!(file = m.path, err = %e, "no passage for the listening test");
            refuse!("the_file_isnt_valid_audio_or_its_damaged");
        }
        tokio::fs::rename(&tmp, &to).await?;
        Ok(to)
    }

    /// Puts the votes of the tests that are open. Those that are over keep the ones they had.
    pub async fn count_auditions(&self, l: &mut [Audition]) -> Result<()> {
        let ids: Vec<i64> = l.iter().filter(|x| x.open).map(|x| x.id).collect();
        let sql = "SELECT audition_id, count(*) FILTER (WHERE likes), count(*) FILTER (WHERE NOT likes) FROM audition_votes WHERE audition_id = ANY($1) GROUP BY 1";
        let rows = self.db.rows(sql, &[&ids]).await?;
        for x in l {
            if let Some(r) = rows.iter().find(|r| r.get::<_, i64>(0) == x.id) {
                (x.yes, x.no) = (r.get(1), r.get(2));
            }
            x.verdict = verdict(x.yes, x.no).into();
        }
        Ok(())
    }

    /// Ends a test, with what the station decided, if it did.
    pub async fn close_audition(&self, x: &mut Audition, choice: &str) -> Result<()> {
        if x.open {
            self.count_auditions(std::slice::from_mut(x)).await?;
            (x.open, x.closed_at) = (false, Some(Time::now()));
        }
        x.choice = choice.into();
        Ok(self.db.update(x, &["open", "closed_at", "choice", "yes", "no"]).await?)
    }

    /// Forgets the single votes some time after a test, and the passages that belong to nobody.
    pub(crate) async fn tend_auditions(&self) -> Result<()> {
        let Ok(l) = std::fs::read_dir(self.path("auditions")) else { return Ok(()) }; // never used
        let old: Vec<PathBuf> =
            l.flatten().filter(|f| f.metadata().is_ok_and(|m| m.modified().is_ok_and(|t| t.elapsed().is_ok_and(|e| e.as_secs() > 3600)))).map(|f| f.path()).collect();
        let sql = "DELETE FROM audition_votes WHERE audition_id IN (SELECT id FROM auditions WHERE NOT open AND closed_at < $1)";
        self.db.run(sql, &[&Time::now().days(-KEPT)]).await?;
        let known: std::collections::HashSet<String> = self.db.list("SELECT clip FROM auditions", &[]).await?.into_iter().collect();
        for f in old {
            if !f.file_name().and_then(|n| n.to_str()).and_then(|n| n.strip_suffix(".mp3")).is_some_and(|n| known.contains(n)) {
                let _ = tokio::fs::remove_file(f).await;
            }
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn what_can_be_said_of_some_votes() {
        for (yes, no, want) in [
            (0, 0, "few"),
            (5, 0, "few"),
            (0, 9, "few"),
            (10, 0, "yes"),
            (0, 10, "no"),
            (7, 3, "split"),
            (9, 3, "split"),
            (10, 2, "yes"),
            (59, 41, "split"),
            (62, 38, "yes"),
            (38, 62, "no"),
            (500, 500, "split"),
            (600, 400, "yes"),
        ] {
            assert_eq!(verdict(yes, no), want, "{yes} yes and {no} no");
        }
    }
}
