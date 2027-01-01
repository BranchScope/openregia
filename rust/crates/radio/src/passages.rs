//! The joints between the tracks of a day that has to come, one after the other. They are played by the same engine as the station, with its
//! crossfade and its character, and only when somebody asks. What people fix holds from then on: for those two tracks when they meet, or for
//! each of them whatever comes next.

use crate::engine::{Engine, sound_of};
use crate::handover::gain;
use crate::plan::{Mix, plan_mix};
use crate::queue::{cues, is_voice, overlap};
use crate::{Error, Result, hash_token, other, refuse};
use base::Time;
use data::{BroadcastConfig, Media, Passage};
use serde::Serialize;
use sound::{Event, Track, frames};
use std::collections::HashMap;
use std::io::Write;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::time::{Duration, SystemTime};
use tokio::sync::Semaphore;
use tokio::time::timeout;

/// Seconds to hear before the joint, and after it,
const AROUND: f64 = 8.0;
/// and some more that nobody hears: the processing gets used to the level of the music.
const LEAD: f64 = 10.0;
/// In one list.
const MOST: usize = 60;
/// Files, before the oldest go.
const KEPT: usize = 200;
/// The longest overlap.
const LONGEST: f64 = 30.0;
/// A track shorter than this is not eaten by the crossfade.
const SHORT: f64 = 15.0;

/// How a track of the queue begins and ends on air.
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub(crate) struct Joint {
    pub from: f64,
    pub to: f64,
    /// How long it plays together with the next one, when it was planned,
    pub long: Option<f64>,
    /// and with the one before.
    pub after: Option<f64>,
    /// How long the one before wants to play together with this one, planned or not.
    pub before: f64,
    /// The one before talks over its beginning.
    pub voice: bool,
    /// The two at its end are on the same beat,
    pub beat: bool,
    /// and the two at its beginning.
    pub beats: bool,
}

/// What a track that has been given to the station means to do at its end.
#[derive(Clone, Copy, Debug, Default)]
pub(crate) struct Leaving {
    pub mix: Option<Mix>,
    pub long: f64,
    pub voice: bool,
}

/// Whether a voice ends over the beginning of what comes after.
pub(crate) fn talks_over(m: &Media, from: f64, to: f64) -> bool {
    is_voice(&m.path) && m.start_next.is_some_and(|s| s > from && s < to)
}

impl Joint {
    /// Tells the station where a track begins and ends, how it fades and how loud it is. It returns how long it will play together with the
    /// next one.
    pub fn sound(&self, t: &mut Track, m: &Media, b: &BroadcastConfig) -> f64 {
        t.mix = self.long.unwrap_or(0.0);
        t.mix_after = self.after.filter(|_| self.beats).unwrap_or(0.0);
        t.from = self.from.max(0.0);
        t.to = if self.to < m.length { self.to } else { 0.0 };
        // Who waits for the other one to be over has nothing to come out of.
        t.fade_in = if self.after == Some(0.0) { Some(0.0) } else { m.fade_in };
        t.fade_out = m.fade_out;
        t.gain = gain(m, b);
        let usual = b.crossfade_seconds;
        let plays = self.to - self.from;
        let mut long = usual;
        // How long its beginning stays together with the one before, when it is not as long as its end.
        t.cover = None;
        if let Some(l) = self.long {
            long = l;
            t.cross = Some(long);
        } else if let Some(s) = m.start_next.filter(|s| *s > self.from && *s < self.to) {
            long = (self.to - s).min(LONGEST);
            t.cross = Some(long);
            if t.jingle && is_voice(&m.path) {
                t.talk = long;
                t.cover = Some(long.min(s - self.from).min(usual.max(0.6))); // what goes under its first words cannot be longer than the part where it talks alone
            }
        } else if t.jingle || plays < SHORT {
            long = usual.min(0.6); // as in `laps`
            t.cross = Some(long);
        }
        // What a track says about its end counts for its beginning too, and so does the crossfade of the station: when the one before wants to
        // be together for longer, it has to be told. Under a voice it is always as long as the voice says.
        if self.voice || (self.after.is_some() || !t.jingle && plays >= SHORT) && self.before > long.min(usual) {
            t.cover = Some(self.before);
        }
        long
    }
}

