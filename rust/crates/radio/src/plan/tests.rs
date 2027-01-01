use super::*;
use data::{GroupMember, Media, MediaBeats};
use jiff::civil::DateTime;
use rand::seq::SliceRandom;
use std::sync::{Arc, Mutex};

/// Playlists in memory.
#[derive(Clone, Default)]
struct Shelves(Arc<Mutex<Inside>>);

#[derive(Default)]
struct Inside {
    all: HashMap<i64, Vec<Track>>,
    left: HashMap<i64, Vec<Track>>,
    /// A new order at every round, or at every track when the order is random, as the database does.
    shuffle: Option<StdRng>,
}

impl Shelves {
    fn new(all: impl IntoIterator<Item = (i64, Vec<Track>)>) -> Shelves {
        Shelves(Arc::new(Mutex::new(Inside { all: all.into_iter().collect(), ..Default::default() })))
    }

    fn take(&self, pl: i64, media: i64) {
        if let Some(l) = self.0.lock().unwrap().left.get_mut(&pl)
            && let Some(i) = l.iter().position(|x| x.media == media)
        {
            l.remove(i);
        }
    }
}

#[async_trait]
impl Shelf for Shelves {
    async fn back(&self, _: &Playlist, _: &Want) -> bool {
        false
    }
    async fn left(&self, pl: &Playlist, _: i64, _: &Want) -> Vec<Track> {
        if pl.order == kind::RANDOM && self.0.lock().unwrap().shuffle.is_some() {
            self.again(pl, Time::ZERO).await;
        }
        self.0.lock().unwrap().left.get(&pl.id).cloned().unwrap_or_default()
    }
    async fn again(&self, pl: &Playlist, _: Time) {
        let mut s = self.0.lock().unwrap();
        let mut l = s.all.get(&pl.id).cloned().unwrap_or_default();
        if let Some(r) = &mut s.shuffle {
            l.shuffle(r);
        }
        s.left.insert(pl.id, l);
    }
    async fn pass(&self, pl: &Playlist, it: &Track) {
        self.take(pl.id, it.media);
    }
}

fn songs(from: i64, n: i64) -> Vec<Track> {
    (from..from + n).map(|i| Track { row: i, media: i, song: format!("s{i}"), title: format!("T{i}"), artist: format!("A{i}"), ..Default::default() }).collect()
}

pub(super) fn pl(id: i64, r#type: &str) -> Playlist {
    Playlist {
        id,
        name: format!("P{id}"),
        is_enabled: true,
        r#type: r#type.into(),
        source: "songs".into(),
        order: "sequential".into(),
        weight: 3,
        avoid_duplicates: true,
        ..Default::default()
    }
}

pub(super) fn at(s: &str) -> Time {
    Time::from(&s.parse::<DateTime>().unwrap().in_tz("Europe/Rome").unwrap())
}

fn planner(it: &Shelves, pls: impl IntoIterator<Item = Playlist>) -> Planner {
    let mut p = Planner::new(pls.into_iter().collect(), Box::new(it.clone()), TimeZone::get("Europe/Rome").unwrap());
    p.luck = StdRng::seed_from_u64(1);
    p.apart = 7200.0;
    p
}

/// Plays for a while, and says from which playlist each track came.
async fn play(p: &mut Planner, it: &Shelves, mut at: Time, n: usize, step: f64) -> (Vec<i64>, Vec<i64>) {
    let (mut ids, mut media) = (vec![], vec![]);
    while ids.len() < n {
        p.starved.clear();
        let out = p.next(at).await;
        if out.is_empty() {
            ids.push(0);
            at = at.plus(step);
        }
        for k in out {
            it.take(k.playlist, k.item.media);
            p.remember(k.playlist, k.jingle, &k.item, at);
            ids.push(k.playlist);
            media.push(k.item.media);
            at = at.plus(step);
        }
    }
    (ids, media)
}

const MINUTE: f64 = 60.0;

