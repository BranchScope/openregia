//! What plays next.
//!
//! The planner does not touch the counters of the database: when something last played is always worked out from the history and the
//! queue, so a queue that is emptied leaves nothing wrong behind.

mod aging;
pub(crate) mod clock;
mod mix;
mod special;

pub use aging::{Aged, Aging, Lately, Want, group_at, group_name, weeks};
pub use clock::{ANNOUNCEMENT, PLAYLIST, ROTATION, clock_at, sharp};
pub use mix::{Mix, plan_mix};
pub use special::{Ads, Hours};

use crate::airplay::Tuned;
use crate::energy::Mood;
use async_trait::async_trait;
use base::note;
use base::schedule::{self, Occurrence};
use data::{Announcement, Campaign, Clock, ClockSlot, HostConfig, Playlist, ScheduleItem, Time, kind};
use jiff::tz::TimeZone;
use rand::rngs::StdRng;
use rand::{Rng, SeedableRng};
use std::collections::{HashMap, HashSet, VecDeque};
use std::sync::OnceLock;

/// A track of a playlist that could play.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct Track {
    pub row: i64,
    pub media: i64,
    pub song: String,
    pub title: String,
    pub artist: String,
    pub artists: Vec<String>,
    pub bpm: f64,
    pub key: String,
    pub length: f64,
    /// The day it counts from, and how charged it is: only where the station looks at them, see `airplay`.
    pub since: Time,
    pub energy: f64,
}

impl Track {
    /// Who plays it, one by one.
    pub fn who(&self) -> Vec<String> {
        if self.artists.is_empty() { vec![self.artist.clone()] } else { self.artists.clone() }
    }
}

/// Where the tracks of the playlists are.
#[async_trait]
pub trait Shelf: Send + Sync {
    /// The tracks still to be played in this round, among those that are wanted, in order.
    async fn left(&self, pl: &Playlist, limit: i64, w: &Want) -> Vec<Track>;
    /// The round begins again.
    async fn again(&self, pl: &Playlist, at: Time);
    /// Leaves a track out of this round.
    async fn pass(&self, pl: &Playlist, it: &Track);
    /// The round begins again only for the tracks with a wanted energy. False: there are none that had already played.
    async fn back(&self, pl: &Playlist, w: &Want) -> bool;
}

/// Something that has played, or is in the queue. The latest comes first.
#[derive(Clone, Debug, Default)]
pub struct Played {
    pub playlist: i64,
    pub song: String,
    pub artists: Vec<String>,
    pub at: Time,
    pub jingle: bool,
    pub campaign: i64,
    pub announce: i64,
    pub host: bool,
    pub bpm: f64,
    pub key: String,
    pub title: String,
    pub energy: f64,
}

#[derive(Clone, Debug, Default)]
pub struct Pick {
    /// 0: it is not from a playlist.
    pub playlist: i64,
    pub jingle: bool,
    pub item: Track,
    pub log: Vec<String>,
    /// People like it: it stays in this round.
    pub again: bool,
    pub campaign: Option<Campaign>,
    pub announce: Option<Announcement>,
    pub host: bool,
    /// The moment of the clock that asked for it.
    pub slot: Option<ClockSlot>,
}

pub struct Planner {
    pub pls: Vec<Playlist>,
    pub shelf: Box<dyn Shelf>,
    pub recent: VecDeque<Played>,
    /// Tracks played before those, since a playlist that is not among them.
    pub before: HashMap<i64, i64>,
    /// Seconds before a track or an artist comes back.
    pub apart: f64,
    pub luck: StdRng,
    pub zone: TimeZone,
    /// Playlists with nothing to play in this round.
    pub starved: HashSet<i64>,
    /// By track, from -1, everybody dislikes it, to 1.
    pub votes: HashMap<String, f64>,
    /// How much they count, from 0 to 1.
    pub weight: f64,
    pub ads: Vec<Ads>,
    /// Seconds between two of the same sector.
    pub ads_gap: f64,
    pub announce: Vec<Announcement>,
    /// None when it cannot talk.
    pub host: Option<HostConfig>,
    pub clocks: Vec<Clock>,
    heard: OnceLock<Lately>,
    /// None: every track plays as often as the others.
    pub aging: Option<Aging>,
    /// None: every hour is the same.
    pub mood: Option<Mood>,
    /// What the two above need to know about each track.
    pub tuned: Option<Tuned>,
    /// Rather nothing than the same artist again: another playlist may have somebody else.
    strict: bool,
    /// None of the new tracks has its turn now.
    looked: bool,
}

