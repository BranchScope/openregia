//! What plays at its own moment: ads, announcements, the voice that presents the tracks.

use super::*;
use base::schedule::Slot;
use jiff::civil::Date;
use jiff::{ToSpan, ZonedDateTime};

/// How long before the end of its hours the last ad is due.
const LAST_TRACK: f64 = 360.0;

/// An advertiser with its recordings, played in turn.
#[derive(Clone, Debug, Default)]
pub struct Ads {
    pub campaign: Campaign,
    pub spots: Vec<Track>,
    /// Since the beginning.
    pub plays: i64,
}

/// The hours in which something may play. The same start and end: all day.
#[derive(Clone, Copy, Default)]
pub struct Hours<'a> {
    pub from: i64,
    pub to: i64,
    pub days: &'a [i64],
    pub first: &'a str,
    pub last: &'a str,
}

impl Slot for Hours<'_> {
    fn start_time(&self) -> i64 {
        self.from
    }
    fn end_time(&self) -> i64 {
        self.to
    }
    fn start_date(&self) -> &str {
        self.first
    }
    fn end_date(&self) -> &str {
        self.last
    }
    fn days(&self) -> &[i64] {
        self.days
    }
}

impl Hours<'_> {
    fn on(self, day: Date, zone: &TimeZone) -> Option<Occurrence> {
        if self.from != self.to {
            return schedule::on_day(&self, day, zone);
        }
        let mut o = schedule::on_day(&Hours { from: 0, to: 0, ..self }, day, zone)?;
        o.end = schedule::moment(day.checked_add(1.day()).ok()?, 0, zone);
        Some(o)
    }

    /// The hours of the day, or of the night begun yesterday, that hold this moment.
    pub fn holding(self, at: Time, local: &ZonedDateTime) -> Option<Occurrence> {
        let today = local.date();
        [Some(today), today.checked_sub(1.day()).ok()].into_iter().flatten().find_map(|d| self.on(d, local.time_zone()).filter(|o| at >= o.start && at < o.end))
    }
}

impl Planner {
    /// An announcement or an ad, when its moment has come.
    pub(super) fn special(&mut self, at: Time) -> Option<Pick> {
        let local = at.at(&self.zone);
        for a in &self.announce {
            let Some(o) = (Hours { from: a.start_time, to: a.end_time, days: &a.days, ..Default::default() }).holding(at, &local) else { continue };
            if self.clock_says(a.id, &local) {
                continue;
            }
            let due = clock::minute_before(at, a.minute, &self.zone);
            if at.since(due) >= 600.0 || due < o.start || self.recent.iter().any(|h| h.announce == a.id && h.at >= due) {
                continue;
            }
            return Some(Pick {
                jingle: true,
                announce: Some(a.clone()),
                log: vec![note("at_minute_minute_of_every_hour", &[("minute", &a.minute)])],
                ..Default::default()
            });
        }
        if self.recent.front().is_some_and(|h| h.campaign != 0) {
            return None; // one at a time: music in between
        }
        let mut best: Option<(usize, f64)> = None;
        for (i, x) in self.ads.iter().enumerate() {
            let c = &x.campaign;
            let Some(o) = (Hours { from: c.start_time, to: c.end_time, days: &c.days, first: &c.start_date, last: &c.end_date }).holding(at, &local) else { continue };
            if x.spots.is_empty() {
                continue;
            }
            let (mut today, mut last, mut near) = (0, Time::ZERO, false);
            for h in self.recent.iter().filter(|h| h.campaign != 0) {
                if h.campaign == c.id && h.at >= o.start {
                    today += 1;
                    last = last.max(h.at);
                }
                let rival = self.ads.iter().find(|a| a.campaign.id == h.campaign && a.campaign.id != c.id);
                near |= !c.sector.is_empty() && rival.is_some_and(|r| artist_key(&r.campaign.sector) == artist_key(&c.sector)) && at.since(h.at) < self.ads_gap;
            }
            let n = c.per_day.max(1);
            if near || today >= n {
                continue;
            }
            // The plays are spread over the hours: the first one half a step in, then one at every step. They are all out some minutes before
            // the end: the track on air then may be long.
            let all = o.seconds();
            let step = (all - LAST_TRACK.min(all / 4.0)) / n as f64;
            let wait = at.since(o.start) - (step * today as f64 + step / 2.0);
            // Late, and little time left: closer together.
            if wait < 0.0 || today > 0 && at.since(last) < (step / 2.0).min(o.end.since(at) / (n - today + 1) as f64) {
                continue;
            }
            if best.is_none_or(|b| wait / step > b.1) {
                best = Some((i, wait / step));
            }
        }
        if let Some((i, _)) = best {
            let x = &mut self.ads[i];
            x.plays += 1;
            let item = x.spots[(x.plays - 1) as usize % x.spots.len()].clone();
            return Some(Pick {
                jingle: true,
                log: vec![note("sponsor_name", &[("name", &x.campaign.name)])],
                campaign: Some(x.campaign.clone()),
                item,
                ..Default::default()
            });
        }
        let every = self.host_talks(at)?;
        Some(Pick { jingle: true, host: true, log: vec![note("tracks_between_two_breaks", &[("n", &every)])], ..Default::default() })
    }

    /// Whether it is time for the synthetic voice to present the tracks, and after how many. It never follows other words.
    pub(super) fn host_talks(&self, at: Time) -> Option<i64> {
        let h = self.host.as_ref()?;
        Hours { from: h.start_time, to: h.end_time, days: &h.days, ..Default::default() }.holding(at, &at.at(&self.zone))?;
        let every = h.every.max(1);
        let mut songs = 0;
        for (i, p) in self.recent.iter().enumerate() {
            if p.host || p.announce != 0 && i == 0 {
                return (p.host && songs >= every).then_some(every);
            }
            songs += !p.jingle as i64;
        }
        (songs >= every).then_some(every)
    }
}
