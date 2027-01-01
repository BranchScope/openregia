//! The practice studio. A new DJ uses the desk of the real one, and the sound stays in their browser: nothing here knows the engine of the
//! sound. What arrives at the end is a recording to hear again, and the voice alone, which is only measured.

use crate::{App, Noted, Result, other, refuse};
use base::Time;
use data::{Media, Practice, PracticePoint, PracticeReport, PracticeTrack, Station};
use files::LOOKS;
use std::collections::HashMap;
use std::path::{Path, PathBuf};
use std::time::Duration;

/// Days before it is deleted.
pub const DAYS: i64 = 30;
/// Seconds of one practice.
const MOST: f64 = 7200.0;
/// Of one person.
pub const KEPT: i64 = 30;

/// dBFS of somebody who talks: too low, too loud, and as it should be.
const LOW: f64 = -27.0;
const LOUD: f64 = -12.0;
const GOOD: f64 = -19.0;
/// dB that the voice needs over what plays under it.
const OVER: f64 = 4.0;
/// dBFS and seconds of a hole.
const DEAD: f64 = -55.0;
const HOLE: f64 = 2.5;
/// Seconds: the end of a track is made to be talked over.
const TAIL: f64 = 30.0;
/// Seconds before the singing: right on time.
const JUST: f64 = 3.0;
/// Measures per second.
const RATE: usize = 10;

/// A track that was heard, with what is known of it.
#[derive(Clone, Debug, Default)]
struct Sung {
    track: PracticeTrack,
    /// Of the whole track. 0: nobody knows whether somebody sings.
    length: f64,
    /// None: nobody sings, or nobody knows.
    sings: Option<f64>,
}

impl App {
    fn practice_file(&self, id: i64, what: &str) -> PathBuf {
        self.path("practice").join(format!("{id}{what}"))
    }

    /// What people hear again.
    pub fn practice_path(&self, id: i64) -> PathBuf {
        self.practice_file(id, ".mp3")
    }

    /// Takes what a browser recorded: everything together, and the voice alone. It is measured later, one at a time.
    pub async fn add_practice(&self, p: &mut Practice, sound: &Path, voice: &Path) -> Result<()> {
        tokio::fs::create_dir_all(self.path("practice")).await?;
        for f in [sound, voice] {
            let Ok(i) = files::probe(f).await else { refuse!("the_recording_cant_be_read") };
            if i.duration > MOST + 60.0 {
                refuse!("a_practice_lasts_two_hours_at_most");
            }
            if f == sound {
                p.length = tenth(i.duration);
            }
        }
        p.state = "measuring".into();
        self.db.insert(p).await?;
        for (f, what) in [(sound, ".sound"), (voice, ".voice")] {
            if let Err(e) = tokio::fs::rename(f, self.practice_file(p.id, what)).await {
                self.drop_practice(p.id).await?;
                return Err(e.into());
            }
        }
        let me = self.arc();
        tokio::spawn(async move { me.measure_practices().await.noted("the practices") });
        Ok(())
    }

    /// Does those that wait, and those that a restart interrupted.
    pub(crate) async fn measure_practices(&self) -> Result<()> {
        let _one = self.practicing.lock().await;
        while let Some(mut p) = self.db.one::<Practice>("WHERE state = 'measuring' ORDER BY id", &[]).await? {
            let half = Duration::from_secs(1800);
            let done = tokio::time::timeout(half, self.measure_practice(&p)).await.unwrap_or_else(|_| Err(other("it takes too long")));
            p.state = match done {
                Ok(r) => {
                    p.report = Some(r);
                    "ready".into()
                }
                Err(e) => {
                    tracing::warn!(practice = p.id, error = %e, "a practice could not be measured");
                    "failed".into()
                }
            };
            let there = self.db.count::<Practice>("WHERE id = $1", &[&p.id]).await? > 0;
            if there {
                self.db.update(&mut p, &["state", "report"]).await?;
                for what in [".sound", ".voice"] {
                    let _ = tokio::fs::remove_file(self.practice_file(p.id, what)).await;
                }
            } else {
                self.drop_practice(p.id).await?; // deleted in the meantime
            }
            self.bus.tell(p.station_id, "practice", &serde_json::json!({"id": p.id}), false);
        }
        Ok(())
    }

