//! Where the singing starts: whoever talks over the beginning of a track has to stop there. What people put on the waveform wins, then the
//! lyrics, when they have their times, then what was heard in the sound.

use crate::doubles::{HUNTABLE, ONCE};
use crate::{App, Engine, Noted, Result, lower};
use data::{Media, MediaSinging, TrackLyrics};
use film::read_lrc;
use regex::Regex;
use serde::Serialize;
use std::collections::HashMap;
use std::sync::LazyLock;
use std::time::{Duration, Instant};
use store::Fail;

/// What is known of a track.
#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct Singing {
    /// In seconds from the beginning of the file: none when nobody sings, or when `from` is empty and nobody knows.
    pub at: Option<f64>,
    /// hand, lyrics, sound
    pub from: &'static str,
}

impl Singing {
    fn of(at: f64, from: &'static str) -> Singing {
        Singing { at: Some(at).filter(|v| *v >= 0.0), from }
    }
}

/// How the search is going, and how often it was right where somebody else knows the answer.
#[derive(Clone, Debug, Default, Serialize)]
pub struct Listening {
    pub mode: String,
    pub done: i64,
    pub total: i64,
    /// Tracks with lyrics that have their times, or with a point put by hand.
    pub checked: i64,
    /// Of those, within a second.
    pub right: i64,
}

const NOT_SUNG: &str = "NOT EXISTS (SELECT 1 FROM media_singings s WHERE s.media_id = media.id)";

/// The tracks that are long enough to have a beginning somebody talks over: not the jingles.
fn singable() -> String {
    format!("{HUNTABLE} AND length >= 30")
}

impl App {
    pub async fn singing_of(&self, m: &Media) -> Result<Singing> {
        Ok(self.singing_of_all(std::slice::from_ref(m)).await?.pop().unwrap_or_default())
    }

    /// Does the same for many tracks, with the same two questions to the database.
    pub async fn singing_of_all(&self, ms: &[Media]) -> Result<Vec<Singing>> {
        let ids: Vec<i64> = ms.iter().map(|m| m.id).collect();
        let heard: HashMap<i64, f64> = self.db.all::<MediaSinging>("WHERE media_id = ANY($1)", &[&ids]).await?.into_iter().map(|h| (h.media_id, h.at)).collect();
        // Those that the archive of the lyrics had.
        let found = self.db.all::<TrackLyrics>("WHERE media_id = ANY($1) AND text <> ''", &[&ids]).await?;
        let found: HashMap<i64, TrackLyrics> = found.into_iter().map(|l| (l.media_id, l)).collect();
        let of = |m: &Media| {
            if let Some(at) = m.vocals {
                return Singing::of(at, "hand");
            }
            let other = found.get(&m.id).filter(|l| l.song_id == m.song_id).map_or("", |l| &l.text);
            match first_line(m, other) {
                Some(at) => Singing::of(at, "lyrics"),
                None => heard.get(&m.id).map(|at| Singing::of(*at, "sound")).unwrap_or_default(),
            }
        };
        Ok(ms.iter().map(of).collect())
    }

    pub async fn listening_of(&self, storage: i64) -> Result<Listening> {
        let many = async |more: &str| self.db.value::<i64>(&format!("SELECT count(*) FROM media WHERE {}{more}", singable()), &[&storage]).await;
        let mode = self.db.value("SELECT singing FROM storage_locations WHERE id = $1", &[&storage]).await?;
        let total = many("").await?;
        let mut h = Listening { mode, total, done: total - many(&format!(" AND {NOT_SUNG}")).await?, ..Default::default() };
        if h.done == 0 {
            return Ok(h);
        }
        let sql = format!(
            "WHERE {} AND NOT {NOT_SUNG} AND (vocals IS NOT NULL OR lyrics LIKE '%[0%' OR id IN (SELECT media_id FROM track_lyrics WHERE text <> '')) ORDER BY id DESC LIMIT 1000",
            singable()
        );
        let ms = self.db.all::<Media>(&sql, &[&storage]).await?;
        let ids: Vec<i64> = ms.iter().map(|m| m.id).collect();
        let heard: HashMap<i64, f64> = self.db.all::<MediaSinging>("WHERE media_id = ANY($1)", &[&ids]).await?.into_iter().map(|h| (h.media_id, h.at)).collect();
        for (m, s) in ms.iter().zip(self.singing_of_all(&ms).await?) {
            if s.from == "hand" || s.from == "lyrics" {
                let x = heard.get(&m.id).copied().unwrap_or(0.0);
                h.checked += 1;
                h.right += i64::from(s.at.map_or(x < 0.0, |at| x >= 0.0 && (x - at).abs() <= 1.0));
            }
        }
        Ok(h)
    }

