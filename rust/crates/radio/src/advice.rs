//! Advice: what the last weeks of listening suggest to change.
//!
//! Everything rests on one question: how many people go away while something is on, against how many would have gone away anyway at that hour
//! with that many people listening. Chance alone makes some tracks look bad, the more so on a small radio: only what chance can hardly explain
//! is told, and always with the numbers it comes from.

use crate::tasks::listen_span;
use crate::{App, Engine, Result};
use base::schedule;
use data::{ScheduleItem, Show, Time};
use jiff::tz::TimeZone;
use serde::{Deserialize, Serialize};
use std::borrow::Cow;
use std::collections::HashMap;
use std::hash::Hash;
use std::sync::Arc;
use std::time::Duration;

pub(crate) const DAYS: i64 = 60;
/// People who left: with fewer, no advice.
pub(crate) const LEAST: i64 = 100;
const MOST: usize = 12;
/// How far from what is expected, in standard deviations. Hundreds of tracks are compared at the same time, and every kind of music in every
/// hour of the week: with the usual 2 some would be blamed by chance every day.
const SURE: f64 = 3.3;
const SURE_OF_AN_HOUR: f64 = 4.0;

#[derive(Clone, Debug, Default, Serialize)]
pub struct Advice {
    pub days: i64,
    /// People who went away, all together.
    pub left: i64,
    pub needed: i64,
    /// The statistics of the listeners are turned off.
    pub off: bool,
    pub tips: Vec<Tip>,
    pub made_at: Time,
}

/// A piece of advice, with its reason.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Tip {
    /// song_loses, song_keeps, playlist_loses, playlist_keeps, genre_more, genre_less, ads, jingles, voices, live_loses, live_keeps, empty_peak
    pub kind: Cow<'static, str>,
    pub name: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub artist: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub id: Option<i64>,
    /// 0 Sunday. -1: every day.
    pub day: i64,
    /// -1: always.
    pub hour: i64,
    pub left: i64,
    pub expected: f64,
    pub plays: i64,
    /// How much of that hour it has now, 0-1.
    pub share: f64,
    /// Listening, on average.
    pub people: f64,
    #[serde(skip)]
    sure: f64,
}

/// A track that went on air, with who went away meanwhile.
#[derive(Clone, Debug, Default)]
pub(crate) struct Aired {
    id: i64,
    song_id: String,
    media: Option<i64>,
    playlist: Option<i64>,
    streamer: Option<i64>,
    campaign: Option<i64>,
    announcement: Option<i64>,
    visible: bool,
    title: String,
    artist: String,
    genre: String,
    playlist_name: String,
    pub started_at: Time,
    minutes: f64,
    /// Listening, on average.
    heads: f64,
    left: i64,
    /// The most who went away in the same second.
    burst: i64,
}

/// Players keep some seconds in reserve, and it takes a moment to turn a radio off: who goes away in the first seconds of a track was hearing
/// the one before. Whoever is back within two minutes never went away: a tunnel, a change of network.
/// The listeners of the period are read once: looking for the same person again in the whole archive took minutes.
const LOST: &str = "WITH s AS MATERIALIZED (SELECT id, hash, device, started_at, ended_at FROM listeners
        WHERE station_id = $1 AND started_at < $3::timestamptz + interval '2 minutes' AND (ended_at IS NULL OR ended_at >= $2)),
    gone AS (SELECT l.ended_at, count(*) OVER (PARTITION BY date_trunc('second', l.ended_at)) AS same FROM s l
        WHERE l.ended_at >= $2 AND l.ended_at < $3 AND l.device <> 'bot' AND l.ended_at - l.started_at > interval '30 seconds' AND NOT EXISTS (
            SELECT 1 FROM s n WHERE n.hash = l.hash AND n.hash <> '' AND n.id <> l.id
                AND n.started_at > l.started_at AND n.started_at < l.ended_at + interval '2 minutes' AND coalesce(n.ended_at, now()) > l.ended_at))
    SELECT h.id, count(*), max(g.same) FROM gone g CROSS JOIN LATERAL (SELECT id FROM song_histories
        WHERE station_id = $1 AND started_at <= g.ended_at - interval '5 seconds' ORDER BY started_at DESC LIMIT 1) h GROUP BY h.id";