/// Every track must play once before any repeats (AzuraCast #8209).
#[tokio::test]
async fn a_shuffled_round_plays_every_song() {
    let it = Shelves::new([(1, songs(1, 30))]);
    let mut p = planner(&it, [Playlist { order: "shuffle".into(), ..pl(1, "default") }]);
    let (_, media) = play(&mut p, &it, at("2026-12-29T10:00"), 30, 3.0 * MINUTE).await;
    assert_eq!(media.iter().collect::<HashSet<_>>().len(), 30, "{media:?}");
}

/// A jingle "every 3 tracks" must come back forever, not just once (#8778).
#[tokio::test]
async fn a_jingle_every_three_songs() {
    let it = Shelves::new([(1, songs(1, 50)), (2, songs(100, 2))]);
    let jingle = Playlist { per_songs: 3, is_jingle: true, ..pl(2, "per_songs") };
    let (ids, _) = play(&mut planner(&it, [pl(1, "default"), jingle]), &it, at("2026-12-29T10:00"), 20, 3.0 * MINUTE).await;
    let when: Vec<usize> = ids.iter().enumerate().filter(|x| *x.1 == 2).map(|x| x.0).collect();
    assert!(when.len() >= 4 && when.windows(2).all(|w| w[1] - w[0] == 4), "{ids:?}");
}

#[tokio::test]
async fn what_is_scheduled_wins_and_plays_once() {
    let it = Shelves::new([(1, songs(1, 50)), (2, songs(100, 3))]);
    let show = Playlist { schedule: vec![ScheduleItem { start_time: 1000, end_time: 1100, loop_once: true, ..Default::default() }], ..pl(2, "default") };
    let (ids, media) = play(&mut planner(&it, [pl(1, "default"), show]), &it, at("2026-12-29T09:54"), 8, 3.0 * MINUTE).await;
    assert_eq!(ids, [1, 1, 2, 2, 2, 1, 1, 1], "{media:?}");
}

/// The block of a lineup is always whole (#8746, #8771).
#[tokio::test]
async fn a_lineup_stays_together() {
    let it = Shelves::new([(1, songs(1, 50)), (2, songs(100, 20)), (3, songs(200, 20))]);
    let members = vec![GroupMember { playlist_id: 3, count: 1 }, GroupMember { playlist_id: 2, count: 2 }];
    let group = Playlist { source: "group".into(), per_songs: 4, members, ..pl(9, "per_songs") };
    let mut p = planner(&it, [pl(1, "default"), pl(2, "default"), pl(3, "default"), group]);
    let (ids, _) = play(&mut p, &it, at("2026-12-29T10:00"), 24, 3.0 * MINUTE).await;
    let blocks: Vec<usize> = (0..ids.len()).filter(|i| ids[*i] == 3).collect();
    assert!(blocks.len() >= 2 && blocks.iter().all(|i| ids.get(i + 1).is_none_or(|x| *x == 2) && ids.get(i + 2).is_none_or(|x| *x == 2)), "{ids:?}");
}

#[tokio::test]
async fn a_lineup_called_once_plays_once() {
    for slot in [
        ScheduleItem { start_time: 1000, end_time: 1000, ..Default::default() },
        ScheduleItem { start_time: 1000, end_time: 1100, loop_once: true, ..Default::default() },
    ] {
        let it = Shelves::new([(1, songs(1, 50)), (2, songs(100, 30)), (3, songs(200, 30))]);
        let members = vec![GroupMember { playlist_id: 2, count: 2 }, GroupMember { playlist_id: 3, count: 1 }];
        let group = Playlist { source: "group".into(), members, schedule: vec![slot], ..pl(9, "default") };
        let mut p = planner(&it, [pl(1, "default"), pl(2, "default"), pl(3, "default"), group]);
        assert_eq!(play(&mut p, &it, at("2026-12-29T09:57"), 9, 3.0 * MINUTE).await.0, [1, 2, 2, 3, 1, 1, 1, 1, 1]);
    }
}

