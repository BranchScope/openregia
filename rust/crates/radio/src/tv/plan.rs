//! What goes on air on the TV, and when. Nothing here touches the clock or the database: the same steps say what comes next and what the
//! whole day will look like.

use base::schedule::{between, current, on_day};
use data::{ScheduleItem, Time, TvChannel, TvList, TvOpen, TvPlan, TvSlot};
use jiff::tz::TimeZone;
use std::collections::{BTreeMap, HashMap};
use std::sync::Arc;

/// Seconds: a list that starts this soon has already started. Videos are cut where a piece ends, which can be so far from the hour.
const NEAR: f64 = 2.1;
/// Seconds: no ad comes sooner than this after a video began, nor later than this before it ends.
const QUIET: f64 = 60.0;
/// Seconds: ads can interrupt only a video longer than this.
const LONG: f64 = 1200.0;

/// A video that is ready.
#[derive(Debug, Default)]
pub struct Film {
    pub id: i64,
    pub key: String,
    pub title: String,
    pub kind: String,
    /// Size and pictures a second.
    pub look: String,
    /// The days of an ad. YYYY-MM-DD or empty.
    pub days: [String; 2],
    /// When each piece begins, and then the end of the last one.
    pub starts: Vec<f64>,
    /// Where each piece begins in its file, and then the end of the last one: the good copy and the small one.
    pub at: [Vec<u64>; 2],
}

impl Film {
    pub fn pieces(&self) -> usize {
        self.starts.len().saturating_sub(1)
    }

    pub fn length(&self) -> f64 {
        self.starts.last().copied().unwrap_or(0.0)
    }

    /// The edge closest to a second.
    fn edge(&self, second: f64) -> usize {
        let i = self.starts.partition_point(|s| *s < second);
        match i {
            0 => 0,
            i if i >= self.starts.len() => self.pieces(),
            i if second - self.starts[i - 1] < self.starts[i] - second => i - 1,
            i => i,
        }
    }
}

/// Everything there is to broadcast.
#[derive(Default)]
pub struct Shelf {
    pub set: TvChannel,
    pub lists: Vec<TvList>,
    pub films: HashMap<i64, Arc<Film>>,
    pub jingles: Vec<Arc<Film>>,
    pub ads: Vec<Arc<Film>>,
    pub zone: Option<TimeZone>,
}

/// A piece of a video, with its place on air.
#[derive(Clone, Debug)]
pub struct Next {
    pub film: Arc<Film>,
    pub list: i64,
    pub first: usize,
    pub pieces: usize,
}

impl Next {
    fn whole(film: &Arc<Film>, list: i64) -> Next {
        Next { film: film.clone(), list, first: 0, pieces: film.pieces() }
    }

    pub fn seconds(&self) -> f64 {
        self.film.starts[self.first + self.pieces] - self.film.starts[self.first]
    }
}

impl Shelf {
    fn zone(&self) -> TimeZone {
        self.zone.clone().unwrap_or(TimeZone::UTC)
    }

    /// The videos of a list that can go on air.
    fn ready<'a>(&'a self, l: &'a TvList) -> impl Iterator<Item = &'a Arc<Film>> {
        l.videos.iter().filter_map(|id| self.films.get(id)).filter(|f| f.pieces() > 0)
    }

    fn lists(&self, hours: bool) -> impl Iterator<Item = &TvList> {
        self.lists.iter().filter(move |l| l.is_enabled && l.schedule.is_empty() != hours && self.ready(l).next().is_some())
    }