const AIRED: &str = "SELECT h.id, h.song_id, h.media_id, h.playlist_id, h.streamer_id, h.campaign_id, h.announce_id, h.visible, h.title, h.artist,
        coalesce(m.genre, ''), coalesce(p.name, ''), h.started_at, (extract(epoch FROM h.ended_at - h.started_at) / 60)::float8, ((h.listeners_start + h.listeners_end) / 2.0)::float8
    FROM song_histories h LEFT JOIN media m ON m.id = h.media_id LEFT JOIN playlists p ON p.id = h.playlist_id
    WHERE h.station_id = $1 AND h.started_at >= $2 AND h.started_at < $3 AND h.ended_at IS NOT NULL ORDER BY h.started_at";

impl Engine {
    /// Reads the last weeks again at most once an hour.
    pub async fn advice(&self) -> Arc<Advice> {
        self.advised.get(Duration::from_secs(3600), || async { Ok(Arc::new(self.advise().await?)) }).await
    }

    async fn advise(&self) -> Result<Advice> {
        let now = Time::now();
        let mut a = Advice { days: DAYS, needed: LEAST, made_at: now, off: self.app.settings().analytics_level == "none", ..Default::default() };
        if a.off {
            return Ok(a);
        }
        (a.left, a.tips) = advise(self.what_aired(now.days(-DAYS), now).await?, &self.zone());
        if a.left >= LEAST {
            a.tips.extend(self.empty_peak(now).await?);
        }
        Ok(a)
    }

    /// Every track of a period, with how many people went away during it.
    pub(crate) async fn what_aired(&self, from: Time, to: Time) -> Result<Vec<Aired>> {
        let lost: HashMap<i64, (i64, i64)> = self.app.db.rows(LOST, &[&self.id, &from, &to]).await?.iter().map(|r| (r.get(0), (r.get(1), r.get(2)))).collect();
        let rows = self.app.db.rows(AIRED, &[&self.id, &from, &to]).await?;
        let read = |r: &data::Row| {
            let id = r.get(0);
            let (left, burst) = lost.get(&id).copied().unwrap_or_default();
            Aired {
                id,
                song_id: r.get(1),
                media: r.get(2),
                playlist: r.get(3),
                streamer: r.get(4),
                campaign: r.get(5),
                announcement: r.get(6),
                visible: r.get(7),
                title: r.get(8),
                artist: r.get(9),
                genre: r.get(10),
                playlist_name: r.get(11),
                started_at: r.get(12),
                minutes: r.get(13),
                heads: r.get(14),
                left,
                burst,
            }
        };
        Ok(rows.iter().map(read).collect())
    }

    /// The hour of the week with most people, in the weeks before a day, and nobody at the microphone.
    pub(crate) async fn empty_peak(&self, until: Time) -> Result<Option<Tip>> {
        let (db, zone) = (&self.app.db, self.zone());
        let sql = "SELECT moment, avg::float8 FROM analytics WHERE station_id = $1 AND period = 'hour' AND moment >= $2 AND moment < $3";
        let rows = db.rows(sql, &[&self.id, &until.days(-DAYS), &until]).await?;
        let mut sums: HashMap<(i64, i64), (f64, i64)> = HashMap::new();
        let mut all = 0.0;
        for r in &rows {
            let (at, avg): (Time, f64) = (r.get(0), r.get(1));
            let s = sums.entry(slot(at, &zone)).or_default();
            *s = (s.0 + avg, s.1 + 1);
            all += avg;
        }
        let (mut best, mut most) = ((0, 0), 0.0);
        for (s, (v, n)) in sums {
            let v = v / n as f64;
            if n >= 4 && (v > most || v == most && s < best) {
                (best, most) = (s, v);
            }
        }
        if most < 5.0 || most < 1.5 * all / rows.len().max(1) as f64 {
            return Ok(None);
        }
        let mut items: Vec<ScheduleItem> = db.all("WHERE streamer_id IN (SELECT id FROM streamers WHERE station_id = $1 AND is_active) ORDER BY id", &[&self.id]).await?;
        for sh in db.all::<Show>("WHERE station_id = $1 AND is_enabled ORDER BY id", &[&self.id]).await? {
            items.extend(self.app.show_times(&sh).await?);
        }
        let today = Time::now().at(&zone).date();
        let days = (0..7).filter_map(|n| today.checked_add(jiff::Span::new().days(n)).ok());
        let day = days.into_iter().find(|d| d.weekday().to_sunday_zero_offset() as i64 == best.0).unwrap_or(today);
        let from = schedule::moment(day, best.1 * 100, &zone);
        if !schedule::between(&items, &from.at(&zone), &from.plus(3600.0).at(&zone)).is_empty() {
            return Ok(None);
        }
        Ok(Some(Tip { kind: "empty_peak".into(), day: best.0, hour: best.1, people: most, ..Default::default() }))
    }
}

