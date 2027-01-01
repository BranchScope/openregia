//! Whole days of make-believe stations, played on a copy of their playlists as the dress rehearsal does.

use super::tests::{at, pl};
use super::*;
use crate::draft::{Copy, Draft, Row};
use crate::energy::flat_days;
use base::schedule::moment;
use data::{RotationGroup, ScheduleItem};
use jiff::civil::{Date, Weekday, date};
use jiff::{ToSpan, ZonedDateTime};
use std::sync::Arc;

struct Heard {
    at: Time,
    playlist: i64,
    jingle: bool,
    campaign: i64,
    item: Track,
}

type Lists = HashMap<i64, Vec<Row>>;

async fn play(p: &mut Planner, d: &Draft, from: Time, days: i64) -> Vec<Heard> {
    let (mut out, mut at, end) = (vec![], from, from.days(days));
    while at < end {
        p.starved.clear();
        let picks = p.next(at).await;
        assert!(!picks.is_empty(), "silence at {at:?}");
        for k in picks {
            if k.campaign.is_none() && !k.again && p.playlist(k.playlist).is_some_and(|l| l.order != kind::RANDOM) {
                d.take(k.playlist, k.item.row);
            }
            p.remember(k.playlist, k.jingle, &k.item, at);
            let campaign = k.campaign.map_or(0, |c| c.id);
            p.recent[0].campaign = campaign;
            let long = k.item.length;
            out.push(Heard { at, playlist: k.playlist, jingle: k.jingle, campaign, item: k.item });
            at = at.plus(long);
        }
        while p.recent.back().is_some_and(|h| at.since(h.at) > 26.0 * 3600.0) {
            p.recent.pop_back();
        }
    }
    out
}

/// A playlist: some tracks of each age, in weeks.
fn library(from: i64, now: Time, ages: &[(i64, i64)]) -> Vec<Row> {
    let ages = ages.iter().flat_map(|(w, n)| (0..*n).map(move |_| *w));
    (from + 1..)
        .zip(ages)
        .map(|(i, w)| {
            let item = Track {
                row: i,
                media: i,
                song: format!("s{i}"),
                title: format!("T{i}"),
                artist: format!("A{}", i % 97),
                length: 210.0,
                since: now.days(-7 * w - 1),
                energy: -1.0,
                ..Default::default()
            };
            Row { item, position: 0, shuffle: i * 7919 % 10007, pending: true }
        })
        .collect()
}

fn station(now: Time, groups: &[RotationGroup], lists: Lists, pls: Vec<Playlist>, seed: u64) -> (Planner, Arc<Draft>) {
    let mut a = Aging { groups: groups.to_vec(), played: Some(HashMap::new()), ..Default::default() };
    let old = a.old(now);
    for (id, rows) in &lists {
        for r in rows {
            if r.item.since > old {
                a.rows.push(Aged { item: r.item.clone(), playlist: *id });
                a.since.insert(r.item.song.clone(), r.item.since);
            } else {
                a.classic.insert(*id);
            }
        }
    }
    a.rows.sort_by_key(|r| r.item.row);
    let d = Draft::of(lists, &pls, StdRng::seed_from_u64(seed + 1000));
    let mut p = Planner::new(pls, Box::new(Copy(d.clone())), TimeZone::get("Europe/Rome").unwrap());
    (p.luck, p.apart) = (StdRng::seed_from_u64(seed), 7200.0);
    p.aging = (!groups.is_empty()).then_some(a);
    (p, d)
}

fn shuffled(id: i64) -> Playlist {
    Playlist { order: kind::SHUFFLE.into(), ..pl(id, kind::DEFAULT) }
}

fn groups(l: &[(i64, i64)]) -> Vec<RotationGroup> {
    l.iter().map(|(weeks, per_day)| RotationGroup { weeks: *weeks, per_day: *per_day, ..Default::default() }).collect()
}

/// How many times a day each track of a group plays, on average.
fn per_day(l: &[Heard], days: f64, of: impl Fn(&Heard) -> Option<usize>) -> HashMap<Option<usize>, f64> {
    let mut n: HashMap<Option<usize>, (f64, HashSet<i64>)> = HashMap::new();
    for x in l {
        let g = n.entry(of(x)).or_default();
        g.0 += 1.0;
        g.1.insert(x.item.media);
    }
    n.into_iter().map(|(k, (plays, tracks))| (k, plays / tracks.len() as f64 / days)).collect()
}

