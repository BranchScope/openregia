//! The rotation of a big station: a new track plays so many times a day for some weeks, then less, then it is a classic. Each group is like a
//! clock of its own that says "now one of mine"; inside it the turn is of whoever has been waiting longest, and what is left over belongs to
//! the classics.

use super::*;
use crate::energy::{Mood, WIDTHS};
use data::RotationGroup;

const HOUR: f64 = 3600.0;
const DAY: f64 = 86400.0;
/// Of the time on air, at most, for what is not a classic yet,
const NEWEST_SHARE: f64 = 0.75;
/// and no more than these one after the other.
const NEWEST_ROW: usize = 3;

/// Which tracks of a playlist may play. Empty: all of them.
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct Want {
    /// Arrived by then: the classics.
    pub until: Option<Time>,
    /// Energy. Whoever has not been measured is always welcome.
    pub low: f64,
    pub high: f64,
    /// The closest to this energy first, when it is not zero.
    pub near: f64,
}

impl Want {
    pub fn fits(&self, it: &Track) -> bool {
        self.until.is_none_or(|u| it.since <= u) && (self.high == 0.0 || it.energy < 0.0 || (self.low..=self.high).contains(&it.energy))
    }

    /// How far a track is from the energy that is wanted. One that was not measured is in the middle of the road.
    pub fn distance(&self, it: &Track) -> f64 {
        if it.energy < 0.0 { 15.0 } else { (it.energy - self.near).abs() }
    }
}

/// What the planner knows about the tracks that are not classics yet.
#[derive(Clone, Debug, Default)]
pub struct Aging {
    pub groups: Vec<RotationGroup>,
    pub rows: Vec<Aged>,
    /// By song.
    pub since: HashMap<String, Time>,
    /// The playlists that have some.
    pub classic: HashSet<i64>,
    /// When a track was last on air, where that is further back than the planner remembers. None: nobody looks at it.
    pub played: Option<HashMap<String, Time>>,
}

#[derive(Clone, Debug, Default)]
pub struct Aged {
    pub item: Track,
    pub playlist: i64,
}

/// How long it takes to become a classic.
pub fn weeks(groups: &[RotationGroup]) -> i64 {
    groups.iter().map(|g| g.weeks).sum()
}

/// In which group a track is. None: it is a classic.
pub fn group_at(groups: &[RotationGroup], mut since: Time, at: Time) -> Option<usize> {
    groups.iter().position(|g| {
        since = since.days(7 * g.weeks);
        since > at
    })
}

/// How people call a group: as they wrote it, or as it is.
pub fn group_name(groups: &[RotationGroup], g: Option<usize>) -> String {
    match g.and_then(|i| groups.get(i)) {
        None => note("rotation_classics", &[]),
        Some(x) if !x.name.is_empty() => x.name.clone(),
        _ if g == Some(0) => note("rotation_new", &[]),
        _ => note("rotation_less_often", &[]),
    }
}

impl Aging {
    /// The last day of arrival of those that are classics at a moment.
    pub fn old(&self, at: Time) -> Time {
        at.days(-7 * weeks(&self.groups))
    }

    fn group(&self, song: &str, at: Time) -> Option<usize> {
        self.since.get(song).and_then(|s| group_at(&self.groups, *s, at))
    }

    /// Whether a playlist has something besides the new tracks.
    fn has_classics(&self, playlist: i64, at: Time) -> bool {
        self.classic.contains(&playlist) || self.rows.iter().any(|r| r.playlist == playlist && group_at(&self.groups, r.item.since, at).is_none())
    }

    /// How long it should be between two tracks of each group, whichever they are, and how much everybody has to slow down to fit in a day.
    /// Zero: the group is empty.
    pub fn paces(&self, at: Time) -> (Vec<f64>, f64) {
        let mut groups = vec![(0.0, 0.0); self.groups.len()];
        let (mut seen, mut classics) = (HashSet::new(), !self.classic.is_empty());
        for r in &self.rows {
            match group_at(&self.groups, r.item.since, at) {
                None => classics = true,
                Some(g) if seen.insert(r.item.media) => {
                    groups[g].0 += 1.0;
                    groups[g].1 += r.item.length;
                }
                _ => {}
            }
        }
        let wanted: f64 = groups.iter().zip(&self.groups).map(|((_, long), g)| long * g.per_day as f64).sum(); // seconds a day
        let room = if classics { DAY * NEWEST_SHARE } else { DAY };
        let slower = (wanted / room).max(1.0);
        let pace = |((n, _), g): (&(f64, f64), &RotationGroup)| if *n > 0.0 && g.per_day > 0 { slower * DAY / n / g.per_day as f64 } else { 0.0 };
        (groups.iter().zip(&self.groups).map(pace).collect(), slower)
    }
}