/// The music of a lineup that is over plays by itself, when the station has nothing else.
#[tokio::test]
async fn no_silence_after_a_lineup() {
    let it = Shelves::new([(1, songs(1, 50)), (2, songs(100, 30))]);
    let group = || Playlist {
        source: "group".into(),
        members: vec![GroupMember { playlist_id: 1, count: 2 }],
        schedule: vec![ScheduleItem { start_time: 1000, end_time: 1100, ..Default::default() }],
        ..pl(9, "default")
    };
    let (ids, _) = play(&mut planner(&it, [pl(1, "default"), group()]), &it, at("2026-12-29T10:52"), 8, 3.0 * MINUTE).await;
    assert!(!ids.contains(&0), "silence: {ids:?}");
    let (ids, _) = play(&mut planner(&it, [pl(1, "default"), pl(2, "default"), group()]), &it, at("2026-12-29T11:00"), 8, 3.0 * MINUTE).await;
    assert!(!ids.contains(&1), "it plays by itself while there is other music: {ids:?}");
}

/// When summer time ends, the hour from two to three happens twice: what plays every hour plays in both.
#[tokio::test]
async fn an_hour_that_happens_twice() {
    for what in ["announcement", "playlist", "clock"] {
        let it = Shelves::new([(1, songs(1, 300)), (2, songs(400, 30))]);
        let jingle = Playlist { per_hour_minute: 10, ..pl(2, if what == "playlist" { "per_hour" } else { "advanced" }) };
        let mut p = planner(&it, [pl(1, "default"), jingle]);
        match what {
            "announcement" => p.announce = vec![Announcement { id: 7, minute: 10, is_enabled: true, ..Default::default() }],
            "clock" => p.clocks = on_clock([slot(10, "playlist", 2, 1)]),
            _ => {}
        }
        let mut when = vec![];
        for i in 0..60 {
            let now = at("2027-10-31T00:30").plus(i as f64 * 4.0 * MINUTE); // at 3:00 it is 2:00 again
            let k = p.next(now).await.remove(0);
            p.remember(k.playlist, k.jingle, &k.item, now);
            it.take(k.playlist, k.item.media);
            if let Some(a) = &k.announce {
                p.recent[0].announce = a.id;
            }
            if k.announce.is_some() || k.playlist == 2 {
                when.push(now.at(&TimeZone::get("Europe/Rome").unwrap()).strftime("%H:%M %Z").to_string());
            }
        }
        assert_eq!(when, ["01:10 CEST", "02:10 CEST", "02:10 CET", "03:10 CET"], "{what}");
    }
}

#[tokio::test]
async fn once_an_hour() {
    let it = Shelves::new([(1, songs(1, 50)), (2, songs(100, 2))]);
    let mut p = planner(&it, [pl(1, "default"), Playlist { per_hour_minute: 30, ..pl(2, "per_hour") }]);
    let (ids, _) = play(&mut p, &it, at("2026-12-29T10:20"), 30, 4.0 * MINUTE).await;
    assert_eq!(ids.iter().filter(|i| **i == 2).count(), 2, "10:30 and 11:30 in two hours: {ids:?}");
}

#[tokio::test]
async fn never_stuck_with_few_songs() {
    let it = Shelves::new([(1, songs(1, 2))]);
    let mut p = planner(&it, [Playlist { order: "shuffle".into(), ..pl(1, "default") }]);
    let (ids, _) = play(&mut p, &it, at("2026-12-29T10:00"), 10, MINUTE).await;
    assert!(!ids.contains(&0), "silence with tracks available");
}

/// An empty playlist asked for outside the normal round (a timed break) must not stop the program.
#[tokio::test]
async fn an_empty_break() {
    let mut p = planner(&Shelves::default(), [Playlist { order: "shuffle".into(), interrupt: true, ..pl(7, "default") }]);
    assert!(p.from_playlist(7, Time::now()).await.is_empty());
}

fn on_clock(slots: impl IntoIterator<Item = ClockSlot>) -> Vec<Clock> {
    vec![Clock { id: 1, is_enabled: true, hours: (0..168).collect(), slots: slots.into_iter().collect(), ..Default::default() }]
}