fn counted(l: &[Heard]) -> HashMap<i64, i64> {
    let mut n = HashMap::new();
    l.iter().for_each(|x| *n.entry(x.item.media).or_default() += 1);
    n
}

fn least_and_most(n: &HashMap<i64, i64>) -> (i64, i64) {
    (n.values().copied().min().unwrap_or(0), n.values().copied().max().unwrap_or(0))
}

#[tokio::test]
async fn new_music_plays_more_then_less() {
    let (now, big) = (at("2026-03-02T00:00"), groups(&[(4, 5), (8, 2)]));
    let (mut p, d) = station(now, &big, HashMap::from([(1, library(0, now, &[(0, 12), (6, 20), (50, 600)]))]), vec![shuffled(1)], 3);
    let l = play(&mut p, &d, now, 5).await;
    let n = per_day(&l, 5.0, |x| group_at(&big, x.item.since, now));
    assert!((n[&Some(0)] - 5.0).abs() < 0.5 && (n[&Some(1)] - 2.0).abs() < 0.3 && n[&None] <= 1.0, "{n:?}");
    // Spread over the day, and never the same artist twice in a row.
    let mut last = HashMap::new();
    for (i, x) in l.iter().enumerate() {
        assert!(i == 0 || l[i - 1].item.artist != x.item.artist, "{} twice in a row", x.item.artist);
        let again = last.insert(x.item.media, x.at).map(|t| x.at.since(t));
        assert!(group_at(&big, x.item.since, now) != Some(0) || again.is_none_or(|s| s >= 9000.0), "again after {again:?}");
    }
}

/// Whatever the number of new tracks, the classics keep a quarter of the time, and the new ones share the rest.
#[tokio::test]
async fn too_many_new_tracks_leave_room_for_the_classics() {
    let (now, big) = (at("2026-03-02T00:00"), groups(&[(4, 5), (8, 2)]));
    let (mut p, d) = station(now, &big, HashMap::from([(1, library(0, now, &[(0, 300), (50, 200)]))]), vec![shuffled(1)], 3);
    let slower = p.aging.as_ref().unwrap().paces(now).1;
    assert!((4.0..6.0).contains(&slower), "{slower} times slower");
    let (new, classics): (Vec<Heard>, Vec<Heard>) = play(&mut p, &d, now, 4).await.into_iter().partition(|x| group_at(&big, x.item.since, now).is_some());
    let share = classics.len() as f64 / (classics.len() + new.len()) as f64;
    assert!((0.22..0.35).contains(&share), "classics {share} of the time");
    let n = counted(&new);
    let (least, most) = least_and_most(&n);
    assert!(n.len() == 300 && most - least <= 2, "{} new tracks on air, from {least} to {most} times", n.len());
}

/// A library where everything is new, and one where nothing is: no silence, no favorites.
#[tokio::test]
async fn only_new_or_only_classics() {
    let (now, big) = (at("2026-03-02T00:00"), groups(&[(4, 5), (8, 2)]));
    for (age, tracks) in [(0, 60), (0, 3), (90, 60)] {
        let (mut p, d) = station(now, &big, HashMap::from([(1, library(0, now, &[(age, tracks)]))]), vec![shuffled(1)], 3);
        let n = counted(&play(&mut p, &d, now, 2).await);
        let (least, most) = least_and_most(&n);
        assert!(n.len() as i64 == tracks && most <= least * 3 / 2 + 2, "{tracks} of {age} weeks: {} on air, from {least} to {most} times", n.len());
    }
}

/// The weeks go by: a track moves on by itself, also in a rehearsal of the days to come.
#[tokio::test]
async fn tracks_change_group_by_themselves() {
    let (since, two) = (at("2026-03-02T10:00"), groups(&[(1, 6), (1, 2)]));
    for (day, want) in [(0, Some(0)), (6, Some(0)), (7, Some(1)), (13, Some(1)), (14, None), (400, None)] {
        assert_eq!(group_at(&two, since, since.days(day)), want, "after {day} days");
    }
    let now = at("2026-03-02T00:00");
    let mut list = library(0, now, &[(0, 5), (50, 400)]);
    list[..5].iter_mut().for_each(|r| r.item.since = now.days(-5)); // two days as new, then a week less often
    let (mut p, d) = station(now, &two, HashMap::from([(1, list)]), vec![shuffled(1)], 3);
    let mut n = [0; 12];
    for x in play(&mut p, &d, now, 12).await.iter().filter(|x| x.item.media <= 5) {
        n[(x.at.since(now) / 86400.0) as usize] += 1;
    }
    // As classics they play once a day, like the other four hundred.
    assert!(n[1] >= 26 && (7..=14).contains(&n[4]) && n[9..].iter().sum::<i32>() <= 20, "plays of the five tracks, day by day: {n:?}");
}

