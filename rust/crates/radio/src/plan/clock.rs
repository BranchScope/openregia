//! The clock of the radio: a typical hour, drawn once and given to the hours of the week.

use super::*;
use jiff::ZonedDateTime;

/// After this a moment is lost: the news of half past are no good at ten to.
pub(crate) const LATE: f64 = 15.0 * 60.0;
/// How far ahead a track is chosen by its length, to arrive on time.
const ROOM: f64 = 12.0 * 60.0;
/// What interrupts is not late when the station comes back a little after.
pub const CUT_WITHIN: f64 = 30.0;

pub const PLAYLIST: &str = "playlist";
pub const ANNOUNCEMENT: &str = "announcement";
/// Back to the usual music.
pub const ROTATION: &str = "rotation";

pub(crate) fn hour_of(t: &ZonedDateTime) -> Time {
    Time::from(&t.start_of_hour())
}

trait Hour {
    fn start_of_hour(&self) -> ZonedDateTime;
}

impl Hour for ZonedDateTime {
    fn start_of_hour(&self) -> ZonedDateTime {
        self.with().minute(0).second(0).subsec_nanosecond(0).build().unwrap_or_else(|_| self.clone())
    }
}

/// The last time that a minute of the hour came.
pub fn minute_before(at: Time, minute: i64, zone: &TimeZone) -> Time {
    let t = hour_of(&at.at(zone)).plus(minute as f64 * 60.0);
    if t > at { t.plus(-3600.0) } else { t }
}

/// An hour that has a clock. When two of them ask for the same hour, the first one wins.
pub fn clock_at(clocks: &[Clock], local: &ZonedDateTime) -> Option<(Clock, Time)> {
    let n = (schedule::weekday(local.date()) - 1) * 24 + local.hour() as i64;
    clocks.iter().find(|c| c.is_enabled && c.hours.contains(&n)).map(|c| (c.clone(), hour_of(local)))
}

pub(crate) fn due(start: Time, s: &ClockSlot) -> Time {
    start.plus(s.at as f64 * 60.0)
}

/// The moment of the clock that has just come and does not wait for the end of the track.
pub fn sharp(clocks: &[Clock], at: Time, zone: &TimeZone) -> Option<(ClockSlot, Time)> {
    let (c, start) = clock_at(clocks, &at.at(zone))?;
    c.slots.into_iter().filter(|s| s.sharp).map(|s| (due(start, &s), s)).find(|(d, _)| at >= *d && at.since(*d) < CUT_WITHIN).map(|(d, s)| (s, d))
}

impl Planner {
    /// Which moment of the clock has come and is still to be played, and what goes on until the next one.
    pub(super) fn clock_slots(&self, at: Time) -> (Option<ClockSlot>, Option<ClockSlot>) {
        let (mut now, mut on) = (None, None);
        let mut used = HashSet::new(); // each play is good for one moment only
        for back in [3600.0, 0.0] {
            let Some((c, start)) = clock_at(&self.clocks, &at.plus(-back).at(&self.zone)) else { continue };
            for s in c.slots {
                let d = due(start, &s);
                if d > at {
                    break;
                }
                if s.count == 0 {
                    if back == 0.0 {
                        on = Some(s);
                    }
                } else if !self.answered(&s, d, &mut used) && at.since(d) < LATE && now.is_none() {
                    now = Some(s);
                }
            }
        }
        (now, on)
    }

    /// Whether what a moment asks for has played. Those plays are taken for it.
    fn answered(&self, s: &ClockSlot, due: Time, used: &mut HashSet<usize>) -> bool {
        let mut ids = vec![s.playlist_id];
        let mut group = false;
        if let Some(pl) = self.playlist(s.playlist_id).filter(|p| p.source == kind::GROUP) {
            // A lineup leaves the names of its playlists.
            group = true;
            ids.extend(pl.members.iter().map(|m| m.playlist_id));
        }
        let first = self.recent.iter().position(|h| h.at < due.plus(-1.0)).unwrap_or(self.recent.len());
        let mut n = 0;
        for i in (0..first).rev() {
            if n >= s.count && !group {
                break;
            }
            let h = &self.recent[i];
            if h.at.since(due) >= LATE + ROOM {
                break;
            }
            let this = s.r#do == ANNOUNCEMENT && h.announce == s.announce_id || s.r#do == PLAYLIST && h.playlist != 0 && ids.contains(&h.playlist);
            if this && used.insert(i) {
                n += 1;
            }
        }
        n >= s.count || group && n > 0
    }

    /// Whether an announcement has its moments in the clock of this hour: its own minute does not count there.
    pub(super) fn clock_says(&self, id: i64, local: &ZonedDateTime) -> bool {
        clock_at(&self.clocks, local).is_some_and(|(c, _)| c.slots.iter().any(|s| s.r#do == ANNOUNCEMENT && s.announce_id == id))
    }

    /// Plays what a moment of the clock asks for.
    pub(crate) async fn picks_of_slot(&mut self, s: &ClockSlot, at: Time) -> Vec<Pick> {
        let why = note("clock_of_the_radio_at_minute", &[("minute", &s.at)]);
        if s.r#do == ANNOUNCEMENT {
            let a = self.announce.iter().find(|a| a.id == s.announce_id).cloned();
            return a.map(|a| Pick { jingle: true, announce: Some(a), slot: Some(s.clone()), log: vec![why], ..Default::default() }).into_iter().collect();
        }
        if s.r#do != PLAYLIST || self.playlist(s.playlist_id).is_none_or(|p| p.source == kind::REMOTE && p.remote_type != "playlist") {
            return vec![];
        }
        let mut out = self.from_playlist(s.playlist_id, at).await;
        self.explain(&mut out, s.playlist_id, &why);
        for k in &mut out {
            k.slot = Some(s.clone());
        }
        out
    }

    /// The seconds left before something that starts on the dot. Zero: nothing near.
    pub(super) fn room(&self, at: Time) -> f64 {
        let hour = hour_of(&at.at(&self.zone));
        for ahead in [0.0, 3600.0] {
            let Some((c, start)) = clock_at(&self.clocks, &hour.plus(ahead).at(&self.zone)) else { continue };
            if let Some(d) = c.slots.iter().filter(|s| s.sharp).map(|s| due(start, s).since(at)).find(|d| *d > 0.0) {
                return if d > ROOM { 0.0 } else { d };
            }
        }
        0.0
    }

    /// Whether what a listener asked for has to wait: a moment of the clock has come, or one on the dot would cut the song.
    pub fn clock_first(&self, length: f64, at: Time) -> bool {
        if self.clock_slots(at).0.is_some() {
            return true;
        }
        let room = self.room(at);
        room > 0.0 && length > room + 10.0 && length < ROOM
    }
}

/// Orders the tracks so that the one on air before a precise moment ends near it: close enough to fade, or early enough to leave room
/// for another one. Among equals the order stays.
pub(super) fn fits(list: &mut [Track], room: f64) {
    let cost = |it: &Track| {
        let left = room - it.length;
        match () {
            () if it.length <= 0.0 => 500.0,
            () if left < -10.0 => 1000.0 - left,
            () if left < 25.0 => left.abs(),
            () if left < 120.0 => 200.0 + left,
            () => 100.0,
        }
    };
    list.sort_by(|a, b| cost(a).total_cmp(&cost(b)));
}