    /// Turns the search on or off. It returns at once.
    pub async fn look_for_singing(&self, storage: i64, mode: &str) -> Result<()> {
        self.db.run("UPDATE storage_locations SET singing = $2 WHERE id = $1", &[&storage, &mode]).await?;
        if !mode.is_empty() {
            let me = self.arc();
            tokio::spawn(async move { me.find_singing(storage).await });
        }
        Ok(())
    }

    pub(crate) async fn resume_singing(&self) -> Result<()> {
        for id in self.db.list::<i64>("SELECT id FROM storage_locations WHERE singing <> '' ORDER BY id", &[]).await? {
            self.find_singing(id).await;
        }
        Ok(())
    }

    async fn find_singing(&self, storage: i64) {
        let Some(_turn) = self.listening.begin(storage) else { return };
        self.hear_all(storage).await.noted("where the singing starts");
    }

    async fn hear_all(&self, storage: i64) -> Result<()> {
        let sql = format!("WHERE {} AND {NOT_SUNG} AND id > $2 ORDER BY id LIMIT 1", singable());
        let mut last = 0i64;
        let mode = loop {
            let mode: String = self.db.value("SELECT singing FROM storage_locations WHERE id = $1", &[&storage]).await?;
            if mode.is_empty() {
                return Ok(());
            }
            let Some(m) = self.db.all::<Media>(&sql, &[&storage, &last]).await?.pop() else { break mode };
            last = m.id;
            // What is on air comes first: when the processor is busy, a track every half a minute.
            for _ in 0..15 {
                if self.room() {
                    break;
                }
                tokio::time::sleep(Duration::from_secs(2)).await;
            }
            let start = Instant::now();
            self.hear(&m).await?; // the storage does not answer: it is for another time
            tokio::time::sleep((start.elapsed() / 2).min(Duration::from_secs(5))).await; // who waits to measure something else goes in between
        };
        if mode == ONCE {
            self.db.run("UPDATE storage_locations SET singing = '' WHERE id = $1 AND singing = $2", &[&storage, &ONCE]).await?;
        }
        Ok(())
    }

    /// Looks for the first words in the sound of a track. In one that cannot be read nobody is heard, until it changes. None: it is gone.
    pub async fn hear(&self, m: &Media) -> Result<Option<f64>> {
        let _one = self.jobs.measuring.lock().await; // at a time in the whole server, together with the tempo
        let d = self.driver(m.storage_id).await?;
        let p = match d.local(&m.path).await {
            Ok(p) => p,
            Err(_) if matches!(d.stat(&m.path).await, Err(Fail::Missing)) => return Ok(None), // the next scan of the library finds out
            Err(e) => return Err(e.into()),
        };
        let at = files::singing(&p).await.inspect_err(|e| tracing::info!(file = m.path, why = %e, "nobody heard singing")).unwrap_or(-1.0);
        self.db.put(&mut MediaSinging { media_id: m.id, at }).await?;
        Ok(Some(at))
    }

    /// Lists the tracks by who said where the singing starts: hand, lyrics, heard, and nobody when nobody was heard.
    pub async fn tracks_by_singing(&self, storage: i64, kind: &str, offset: i64, limit: i64) -> Result<(Vec<Media>, i64)> {
        const TIMES: &str = "(lyrics LIKE '%[0%' OR EXISTS (SELECT 1 FROM track_lyrics l WHERE l.media_id = media.id AND l.song_id = media.song_id AND l.text <> ''))";
        let what = match kind {
            "hand" => "vocals IS NOT NULL".to_string(),
            "lyrics" => format!("vocals IS NULL AND {TIMES}"),
            _ => {
                let none = if kind == "nobody" { "<" } else { ">=" };
                format!("vocals IS NULL AND NOT {TIMES} AND EXISTS (SELECT 1 FROM media_singings s WHERE s.media_id = media.id AND s.at {none} 0)")
            }
        };
        let of = format!("WHERE {} AND {what}", singable());
        let total = self.db.value(&format!("SELECT count(*) FROM media {of}"), &[&storage]).await?;
        Ok((self.db.all(&format!("{of} ORDER BY artist, title, id OFFSET $2 LIMIT $3"), &[&storage, &offset, &limit]).await?, total))
    }
}