impl App {
    /// Works out how much each finished track was listened to: for every listener, the seconds they were connected while the track was on
    /// air. It also covers tracks that aired before this count existed. When statistics only keep the number of listeners, single listens are
    /// not saved, so the average between listeners at the start and at the end is used.
    pub async fn fill_listened(&self) -> Result<()> {
        let mut sql = if self.settings().analytics_level == "none" {
            "UPDATE song_histories h SET listen_seconds = (h.listeners_start + h.listeners_end) / 2.0 * extract(epoch FROM h.ended_at - h.started_at)".into()
        } else {
            format!(
                "UPDATE song_histories h SET listen_seconds = coalesce((SELECT sum(extract(epoch FROM LEAST(coalesce(l.ended_at, now()), h.ended_at) - GREATEST(l.started_at, h.started_at)))
                FROM listeners l WHERE l.station_id = h.station_id AND l.device <> 'bot' AND {} && tstzrange(h.started_at, h.ended_at)), 0)",
                listen_span("l")
            )
        };
        // A few seconds of margin: whoever disconnects right at the end of the track is recorded shortly after.
        sql += " WHERE h.id IN (SELECT id FROM song_histories WHERE listen_seconds IS NULL AND ended_at >= started_at AND ended_at < $1 ORDER BY id LIMIT 2000)";
        for _ in 0..500 {
            if self.db.run(&sql, &[&Time::now().plus(-3.0)]).await? < 2000 {
                break;
            }
        }
        Ok(())
    }
}

/// The day and the hour of the week.
fn slot(t: Time, zone: &TimeZone) -> (i64, i64) {
    let at = t.at(zone);
    (at.weekday().to_sunday_zero_offset() as i64, at.hour() as i64)
}

/// What happened while something was on.
#[derive(Clone, Default)]
struct Tally {
    tip: Tip,
    left: i64,
    expected: f64,
    /// Minutes on air.
    time: f64,
    /// People, times minutes.
    heads: f64,
    plays: i64,
}

impl Tally {
    fn add(&mut self, x: &Aired, rate: f64) {
        self.left += x.left;
        self.expected += x.heads * x.minutes * rate;
        self.time += x.minutes;
        self.heads += x.heads * x.minutes;
        self.plays += 1;
    }

    /// Whether something is far from what was expected: above 0 it loses people, below it keeps them. 0: who knows. `part` is how much was
    /// heard of it against what it is compared with: the less there is to compare, the less is certain.
    fn verdict(&self, more: f64, less: f64, plays: i64, part: f64, sure: f64) -> f64 {
        if self.plays < plays || self.expected <= 0.0 {
            return 0.0;
        }
        let (n, e) = (self.left as f64, self.expected);
        // Anscombe: this way a count behaves like a normal variable, even a small one.
        let z = 2.0 * ((n + 0.375).sqrt() - (e + 0.375).sqrt()) / (1.0 + part).sqrt();
        let far = n >= 8.0 && n / e >= more && z >= sure || e >= 10.0 && n / e <= less && z <= -sure;
        if far { z } else { 0.0 }
    }

    fn told(&self, kind: &'static str, z: f64) -> Tip {
        let people = if self.time > 0.0 { self.heads / self.time } else { 0.0 };
        Tip { kind: kind.into(), left: self.left, expected: self.expected, plays: self.plays, sure: z.abs(), people, ..self.tip.clone() }
    }
}

fn of<K: Hash + Eq>(m: &mut HashMap<K, Tally>, k: K, tip: impl FnOnce() -> Tip) -> &mut Tally {
    m.entry(k).or_insert_with(|| Tally { tip: tip(), ..Default::default() })
}

