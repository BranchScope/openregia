//! My tracks: the hearts that listeners leave, in lists that only a key opens.

use crate::now::Cover;
use crate::{App, Result, hash_token, refuse, token};
use base::Time;
use data::{Heart, HeartList, Media, SongHistory, Station};
use serde::Serialize;
use std::collections::HashMap;

const MOST: i64 = 2000;
/// Years without anybody opening a list.
const KEPT: i64 = 2;

/// A track of a list, as its owner sees it.
#[derive(Debug, Serialize)]
pub struct Kept {
    pub song_id: String,
    pub title: String,
    pub artist: String,
    pub art: String,
    /// For the play button, where the station allows it.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub play: String,
    pub at: Time,
}

/// How a track does in the hearts of people.
#[derive(Debug, Serialize)]
pub struct Loved {
    pub song_id: String,
    pub title: String,
    pub artist: String,
    pub art: String,
    pub media_id: i64,
    /// In the lists now.
    pub hearts: i64,
    /// Those left in the period.
    pub fresh: i64,
    pub plays: i64,
    /// The listeners of each play, added up.
    pub heard: f64,
    /// The hearts it would have if it were like the others.
    pub expected: f64,
}

/// A track has too few hearts for chance to explain it: among a hundred tracks that people like as much as the others, less than one would
/// do so badly.
fn few(got: i64, expected: f64) -> bool {
    let (mut p, mut ways) = (0.0, 0.0);
    for i in 0..=got {
        ways += (i.max(1) as f64).ln();
        p += (i as f64 * expected.ln() - expected - ways).exp();
    }
    expected > 0.0 && p < 0.01
}

impl App {
    async fn heart_list(&self, station: i64, key: &str) -> Result<Option<HeartList>> {
        if key.is_empty() {
            return Ok(None);
        }
        let l = self.db.one::<HeartList>("WHERE key_hash = $1 AND station_id = $2", &[&hash_token(key), &station]).await?;
        if let Some(l) = l.as_ref().filter(|l| l.opened_at.ago() > 86400.0) {
            self.db.run("UPDATE heart_lists SET opened_at = now() WHERE id = $1", &[&l.id]).await?;
        }
        Ok(l)
    }

    /// Takes away the lists that nobody has opened for years.
    pub(crate) async fn tend_hearts(&self) -> Result<()> {
        self.db.run(&format!("DELETE FROM heart_lists WHERE opened_at < now() - interval '{KEPT} years'"), &[]).await?;
        Ok(())
    }

    /// A key opens a list.
    pub async fn has_hearts(&self, station: i64, key: &str) -> Result<bool> {
        Ok(self.heart_list(station, key).await?.is_some())
    }

    /// Keeps a track in a list or takes it out, and gives back the key of the list: a new one for whoever had none, nothing when the last
    /// track is gone, because then the list goes too.
    pub async fn heart(&self, station: i64, key: &str, song: &str, on: bool) -> Result<String> {
        let l = self.heart_list(station, key).await?;
        if !on {
            let Some(l) = l else { return Ok(String::new()) };
            self.db.run("DELETE FROM hearts WHERE list_id = $1 AND song_id = $2", &[&l.id, &song]).await?;
            let over = self.db.run("DELETE FROM heart_lists l WHERE id = $1 AND NOT EXISTS (SELECT 1 FROM hearts h WHERE h.list_id = l.id)", &[&l.id]).await? > 0;
            return Ok(if over { String::new() } else { key.into() });
        }
        let h = self.db.one::<SongHistory>("WHERE station_id = $1 AND song_id = $2 AND visible ORDER BY id DESC", &[&station, &song]).await?;
        let Some(h) = h.filter(|_| !song.is_empty()) else { refuse!("this_track_was_not_on_air_here") };
        let (now, tx) = (Time::now(), self.db.begin().await?);
        let (key, list) = match l {
            Some(l) => (key.to_string(), l.id),
            None => {
                let key = token(24);
                let mut l = HeartList { station_id: station, key_hash: hash_token(&key), created_at: now, opened_at: now, ..Default::default() };
                tx.insert(&mut l).await?;
                (key, l.id)
            }
        };
        if tx.count::<Heart>("WHERE list_id = $1", &[&list]).await? >= MOST {
            refuse!("your_list_is_full", "n" = MOST);
        }
        let sql = "INSERT INTO hearts (list_id, song_id, station_id, title, artist, created_at) VALUES ($1, $2, $3, $4, $5, now()) ON CONFLICT DO NOTHING";
        tx.run(sql, &[&list, &song, &station, &h.title, &h.artist]).await?;
        tx.commit().await?;
        Ok(key)
    }

    /// Reads a list, the last track first. None: nobody knows that key.
    pub async fn hearts(&self, st: &Station, key: &str) -> Result<Option<Vec<Kept>>> {
        let Some(l) = self.heart_list(st.id, key).await? else { return Ok(None) };
        let l: Vec<Heart> = self.db.all("WHERE list_id = $1 ORDER BY created_at DESC", &[&l.id]).await?;
        let media = self.media_of_songs(st.media_storage_id, l.iter().map(|h| h.song_id.clone()).collect()).await?;
        let past: Vec<SongHistory> = media.values().map(|m| SongHistory { media_id: Some(m.id), ..Default::default() }).collect();
        let mut play = self.replayable(st, &past).await?;
        let show = |h: Heart| {
            let m = media.get(&h.song_id);
            let art = self.art_url(st, m.map(Cover::from).as_ref());
            Kept { art, play: m.and_then(|m| play.remove(&m.id)).unwrap_or_default(), at: h.created_at, song_id: h.song_id, title: h.title, artist: h.artist }
        };
        Ok(Some(l.into_iter().map(show).collect()))
    }