/// New tracks in a playlist of their own, the classics in another: the weights share out what is left.
#[tokio::test]
async fn new_tracks_in_a_playlist_of_their_own() {
    let (now, big) = (at("2026-03-02T00:00"), groups(&[(4, 5), (8, 2)]));
    let lists = HashMap::from([(1, library(0, now, &[(1, 10)])), (2, library(1000, now, &[(60, 300)])), (3, library(2000, now, &[(60, 300)]))]);
    let of = |id, weight| Playlist { weight, ..shuffled(id) };
    let (mut p, d) = station(now, &big, lists, vec![of(1, 3), of(2, 6), of(3, 2)], 3);
    let l = play(&mut p, &d, now, 4).await;
    let n = |id| l.iter().filter(|x| x.playlist == id).count() as f64;
    assert!((n(1) / 40.0 - 5.0).abs() < 0.5, "new tracks {} times a day", n(1) / 40.0);
    assert!((2.2..4.0).contains(&(n(2) / n(3))), "weights 6 and 2, plays {} and {}", n(2), n(3));
}

/// The jingle every three tracks, the show on the hour and the list in order do not know that the tracks have an age.
#[tokio::test]
async fn the_rotation_leaves_the_rest_alone() {
    let (now, big) = (at("2026-03-02T00:00"), groups(&[(4, 5), (8, 2)]));
    let jingle = Playlist { per_songs: 3, is_jingle: true, ..pl(2, kind::PER_SONGS) };
    let show = Playlist { schedule: vec![ScheduleItem { start_time: 1000, end_time: 1100, ..Default::default() }], ..pl(3, kind::DEFAULT) };
    let (mut j, mut s) = (library(5000, now, &[(0, 2)]), library(6000, now, &[(0, 40)]));
    j.iter_mut().for_each(|r| r.item.length = 8.0);
    (0..).zip(&mut s).for_each(|(i, r)| r.position = i);
    let (mut p, d) = station(now, &big, HashMap::from([(1, library(0, now, &[(0, 10), (50, 300)])), (2, j), (3, s)]), vec![shuffled(1), jingle, show], 3);
    p.aging.as_mut().unwrap().rows.retain(|r| r.playlist == 1); // as `aging_of` does
    let (mut gap, mut last) = (0, 0);
    for x in play(&mut p, &d, now, 1).await {
        let h = x.at.at(&p.zone).hour();
        assert!(!(x.playlist == 3 && h != 10 || x.playlist == 1 && h == 10), "playlist {} at {h}", x.playlist);
        if x.playlist == 3 {
            assert!(x.item.media > last, "out of order");
            last = x.item.media;
        }
        if x.jingle {
            assert!(gap <= 3, "{gap} tracks without a jingle");
        }
        gap = if x.jingle { 0 } else { gap + 1 };
    }
}

#[test]
fn not_too_much_alike() {
    let mut p = Planner::new(vec![], Box::new(Copy(Draft::of(HashMap::new(), &[], StdRng::seed_from_u64(1)))), TimeZone::UTC);
    let before = Played { artists: vec!["Ann".into()], title: "Sea (Live)".into(), bpm: 120.0, key: "Am".into(), energy: 60.0, ..Default::default() };
    p.recent = [Played { jingle: true, ..Default::default() }, before].into();
    let of = |artist: &str, title: &str, bpm, key: &str, energy| Track { artist: artist.into(), title: title.into(), bpm, key: key.into(), energy, ..Default::default() };
    for (it, mixes, close) in [
        (of("Bob", "Sky", 121.0, "Am", 62.0), false, true),
        (of("Bob", "Sky", 121.0, "Am", 62.0), true, false),
        (of("Bob", "Sky", 121.0, "Am", 80.0), false, false),
        (of("Bob", "Sky", 121.0, "F#", 62.0), false, false),
        (of("Bob", "Sky", 100.0, "Am", 62.0), false, false),
        (of("Bob", "Sky", 121.0, "Am", -1.0), false, false),
        (of("Bob", "Sea [Remix]", 0.0, "", -1.0), true, true),
        (of("ann ", "Sky", 0.0, "", -1.0), false, true),
        (Track { artists: vec!["Bob".into(), "Ann".into()], ..of("Bob & Ann", "Sky", 0.0, "", -1.0) }, false, true),
    ] {
        assert_eq!(p.too_close(&it, mixes), close, "{it:?}, mixes {mixes}");
    }
}