    async fn measure_practice(&self, p: &Practice) -> Result<PracticeReport> {
        let sound = self.practice_file(p.id, ".sound");
        files::convert(&sound, &self.practice_path(p.id), "mp3", 128).await?;
        let (mix, voice) = (files::loud(&sound).await?, files::loud(&self.practice_file(p.id, ".voice")).await?);
        Ok(study(&mix, &voice, &self.sung(p).await?))
    }

    /// Adds to what played where the singing starts.
    async fn sung(&self, p: &Practice) -> Result<Vec<Sung>> {
        let Some(st) = self.db.get::<Station>(p.station_id).await? else { return Ok(vec![]) };
        let ids: Vec<i64> = p.tracks.iter().map(|t| t.media_id).collect();
        let ms: Vec<Media> = self.db.all("WHERE id = ANY($1) AND storage_id = $2", &[&ids, &st.media_storage_id]).await?;
        let known: HashMap<i64, _> = ms.iter().zip(self.singing_of_all(&ms).await?).map(|(m, s)| (m.id, (m.length, s))).collect();
        let of = |t: &PracticeTrack| {
            let (length, sings) = known.get(&t.media_id).map_or((0.0, None), |(length, s)| (if s.from.is_empty() { 0.0 } else { *length }, s.at));
            Sung { track: t.clone(), length, sings }
        };
        Ok(p.tracks.iter().map(of).collect())
    }

    /// Deletes a practice with its recording, for good: it is the voice of a person.
    pub async fn drop_practice(&self, id: i64) -> Result<()> {
        self.db.delete::<Practice>(id).await?;
        for what in [".mp3", ".sound", ".voice"] {
            let _ = tokio::fs::remove_file(self.practice_file(id, what)).await;
        }
        Ok(())
    }

    /// Does it for all those of a person or of a station.
    pub async fn drop_practices(&self, which: &str, args: &[&(dyn data::ToSql + Sync)]) -> Result<()> {
        for id in self.db.list::<i64>(&format!("SELECT id FROM practices WHERE {which}"), args).await? {
            self.drop_practice(id).await?;
        }
        Ok(())
    }

    /// Deletes the old ones, and the recordings left without a row.
    pub(crate) async fn tend_practices(&self) -> Result<()> {
        self.drop_practices("created_at < $1", &[&Time::now().days(-DAYS)]).await?;
        let Ok(mut l) = tokio::fs::read_dir(self.path("practice")).await else { return Ok(()) };
        while let Some(f) = l.next_entry().await? {
            let old = f.metadata().await.and_then(|m| m.modified()).ok().and_then(|t| t.elapsed().ok()).is_some_and(|t| t.as_secs() > 3600);
            let id = f.path().file_stem().and_then(|s| s.to_str()?.parse::<i64>().ok());
            if let (true, Some(id)) = (old, id)
                && self.db.count::<Practice>("WHERE id = $1", &[&id]).await? == 0
            {
                let _ = tokio::fs::remove_file(f.path()).await;
            }
        }
        Ok(())
    }
}