    /// Finds the files of some tracks in a library, one for each.
    async fn media_of_songs(&self, storage: i64, songs: Vec<String>) -> Result<HashMap<String, Media>> {
        let sql = "WHERE storage_id = $1 AND song_id = ANY($2) AND id IN (SELECT min(id) FROM media WHERE storage_id = $1 AND song_id = ANY($2) GROUP BY song_id)";
        Ok(self.db.all::<Media>(sql, &[&storage, &songs]).await?.into_iter().map(|m| (m.song_id.clone(), m)).collect())
    }

    /// Moves the tracks of a list into another one, and deletes the first.
    pub async fn join_hearts(&self, station: i64, from: &str, into: &str) -> Result<()> {
        let (Some(x), Some(y)) = (self.heart_list(station, from).await?, self.heart_list(station, into).await?) else { return Ok(()) };
        if x.id == y.id {
            return Ok(());
        }
        let tx = self.db.begin().await?;
        let sql = "INSERT INTO hearts (list_id, song_id, station_id, title, artist, created_at)
            SELECT $1, song_id, station_id, title, artist, created_at FROM hearts WHERE list_id = $2 ON CONFLICT DO NOTHING";
        tx.run(sql, &[&y.id, &x.id]).await?;
        tx.delete::<HeartList>(x.id).await?;
        Ok(tx.commit().await?)
    }

    /// Deletes a list with everything in it: the station does not count those hearts any more.
    pub async fn drop_hearts(&self, station: i64, key: &str) -> Result<()> {
        self.db.run("DELETE FROM heart_lists WHERE key_hash = $1 AND station_id = $2", &[&hash_token(key), &station]).await?;
        Ok(())
    }

    /// The tracks by hearts: "period" those left between two moments, "few" those that many heard and hardly anybody kept, otherwise those in
    /// the lists now.
    pub async fn loved(&self, st: &Station, by: &str, from: Time, to: Time) -> Result<Vec<Loved>> {
        let (which, order) = match by {
            "period" => ("fresh > 0", "fresh DESC, hearts DESC"),
            "few" => ("expected > 4", "expected - hearts DESC"), // below, not even one without hearts says anything: see `few`
            _ => ("hearts > 0", "hearts DESC, fresh DESC"),
        };
        // Before the first heart nobody could leave one: what played then does not count.
        let sql = format!(
            "WITH since AS (SELECT greatest($2::timestamptz, min(created_at)) AS at FROM hearts WHERE station_id = $1),
            p AS (SELECT song_id, max(title) AS title, max(artist) AS artist, count(*) AS plays, sum(CASE WHEN ended_at IS NULL THEN listeners_start ELSE (listeners_start + listeners_end) / 2.0 END) AS heard
                FROM song_histories, since WHERE station_id = $1 AND visible AND song_id <> '' AND started_at >= since.at AND started_at < $3 GROUP BY song_id),
            h AS (SELECT song_id, max(title) AS title, max(artist) AS artist, count(*) AS hearts, count(*) FILTER (WHERE created_at >= $2 AND created_at < $3) AS fresh FROM hearts WHERE station_id = $1 GROUP BY song_id),
            x AS (SELECT song_id, coalesce(h.title, p.title) AS title, coalesce(h.artist, p.artist) AS artist, coalesce(hearts, 0) AS hearts, coalesce(fresh, 0) AS fresh, coalesce(plays, 0) AS plays,
                coalesce(heard, 0) AS heard, coalesce(heard * (SELECT sum(fresh) FROM h) / nullif((SELECT sum(heard) FROM p), 0), 0) AS expected FROM p FULL JOIN h USING (song_id))
            SELECT song_id, title, artist, hearts, fresh, plays, heard::float8, expected::float8 FROM x WHERE {which} ORDER BY {order}, title LIMIT 300"
        );
        let rows = self.db.rows(&sql, &[&st.id, &from, &to]).await?;
        let media = self.media_of_songs(st.media_storage_id, rows.iter().map(|r| r.get(0)).collect()).await?;
        let mut out = vec![];
        for r in rows {
            let m = media.get(r.get::<_, &str>(0));
            let (hearts, expected) = (r.get(3), r.get(7));
            if by == "few" && (m.is_none() || !few(hearts, expected)) {
                continue;
            }
            out.push(Loved {
                song_id: r.get(0),
                title: r.get(1),
                artist: r.get(2),
                art: self.art_url(st, m.map(Cover::from).as_ref()),
                media_id: m.map_or(0, |m| m.id),
                hearts,
                fresh: r.get(4),
                plays: r.get(5),
                heard: r.get(6),
                expected,
            });
        }
        Ok(out)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn what_chance_does_not_explain() {
        let is = [(0, 4.7), (1, 7.0), (900, 1000.0)];
        let is_not = [(0, 0.0), (0, 3.0), (0, 4.5), (1, 5.0), (5, 5.0), (950, 1000.0), (1000, 1000.0), (3000, 1000.0)];
        assert!(is.iter().all(|x| few(x.0, x.1)) && !is_not.iter().any(|x| few(x.0, x.1)));
    }
}