#[tokio::test]
async fn the_music_follows_the_curve() {
    let now = at("2026-03-02T00:00");
    let (mut list, mut luck) = (library(0, now, &[(50, 400)]), StdRng::seed_from_u64(5));
    list.iter_mut().for_each(|r| r.item.energy = luck.random_range(10.0..90.0));
    let mut days = flat_days(50);
    for h in 0..24 {
        (days[0][h], days[1][h]) = (if h < 12 { 15 } else { 85 }, 85);
    }
    let ranks: Arc<Vec<f64>> = Arc::new((0..=100).map(|i| 10.0 + i as f64 * 0.8).collect());
    for rotation in [vec![], groups(&[(4, 5), (8, 2)])] {
        let (mut p, d) = station(now, &rotation, HashMap::from([(1, list.clone())]), vec![shuffled(1)], 3);
        let m = Mood { days: days.clone(), ranks: ranks.clone(), zone: p.zone.clone() };
        p.mood = Some(m.clone());
        let l = play(&mut p, &d, now, 2).await;
        let (mut far, mut seen) = (0.0, HashMap::new());
        for x in &l {
            far += (m.rank(x.item.energy) - m.target(x.at)).abs() / l.len() as f64;
            let again = seen.insert(x.item.media, x.at).map(|t| x.at.since(t));
            assert!(again.is_none_or(|s| s >= p.apart), "again after {again:?}");
        }
        assert!(far <= 9.0 && seen.len() >= 200, "{far} points from the curve on average, {} tracks of 400 on air", seen.len());
    }
}

/// A curve that asks for what is not there gets the nearest, and the other rules come first.
#[tokio::test]
async fn a_curve_nobody_can_follow() {
    let now = at("2026-03-02T00:00");
    let mut list = library(0, now, &[(50, 40)]);
    (0..).zip(&mut list).for_each(|(i, r)| r.item.energy = 20.0 + (i % 5) as f64);
    let (mut p, d) = station(now, &[], HashMap::from([(1, list)]), vec![shuffled(1)], 3);
    p.mood = Some(Mood { days: flat_days(95), ranks: Arc::new((0..=100).map(f64::from).collect()), zone: p.zone.clone() });
    let mut last = HashMap::new();
    for x in play(&mut p, &d, now, 1).await {
        let again = last.insert(x.item.media, x.at).map(|t| x.at.since(t));
        assert!(again.is_none_or(|s| s >= 3600.0), "again after {again:?}");
    }
    assert_eq!(last.len(), 40);
}

/// A small station: eight artists, who are all on air every few minutes. The new tracks have to find their place all the same.
#[tokio::test]
async fn new_music_of_artists_who_are_always_on() {
    let (now, big) = (at("2026-09-14T00:00"), groups(&[(4, 5), (8, 2)]));
    let mut rows = library(0, now, &[(0, 6), (60, 24)]);
    (0..).zip(&mut rows).for_each(|(i, r)| (r.item.artist, r.item.length) = (format!("A{}", i % 8), 45.0));
    let (mut p, d) = station(now, &big, HashMap::from([(1, rows)]), vec![shuffled(1)], 3);
    let l = play(&mut p, &d, now, 3).await;
    let n = per_day(&l, 3.0, |x| group_at(&big, x.item.since, now));
    assert!((4.2..=5.5).contains(&n[&Some(0)]), "each new track plays {} times a day instead of 5", n[&Some(0)]);
    assert!(l.windows(2).all(|w| w[0].item.artist != w[1].item.artist), "an artist twice in a row");
}