fn slot(at: i64, r#do: &str, playlist_id: i64, count: i64) -> ClockSlot {
    ClockSlot { at, r#do: r#do.into(), playlist_id, count, ..Default::default() }
}

#[tokio::test]
async fn the_order_of_the_clock() {
    let it = Shelves::new([(1, songs(1, 60)), (2, songs(100, 5)), (3, songs(200, 20)), (4, songs(300, 30))]);
    let mut p = planner(&it, [pl(1, "default"), pl(2, "advanced"), pl(3, "advanced"), pl(4, "advanced")]); // only the clock calls them
    p.clocks = on_clock([slot(0, "playlist", 2, 1), slot(2, "playlist", 3, 2), slot(20, "playlist", 4, 0), slot(40, "rotation", 0, 0)]);
    let (ids, _) = play(&mut p, &it, at("2026-12-30T10:00"), 16, 4.0 * MINUTE).await;
    // 00 the jingle, 04 and 08 two hits, 12 and 16 the rotation, then the fourth playlist up to 40, and the rotation again.
    assert_eq!(ids, [2, 3, 3, 1, 1, 4, 4, 4, 4, 4, 1, 1, 1, 1, 1, 2]);
}

#[tokio::test]
async fn a_play_is_good_for_one_moment() {
    let it = Shelves::new([(1, songs(1, 60)), (2, songs(100, 9))]);
    let mut p = planner(&it, [pl(1, "default"), pl(2, "advanced")]);
    p.clocks = on_clock([slot(2, "playlist", 2, 1), slot(5, "playlist", 2, 1)]);
    assert_eq!(play(&mut p, &it, at("2026-12-30T10:06"), 4, 3.0 * MINUTE).await.0, [2, 2, 1, 1]);
    assert_eq!(play(&mut p, &it, at("2026-12-30T11:25"), 2, 3.0 * MINUTE).await.0, [1, 1], "too late for this hour");
}

#[tokio::test]
async fn the_news_at_their_moment_of_the_clock() {
    let it = Shelves::new([(1, songs(1, 60))]);
    let mut p = planner(&it, [pl(1, "default")]);
    p.announce = vec![Announcement { id: 7, name: "News".into(), minute: 10, is_enabled: true, ..Default::default() }];
    p.clocks = on_clock([ClockSlot { announce_id: 7, ..slot(30, "announcement", 0, 1) }]);
    assert!(p.next(at("2026-12-30T10:11")).await[0].announce.is_none(), "its own minute should not count where the clock already has it");
    assert!(p.next(at("2026-12-30T10:31")).await[0].announce.is_some(), "the news did not come at half past");
    p.recent.push_front(Played { announce: 7, at: at("2026-12-30T10:31"), jingle: true, ..Default::default() });
    assert!(p.next(at("2026-12-30T10:32")).await[0].announce.is_none(), "the news came twice");
}

#[test]
fn requests_wait_for_the_clock() {
    let mut p = planner(&Shelves::default(), [pl(1, "default"), pl(2, "advanced")]);
    p.clocks = on_clock([slot(2, "playlist", 2, 1), ClockSlot { sharp: true, ..slot(30, "playlist", 2, 1) }]);
    for (when, length, wait) in [
        ("10:01", 200.0, false), // nothing asked for yet
        ("10:03", 200.0, true),  // the moment has come
        ("10:18", 200.0, false), // too late for it, and the next one is far
        ("10:24", 200.0, false), // it ends in time
        ("10:27", 200.0, true),  // it would be cut
        ("10:27", 900.0, false), // too long to fit anywhere: better cut than never
        ("10:46", 200.0, false),
    ] {
        assert_eq!(p.clock_first(length, at(&format!("2026-12-30T{when}"))), wait, "{when}, a song of {length} seconds");
    }
}

#[test]
fn what_fits_before_a_precise_moment() {
    let l: Vec<Track> = [200.0, 245.0, 290.0, 120.0].iter().zip(1..).map(|(length, row)| Track { row, length: *length, ..Default::default() }).collect();
    let first = |room: f64| {
        let mut l = l.clone();
        clock::fits(&mut l, room);
        l[0].row
    };
    assert_eq!(first(240.0), 2);
    assert_eq!(first(420.0), 1, "room for another one after it: the order stays");
}

#[tokio::test]
async fn votes_count_without_taking_over() {
    async fn count(order: &str, weight: f64) -> [usize; 3] {
        let it = Shelves::new([(1, songs(1, 40))]);
        it.0.lock().unwrap().shuffle = Some(StdRng::seed_from_u64(2));
        let mut p = planner(&it, [Playlist { order: order.into(), ..pl(1, "default") }]);
        p.apart = 1800.0;
        p.weight = weight;
        p.votes = HashMap::from([("s1".into(), 0.8), ("s2".into(), -0.8)]);
        let mut n = [0; 41];
        let mut now = at("2026-01-05T08:00");
        for _ in 0..4000 {
            let k = p.next(now).await.remove(0);
            it.take(1, k.item.media);
            if k.again {
                let l = &mut it.0.lock().unwrap().left;
                let l = l.get_mut(&1).unwrap();
                l.insert(p.luck.random_range(0..=l.len()), k.item.clone());
            }
            p.remember(1, false, &k.item, now);
            p.recent.truncate(100);
            n[k.item.media as usize] += 1;
            now = now.plus(240.0);
        }
        [n[1], n[2], n[3]]
    }
    for order in ["shuffle", "random"] {
        if order == "shuffle" {
            assert_eq!(count(order, 0.0).await[..2], [100, 100], "votes do not count");
        }
        let [liked, disliked, others] = count(order, 1.0).await;
        assert!(liked >= others * 13 / 10 && liked <= others * 4, "{order}: a liked track plays {liked} times, the others {others}");
        assert!(disliked <= others * 8 / 10 && disliked >= others / 10, "{order}: a disliked track plays {disliked} times, the others {others}");
    }
}

#[tokio::test]
async fn ads_are_spread_over_their_hours() {
    let ad = |id: i64, sector: &str, per_day, start_time, end_time| Ads {
        campaign: Campaign { id, name: "C".into(), sector: sector.into(), per_day, start_time, end_time, is_enabled: true, ..Default::default() },
        spots: songs(id * 1000, 2),
        plays: 0,
    };
    let it = Shelves::new([(1, songs(1, 300))]);
    let mut p = planner(&it, [pl(1, "default")]);
    p.ads_gap = 1800.0;
    p.ads = vec![ad(1, "Cars", 8, 800, 2000), ad(2, "cars ", 8, 800, 2000), ad(3, "", 3, 0, 0), ad(4, "Food", 5, 2200, 200)];
    p.ads[3].campaign.start_date = "2026-01-05".into();
    let (mut ads, mut now, mut music) = (vec![], at("2026-01-05T00:00"), true);
    while now < at("2026-01-06T00:00") {
        let k = p.next(now).await.remove(0);
        p.remember(k.playlist, k.jingle, &k.item, now);
        match k.campaign {
            None => {
                it.take(1, k.item.media);
                music = true;
                now = now.plus(240.0);
            }
            Some(c) => {
                assert!(music, "two ads in a row");
                music = false;
                ads.push((c.id, k.item.media, now));
                p.recent[0].campaign = c.id;
                now = now.plus(30.0);
            }
        }
    }
    let plays = |id| ads.iter().filter(|a| a.0 == id).count();
    let hour = |t: Time| t.at(&p.zone).hour();
    assert_eq!((plays(1), plays(2), plays(3)), (8, 8, 3));
    assert!(plays(4) >= 2 && ads.iter().all(|a| a.0 != 4 || hour(a.2) >= 22));
    let rivals: Vec<Time> = ads.iter().filter(|a| a.0 < 3).map(|a| a.2).collect();
    assert!(rivals.iter().all(|t| (8..20).contains(&hour(*t))) && rivals.windows(2).all(|w| w[1].since(w[0]) >= 1800.0));
    assert_eq!(ads.iter().filter(|a| a.1 == 1000).count(), 4, "the recordings take turns");
}

#[tokio::test]
async fn announcements_at_the_hour() {
    let it = Shelves::new([(1, songs(1, 300))]);
    let mut p = planner(&it, [pl(1, "default")]);
    p.announce = vec![Announcement { id: 7, start_time: 700, end_time: 1000, ..Default::default() }];
    let (mut said, mut now) = (0, at("2026-01-05T05:58"));
    while now < at("2026-01-05T12:00") {
        let k = p.next(now).await.remove(0);
        p.remember(k.playlist, k.jingle, &k.item, now);
        if let Some(a) = k.announce {
            p.recent[0].announce = a.id;
            said += 1;
            now = now.plus(8.0);
        } else {
            it.take(1, k.item.media);
            now = now.plus(240.0);
        }
    }
    assert_eq!(said, 3);
}

#[test]
fn when_the_voice_talks() {
    let song = || Played { song: "x".into(), ..Default::default() };
    let jingle = || Played { jingle: true, ..Default::default() };
    let host = || Played { jingle: true, host: true, ..Default::default() };
    let news = || Played { jingle: true, announce: 3, ..Default::default() };
    let noon = at("2026-12-30T12:00");
    let mut p = planner(&Shelves::default(), []);
    p.host = Some(HostConfig { every: 3, ..Default::default() });
    for (i, (recent, want)) in [
        (vec![song(), song(), song()], true),
        (vec![song(), song()], false),
        (vec![host(), song(), song(), song()], false),
        (vec![song(), song(), host(), song()], false),
        (vec![song(), jingle(), song(), song(), host()], true),
        (vec![news(), song(), song(), song()], false),
        (vec![song(), news(), song(), song(), song()], true),
    ]
    .into_iter()
    .enumerate()
    {
        p.recent = recent.into();
        assert_eq!(p.host_talks(noon).is_some(), want, "{i}");
    }
    p.host = Some(HostConfig { every: 3, start_time: 1300, end_time: 1500, ..Default::default() });
    assert!(p.host_talks(noon).is_none(), "not at this time");
}

#[test]
fn on_the_beat() {
    let song = |id: i64, bpm: f64| {
        let p = 60.0 / bpm;
        Media { id, length: 200.0, bpm, beats: MediaBeats { r#in: 0.4, in_period: p, out: 170.2, out_period: p, out_end: 198.0, steady: true }, ..Default::default() }
    };
    let mix = |a: &Media, b: &Media| plan_mix(a, b, (0.0, 199.0), (0.0, 200.0));
    let p = mix(&song(1, 124.0), &song(2, 124.5)).unwrap();
    assert!(p.next == 2 && p.start == 0.4 && p.out <= 198.0 && p.out >= 196.0 && p.long >= 7.0, "{p:?}");
    let beat = (p.out - p.long - 170.2) / (60.0 / 124.0);
    assert!((beat - beat.round()).abs() < 0.001, "the overlap does not start on a beat: {beat}");
    assert!(mix(&song(1, 124.0), &song(2, 140.0)).is_none());
    assert!(mix(&song(1, 87.0), &song(2, 174.0)).is_some(), "87 and 174 are the same beat");
    let mut loose = song(1, 124.0);
    loose.beats.steady = false;
    assert!(mix(&loose, &song(2, 124.0)).is_none());
    let (long, short) = (mix(&song(1, 124.0), &song(2, 124.0)).unwrap(), mix(&song(1, 124.0), &song(2, 126.5)).unwrap());
    assert!(short.long < long.long, "a larger gap needs a shorter overlap");
}

#[test]
fn what_goes_well_after() {
    let mut p = planner(&Shelves::default(), []);
    p.recent = [Played { jingle: true, ..Default::default() }, Played { bpm: 124.0, key: "Am".into(), ..Default::default() }].into();
    let l: Vec<Track> =
        [(1, 90.0, "Am"), (2, 125.0, "F#"), (3, 124.5, "C"), (4, 0.0, "")].map(|(media, bpm, key)| Track { media, bpm, key: key.into(), ..Default::default() }).into();
    assert_eq!(p.goes_with(&l, &|_| true).unwrap().media, 3);
    assert_eq!(p.goes_with(&l, &|t| t.media != 3).unwrap().media, 2);
    assert!(p.goes_with(&l[3..], &|_| true).is_none());
}