/// At full weight a favorite comes back within the same round 6 times out of 10, and a disliked track is left out of 8 rounds out of
/// 10: nothing takes over, nothing disappears.
const MOST_AGAIN: f64 = 0.6;
const MOST_LEFT: f64 = 0.8;
/// How many tracks of a playlist are looked at.
const MANY: i64 = 200;

pub fn artist_key(a: &str) -> String {
    a.trim().to_lowercase()
}

/// Everything that a playlist has to say about this moment.
struct When {
    has: bool,
    active: bool,
    slot: Option<(Occurrence, ScheduleItem)>,
}

impl Planner {
    pub fn new(pls: Vec<Playlist>, shelf: Box<dyn Shelf>, zone: TimeZone) -> Planner {
        Planner {
            pls,
            shelf,
            recent: VecDeque::new(),
            before: HashMap::new(),
            apart: 0.0,
            luck: StdRng::from_os_rng(),
            zone,
            starved: HashSet::new(),
            votes: HashMap::new(),
            weight: 0.0,
            ads: vec![],
            ads_gap: 0.0,
            announce: vec![],
            host: None,
            clocks: vec![],
            heard: OnceLock::new(),
            aging: None,
            mood: None,
            tuned: None,
            strict: false,
            looked: false,
        }
    }

    pub fn playlist(&self, id: i64) -> Option<&Playlist> {
        self.pls.iter().find(|p| p.id == id)
    }

    /// The history only knows the playlists of a lineup: it has played when one of them has.
    pub(crate) fn last_played(&self, pl: &Playlist) -> (Option<Time>, i64) {
        let (mut songs, parts) = (0, pl.parts());
        for h in &self.recent {
            if h.playlist != 0 && parts.contains(&h.playlist) {
                return (Some(h.at), songs);
            }
            songs += !h.jingle as i64;
        }
        (None, songs + self.before.get(&pl.id).copied().unwrap_or(0))
    }

    /// Whether the playlist has a time of its own, and whether it has come.
    fn when(&self, pl: &Playlist, at: Time) -> When {
        if pl.schedule.is_empty() {
            return When { has: false, active: true, slot: None };
        }
        let now = at.at(&self.zone);
        let mut slot = schedule::current(&pl.schedule, &now).map(|(i, o)| (o, i.clone()));
        if slot.is_none() {
            // A "single time" start already in progress goes on until its tracks run out.
            let from = at.plus(-12.0 * 3600.0).at(&self.zone);
            slot = schedule::between(&pl.schedule, &from, &now)
                .into_iter()
                .find(|(_, o)| o.point && pl.queue_reset_at >= o.start && at >= o.start)
                .map(|(i, o)| (o, i.clone()));
        }
        When { has: true, active: slot.is_some(), slot }
    }