/// At the end of a round only tracks of one artist may be left: who listens must not hear them one after the other.
#[tokio::test]
async fn the_same_artist_at_the_end_of_a_round() {
    let now = at("2026-03-02T00:00");
    for rotation in [vec![], groups(&[(4, 5), (8, 2)])] {
        for seed in 0..8 {
            // Eight artists: six new tracks, and twenty-four of many years ago.
            let mut rows = library(0, now, &[(0, 6), (400, 24)]);
            (0..).zip(&mut rows).for_each(|(i, r)| (r.item.artist, r.item.length, r.shuffle) = (format!("A{}", i % 8), 45.0, (i * 7919 + seed * 104_729) % 10007));
            let (mut p, d) = station(now, &rotation, HashMap::from([(1, rows)]), vec![shuffled(1)], seed as u64);
            p.apart = 600.0;
            let l = play(&mut p, &d, now, 1).await;
            let twice = l.windows(2).filter(|w| w[0].item.artist == w[1].item.artist).count();
            assert_eq!(twice, 0, "seed {seed}: the same artist twice in a row out of {}", l.len());
            if rotation.is_empty() {
                // And the round stays fair.
                let n = counted(&l);
                let (low, high) = least_and_most(&n);
                assert!(n.len() == 30 && high - low <= high / 10 + 1, "seed {seed}: from {low} to {high} plays");
            }
        }
    }
}

/// The clock on the wall: whether a slot is open at a moment, worked out without the code of the schedule.
fn in_slot(s: &ScheduleItem, at: &ZonedDateTime) -> bool {
    let (hm, mut day) = (at.hour() as i64 * 100 + at.minute() as i64, at.date());
    let (from, to) = (s.start_time, s.end_time);
    if from > to && hm < to {
        day = day.yesterday().unwrap(); // it began then
    } else if hm < from || from <= to && hm >= to {
        return false;
    }
    let k = day.to_string();
    let w = day.weekday().to_monday_one_offset() as i64;
    (s.days.is_empty() || s.days.contains(&w)) && (s.start_date.is_empty() || k >= s.start_date) && (s.end_date.is_empty() || k <= s.end_date)
}

/// Where the hour changes, and where it does not.
fn beginning(seed: u64) -> Date {
    [date(2026, 3, 27), date(2026, 10, 23), date(2026, 6, 1)][seed as usize % 3]
}

struct Made {
    luck: StdRng,
    lists: Lists,
    pls: Vec<Playlist>,
    id: i64,
}

impl Made {
    fn new(seed: u64) -> Made {
        Made { luck: StdRng::seed_from_u64(seed), lists: HashMap::new(), pls: vec![], id: 0 }
    }