/// Compares every track, list, kind of music and break with what is usual at its hour.
pub(crate) fn advise(mut rows: Vec<Aired>, zone: &TimeZone) -> (i64, Vec<Tip>) {
    rows.retain(|x| {
        let real = x.minutes > 0.0 && x.minutes <= 24.0 * 60.0 && (x.heads > 0.0 || x.left > 0);
        real && x.burst < ((x.heads * 0.3) as i64).max(4) // everybody at the same instant: the server was restarted, or its network went down
    });
    let hour = |x: &Aired| x.started_at.at(zone).hour() as usize;
    let (mut all, mut hours) = (Tally::default(), vec![Tally::default(); 24]);
    for x in &mut rows {
        x.heads = x.heads.max(0.5);
        all.add(x, 1.0);
        hours[hour(x)].add(x, 1.0);
    }
    if all.left < LEAST {
        return (all.left, vec![]);
    }
    let usual = all.left as f64 / all.heads;
    let rate = |h: usize| {
        const LEND: f64 = 20.0; // an hour with little to say borrows from the whole day
        (hours[h].left as f64 + LEND) / (hours[h].heads + LEND / usual)
    };
    let always = || Tip { day: -1, hour: -1, ..Default::default() };
    let (mut songs, mut lists, mut breaks) = (HashMap::new(), HashMap::new(), HashMap::new());
    for x in &rows {
        let r = rate(hour(x));
        let kind = match x {
            Aired { streamer: Some(_), .. } => "live",
            Aired { campaign: Some(_), .. } => "ads",
            Aired { announcement: Some(_), .. } => "voices",
            Aired { visible: false, .. } => "jingles",
            _ => "",
        };
        if !kind.is_empty() {
            of(&mut breaks, kind, always).add(x, r);
        } else if x.media.is_some() {
            of(&mut songs, &*x.song_id, || Tip { name: x.title.clone(), artist: x.artist.clone(), id: x.media, ..always() }).add(x, r);
        }
        if let Some(p) = x.playlist.filter(|_| x.visible && x.streamer.is_none()) {
            of(&mut lists, p, || Tip { name: x.playlist_name.clone(), id: Some(p), ..always() }).add(x, r);
        }
    }
    let mut tips = vec![];
    let mut tell = |t: &Tally, plays, more, less, loses: &'static str, keeps: &'static str| {
        let z = t.verdict(more, less, plays, t.heads / (all.heads - t.heads).max(1.0), SURE);
        let kind = if z > 0.0 { loses } else { keeps };
        if z != 0.0 && !kind.is_empty() {
            tips.push(t.told(kind, z));
        }
    };
    songs.values().for_each(|t| tell(t, 4, 1.6, 0.5, "song_loses", "song_keeps"));
    if lists.len() > 1 {
        lists.values().for_each(|t| tell(t, 20, 1.3, 0.75, "playlist_loses", "playlist_keeps"));
    }
    for (k, t) in &breaks {
        match *k {
            "live" => tell(t, 1, 1.5, 0.75, "live_loses", "live_keeps"),
            _ => tell(t, 10, 1.4, 0.0, k, ""),
        }
    }
    tips.extend(genres(&rows, zone));
    tips.sort_by(|a, b| b.sure.total_cmp(&a.sure).then_with(|| (&a.name, a.day, a.hour).cmp(&(&b.name, b.day, b.hour))));
    (all.left, few(tips))
}

/// The best of each kind: ten tracks to take away are a chore, not advice.
fn few(tips: Vec<Tip>) -> Vec<Tip> {
    let mut n: HashMap<Cow<str>, i64> = HashMap::new();
    let fits = |t: &Tip| {
        let k = n.entry(t.kind.clone()).or_default();
        *k += 1;
        *k <= 3
    };
    tips.into_iter().filter(fits).take(MOST).collect()
}