    /// Whether it is the turn of a playlist that plays now and then, and why.
    pub(crate) fn due(&self, pl: &Playlist, at: Time) -> Option<String> {
        let (last, songs) = self.last_played(pl);
        match &*pl.r#type {
            kind::PER_SONGS => {
                let n = pl.per_songs.max(1);
                (songs >= n).then(|| note("n_tracks_have_played_out", &[("n", &songs), ("total", &n)]))
            }
            kind::PER_MINUTES => last.is_none_or(|l| at.since(l) >= pl.per_minutes.max(1) as f64 * 60.0).then(|| note("every_n_minutes", &[("n", &pl.per_minutes)])),
            kind::PER_HOUR => {
                let target = clock::minute_before(at, pl.per_hour_minute, &self.zone);
                (at.since(target) < schedule::POINT_WINDOW && last.is_none_or(|l| l < target))
                    .then(|| note("at_minute_minute_of_every_hour", &[("minute", &pl.per_hour_minute)]))
            }
            _ => None,
        }
    }

    /// The next track, or the whole block when it is the turn of a lineup.
    pub async fn next(&mut self, at: Time) -> Vec<Pick> {
        let (now, on) = self.clock_slots(at);
        if let Some(s) = now {
            let out = self.picks_of_slot(&s, at).await;
            if !out.is_empty() {
                return out;
            }
        }
        if let Some(k) = self.special(at) {
            return vec![k];
        }
        if let Some(s) = on {
            let out = self.picks_of_slot(&s, at).await;
            if !out.is_empty() {
                return out;
            }
        }
        let in_group: HashSet<i64> = self.pls.iter().filter(|p| p.is_enabled && p.source == kind::GROUP).flat_map(|p| p.members.iter().map(|m| m.playlist_id)).collect();
        // From what comes first: now and then at its own time, now and then, at its own time, always, what belongs to a lineup.
        let mut tiers: [Vec<(i64, i64, String)>; 5] = Default::default();
        for pl in &self.pls {
            if !pl.is_enabled || pl.r#type == kind::ADVANCED || pl.source == kind::REMOTE && pl.remote_type != "playlist" {
                continue;
            }
            let w = self.when(pl, at);
            if !w.active {
                continue;
            }
            let (tier, why) = if pl.r#type != kind::DEFAULT {
                match self.due(pl, at) {
                    Some(why) if w.has => (0, note("scheduled_why", &[("why", &why)])),
                    Some(why) => (1, why),
                    None => continue,
                }
            } else if w.has {
                (2, note("scheduled_at_this_time", &[]))
            } else {
                // From the lineup only, unless there is nothing else.
                (3 + in_group.contains(&pl.id) as usize, note("in_rotation_lowercase", &[]))
            };
            tiers[tier].push((pl.id, pl.weight.max(1), why));
        }
        for tier in tiers {
            if self.aging.is_none() {
                let out = self.draw(tier, at).await;
                if !out.is_empty() {
                    return out;
                }
                continue;
            }
            let pls: Vec<i64> = tier.iter().map(|c| c.0).filter(|id| self.playlist(*id).is_some_and(|p| p.r#type == kind::DEFAULT)).collect();
            if let Some(k) = self.newer(&pls, at, false) {
                return vec![k];
            }
            self.strict = true;
            let mut out = self.draw(tier.clone(), at).await;
            self.strict = false;
            if out.is_empty() {
                out = self.draw(tier, at).await;
            }
            if out.is_empty() {
                out.extend(self.newer(&pls, at, true));
            }
            if !out.is_empty() {
                return out;
            }
        }
        vec![]
    }

    /// Draws one of some playlists, by weight, until one has something to play.
    async fn draw(&mut self, mut tier: Vec<(i64, i64, String)>, at: Time) -> Vec<Pick> {
        while !tier.is_empty() {
            let mut r = self.luck.random_range(0..tier.iter().map(|c| c.1).sum::<i64>());
            let i = tier
                .iter()
                .position(|c| {
                    r -= c.1;
                    r < 0
                })
                .unwrap_or(tier.len() - 1);
            let (id, _, why) = tier.remove(i);
            self.looked = self.playlist(id).is_some_and(|p| p.r#type == kind::DEFAULT && p.source != kind::GROUP);
            let mut out = self.from_playlist(id, at).await;
            self.looked = false;
            if !out.is_empty() {
                self.explain(&mut out, id, &why);
                return out;
            }
        }
        vec![]
    }

    fn explain(&self, out: &mut [Pick], playlist: i64, why: &str) {
        let name = self.playlist(playlist).map_or("", |p| &p.name);
        for k in out {
            k.log.insert(0, note("playlist_name_why", &[("name", &name), ("why", &why)]));
        }
    }

    pub async fn from_playlist(&mut self, id: i64, at: Time) -> Vec<Pick> {
        let Some(pl) = self.playlist(id).cloned() else { return vec![] };
        if pl.source != kind::GROUP {
            return self.picks_of(&pl, at).await;
        }
        // Told to play once, it does not begin again in the same slot. It may have started a few seconds early.
        let once = self.when(&pl, at).slot.filter(|(o, i)| i.loop_once || o.point);
        if once.is_some_and(|(o, _)| self.last_played(&pl).0.is_some_and(|t| t > o.start.plus(-60.0))) {
            return vec![];
        }
        let mut out = vec![];
        for m in &pl.members {
            for _ in 0..m.count.max(1) {
                // Read again every time: its round may have begun again.
                let Some(sub) = self.playlist(m.playlist_id).filter(|p| p.is_enabled && p.source != kind::GROUP).cloned() else { break };
                let mut got = self.picks_of(&sub, at).await;
                let Some(first) = got.first_mut() else { break };
                first.log.push(note("block_of_the_lineup_name", &[("name", &pl.name)]));
                self.remember(sub.id, sub.is_jingle, &first.item, at);
                out.append(&mut got);
            }
        }
        out
    }

    async fn picks_of(&mut self, pl: &Playlist, at: Time) -> Vec<Pick> {
        if pl.source == kind::REMOTE {
            return vec![Pick { playlist: pl.id, jingle: pl.is_jingle, log: vec![note("remote_list", &[])], ..Default::default() }];
        }
        self.pick_song(pl, at).await.into_iter().collect()
    }

    pub fn remember(&mut self, playlist: i64, jingle: bool, it: &Track, at: Time) {
        let (title, energy) = (it.title.clone(), it.energy);
        let new = Played { playlist, song: it.song.clone(), artists: it.who(), at, jingle, bpm: it.bpm, key: it.key.clone(), title, energy, ..Default::default() };
        if let Some(h) = self.heard.get_mut() {
            h.add(&new);
        }
        if let Some(p) = self.aging.as_mut().and_then(|a| a.played.as_mut()) {
            p.insert(it.song.clone(), at);
        }
        self.recent.push_front(new);
    }

    async fn begin_again(&mut self, pl: &Playlist, at: Time) {
        self.shelf.again(pl, at).await;
        if let Some(p) = self.pls.iter_mut().find(|p| p.id == pl.id) {
            p.queue_reset_at = at;
        }
    }

    async fn pick_song(&mut self, pl: &Playlist, at: Time) -> Option<Pick> {
        if self.starved.contains(&pl.id) {
            return None;
        }
        let w = self.when(pl, at);
        let once = w.slot.as_ref().is_some_and(|(o, i)| i.loop_once || o.point);
        if once && w.slot.is_some_and(|(o, _)| pl.queue_reset_at < o.start) {
            self.begin_again(pl, at).await; // a new time slot: from the beginning
        }
        let aged = self.aging.is_some() && self.takes_age(pl, at);
        let alone = aged && !self.looked;
        if alone && let Some(k) = self.newer(&[pl.id], at, false) {
            return Some(k);
        }
        let mut list = if !aged || self.has_classics(pl.id, at) { self.songs(pl, at, once).await } else { vec![] };
        if list.is_empty() {
            if alone && let Some(k) = self.newer(&[pl.id], at, true) {
                return Some(k);
            }
            self.starved.insert(pl.id);
            return None;
        }
        if list.len() == 1 && self.weight > 0.0 && self.mood.is_none() && self.just_heard(&list[0].song, at) {
            // A favorite, left alone at the end of the round.
            self.shelf.pass(pl, &list[0]).await;
            self.begin_again(pl, at).await;
            let again = self.songs(pl, at, once).await;
            if !again.is_empty() {
                list = again;
            }
        }
        if !once && self.round_ends(pl, &list, at) {
            self.begin_again(pl, at).await;
            let again = self.songs(pl, at, once).await;
            if !again.is_empty() {
                list = again;
            }
        }
        if aged {
            list = self.spaced(pl, list, at);
            if list.is_empty() {
                return None;
            }
        }
        self.by_taste(pl, &mut list);
        let room = self.room(at);
        if room > 0.0 && pl.order != kind::SEQUENTIAL && !pl.is_jingle {
            clock::fits(&mut list, room);
        }
        loop {
            let (item, why) = self.choose(pl, &list, at);
            let mut k = Pick { playlist: pl.id, jingle: pl.is_jingle, item, log: vec![why], ..Default::default() };
            if aged {
                k.log.push(note("a_classic_plays_in_the_time_left", &[]));
            }
            if let Some(m) = self.mood.as_ref().filter(|_| !pl.is_jingle && pl.order != kind::SEQUENTIAL) {
                k.log.push(m.says(k.item.energy, at));
            }
            let o = self.opinion(pl, &k.item);
            if pl.order == kind::SHUFFLE && list.len() > 1 {
                let luck: f64 = self.luck.random();
                if luck < o * MOST_AGAIN {
                    k.again = true;
                    k.log.push(note("people_like_it_it_comes_back_sooner", &[]));
                } else if luck < -o * MOST_LEFT {
                    // It skips this round.
                    self.shelf.pass(pl, &k.item).await;
                    list.retain(|x| (x.row, x.media) != (k.item.row, k.item.media));
                    continue;
                }
            }
            return Some(k);
        }
    }

    /// Avoids repeating track and artist within the time that was chosen. When that is not possible the rules loosen, rather than running
    /// out of music.
    fn choose(&self, pl: &Playlist, list: &[Track], at: Time) -> (Track, String) {
        if pl.order == kind::SEQUENTIAL {
            return (list[0].clone(), note("sequential_order", &[]));
        }
        if pl.is_jingle || list.len() == 1 {
            return (list[0].clone(), note("first_available", &[]));
        }
        let h = self.lately();
        let mixed = |may: &dyn Fn(&Track) -> bool| if pl.mix { self.goes_with(list, may) } else { None };
        if !pl.avoid_duplicates || self.apart <= 0.0 {
            let new = |it: &Track| it.song != h.last;
            if let Some(it) = mixed(&new) {
                return (it.clone(), mix::said(it));
            }
            return match list.iter().find(|it| new(it)) {
                Some(it) => (it.clone(), note("repeat_check_is_off", &[])),
                None => (list[0].clone(), note("only_track_left", &[])),
            };
        }
        let fresh = |it: &Track| self.rested(&h.song, &it.song, at);
        let good = |it: &Track| self.may(pl, it, at);
        if let Some(it) = mixed(&good).or_else(|| mixed(&|it| fresh(it) && !self.same_artist(it))).or_else(|| mixed(&fresh)) {
            return (it.clone(), mix::said(it));
        }
        if let Some(it) = list.iter().find(|it| good(it)) {
            return (it.clone(), note("track_and_artist_not_heard_recently", &[]));
        }
        if let Some((it, why)) = self.closer(list, at) {
            return (it.clone(), note(why, &[]));
        }
        let oldest = list.iter().min_by_key(|it| h.song.get(&it.song).copied().unwrap_or(Time::ZERO)).unwrap_or(&list[0]);
        (oldest.clone(), note("every_track_is_recent_chose", &[]))
    }

    /// What people think of a track, already multiplied by how much votes count here.
    fn opinion(&self, pl: &Playlist, it: &Track) -> f64 {
        if self.weight == 0.0 || pl.is_jingle || pl.order != kind::SHUFFLE && pl.order != kind::RANDOM {
            return 0.0;
        }
        self.weight * self.votes.get(&it.song).copied().unwrap_or(0.0)
    }

    /// Draws the order of a playlist played at random: the more a track is liked, the closer to the top.
    fn by_taste(&mut self, pl: &Playlist, list: &mut Vec<Track>) {
        if self.weight == 0.0 || pl.order != kind::RANDOM {
            return;
        }
        let mut drawn: Vec<(f64, Track)> = Vec::with_capacity(list.len());
        for it in list.drain(..) {
            let o = self.opinion(pl, &it);
            let w = if o > 0.0 { o * 2.0 } else { o * MOST_LEFT };
            drawn.push((self.luck.random::<f64>().powf(1.0 / (1.0 + w)), it));
        }
        drawn.sort_by(|a, b| b.0.total_cmp(&a.0));
        list.extend(drawn.into_iter().map(|x| x.1));
    }

    /// Whether a track played a short while ago.
    fn just_heard(&self, song: &str, at: Time) -> bool {
        !song.is_empty() && self.recent.iter().find(|h| h.song == song).is_some_and(|h| at.since(h.at) < self.apart.max(3600.0))
    }
}

#[cfg(test)]
mod tests;
#[cfg(test)]
mod whole_days;