/// A track that goes into another one.
#[derive(Clone, Debug, Serialize)]
pub struct Meeting {
    pub at: Time,
    pub from: Side,
    pub to: Side,
    /// How long they play together.
    pub long: f64,
    /// usual, smart: as the crossfade of the station is set, beat, hand, apart: one after the other
    pub how: &'static str,
    /// Somebody decided about these two.
    pub fixed: bool,
    /// These two meet in the time that was asked for.
    pub times: i64,
}

/// One of the two tracks.
#[derive(Clone, Debug, Serialize)]
pub struct Side {
    pub media_id: i64,
    pub title: String,
    pub artist: String,
    pub jingle: bool,
    pub length: f64,
    pub r#in: f64,
    pub out: f64,
}

impl Side {
    fn of(m: &Media, j: &Joint, jingle: bool) -> Side {
        Side { media_id: m.id, title: m.title.clone(), artist: m.artist.clone(), jingle, length: m.length, r#in: j.from, out: j.to }
    }
}

/// A joint that somebody decided about, with the names of the two.
#[derive(Serialize)]
pub struct Fixed {
    #[serde(flatten)]
    pub passage: Passage,
    pub from_title: String,
    pub from_artist: String,
    pub to_title: String,
    pub to_artist: String,
}

/// A joint to listen to.
#[derive(Clone, Debug, Default)]
pub struct Ask {
    pub from: i64,
    pub to: i64,
    pub jingles: [bool; 2],
    /// On the beat, if they can.
    pub mix: bool,
    /// A choice that nobody has kept yet: out, in, long.
    pub r#try: Option<[f64; 3]>,
    /// And it would hold whatever they meet.
    pub always: bool,
}

/// One at a time: two engines together would take the processor from the station.
static HEARING: Semaphore = Semaphore::const_new(1);

/// Changes two tracks so that the first one always ends like this, and the second always begins there, whatever they meet.
fn ever_meet(a: &mut Media, b: &mut Media, p: &Passage) {
    let next = (p.out - p.long.max(0.05)).max(0.0); // where the next one starts has to be before the end
    (a.cue_out, a.start_next, b.cue_in) = (Some(p.out), Some(next), Some(p.r#in));
}

/// How a track goes into the next one: as somebody wants it, or on the beat where the playlist mixes. None: the crossfade of the station will
/// do. Where the station has none, one track always waits for the other.
pub(crate) fn plan_for(c: &BroadcastConfig, fixed: &HashMap<(i64, i64), Passage>, a: &Media, b: &Media, (from, to): (f64, f64), mix: bool) -> Option<Mix> {
    let (next_from, next_to) = cues(b, c);
    let fades = overlap(c) > 0.0;
    // The files may have changed since.
    if let Some(x) = fixed.get(&(a.id, b.id)).filter(|x| x.out > from + 1.0 && x.out <= a.length + 0.05 && x.r#in < next_to - 1.0) {
        let long = if fades { x.long.min((x.out - from) / 2.0).min((next_to - x.r#in) / 2.0) } else { 0.0 };
        return Some(Mix { next: b.id, out: x.out.min(a.length), long, start: x.r#in.max(0.0), beat: false });
    }
    if mix && fades { plan_mix(a, b, (from, to), (next_from, next_to)) } else { None }
}

/// Works out the end of a track and the beginning of the next one, as it is done for the queue, and how long they are together.
fn joint_of(c: &BroadcastConfig, a: &Media, b: &Media, jingles: [bool; 2], p: Option<Mix>) -> ([Joint; 2], [Track; 2], f64) {
    let of = |m: &Media| {
        let (from, to) = cues(m, c);
        Joint { from, to, ..Default::default() }
    };
    let (mut x, mut y) = (of(a), of(b));
    if let Some(p) = p {
        (x.to, x.long, x.beat) = (p.out, Some(p.long), p.beat);
        (y.from, y.after, y.beats) = (p.start, Some(p.long), p.beat);
    }
    let named = |id: i64, m: &Media, jingle: bool| Track { id, title: m.title.clone(), artist: m.artist.clone(), jingle, ..Default::default() };
    let (mut s, mut t) = (named(1, a, jingles[0]), named(2, b, jingles[1]));
    let mut long = x.sound(&mut s, a, c);
    (y.before, y.voice) = (long, jingles[0] && talks_over(a, x.from, x.to));
    y.sound(&mut t, b, c);
    if p.is_none() {
        long = long.min(t.cover.or(t.cross).unwrap_or(c.crossfade_seconds)); // what is short says how long it can be covered
    }
    if overlap(c) == 0.0 {
        long = 0.0;
    }
    ([x, y], [s, t], long)
}

impl Engine {
    /// The joints that somebody decided about.
    pub(crate) async fn fixed(&self) -> Arc<HashMap<(i64, i64), Passage>> {
        let read = || async {
            let l: Vec<Passage> = self.app.db.all("WHERE station_id = $1", &[&self.id]).await?;
            Ok(Arc::new(l.into_iter().map(|p| ((p.from_id, p.to_id), p)).collect()))
        };
        self.joints.get(Duration::from_secs(3600), read).await
    }

    /// Those of a part of a day, as the dress rehearsal sees it: two tracks that meet again are there once. With jingles they count as tracks.
    pub async fn meetings(&self, from: Time, to: Time, jingles: bool) -> Result<Vec<Meeting>> {
        let r = self.rehearse(from, to).await?;
        let (fixed, st) = (self.fixed().await, self.st());
        let c = &st.broadcast;
        let ids: Vec<i64> = r.items.iter().map(|x| x.media_id).filter(|id| *id != 0).collect();
        let known: HashMap<i64, Media> = self.app.db.all::<Media>("WHERE id = ANY($1)", &[&ids]).await?.into_iter().map(|m| (m.id, m)).collect();
        let counts = |k: &str| k == "track" || jingles && k == "jingle";
        let mut out: Vec<Meeting> = vec![];
        let mut seen: HashMap<_, usize> = HashMap::new();
        for w in r.items.windows(2) {
            let (x, y) = (&w[0], &w[1]);
            if x.cut || !counts(x.kind) || !counts(y.kind) {
                continue;
            }
            let (Some(a), Some(b)) = (known.get(&x.media_id), known.get(&y.media_id)) else { continue };
            let mix = x.mixes && y.mixes && x.kind == "track" && y.kind == "track";
            if let Some(n) = seen.get::<(i64, i64, bool)>(&(a.id, b.id, mix)) {
                out[*n].times += 1;
                continue;
            }
            if out.len() == MOST {
                continue;
            }
            seen.insert((a.id, b.id, mix), out.len());
            let sides = [x.kind == "jingle", y.kind == "jingle"];
            let ([p, q], _, long) = joint_of(c, a, b, sides, plan_for(c, &fixed, a, b, cues(a, c), mix));
            let by_hand = fixed.contains_key(&(a.id, b.id));
            let how = match () {
                () if p.beat => "beat",
                () if by_hand => "hand",
                () if long == 0.0 => "apart",
                () if c.crossfade_type == "smart" => "smart",
                () => "usual",
            };
            out.push(Meeting { at: y.at, from: Side::of(a, &p, sides[0]), to: Side::of(b, &q, sides[1]), long, how, fixed: by_hand, times: 1 });
        }
        Ok(out)
    }

    /// Whether two tracks can go one into the other like this.
    pub async fn check_passage(&self, p: &mut Passage) -> Result<(Media, Media)> {
        let (a, b) = self.two(p.from_id, p.to_id).await?;
        if [p.out, p.r#in, p.long].iter().any(|v| v.is_nan() || *v < 0.0) {
            refuse!("invalid_data");
        }
        let c = &self.st().broadcast;
        let (from, to) = (cues(&a, c).0, cues(&b, c).1);
        p.out = p.out.min(a.length);
        if p.out < from + 2.0 || p.r#in > to - 2.0 {
            refuse!("leave_at_least_two_seconds_of_each_track");
        }
        if p.long > LONGEST || p.long > (p.out - from) / 2.0 || p.long > (to - p.r#in) / 2.0 {
            refuse!("they_cannot_play_together_for_so_long");
        }
        Ok((a, b))
    }

    /// A pair of tracks of the station.
    async fn two(&self, from: i64, to: i64) -> Result<(Media, Media)> {
        let one = async |id: i64| self.app.db.one::<Media>("WHERE storage_id = $1 AND id = $2", &[&self.st().media_storage_id, &id]).await?.ok_or(Error::Missing);
        Ok((one(from).await?, one(to).await?))
    }

    /// Keeps how a track goes into another one: when the two meet, or always.
    pub async fn fix_passage(&self, mut p: Passage, always: bool) -> Result<()> {
        let (mut a, mut b) = self.check_passage(&mut p).await?;
        let tx = self.app.db.begin().await?;
        tx.run("DELETE FROM passages WHERE station_id = $1 AND from_id = $2 AND to_id = $3", &[&self.id, &a.id, &b.id]).await?;
        if always {
            ever_meet(&mut a, &mut b, &p);
            tx.update(&mut a, &["cue_out", "start_next"]).await?;
            tx.update(&mut b, &["cue_in"]).await?;
        } else {
            tx.insert(&mut Passage { id: 0, station_id: self.id, created_at: Time::now(), ..p }).await?;
        }
        tx.commit().await?;
        self.mark_dirty().await;
        Ok(())
    }

    /// Gives a joint back to the automatic choice.
    pub async fn free_passage(&self, id: i64) -> Result<()> {
        let n = self.app.db.run("DELETE FROM passages WHERE station_id = $1 AND id = $2", &[&self.id, &id]).await?;
        self.mark_dirty().await;
        if n == 0 { Err(Error::Missing) } else { Ok(()) }
    }

    pub async fn fixed_joints(&self) -> Result<Vec<Fixed>> {
        let sql = "SELECT p.id, a.title, a.artist, b.title, b.artist FROM passages p JOIN media a ON a.id = p.from_id JOIN media b ON b.id = p.to_id
			WHERE p.station_id = $1 ORDER BY p.created_at DESC, p.id DESC LIMIT 500";
        let rows = self.app.db.rows(sql, &[&self.id]).await?;
        let mut all: HashMap<i64, Passage> = self.app.db.all::<Passage>("WHERE station_id = $1", &[&self.id]).await?.into_iter().map(|p| (p.id, p)).collect();
        Ok((rows.iter())
            .filter_map(|r| Some(Fixed { passage: all.remove(&r.get(0))?, from_title: r.get(1), from_artist: r.get(2), to_title: r.get(3), to_artist: r.get(4) }))
            .collect())
    }

    /// Makes the sound of a joint, or finds it already made. The file is an MP3, and the joint is `AROUND` seconds into it.
    pub async fn hear_joint(&self, h: Ask) -> Result<PathBuf> {
        let (mut a, mut b) = self.two(h.from, h.to).await?;
        let st = self.st();
        let c = &st.broadcast;
        let plan = match h.r#try {
            None => plan_for(c, &*self.fixed().await, &a, &b, cues(&a, c), h.mix),
            Some([out, r#in, long]) => {
                let mut p = Passage { from_id: h.from, to_id: h.to, out, r#in, long, ..Default::default() };
                self.check_passage(&mut p).await?;
                if h.always {
                    ever_meet(&mut a, &mut b, &p);
                    None
                } else {
                    Some(Mix { next: b.id, out: p.out, long: if self.overlap() == 0.0 { 0.0 } else { p.long }, start: p.r#in, beat: false })
                }
            }
        };
        let (joints, mut tracks, long) = joint_of(c, &a, &b, h.jingles, plan);
        // Only the end of one and the beginning of the other.
        let lead = if matches!(&*c.processing, "" | "none") { 0.0 } else { LEAD };
        let begin = joints[0].from.max(joints[0].to - long - AROUND - lead);
        let skip = (joints[0].to - long - AROUND - begin).max(0.0);
        tracks[0].from = begin;
        tracks[1].to = joints[1].to.min(joints[1].from + long + AROUND + c.crossfade_seconds);
        let sound = sound_of(c);
        let file = |m: &Media| (m.unique_id.clone(), m.mtime, m.size);
        let key = hash_token(&format!("{tracks:?} {:?} {:?} {sound:?} {skip}", file(&a), file(&b)));
        let dir = self.app.path("tmp/joints");
        let to = dir.join(format!("{}-{}.mp3", self.id, &key[..24]));
        if let Ok(f) = std::fs::File::open(&to) {
            let _ = f.set_modified(SystemTime::now());
            return Ok(to);
        }
        let make = async {
            let d = self.app.driver(a.storage_id).await?;
            for (t, m) in tracks.iter_mut().zip([&a, &b]) {
                let Ok(Ok(f)) = timeout(Duration::from_secs(40), d.local(&m.path)).await else { refuse!("the_track_name_cannot_be_read", "name" = &m.title) };
                t.file = f.to_string_lossy().into_owned();
            }
            let _one = HEARING.acquire().await.map_err(other)?;
            tokio::fs::create_dir_all(&dir).await?;
            let (pcm, mp3) = (dir.join("work.pcm"), dir.join("work.mp3"));
            let (raw, much) = (pcm.clone(), skip + 2.0 * AROUND + long);
            tokio::task::spawn_blocking(move || play(sound, tracks, much, &raw)).await.map_err(other)??;
            let (from, rate) = (format!("{skip:.3}"), sound::RATE.to_string());
            let args = ["-nostdin", "-v", "error", "-f", "s16le", "-ar", &rate, "-ac", "2", "-ss", &from, "-i"];
            let (raw, made) = (pcm.to_string_lossy(), mp3.to_string_lossy());
            files::run("ffmpeg", Duration::from_secs(60), args.into_iter().chain([&*raw, "-c:a", "libmp3lame", "-b:a", "160k", "-y", &*made])).await?;
            tokio::fs::rename(&mp3, &to).await?;
            let _ = tokio::fs::remove_file(&pcm).await;
            tidy(&dir);
            Ok(())
        };
        match timeout(Duration::from_secs(90), make).await.unwrap_or_else(|_| Err(other("too slow"))) {
            Ok(()) => Ok(to),
            Err(e @ Error::Said(_)) => Err(e),
            Err(e) => {
                tracing::warn!(station = self.id, err = %e, "a joint could not be made");
                refuse!("this_joint_could_not_be_made")
            }
        }
    }
}

/// Plays two tracks as fast as the processor can, and writes what would be heard.
fn play(s: sound::Settings, tracks: [Track; 2], seconds: f64, to: &Path) -> Result<()> {
    let mut e = sound::Engine::new(s, true);
    let mut left = tracks.into_iter();
    let mut out = std::io::BufWriter::new(std::fs::File::create(to)?);
    let (mut piece, mut events) = ([[0.0f32; 2]; sound::RATE / 100], vec![]);
    let mut done = 0;
    while done < frames(seconds) {
        e.render(&mut piece, &mut events);
        for x in events.drain(..) {
            match x {
                Event::Want(n) => e.load(n, left.next()),
                Event::Failed { why, .. } => return Err(other(why)),
                _ => {}
            }
        }
        if done == 0 && !e.on_tracks() {
            continue; // the first one is being opened
        }
        for v in piece.iter().flatten() {
            out.write_all(&((v.clamp(-1.0, 1.0) * 32767.0) as i16).to_le_bytes())?;
        }
        done += piece.len();
    }
    Ok(out.flush()?)
}

/// Leaves the files of the last day, and not too many of them.
fn tidy(dir: &Path) {
    let Ok(l) = std::fs::read_dir(dir) else { return };
    let mut files: Vec<(SystemTime, PathBuf)> =
        l.flatten().filter_map(|f| f.metadata().ok().filter(|m| m.is_file()).and_then(|m| Some((m.modified().ok()?, f.path())))).collect();
    files.sort_by_key(|f| std::cmp::Reverse(f.0));
    for (i, (at, f)) in files.iter().enumerate() {
        if i >= KEPT || at.elapsed().is_ok_and(|e| e > Duration::from_secs(24 * 3600)) {
            let _ = std::fs::remove_file(f);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn config() -> BroadcastConfig {
        BroadcastConfig { crossfade_type: "normal".into(), crossfade_seconds: 3.0, ..Default::default() }
    }

    /// A joint as somebody wants it has to say so to both tracks: the shorter of the two decides.
    #[test]
    fn what_a_joint_tells_the_station() {
        let c = config();
        let of = |from_id, to_id, out, r#in, long| ((from_id, to_id), Passage { from_id, to_id, out, r#in, long, ..Default::default() });
        let fixed = HashMap::from([of(1, 2, 170.0, 4.0, 8.0), of(2, 1, 999.0, 0.0, 2.0)]);
        let one = Media { id: 1, length: 180.0, ..Default::default() };
        let two = Media { id: 2, length: 200.0, ..Default::default() };
        let planned = |a: &Media, b: &Media| plan_for(&c, &fixed, a, b, cues(a, &c), false);

        let (_, [a, b], long) = joint_of(&c, &one, &two, [false; 2], planned(&one, &two));
        assert_eq!((long, a.to, a.cross, a.mix), (8.0, 170.0, Some(8.0), 8.0));
        assert_eq!((b.from, b.cover, b.mix_after), (4.0, Some(8.0), 0.0), "they are not on the beat");
        // The file is not the one of that time: the joint goes back to the usual one.
        assert_eq!(planned(&two, &one), None);
        let (_, [a, b], long) = joint_of(&c, &two, &one, [false; 2], None);
        assert_eq!((long, a.to, a.cross, a.mix, b.from, b.cover), (3.0, 0.0, None, 0.0, 0.0, None), "a usual joint says nothing new");
        // One after the other, without a hole and without a fade.
        let apart = Mix { next: 2, out: 180.0, long: 0.0, start: 1.0, beat: false };
        let (_, [a, b], long) = joint_of(&c, &one, &two, [false; 2], Some(apart));
        assert_eq!((long, a.cross, a.mix, b.fade_in, b.cover), (0.0, Some(0.0), 0.0, Some(0.0), None));
        // A jingle still covers little.
        let jingle = Media { id: 3, length: 6.0, ..Default::default() };
        assert_eq!(joint_of(&c, &one, &jingle, [false, true], None).2, 0.6);
        // A point where the next one starts, earlier than the crossfade: the next one has to be told too.
        let early = Media { start_next: Some(168.0), ..one };
        let (_, [_, b], long) = joint_of(&c, &early, &two, [false; 2], None);
        assert_eq!((long, b.cover), (12.0, Some(12.0)));
    }

    #[test]
    fn whatever_they_meet() {
        for long in [0.0, 5.0] {
            let (mut a, mut b) = (Media { length: 100.0, ..Default::default() }, Media { length: 90.0, ..Default::default() });
            ever_meet(&mut a, &mut b, &Passage { out: 95.0, r#in: 2.0, long, ..Default::default() });
            let (from, to) = cues(&a, &config());
            let got = Joint { from, to, ..Default::default() }.sound(&mut Track::default(), &a, &config());
            assert!(to == 95.0 && cues(&b, &config()).0 == 2.0 && (got - long.max(0.05)).abs() < 0.001, "{long} s: ends at {to}, together for {got}");
        }
    }
}