/// Looks for the music that suits an hour, on one day of the week or on all of them.
fn genres(rows: &[Aired], zone: &TimeZone) -> Vec<Tip> {
    type Slot = (i64, i64);
    let (mut whole, mut by): (HashMap<Slot, Tally>, HashMap<(Slot, String), Tally>) = Default::default();
    let mut names: HashMap<String, String> = HashMap::new();
    for x in rows.iter().filter(|x| x.streamer.is_none() && x.visible) {
        let Some(name) = x.genre.split([';', '/', ',']).find(|s| !s.is_empty()).map(str::trim).filter(|s| !s.is_empty()) else { continue };
        let g = name.to_lowercase();
        let name = names.entry(g.clone()).or_insert_with(|| name.into()).clone();
        let (day, hour) = slot(x.started_at, zone);
        for s in [(day, hour), (-1, hour)] {
            whole.entry(s).or_default().add(x, 0.0);
            of(&mut by, (s, g.clone()), || Tip { name: name.clone(), day: s.0, hour: s.1, ..Default::default() }).add(x, 0.0);
        }
    }
    let mut found: HashMap<(Slot, String), Tip> = HashMap::new();
    for (k, mut t) in by {
        let w = &whole[&k.0];
        let others = w.heads - t.heads;
        if others <= 0.0 || t.plays < 8 || w.plays - t.plays < 8 {
            continue;
        }
        t.expected = t.heads * (w.left - t.left) as f64 / others;
        t.tip.share = t.time / w.time;
        let z = t.verdict(1.5, 0.6, 8, t.heads / others, if k.0.0 >= 0 { SURE_OF_AN_HOUR } else { SURE });
        if z < 0.0 && t.tip.share < 0.5 {
            found.insert(k, t.told("genre_more", z));
        } else if z > 0.0 && t.tip.share > 0.1 {
            found.insert(k, t.told("genre_less", z));
        }
    }
    // What holds on every day does not need to be said for one.
    let again = |k: &(Slot, String), t: &Tip| k.0.0 >= 0 && found.get(&((-1, k.0.1), k.1.clone())).is_some_and(|x| x.kind == t.kind);
    found.iter().filter(|(k, t)| !again(k, t)).map(|(_, t)| t.clone()).collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    struct Dice(u64);

    impl Dice {
        fn next(&mut self) -> f64 {
            self.0 = self.0.wrapping_add(0x9e37_79b9_7f4a_7c15);
            let mut z = self.0;
            z = (z ^ (z >> 30)).wrapping_mul(0xbf58_476d_1ce4_e5b9);
            z = (z ^ (z >> 27)).wrapping_mul(0x94d0_49bb_1331_11eb);
            ((z ^ (z >> 31)) >> 11) as f64 / (1u64 << 53) as f64
        }
    }

    /// Weeks of tracks, with people who go away by chance: 2 in 100 every minute, unless `slope` says otherwise.
    fn pretend_radio(d: &mut Dice, weeks: i64, heads: f64, slope: impl Fn(&Aired) -> f64) -> Vec<Aired> {
        let start = Time::parse("2026-10-05T00:00:00Z").unwrap();
        let (mut at, mut out) = (start, vec![]);
        while at < start.days(7 * weeks) {
            let n = (d.next() * 300.0) as i64 + 1;
            let hour = at.utc().hour() as f64;
            let mut x = Aired {
                song_id: format!("s{n}"),
                media: Some(n),
                playlist: Some(1),
                playlist_name: "All".into(),
                title: format!("Song {n}"),
                artist: "X".into(),
                visible: true,
                started_at: at,
                minutes: 3.0 + d.next() * 2.0,
                genre: ["Rock; Hard rock", "Jazz", "Pop"][n as usize % 3].into(),
                heads: heads * (1.0 + (hour / 24.0 * std::f64::consts::TAU).sin() / 2.0),
                ..Default::default()
            };
            let mean = x.heads * x.minutes * 0.02 * slope(&x);
            let mut q = d.next();
            while q > (-mean).exp() {
                q *= d.next();
                x.left += 1;
            }
            at = at.plus(x.minutes * 60.0);
            out.push(x);
        }
        out
    }

    fn has<'a>(tips: &'a [Tip], kind: &str, name: &str, hour: i64) -> Option<&'a Tip> {
        tips.iter().find(|t| t.kind == kind && t.name == name && t.day == -1 && t.hour == hour)
    }

    #[test]
    fn chance_alone_gets_nothing_blamed() {
        let d = &mut Dice(1);
        let wrong: usize = (0..20).map(|_| advise(pretend_radio(d, 8, 20.0, |_| 1.0), &TimeZone::UTC).1.len()).sum();
        assert!(wrong <= 3, "advice about nothing, over 20 stations: {wrong}");
        let (n, tips) = advise(pretend_radio(d, 1, 0.3, |_| 1.0), &TimeZone::UTC);
        assert!(n < LEAST && tips.is_empty(), "too little to tell: {n} {tips:?}");
    }

    #[test]
    fn what_makes_people_leave_is_found() {
        let d = &mut Dice(2);
        let rows = pretend_radio(d, 8, 20.0, |x| match x.media {
            Some(7) => 3.0,
            Some(8) => 0.1,
            _ if x.started_at.utc().hour() == 9 && x.genre.starts_with('R') => 0.3,
            _ => 1.0,
        });
        let (_, tips) = advise(rows, &TimeZone::UTC);
        let x = has(&tips, "song_loses", "Song 7", -1).expect("the track that makes people leave");
        assert!(x.plays >= 20 && x.left as f64 >= 2.0 * x.expected, "{x:?}");
        assert!(has(&tips, "song_keeps", "Song 8", -1).is_some(), "the track that keeps them: {tips:?}");
        let x = has(&tips, "genre_more", "Rock", 9).expect("the music for nine o'clock");
        assert!((0.2..0.45).contains(&x.share), "{x:?}");
        assert!(tips.len() <= 8, "too much: {tips:?}");
    }

    #[test]
    fn a_restart_of_the_server_blames_nobody() {
        let mut rows = pretend_radio(&mut Dice(3), 8, 20.0, |_| 1.0);
        for x in rows.iter_mut().filter(|x| x.media == Some(9)) {
            (x.left, x.burst) = (20, 19);
        }
        assert!(has(&advise(rows, &TimeZone::UTC).1, "song_loses", "Song 9", -1).is_none());
    }
}