    /// The list of a moment, and when its slot began.
    fn list_at(&self, p: &TvPlan, at: Time) -> Option<(&TvList, Option<Time>)> {
        let now = at.plus(NEAR).at(&self.zone());
        let over = |l: &TvList, s: &TvSlot| s.played >= self.ready(l).count() as i64;
        let mut best: Option<(&TvList, Time)> = None;
        for l in self.lists(true) {
            let Some((it, o)) = current(&l.schedule, &now) else { continue };
            if single(it) && p.slots.get(&l.id).is_some_and(|s| s.start == o.start && over(l, s)) {
                continue;
            }
            if best.is_none_or(|(b, _)| l.on_time && !b.on_time) {
                best = Some((l, o.start));
            }
        }
        // Once begun, a list that starts at an hour and has no end goes on until its last video.
        if best.is_none_or(|(b, _)| !b.on_time) {
            let going = self.lists(true).find_map(|l| {
                let s = p.slots.get(&l.id).filter(|s| s.played > 0 && !over(l, s) && at.since(s.start) < 86400.0)?;
                let day = s.start.at(&self.zone()).date();
                let same = |i: &&ScheduleItem| single(i) && on_day(*i, day, &self.zone()).is_some_and(|o| o.start == s.start);
                l.schedule.iter().find(same).map(|_| (l, s.start))
            });
            best = going.or(best);
        }
        if let Some((l, start)) = best {
            return Some((l, Some(start)));
        }
        let always: Vec<&TvList> = self.lists(false).collect();
        let open = always.iter().find(|l| p.open.contains_key(&l.id));
        open.or_else(|| always.get(p.turn as usize % always.len().max(1))).map(|l| (*l, None))
    }

    /// Chooses what comes after, and remembers it. None: there is nothing for this hour.
    pub fn next(&self, p: &mut TvPlan, at: Time) -> Option<Next> {
        let (l, slot) = self.list_at(p, at)?;
        let last_ad = *p.last_ad.get_or_insert(at);
        let begins = slot.is_some_and(|s| p.slots.get(&l.id).is_none_or(|x| x.start != s));
        if begins {
            p.left = 0;
            p.slots.insert(l.id, TvSlot { start: slot.unwrap_or_default(), played: 0 });
            if l.how == "from_start" {
                p.given.remove(&l.id);
                p.open.remove(&l.id);
            }
        }
        let today = at.at(&self.zone()).date().to_string();
        let ads: Vec<&Arc<Film>> =
            self.ads.iter().filter(|f| f.pieces() > 0 && (f.days[0].is_empty() || f.days[0] <= today) && (f.days[1].is_empty() || today <= f.days[1])).collect();
        let due = (self.set.ad_every > 0 && !ads.is_empty()).then(|| last_ad.plus(self.set.ad_every as f64 * 60.0));
        if p.left == 0 && !begins && due.is_some_and(|d| d <= at) && (self.set.break_long || !p.open.contains_key(&l.id)) {
            p.left = self.set.ads_in_a_row.clamp(1, ads.len() as i64);
        }
        if p.left > 0 && !ads.is_empty() {
            let f = ads[p.ads as usize % ads.len()];
            (p.ads, p.left, p.last_ad) = (p.ads + 1, p.left - 1, Some(at.plus(f.length())));
            return Some(Next::whole(f, l.id));
        }
        p.left = 0;
        let left = p.open.remove(&l.id).filter(|o| l.videos.contains(&o.video));
        let (film, first) = match left.and_then(|o| Some((self.films.get(&o.video)?, o.piece as usize))).filter(|(f, n)| *n < f.pieces()) {
            Some(x) => x,
            None => {
                let jingles: Vec<&Arc<Film>> = self.jingles.iter().filter(|f| f.pieces() > 0).collect();
                if self.set.jingle_every > 0 && p.since >= self.set.jingle_every && !jingles.is_empty() && !(begins && l.on_time) {
                    (p.since, p.jingles) = (0, p.jingles + 1);
                    return Some(Next::whole(jingles[(p.jingles - 1) as usize % jingles.len()], l.id));
                }
                let n = p.given.entry(l.id).or_default();
                let f = self.pick(l, *n)?;
                *n += 1;
                p.since += 1;
                match p.slots.get_mut(&l.id).filter(|_| slot.is_some()) {
                    Some(s) => s.played += 1,
                    None => p.turn += 1,
                }
                (f, 0)
            }
        };
        let (from, mut end) = (film.starts[first], film.pieces());
        let over = at.plus(film.length() - from);
        if let Some(t) = self.cut(l.id, at, over) {
            end = film.edge(from + t.since(at)).clamp(first + 1, end);
        }
        if let Some(d) = due.filter(|d| self.set.break_long && film.length() > LONG && *d < over) {
            let n = film.starts.partition_point(|s| *s < from + d.since(at).max(QUIET));
            if n < end && film.length() - film.starts[n] > QUIET {
                end = n;
            }
        }
        if end < film.pieces() {
            p.open.insert(l.id, TvOpen { video: film.id, piece: end as i64 });
        }
        Some(Next { film: film.clone(), list: l.id, first, pieces: end - first })
    }