/// How far back the plays of a group are counted.
fn span8(t: f64) -> f64 {
    (8.0 * t).min(DAY).max(HOUR)
}

/// When each song and each artist were last on air, and the song before this one.
#[derive(Debug, Default)]
pub struct Lately {
    pub song: HashMap<String, Time>,
    pub artist: HashMap<String, Time>,
    pub last: String,
}

impl Lately {
    pub fn add(&mut self, x: &Played) {
        self.last.clone_from(&x.song);
        if !x.song.is_empty() {
            self.song.insert(x.song.clone(), x.at);
        }
        for a in x.artists.iter().map(|a| artist_key(a)).filter(|a| !a.is_empty()) {
            self.artist.insert(a, x.at);
        }
    }
}

/// Leaves out what tells a version from another: what is in brackets, or after a dash.
fn plain_title(s: &str) -> String {
    let s = s.to_lowercase();
    let s = match s.find(['(', '[']) {
        Some(i) if i > 0 => &s[..i],
        _ => &s,
    };
    s.split(" - ").next().unwrap_or_default().trim().to_string()
}

impl Planner {
    /// It reads the plays once, and then keeps up with `remember`.
    pub(super) fn lately(&self) -> &Lately {
        self.heard.get_or_init(|| {
            let mut h = Lately::default();
            self.recent.iter().rev().for_each(|x| h.add(x));
            h
        })
    }

    /// The track that has just played, if there is one: jingles and words do not count.
    fn previous(&self) -> Option<&Played> {
        self.recent.iter().find(|h| !h.jingle)
    }

    pub(super) fn same_artist(&self, it: &Track) -> bool {
        let Some(h) = self.previous() else { return false };
        let mine: Vec<String> = it.who().iter().map(|a| artist_key(a)).filter(|a| !a.is_empty()).collect();
        h.artists.iter().any(|b| mine.contains(&artist_key(b)))
    }

    /// Whether a track sounds like a copy of the one before. Where the playlist mixes on the beat, the same speed and the same key are what
    /// people want.
    fn alike(&self, it: &Track, mixes: bool) -> bool {
        let Some(h) = self.previous() else { return false };
        let t = plain_title(&it.title);
        if !t.is_empty() && t == plain_title(&h.title) {
            return true; // another version of the same song
        }
        !mixes
            && h.bpm > 0.0
            && h.energy >= 0.0
            && it.energy >= 0.0
            && mix::tempo_gap(h.bpm, it.bpm) < 0.03
            && files::near_keys(&h.key, &it.key) == 0
            && (h.energy - it.energy).abs() < 5.0
    }

    /// Whether a track may not follow the one before: the same artist, or one that sounds like a copy of it.
    pub(super) fn too_close(&self, it: &Track, mixes: bool) -> bool {
        self.same_artist(it) || self.alike(it, mixes)
    }

    /// Whether enough time has gone by since a song, or an artist, was on air.
    pub(super) fn rested(&self, last: &HashMap<String, Time>, k: &str, at: Time) -> bool {
        k.is_empty() || last.get(k).is_none_or(|t| at.since(*t) >= self.apart)
    }

    /// Whether a track can play without coming back too soon.
    pub(super) fn may(&self, pl: &Playlist, it: &Track, at: Time) -> bool {
        let h = self.lately();
        if !pl.avoid_duplicates || self.apart <= 0.0 {
            return it.song != h.last;
        }
        self.rested(&h.song, &it.song, at) && it.who().iter().all(|a| self.rested(&h.artist, &artist_key(a), at))
    }

    /// Whether a playlist follows the age of its tracks at a moment: not one in order, nor one that plays from the first to the last.
    pub(super) fn takes_age(&self, pl: &Playlist, at: Time) -> bool {
        if pl.source != kind::SONGS || pl.is_jingle || pl.order == kind::SEQUENTIAL {
            return false;
        }
        !self.when(pl, at).slot.is_some_and(|(o, i)| i.loop_once || o.point)
    }

    pub(super) fn has_classics(&self, playlist: i64, at: Time) -> bool {
        self.aging.as_ref().is_none_or(|a| a.has_classics(playlist, at))
    }