/// Compares everything that was heard with the voice alone. Both recordings begin together.
fn study(mix: &[f64], voice: &[f64], tracks: &[Sung]) -> PracticeReport {
    let (all, mut said) = (slower(mix), slower(voice));
    said.resize(all.len(), 0.0);
    let rest: Vec<f64> = all.iter().zip(&said).map(|(a, s)| (a * a - s * s).max(0.0).sqrt()).collect();
    let mut points: Vec<PracticePoint> = vec![];
    let mut add = |kind: &str, at: f64, long: f64, db: f64, title: &str| {
        points.push(PracticePoint { kind: kind.into(), at: tenth(at), r#for: tenth(long), db: tenth(db), title: title.into() });
    };
    let gate = gate(&said);
    let talks = talks(&said, gate);
    let (mut power, mut count) = (0.0, 0.0);
    for &(from, to) in &talks {
        let (mut own, mut under, mut heard) = (0.0, 0.0, 0.0);
        for i in (from..to).filter(|i| said[*i] > gate) {
            (own, under, heard) = (own + said[i] * said[i], under + rest[i] * rest[i], heard + 1.0);
        }
        (power, count) = (power + own, count + heard);
        let (level, music) = (decibels((own / heard).sqrt()), decibels((under / heard).sqrt()));
        let (at, long) = (seconds(from), seconds(to - from));
        if level < LOW {
            add("low", at, long, GOOD - level, "");
        } else if level > LOUD {
            add("loud", at, long, level - GOOD, "");
        } else if level - music < OVER {
            add("covered", at, long, level - music, "");
        }
    }
    let mut unknown = std::collections::HashSet::new();
    for Sung { track: t, length, sings } in tracks {
        let Some(sung) = sings else {
            if *length == 0.0 {
                unknown.insert(t.media_id);
            }
            continue;
        };
        let sings = t.from.max(t.from + sung - t.at);
        let until = t.to.min(t.from + length - t.at - TAIL);
        let began = *sung >= t.at; // the beginning of the singing was heard
        for &(from, to) in &talks {
            let here = from.max((sings * RATE as f64) as usize + 2)..to.min((until.max(0.0) * RATE as f64) as usize);
            let (mut over, mut first) = (0, None);
            for i in here.filter(|i| said[*i] > gate) {
                over += 1;
                first.get_or_insert(i);
            }
            let end = seconds(to);
            if let Some(f) = first.filter(|_| seconds(over) >= 0.5) {
                add("sung", seconds(f), seconds(over), 0.0, &t.title);
            } else if began && seconds(from) >= t.from - 10.0 && end > t.from && end <= sings + 0.5 && sings - end <= JUST && sings < t.to {
                add("just", seconds(from), (sings - end).max(0.0), 0.0, &t.title);
            }
        }
    }
    points.extend(holes(&all));
    points.sort_by(|a, b| a.at.total_cmp(&b.at));
    PracticeReport {
        talk: tenth(count / RATE as f64),
        voice: if count > 0.0 { tenth(decibels((power / count).sqrt())) } else { 0.0 },
        voices: picture(&said),
        music: picture(&rest),
        unknown: unknown.len() as i64,
        points,
    }
}

fn seconds(measures: usize) -> f64 {
    measures as f64 / RATE as f64
}

fn tenth(v: f64) -> f64 {
    (v * 10.0).round() / 10.0
}

fn decibels(v: f64) -> f64 {
    20.0 * (v.max(1.0) / 32768.0).log10()
}

/// Fewer measures: RATE a second.
fn slower(l: &[f64]) -> Vec<f64> {
    l.chunks(LOOKS as usize / RATE).map(|p| (p.iter().map(|v| v * v).sum::<f64>() / p.len() as f64).sqrt()).collect()
}

/// How loud the microphone has to be to say that somebody talks: 10 dB over its own noise, which is heard in the pauses.
fn gate(said: &[f64]) -> f64 {
    let mut on: Vec<f64> = said.iter().copied().filter(|v| decibels(*v) >= -75.0).collect(); // otherwise the microphone was closed
    if on.is_empty() {
        return f64::INFINITY;
    }
    on.sort_by(f64::total_cmp);
    let mut noise = decibels(on[on.len() / 10]);
    if noise > LOW - 10.0 {
        noise = -55.0; // never a pause
    }
    10f64.powf((noise + 10.0).clamp(-55.0, -40.0) / 20.0) * 32768.0
}

/// Joins what is said without long pauses. A cough is not talking.
fn talks(said: &[f64], gate: f64) -> Vec<(usize, usize)> {
    let mut out: Vec<(usize, usize)> = vec![];
    for (i, _) in said.iter().enumerate().filter(|(_, v)| **v > gate) {
        match out.last_mut() {
            Some(x) if i - x.1 <= RATE => x.1 = i + 1,
            _ => out.push((i, i + 1)),
        }
    }
    out.retain(|x| x.1 - x.0 >= RATE / 2);
    out
}

/// The silences between the first sound and the last one.
fn holes(all: &[f64]) -> Vec<PracticePoint> {
    let heard: Vec<usize> = (0..all.len()).filter(|i| decibels(all[*i]) >= DEAD).collect();
    let hole = |w: &[usize]| {
        let long = seconds(w[1] - w[0] - 1);
        (long >= HOLE).then(|| PracticePoint { kind: "silence".into(), at: seconds(w[0] + 1), r#for: tenth(long), ..Default::default() })
    };
    heard.windows(2).filter_map(hole).collect()
}

/// The loudest measure of each of up to 600 pieces, from -60 dB (0) to full scale (100).
fn picture(l: &[f64]) -> Vec<i64> {
    let top = |p: &[f64]| ((decibels(p.iter().copied().fold(0.0, f64::max)) + 60.0).max(0.0) / 60.0 * 100.0).round() as i64;
    l.chunks(l.len().div_ceil(600).max(1)).map(top).collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    const QUIET: f64 = -120.0;

    /// What `files::loud` would give: each piece is seconds and dBFS.
    fn levels(pieces: &[(f64, f64)]) -> Vec<f64> {
        pieces.iter().flat_map(|(s, db)| std::iter::repeat_n(10f64.powf(db / 20.0) * 32768.0, (s * LOOKS) as usize)).collect()
    }

    fn song(from: f64, to: f64, at: f64, length: f64, sings: Option<f64>) -> Vec<Sung> {
        vec![Sung { track: PracticeTrack { media_id: 1, title: "Song".into(), from, to, at, ..Default::default() }, length, sings }]
    }

    fn point(kind: &str, at: f64, long: f64, db: f64, title: &str) -> PracticePoint {
        PracticePoint { kind: kind.into(), at, r#for: long, db, title: title.into() }
    }

    #[test]
    fn what_is_found() {
        let music = |db| levels(&[(60.0, db)]);
        let voice = |db| levels(&[(10.0, QUIET), (8.0, db), (42.0, QUIET)]);
        for (name, music, voice, tracks, want, unknown) in [
            ("a good break", music(-28.0), voice(-19.0), vec![], vec![], 0),
            ("low", music(-45.0), voice(-33.0), vec![], vec![point("low", 10.0, 8.0, 14.0, "")], 0),
            ("too loud", music(-28.0), voice(-8.0), vec![], vec![point("loud", 10.0, 8.0, 11.0, "")], 0),
            ("covered", music(-18.0), voice(-19.0), vec![], vec![point("covered", 10.0, 8.0, -1.0, "")], 0),
            ("over the singing", music(-28.0), voice(-19.0), song(5.0, 60.0, 0.0, 200.0, Some(9.0)), vec![point("sung", 14.2, 3.8, 0.0, "Song")], 0),
            ("right before it", music(-28.0), voice(-19.0), song(5.0, 60.0, 2.0, 200.0, Some(16.0)), vec![point("just", 10.0, 1.0, 0.0, "Song")], 0),
            (
                "the end is there to be talked over",
                music(-28.0),
                levels(&[(40.0, QUIET), (8.0, -19.0), (12.0, QUIET)]),
                song(0.0, 60.0, 140.0, 200.0, Some(9.0)),
                vec![],
                0,
            ),
            ("nobody knows where it starts", music(-28.0), music(QUIET), song(0.0, 60.0, 0.0, 0.0, None), vec![], 1),
            ("nobody sings", music(-28.0), music(-19.0), song(0.0, 60.0, 0.0, 200.0, None), vec![], 0),
            (
                "a hole",
                levels(&[(5.0, QUIET), (20.0, -20.0), (6.0, QUIET), (20.0, -20.0), (9.0, QUIET)]),
                music(QUIET),
                vec![],
                vec![point("silence", 25.0, 6.0, 0.0, "")],
                0,
            ),
            (
                "a whisper after a shout",
                music(-50.0),
                levels(&[(5.0, -8.0), (10.0, -60.0), (5.0, -36.0), (40.0, -60.0)]),
                vec![],
                vec![point("loud", 0.0, 5.0, 11.0, ""), point("low", 15.0, 5.0, 17.0, "")],
                0,
            ),
            ("an open microphone", music(-28.0), music(-58.0), vec![], vec![], 0),
        ] {
            let mix: Vec<f64> = music.iter().zip(&voice).map(|(a, b)| a.hypot(*b)).collect();
            let r = study(&mix, &voice, &tracks);
            let near = |g: &PracticePoint, w: &PracticePoint| {
                g.kind == w.kind && g.title == w.title && (g.at - w.at).abs() < 0.2 && (g.r#for - w.r#for).abs() < 0.35 && (g.db - w.db).abs() < 0.5
            };
            assert!(r.points.len() == want.len() && r.unknown == unknown && r.points.iter().zip(&want).all(|(g, w)| near(g, w)), "{name}: {r:?}");
        }
    }

    #[test]
    fn a_long_one_and_nothing() {
        let r = study(&levels(&[(3600.0, -20.0)]), &levels(&[(3600.0, QUIET)]), &[]);
        assert_eq!((r.voices.len(), r.music.len(), r.voices[0], r.music[0], r.talk, r.voice), (600, 600, 0, 67, 0.0, 0.0));
        assert!(study(&[], &[], &[]).points.is_empty());
    }
}