    /// When a list that does not wait starts, between two moments.
    fn cut(&self, mine: i64, from: Time, to: Time) -> Option<Time> {
        let (a, b) = (from.plus(NEAR), to);
        let (za, zb) = (a.at(&self.zone()), b.at(&self.zone()));
        let starts = |l: &TvList| between(&l.schedule, &za, &zb).into_iter().map(|(_, o)| o.start).find(|t| *t > a);
        self.lists(true).filter(|l| l.on_time && l.id != mine).filter_map(starts).min()
    }

    /// The n-th video of a list, counting from when it was made.
    fn pick<'a>(&'a self, l: &'a TvList, n: i64) -> Option<&'a Arc<Film>> {
        let all: Vec<&Arc<Film>> = self.ready(l).collect();
        let (len, n) = (all.len() as i64, n.max(0));
        if len == 0 {
            return None;
        }
        let i = (n % len) as usize;
        if l.how != "shuffle" {
            return Some(all[i]);
        }
        let order = shuffled(l.id, n / len, all.len());
        Some(all[order[i]])
    }

    /// Goes through the hours to come.
    pub fn ahead(&self, mut p: TvPlan, from: Time, to: Time, most: usize) -> Vec<(Time, Next)> {
        let (mut at, mut out) = (from, vec![]);
        while at < to && out.len() < most {
            match self.next(&mut p, at) {
                Some(n) => {
                    let t = at;
                    at = at.plus(n.seconds().max(0.1));
                    out.push((t, n));
                }
                None => match self.opens(at, to) {
                    Some(t) => at = t,
                    None => break,
                },
            }
        }
        out
    }

    /// When there is something to see again.
    pub fn opens(&self, from: Time, to: Time) -> Option<Time> {
        let (a, b) = (from.plus(NEAR).at(&self.zone()), to.at(&self.zone()));
        self.lists(true).filter_map(|l| between(&l.schedule, &a, &b).into_iter().map(|(_, o)| o.start).find(|t| *t > from.plus(NEAR))).min()
    }
}

/// It starts at its hour, and ends with its last video.
fn single(i: &ScheduleItem) -> bool {
    i.start_time == i.end_time
}

/// The order of a round of a list: always the same for the same round, so that what is announced is what goes on air. The first of a
/// round is never the last of the one before.
fn shuffled(list: i64, round: i64, len: usize) -> Vec<usize> {
    let order = |round: i64| {
        let mut x = (list as u64).wrapping_mul(0x9e37_79b9_7f4a_7c15) ^ (round as u64).wrapping_mul(0xbf58_476d_1ce4_e5b9);
        let mut v: Vec<usize> = (0..len).collect();
        for i in (1..len).rev() {
            x = x.wrapping_add(0x9e37_79b9_7f4a_7c15);
            let mut z = x;
            z = (z ^ (z >> 30)).wrapping_mul(0xbf58_476d_1ce4_e5b9);
            z = (z ^ (z >> 27)).wrapping_mul(0x94d0_49bb_1331_11eb);
            v.swap(i, ((z ^ (z >> 31)) % (i as u64 + 1)) as usize);
        }
        v
    };
    let mut v = order(round);
    if round > 0 && len > 2 && order(round - 1).last() == v.first() {
        v.swap(0, 1);
    }
    v
}