    fn add(&mut self, r#type: &str, order: &str, tracks: i64, length: f64) -> i64 {
        let (r, id) = (&mut self.luck, self.pls.len() as i64 + 1);
        let weight = r.random_range(1..6);
        for _ in 0..tracks {
            self.id += 1;
            let i = self.id;
            let (artist, length) = (format!("A{}", r.random_range(0..60)), length * r.random_range(0.6..1.4));
            let item = Track { row: i, media: i, song: format!("s{i}"), title: format!("T{i}"), artist, length, energy: -1.0, ..Default::default() };
            self.lists.entry(id).or_default().push(Row { item, position: i, shuffle: r.random_range(0..i64::MAX), pending: true });
        }
        self.pls.push(Playlist { order: order.into(), weight, ..pl(id, r#type) });
        id
    }

    fn days(&mut self) -> Vec<i64> {
        (1..=7).filter(|_| self.luck.random_range(0..3) > 0).collect()
    }
}

/// Whole weeks of stations made at random, also where the hour changes: no silence, every show in its hours and only there, the jingles when
/// they are due, nothing twice in a row.
#[tokio::test]
async fn whole_weeks() {
    let rome = TimeZone::get("Europe/Rome").unwrap();
    for seed in 0..8 {
        let mut m = Made::new(seed);
        let day = beginning(seed);
        let from = moment(day, m.luck.random_range(0..24) * 100, &rome);
        let order = |m: &mut Made| [kind::SHUFFLE, kind::SHUFFLE, kind::SEQUENTIAL, kind::RANDOM][m.luck.random_range(0..4)];
        for _ in 0..m.luck.random_range(1..4) {
            let (o, n) = (order(&mut m), m.luck.random_range(40..100));
            m.add(kind::DEFAULT, o, n, 200.0);
        }
        let mut shows = vec![];
        for _ in 0..m.luck.random_range(0..4) {
            let (o, n) = (order(&mut m), m.luck.random_range(20..60));
            let id = m.add(kind::DEFAULT, o, n, 200.0);
            for _ in 0..m.luck.random_range(1..3) {
                let time = |r: &mut StdRng| r.random_range(0..24) * 100 + 15 * r.random_range(0..4);
                let mut s = ScheduleItem { start_time: time(&mut m.luck), end_time: time(&mut m.luck), days: m.days(), ..Default::default() };
                if s.start_time == s.end_time {
                    s.end_time = (s.start_time + 200) % 2400;
                }
                if m.luck.random_range(0..4) == 0 {
                    s.start_date = (day + 2.days()).to_string();
                }
                m.pls.last_mut().unwrap().schedule.push(s);
            }
            shows.push(id);
        }
        let kind_of_jingle = [kind::PER_SONGS, kind::PER_MINUTES, kind::PER_HOUR, ""][m.luck.random_range(0..4)];
        if !kind_of_jingle.is_empty() {
            let o = order(&mut m);
            m.add(kind_of_jingle, o, 3, 10.0);
            let (songs, minutes, minute, jingle) = (m.luck.random_range(1..6), m.luck.random_range(10..50), m.luck.random_range(0..60), m.luck.random_range(0..2) == 0);
            let p = m.pls.last_mut().unwrap();
            (p.per_songs, p.per_minutes, p.per_hour_minute, p.is_jingle) = (songs, minutes, minute, jingle);
        }
        let jingle = m.pls.last().filter(|_| !kind_of_jingle.is_empty()).cloned();
        let pls = m.pls.clone();
        let (mut p, d) = station(from, &[], m.lists, m.pls, seed + 1);
        p.apart = 5400.0;
        let l = play(&mut p, &d, from, 9).await;
        let (mut was, mut songs, mut last, mut hours): (Option<&Heard>, i64, Option<Time>, HashMap<i64, i64>) = (None, 0, None, HashMap::new());
        for (i, x) in l.iter().enumerate() {
            let local = x.at.at(&rome);
            let when = format!("seed {seed} from {from:?}, at {local}");
            if let Some(j) = jingle.as_ref().filter(|j| j.id == x.playlist) {
                if i == 0 {
                    continue; // the one of before the beginning
                }
                match &*j.r#type {
                    kind::PER_SONGS => assert_eq!(songs, j.per_songs, "{when}: a jingle too soon or too late"),
                    kind::PER_MINUTES => {
                        let gap = last.map(|t| x.at.since(t) / 60.0 - j.per_minutes as f64);
                        assert!(gap.is_none_or(|g| (0.0..=5.0).contains(&g)), "{when}: a jingle {gap:?} minutes late");
                    }
                    _ => {
                        let late = (local.minute() as i64 - j.per_hour_minute + 60) % 60 * 60 + local.second() as i64;
                        assert!(late <= 300, "{when}: the jingle of the minute {}", j.per_hour_minute);
                        *hours.entry(x.at.plus(-60.0 * j.per_hour_minute as f64).unix() / 3600).or_default() += 1;
                    }
                }
                (songs, last) = (0, Some(x.at));
                if !j.is_jingle {
                    was = Some(x); // it counts as a track
                }
                continue;
            }
            songs += 1;
            let twice = (local.month(), local.day(), local.hour()) == (10, 25, 2);
            let open = |id: &i64| pls[*id as usize - 1].schedule.iter().any(|s| in_slot(s, &local));
            if !twice {
                let show = shows.contains(&x.playlist);
                assert!(!show || open(&x.playlist), "{when}: the show {} out of its hours", x.playlist);
                assert!(show || !shows.iter().any(open), "{when}: music of every day in the hours of a show");
            }
            if let Some(w) = was {
                assert_ne!(w.item.song, x.item.song, "{when}: twice in a row");
                assert!(w.item.artist != x.item.artist || pls[x.playlist as usize - 1].order != kind::SHUFFLE, "{when}: {} twice in a row", x.item.artist);
            }
            was = Some(x);
        }
        if kind_of_jingle == kind::PER_HOUR {
            let (a, b) = (*hours.keys().min().unwrap(), *hours.keys().max().unwrap());
            assert!((a..=b).all(|h| hours.get(&h) == Some(&1)), "seed {seed}: an hour without its jingle, or with two: {hours:?}");
            assert!(b - a >= 9 * 24 - 4, "seed {seed}: jingles only for {} hours", b - a + 1);
        }
    }
}

/// The ads people paid for play as many times as agreed, in their hours, and what a clock asks for comes at its minute.
#[tokio::test]
async fn weeks_of_ads_and_clocks() {
    let rome = TimeZone::get("Europe/Rome").unwrap();
    for seed in 0..8 {
        let (mut m, day) = (Made::new(seed), beginning(seed));
        let from = moment(day, 0, &rome);
        m.add(kind::DEFAULT, kind::SHUFFLE, 120, 200.0);
        let mut clocks: Vec<Clock> = vec![];
        if m.luck.random_range(0..2) == 0 {
            let mut c = Clock { id: 1, is_enabled: true, hours: (0..168).filter(|_| m.luck.random_range(0..3) > 0).collect(), ..Default::default() };
            let mut minute = m.luck.random_range(0..8);
            while minute < 60 {
                let mut s = ClockSlot { at: minute, r#do: PLAYLIST.into(), sharp: m.luck.random_range(0..4) == 0, ..Default::default() };
                match m.luck.random_range(0..3) {
                    0 => (s.playlist_id, s.count) = (m.add(kind::ADVANCED, kind::SHUFFLE, 6, 20.0), m.luck.random_range(1..3)),
                    1 => s.playlist_id = m.add(kind::ADVANCED, kind::SHUFFLE, 60, 200.0),
                    _ => (s.r#do, s.sharp) = (ROTATION.into(), false),
                }
                c.slots.push(s);
                minute += 12 + m.luck.random_range(0..20);
            }
            clocks.push(c);
        }
        let ads: Vec<Ads> = (1..=m.luck.random_range(1..5))
            .map(|id| {
                let (per_day, start) = (m.luck.random_range(1..13), m.luck.random_range(0..24) * 100);
                let long = m.luck.random_range(2..22).max((per_day + 3) / 4);
                let mut c = Campaign {
                    id,
                    name: format!("C{id}"),
                    is_enabled: true,
                    per_day,
                    start_time: start,
                    end_time: (start + 100 * long) % 2400,
                    days: m.days(),
                    ..Default::default()
                };
                if m.luck.random_range(0..3) == 0 && per_day <= 6 {
                    c.sector = "Cars".into(); // two of the same kind keep their distance: with many in a few hours some have no room
                }
                Ads { campaign: c, spots: vec![Track { media: 9001, song: "ad".into(), length: 20.0, ..Default::default() }], plays: 0 }
            })
            .collect();
        let (mut p, d) = station(from, &[], m.lists, m.pls, seed + 1);
        (p.apart, p.ads_gap, p.clocks, p.ads) = (5400.0, 900.0, clocks.clone(), ads.clone());
        let l = play(&mut p, &d, from, 9).await;
        for c in ads.iter().map(|a| &a.campaign) {
            let s = ScheduleItem { start_time: c.start_time, end_time: c.end_time, days: c.days.clone(), ..Default::default() };
            let mut plays: HashMap<Date, i64> = HashMap::new();
            for x in l.iter().filter(|x| x.campaign == c.id) {
                let local = x.at.at(&rome);
                let night = c.start_time > c.end_time && (local.hour() as i64) * 100 < c.end_time;
                *plays.entry(if night { local.date().yesterday().unwrap() } else { local.date() }).or_default() += 1;
                assert!(in_slot(&s, &local) || c.start_time == c.end_time || local.hour() == 2, "seed {seed}: the ad {} out of its hours at {local}", c.id);
            }
            for n in 1..=7 {
                let d = day + n.days();
                let asked = c.days.is_empty() || c.days.contains(&(d.weekday().to_monday_one_offset() as i64));
                let (got, want) = (plays.get(&d).copied().unwrap_or(0), if asked { c.per_day } else { 0 });
                assert_eq!(got, want, "seed {seed}: the ad {} on {d}: from {} to {}, {} ads, clock {}", c.id, c.start_time, c.end_time, ads.len(), !clocks.is_empty());
            }
        }
        for c in &clocks {
            for s in c.slots.iter().filter(|s| s.count > 0) {
                for h in 1..8 * 24 {
                    let hour = from.plus(3600.0 * h as f64);
                    let local = hour.at(&rome);
                    if !c.hours.contains(&(local.weekday().since(Weekday::Monday) as i64 * 24 + local.hour() as i64)) {
                        continue;
                    }
                    let due = hour.plus(60.0 * s.at as f64);
                    let n = l.iter().filter(|x| x.playlist == s.playlist_id && x.at >= due && x.at < due.plus(3600.0)).count() as i64;
                    assert_eq!(n, s.count, "seed {seed}: tracks at the minute {}, {local}", s.at);
                }
            }
        }
    }
}