/// The lines that some lyrics begin with, and that nobody sings.
static CREDITS: LazyLock<Regex> = LazyLock::new(|| {
    Regex::new(r"(?i)^\W*(lyrics?|lyricist|words|music|written|composed?r?|composer|arrang\w+|producer|produced|vocals?|artist|title|album|testo|musica|autore|letra|paroles|作词|作曲|编曲|作詞|編曲)\b?[^a-z]*(:|by\b|di\b|：)|^\W*(instrumental|intro|strumentale)\W*$").unwrap()
});

/// Finds the first words of some lyrics that are sung.
fn first_line(m: &Media, found: &str) -> Option<f64> {
    let mut l = read_lrc(&m.lyrics);
    if l.is_empty() {
        l = read_lrc(found);
    }
    let (title, artist) = (lower(&m.title), lower(&m.artist));
    let sung = |x: &&film::Line| {
        let said = lower(&x.text);
        // Some begin with the name of the song.
        let named = x.at < 1.0 && (!artist.is_empty() && said.contains(&artist) || said == title);
        x.text.contains(char::is_alphabetic) && !CREDITS.is_match(&x.text) && !named
    };
    l.iter().find(sung).map(|x| x.at)
}

// ---------------------------------------------------------------- talking until then

/// Seconds between the last word and the first one that is sung.
const BREATH: f64 = 0.4;
const LONG_TALK: f64 = 25.0;
/// Of the voice, that is heard alone.
const FIRST_WORD: f64 = 0.8;

impl Engine {
    /// Has the host talk over the beginning of the next track, up to where somebody starts to sing. False: nobody knows where that is.
    pub(crate) async fn talk_up(&self, voice: &mut Media, said: f64, next: i64) -> Result<bool> {
        let Some(m) = self.app.db.get::<Media>(next).await? else { return Ok(false) };
        let from = crate::queue::cues(&m, &self.st().broadcast).0;
        let Some(sung) = self.app.singing_of(&m).await?.at else { return Ok(false) };
        // Never with the join that every jingle has: it would cover who sings at once.
        let at = (said - run_up(sung, from)).max(FIRST_WORD).min(said - 0.05);
        (voice.cue_out, voice.start_next, voice.path) = (Some(said), Some(at), format!("{}/", crate::queue::VOICES));
        Ok(true)
    }
}

/// How long a voice can stay over the beginning of a track before somebody sings.
pub(crate) fn run_up(at: f64, from: f64) -> f64 {
    (at - from - BREATH).clamp(0.0, LONG_TALK)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_first_words_that_are_sung() {
        let m = |lyrics: &str| Media { lyrics: lyrics.into(), title: "Blue Window".into(), artist: "The Made Up".into(), ..Default::default() };
        for (lyrics, want) in [
            ("[00:12.50]Here we go\n[00:15.00]Again", Some(12.5)),
            ("[00:00.00]Blue Window\n[00:12.50]Here we go\n[00:15.00]Again", Some(12.5)),
            ("[00:00.50]The Made Up - Blue Window\n[00:09.00]Here we go", Some(9.0)),
            ("[00:00.00]Lyrics: Somebody\n[00:02.00]Music by Somebody else\n[00:20.00]Here we go", Some(20.0)),
            ("[00:01.00]作词 : 某人\n[00:20.00]Here we go", Some(20.0)),
            ("[00:03.00]♪\n[00:07.00](Intro)\n[00:21.00]Here we go", Some(21.0)),
            ("[00:00.00]Blue Window again\n[00:12.00]Blue window", Some(0.0)),
            ("[00:00.30]From the start\n[00:04.00]And on", Some(0.3)),
            ("[00:04.00]Music is playing for you\n[00:08.00]And for me", Some(4.0)), // it begins like a credit, and it is not
            ("Words without their times\nAnd more", None),
            ("", None),
        ] {
            assert_eq!(first_line(&m(lyrics), ""), want, "{lyrics}");
        }
        let other = "[00:05.00]From the archive\n[00:08.00]And more";
        assert_eq!(first_line(&Media::default(), other), Some(5.0));
        assert_eq!(first_line(&m("[00:03.00]Those in the file\n[00:08.00]And more"), other), Some(3.0), "the lyrics of the file come first");
    }

    #[test]
    fn how_long_one_can_talk() {
        for (at, from, want) in [(12.0, 0.0, 11.6), (12.0, 2.0, 9.6), (0.2, 0.0, 0.0), (3.0, 8.0, 0.0), (90.0, 0.0, LONG_TALK)] {
            assert!((run_up(at, from) - want).abs() < 0.001, "singing at {at}, from {from}");
        }
    }
}