    /// The track whose turn has come, among those of some playlists that are not classics yet. With anyway it does not wait for the turn:
    /// there is nothing else.
    pub(super) fn newer(&self, pls: &[i64], at: Time, anyway: bool) -> Option<Pick> {
        let a = self.aging.as_ref().filter(|a| !a.rows.is_empty())?;
        if self.room(at) > 0.0 && !anyway {
            return None;
        }
        let (every, slower) = a.paces(at);
        // What each group has played lately.
        let (mut row, mut going) = (0, true);
        let mut plays: Vec<(Option<Time>, f64)> = vec![(None, 0.0); a.groups.len()];
        for h in self.recent.iter().filter(|h| !h.jingle) {
            let g = a.group(&h.song, h.at);
            going &= g.is_some();
            row += going as usize;
            let Some(g) = g else { continue };
            plays[g].0 = plays[g].0.or(Some(h.at));
            plays[g].1 += (at.since(h.at) < span8(every[g])) as i64 as f64;
        }
        if row >= NEWEST_ROW && !anyway && !a.classic.is_empty() {
            return None;
        }
        // How late each group is, and its patience: 1, it can wait for an artist who has rested. 0: it is so late that anybody will do.
        let turns: Vec<(f64, f64)> = (every.iter().zip(&plays))
            .map(|(t, (last, count))| {
                // A track rarely begins when it should: who is a little early may go, as long as the count over a longer time is right.
                let asked = span8(*t) / t.max(1e-9);
                match last.map(|l| at.since(l)) {
                    _ if *t == 0.0 => (0.0, 0.0),
                    None => (2.0, 0.0),
                    Some(s) if s >= (t / 2.0).max(t - 600.0) && *count < asked => (s / t, (2.0 - s / t - (asked - count) / 2.0).clamp(0.0, 1.0)),
                    _ => (0.0, 0.0),
                }
            })
            .collect();
        let mine: HashMap<i64, &Playlist> = pls.iter().filter_map(|id| self.playlist(*id)).filter(|p| self.takes_age(p, at)).map(|p| (p.id, p)).collect();
        let h = self.lately();
        let mut best: Option<(&Aged, usize, f64)> = None;
        for r in &a.rows {
            let Some(g) = group_at(&a.groups, r.item.since, at) else { continue };
            let Some(pl) = mine.get(&r.playlist).filter(|_| turns[g].0 > 0.0 || anyway) else { continue };
            let turn = slower * DAY / a.groups[g].per_day.max(1) as f64;
            let last = h.song.get(&r.item.song).or_else(|| a.played.as_ref().and_then(|p| p.get(&r.item.song)));
            let mut waited = last.map_or(99.0, |t| (at.since(*t) / turn).min(99.0)); // turns
            let rest = turns[g].1 * self.apart.min(turn * 0.6);
            let soon = || r.item.who().iter().any(|x| h.artist.get(&artist_key(x)).is_some_and(|t| at.since(*t) < rest));
            if waited < 0.6 || self.too_close(&r.item, pl.mix) || soon() {
                if !anyway {
                    continue;
                }
                waited -= 100.0; // better than silence
            }
            if let Some(m) = self.mood.as_ref().filter(|_| r.item.energy >= 0.0) {
                // It waits for an hour that suits it, but not forever: the longer it has been waiting, the less it matters.
                let far = (m.rank(r.item.energy) - m.target(at)).abs();
                if far > 25.0 * waited.max(1.0) {
                    if !anyway {
                        continue;
                    }
                    waited -= far;
                }
            }
            let score = turns[g].0 * 1000.0 + waited;
            if best.is_none_or(|b| score > b.2) {
                best = Some((r, g, score));
            }
        }
        let (r, g, _) = best?;
        let mut log = vec![note("rotation_group_plays_n_times_a_day", &[("group", &group_name(&a.groups, Some(g))), ("n", &a.groups[g].per_day)])];
        log.extend(self.mood.as_ref().map(|m| m.says(r.item.energy, at)));
        Some(Pick { playlist: r.playlist, item: r.item.clone(), log, ..Default::default() })
    }

    /// Leaves out of a list what may not follow the track before. Strict wants at least another artist, or nothing.
    pub(super) fn spaced(&self, pl: &Playlist, list: Vec<Track>, at: Time) -> Vec<Track> {
        let other: Vec<&Track> = list.iter().filter(|it| !self.same_artist(it)).collect();
        let far: Vec<&Track> = other.iter().copied().filter(|it| !self.alike(it, pl.mix)).collect();
        let own = |l: Vec<&Track>| l.into_iter().cloned().collect();
        if far.iter().any(|it| self.may(pl, it, at)) {
            return own(far);
        }
        if !other.is_empty() || self.strict {
            return own(other);
        }
        list
    }