/// What a person reads: the parts of a video interrupted by ads are one video.
pub fn joined(l: &[(Time, Next)]) -> Vec<(Time, f64, Arc<Film>, i64)> {
    let mut out: Vec<(Time, f64, Arc<Film>, i64)> = vec![];
    let mut at: BTreeMap<i64, usize> = BTreeMap::new();
    for (t, n) in l.iter().filter(|(_, n)| n.film.kind == "program") {
        match at.get(&n.list).filter(|i| n.first > 0 && out[**i].2.id == n.film.id) {
            Some(i) => out[*i].1 = t.since(out[*i].0) + n.seconds(),
            None => {
                at.insert(n.list, out.len());
                out.push((*t, n.seconds(), n.film.clone(), n.list));
            }
        }
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    fn film(id: i64, kind: &str, seconds: f64) -> Arc<Film> {
        let n = (seconds / 4.0).ceil() as usize;
        let starts = (0..=n).map(|i| (i as f64 * 4.0).min(seconds)).collect();
        Arc::new(Film { id, kind: kind.into(), title: format!("{kind} {id}"), starts, ..Default::default() })
    }

    fn list(id: i64, videos: &[i64], hours: &[(i64, i64)]) -> TvList {
        let schedule = hours.iter().map(|(a, b)| ScheduleItem { start_time: *a, end_time: *b, ..Default::default() }).collect();
        TvList { id, is_enabled: true, how: "in_order".into(), videos: videos.to_vec(), schedule, ..Default::default() }
    }

    fn shelf(lists: Vec<TvList>, films: &[(i64, f64)]) -> Shelf {
        Shelf { lists, films: films.iter().map(|(id, s)| (*id, film(*id, "program", *s))).collect(), ..Default::default() }
    }

    fn time(s: &str) -> Time {
        Time::from(&format!("2027-01-04T{s}:00Z").parse::<jiff::Timestamp>().unwrap().to_zoned_datetime(TimeZone::UTC))
    }

    /// The hour and the number of everything, with * for what does not start from its beginning.
    fn say(s: &Shelf, from: &str, to: &str) -> String {
        let l = s.ahead(TvPlan::default(), time(from), time(to), 500);
        let one = |(t, n): &(Time, Next)| format!("{} {}{}", t.at(&TimeZone::UTC).strftime("%H:%M"), n.film.id, if n.first > 0 { "*" } else { "" });
        l.iter().map(one).collect::<Vec<_>>().join(", ")
    }

    #[test]
    fn day_and_night() {
        let s = shelf(vec![list(1, &[1, 2, 3], &[])], &[(1, 600.0), (2, 1200.0), (3, 300.0)]);
        assert_eq!(say(&s, "10:00", "11:00"), "10:00 1, 10:10 2, 10:30 3, 10:35 1, 10:45 2");
        // Two lists that are always on take turns.
        let s = shelf(vec![list(1, &[1], &[]), list(2, &[2, 3], &[])], &[(1, 600.0), (2, 600.0), (3, 600.0)]);
        assert_eq!(say(&s, "10:00", "11:00"), "10:00 1, 10:10 2, 10:20 1, 10:30 3, 10:40 1, 10:50 2");
        assert!(shelf(vec![list(1, &[9], &[])], &[]).next(&mut TvPlan::default(), time("10:00")).is_none(), "nothing is ready");
    }

    #[test]
    fn hours() {
        let films = [(1, 1200.0), (2, 1500.0), (3, 600.0)];
        // It waits for the end of the video on air; afterwards the other one goes on.
        let s = shelf(vec![list(1, &[1], &[]), list(2, &[2], &[(1030, 1100)])], &films);
        assert_eq!(say(&s, "10:00", "11:30"), "10:00 1, 10:20 1, 10:40 2, 11:05 1, 11:25 1");
        // It does not wait: the video goes on later, from where it was.
        let mut s = shelf(vec![list(1, &[1], &[]), list(2, &[3], &[(1030, 1030)])], &films);
        s.lists[1].on_time = true;
        assert_eq!(say(&s, "10:00", "11:00"), "10:00 1, 10:20 1, 10:30 3, 10:40 1*, 10:50 1");
        // Only its hours: then there is nothing.
        let s = shelf(vec![list(2, &[3], &[(1030, 1045), (1200, 1200)])], &films);
        assert_eq!(say(&s, "10:00", "13:00"), "10:30 3, 10:40 3, 12:00 3");
        assert_eq!(s.opens(time("11:00"), time("13:00")), Some(time("12:00")));
        // At a single time every video goes once, even if it takes long.
        let s = shelf(vec![list(1, &[3], &[]), list(2, &[1, 2, 1], &[(1000, 1000)])], &films);
        assert_eq!(say(&s, "10:00", "11:20"), "10:00 1, 10:20 2, 10:45 1, 11:05 3, 11:15 3");
    }

    #[test]
    fn from_where_it_was() {
        let mut s = shelf(vec![list(1, &[1, 2, 3], &[(1000, 1015), (1200, 1215)])], &[(1, 600.0), (2, 600.0), (3, 600.0)]);
        assert_eq!(say(&s, "09:00", "13:00"), "10:00 1, 10:10 2, 12:00 3, 12:10 1");
        s.lists[0].how = "from_start".into();
        assert_eq!(say(&s, "09:00", "13:00"), "10:00 1, 10:10 2, 12:00 1, 12:10 2");
        s.lists[0].how = "shuffle".into();
        let (a, b) = (say(&s, "09:00", "13:00"), say(&s, "09:00", "13:00"));
        assert_eq!(a, b, "what is announced is what goes on air");
        for round in 0..50 {
            let mut v = shuffled(7, round, 5);
            assert_ne!(shuffled(7, round + 1, 5)[0], v[4], "never twice in a row");
            v.sort();
            assert_eq!(v, [0, 1, 2, 3, 4]);
        }
    }

    #[test]
    fn jingles_and_ads() {
        let mut s = shelf(vec![list(1, &[1, 2], &[])], &[(1, 600.0), (2, 1800.0)]);
        (s.jingles, s.set.jingle_every) = (vec![film(50, "jingle", 8.0)], 2);
        assert_eq!(say(&s, "10:00", "11:20"), "10:00 1, 10:10 2, 10:40 50, 10:40 1, 10:50 2");
        // Nothing comes before a list that starts on the dot.
        s.lists.push(TvList { on_time: true, ..list(2, &[1], &[(1040, 1040)]) });
        assert_eq!(say(&s, "10:00", "11:20"), "10:00 1, 10:10 2, 10:40 1, 10:50 50, 10:50 1, 11:00 2");
        s.lists.pop();
        s.set.jingle_every = 0;
        (s.ads, s.set.ad_every, s.set.ads_in_a_row) = (vec![film(60, "ad", 20.0), film(61, "ad", 40.0), film(62, "ad", 60.0)], 15, 2);
        // Between a video and the other.
        assert_eq!(say(&s, "10:00", "11:00"), "10:00 1, 10:10 2, 10:40 60, 10:40 61, 10:41 1, 10:51 2");
        // In the middle of the long ones too, but never close to their two ends.
        s.set.break_long = true;
        assert_eq!(say(&s, "10:00", "11:00"), "10:00 1, 10:10 2, 10:15 60, 10:15 61, 10:16 2*, 10:31 62, 10:32 60, 10:32 2*, 10:42 1, 10:52 61, 10:53 62, 10:54 2");
        let l = joined(&s.ahead(TvPlan::default(), time("10:00"), time("11:00"), 99));
        assert_eq!(l.iter().map(|x| (x.2.id, x.1 as i64 / 60)).collect::<Vec<_>>(), [(1, 10), (2, 32), (1, 10), (2, 15)]);
        // Each ad has its days.
        s.ads = vec![Arc::new(Film { days: ["2027-02-01".into(), String::new()], starts: vec![0.0, 4.0], kind: "ad".into(), ..Default::default() })];
        assert_eq!(say(&s, "10:00", "10:45"), "10:00 1, 10:10 2, 10:40 1");
    }

    #[test]
    fn edges() {
        let f = film(1, "program", 21.0);
        assert_eq!([-1.0, 1.9, 2.1, 4.0, 19.0, 20.8, 99.0].map(|s| f.edge(s)), [0, 0, 1, 1, 5, 6, 6]);
        assert_eq!((f.pieces(), f.length()), (6, 21.0));
    }
}