    /// The tracks of a playlist that may play now: where the station has a curve, those that fit the hour, as long as one of them can play
    /// without breaking a rule.
    pub(super) async fn songs(&mut self, pl: &Playlist, at: Time, once: bool) -> Vec<Track> {
        let free = !once && !pl.is_jingle && pl.order != kind::SEQUENTIAL;
        let mut w = Want { until: self.aging.as_ref().filter(|_| free).map(|a| a.old(at)), ..Default::default() };
        let heights = self.mood.as_ref().filter(|_| free).map(|m: &Mood| {
            let target = m.target(at);
            (WIDTHS.map(|x| m.around(target, x)), m.around(target, 0.0).0.max(0.01))
        });
        if let Some((widths, near)) = heights {
            let can = |p: &Planner, l: &[Track]| l.iter().any(|it| p.may(pl, it, at) && (p.aging.is_none() || !p.same_artist(it)));
            for (low, high) in widths {
                (w.low, w.high) = (low, high);
                let mut list = self.shelf.left(pl, MANY, &w).await;
                // Each height of the curve has a round of its own: nobody waits for the rest of the library.
                if !can(self, &list) && self.shelf.back(pl, &w).await {
                    list = self.shelf.left(pl, MANY, &w).await;
                }
                if can(self, &list) {
                    return list;
                }
            }
            (w.low, w.high, w.near) = (0.0, 0.0, near);
        }
        let mut list = self.shelf.left(pl, MANY, &w).await;
        if list.is_empty() && !once {
            self.begin_again(pl, at).await;
            list = self.shelf.left(pl, MANY, &w).await;
        }
        list
    }

    /// Whether the round may as well start again: the few tracks left are all of the artist who has just played, and somebody else in the
    /// playlist has waited enough.
    pub(super) fn round_ends(&self, pl: &Playlist, list: &[Track], at: Time) -> bool {
        if pl.order != kind::SHUFFLE || pl.is_jingle || !pl.avoid_duplicates || self.apart <= 0.0 || !list.iter().all(|it| self.same_artist(it)) {
            return false;
        }
        let began = self.playlist(pl.id).map_or(Time::ZERO, |p| p.queue_reset_at);
        let of = |x: &Played| Track { song: x.song.clone(), artists: x.artists.clone(), ..Default::default() };
        let round: Vec<Track> = self.recent.iter().filter(|x| x.playlist == pl.id && x.at >= began).map(of).collect();
        if list.len() > (round.len() / 10).max(3) {
            return false;
        }
        // Or the others played so long ago that nobody remembers.
        self.somebody_else(&round, at).is_some() || self.recent.back().is_some_and(|x| began < x.at)
    }

    /// The track heard the longest ago, among those of other artists than the one who has just played. It has waited at least half of the
    /// time it should, or half of the time the others did where the playlist is too short for that.
    pub(super) fn somebody_else<'a>(&self, list: &'a [Track], at: Time) -> Option<&'a Track> {
        let (h, mut longest) = (self.lately(), 0.0_f64);
        let mut best: Option<(&Track, f64)> = None;
        for it in list {
            let waited = h.song.get(&it.song).map_or(self.apart, |t| at.since(*t).min(self.apart));
            longest = longest.max(waited);
            if best.is_none_or(|b| waited > b.1) && !self.same_artist(it) {
                best = Some((it, waited));
            }
        }
        best.filter(|b| b.1 >= longest / 2.0).map(|b| b.0)
    }

    /// Few artists in the playlist: the time between two tracks of the same one gets shorter, and only at the end it is none.
    pub(super) fn closer<'a>(&self, list: &'a [Track], at: Time) -> Option<(&'a Track, &'static str)> {
        let h = self.lately();
        let fresh = |it: &&Track| self.rested(&h.song, &it.song, at);
        for part in [2.0, 4.0, 8.0] {
            let waited = |it: &&Track| it.who().iter().all(|a| h.artist.get(&artist_key(a)).is_none_or(|t| at.since(*t) >= self.apart / part));
            if let Some(it) = list.iter().find(|it| fresh(it) && waited(it)) {
                return Some((it, "artist_heard_recently_new_track"));
            }
        }
        if let Some(it) = list.iter().find(|it| fresh(it) && !self.same_artist(it)) {
            return Some((it, "artist_heard_recently_new_track"));
        }
        if let Some(it) = self.somebody_else(list, at) {
            return Some((it, "every_track_is_recent_chose"));
        }
        list.iter().find(fresh).map(|it| (it, "artist_heard_recently_new_track"))
    }
}
