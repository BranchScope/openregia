//! Tests of what the database decides: TEST_DATABASE=postgres://user:password@host/postgres (without, they do nothing).

use crate::{App, Config, Engine, env, song_id};
use data::{Campaign, GroupMember, Listener, Media, Playlist, PlaylistMedia, QueueItem, SmartRule, SmartRules, SongHistory, SongVote, Station, Time, kind};
use std::sync::Arc;

const DAY: f64 = 86400.0;

/// A station of a radio of its own, which does not play.
struct Trial {
    a: Arc<App>,
    e: Arc<Engine>,
    st: Station,
    _dir: tempfile::TempDir,
}

async fn trial(name: &str) -> Option<Trial> {
    let at = std::env::var("TEST_DATABASE").ok()?;
    let (dir, name) = (tempfile::tempdir().unwrap(), format!("omega_trial_{name}"));
    let server = data::Db::open(&at, Arc::new(data::Vault::open(&dir.path().join("k")).unwrap().0)).await.unwrap();
    server.script(&format!("DROP DATABASE IF EXISTS {name} WITH (FORCE)")).await.unwrap();
    server.script(&format!("CREATE DATABASE {name}")).await.unwrap();
    let a = App::open(Config {
        data: dir.path().join("data"),
        keys: dir.path().join("keys"),
        database: format!("{}/{name}", at.rsplit_once('/').unwrap().0),
        locales: env("LOCALES_DIR", concat!(env!("CARGO_MANIFEST_DIR"), "/../../../locales")).into(),
        ..Config::from_env()
    })
    .await
    .unwrap();
    let mut st = Station { name: "Trial".into(), timezone: "Europe/Rome".into(), ..Default::default() };
    a.create_station(&mut st).await.unwrap();
    Some(Trial { e: a.engine(st.id), a, st, _dir: dir })
}

impl Trial {
    /// So many tracks, each of another artist.
    async fn music(&self, n: usize, seconds: f64) -> Vec<Media> {
        let mut out = vec![];
        for i in 0..n {
            let (artist, title) = (format!("Artist {i}"), format!("Track {i}"));
            let mut m = Media { storage_id: self.st.media_storage_id, unique_id: format!("t{i:04}"), path: format!("{i}.mp3"), length: seconds, ..Default::default() };
            (m.song_id, m.artists, m.artist, m.title, m.uploaded_at) = (song_id(&artist, &title), vec![artist.clone()], artist, title, Time::now());
            self.a.db.insert(&mut m).await.unwrap();
            out.push(m);
        }
        out
    }

    async fn list(&self, p: Playlist, tracks: &[Media]) -> Playlist {
        let weight = if p.weight == 0 { 3 } else { p.weight };
        let or = |s: &str, usual: &str| if s.is_empty() { usual.to_string() } else { s.to_string() };
        let (r#type, source, order) = (or(&p.r#type, kind::DEFAULT), or(&p.source, kind::SONGS), or(&p.order, kind::SHUFFLE));
        let mut p = Playlist { station_id: self.st.id, is_enabled: true, r#type, source, order, weight, ..p };
        self.a.db.insert(&mut p).await.unwrap();
        for (i, m) in tracks.iter().enumerate() {
            let i = i as i64;
            let mut x = PlaylistMedia { playlist_id: p.id, media_id: m.id, position: i + 1, shuffle_pos: i * 7919 % 1000, pending: true, ..Default::default() };
            self.a.db.insert(&mut x).await.unwrap();
        }
        p
    }

    async fn aired(&self, h: SongHistory) {
        self.a.db.insert(&mut SongHistory { station_id: if h.station_id == 0 { self.st.id } else { h.station_id }, ..h }).await.unwrap();
    }

    async fn fill(&self) -> Vec<QueueItem> {
        self.e.fill(&mut *self.e.deck.lock().await).await;
        self.e.rows().await
    }

    async fn end(self) {
        self.a.stop().await;
    }
}

/// "is" and "is not" are one the opposite of the other, also for a track with several genres or artists.
#[tokio::test(flavor = "multi_thread")]
async fn a_rule_and_its_opposite() {
    let Some(t) = trial("rules").await else { return };
    let mut ms = t.music(5, 200.0).await;
    for (m, (genre, artist)) in
        ms.iter_mut().zip([("Jazz", ""), ("Rock; Jazz", "Mina feat. Celentano"), ("Rock", "Celentano"), ("", ""), ("Jazz Rock", "Celentano Tribute")])
    {
        m.genre = genre.into();
        if !artist.is_empty() {
            m.artist = artist.into();
        }
        t.a.db.update(m, &["genre", "artist"]).await.unwrap();
    }
    for (field, value, is) in [("genre", "jazz", [0, 1]), ("artist", "Celentano", [1, 2])] {
        for (op, wanted) in [("is", true), ("is_not", false)] {
            let want: Vec<i64> = (0..ms.len()).filter(|i| is.contains(i) == wanted).map(|i| ms[i].id).collect();
            let r = SmartRules { enabled: true, rules: vec![SmartRule { field: field.into(), op: op.into(), value: value.into() }], ..Default::default() };
            let mut got = t.a.follow_rules(t.st.id, t.st.media_storage_id, &r).await.unwrap();
            got.sort();
            assert_eq!(got, want, "{field} {op} {value}");
        }
    }
    t.end().await;
}

/// A playlist that keeps only some tracks keeps the ones its order says.
#[tokio::test(flavor = "multi_thread")]
async fn the_first_of_an_order() {
    let Some(t) = trial("order").await else { return };
    let (mut ms, now) = (t.music(6, 200.0).await, Time::now());
    for (i, m) in ms.iter_mut().enumerate() {
        m.uploaded_at = now.plus(-DAY * [3.0, 1.0, 5.0, 2.0, 6.0, 4.0][i]);
        t.a.db.update(m, &["uploaded_at"]).await.unwrap();
        let at = |station_id, started_at| SongHistory { station_id, media_id: Some(m.id), song_id: m.song_id.clone(), started_at, ..Default::default() };
        for n in 0..[2, 0, 5, 1, 3, 4][i] {
            t.aired(at(0, now.plus(-DAY * (n + 1) as f64))).await;
        }
        for n in 0..10 - i {
            // Another station, and months ago: they do not count.
            t.aired(at(t.st.id + 1000, now.plus(-3600.0 * n as f64))).await;
            t.aired(at(0, now.plus(-DAY * (90 + n) as f64))).await;
        }
        for n in 0..[0, 4, 1, 3, 2, 5][i] {
            let mut v = SongVote { station_id: t.st.id, song_id: m.song_id.clone(), ip_hash: format!("{n}"), value: 1, created_at: now, ..Default::default() };
            t.a.db.insert(&mut v).await.unwrap();
        }
    }
    let ask = async |r: SmartRules| -> Vec<usize> {
        let ids = t.a.follow_rules(t.st.id, t.st.media_storage_id, &r).await.unwrap();
        ids.iter().map(|id| ms.iter().position(|m| m.id == *id).unwrap()).collect()
    };
    for (sort, want) in [("newest", [1, 3, 0]), ("oldest", [4, 2, 5]), ("liked", [5, 1, 3]), ("most_played", [2, 5, 4]), ("least_played", [1, 3, 0])] {
        assert_eq!(ask(SmartRules { enabled: true, limit: 3, sort: sort.into(), ..Default::default() }).await, want, "{sort}");
    }
    for (field, value, want) in [("plays", "3", &[2, 4, 5][..]), ("likes", "3", &[1, 3, 5]), ("played", "80", &[1])] {
        let rules = vec![SmartRule { field: field.into(), op: "at_least".into(), value: value.into() }];
        let mut got = ask(SmartRules { enabled: true, rules, ..Default::default() }).await;
        got.sort();
        assert_eq!(got, want, "{field}");
    }
    t.end().await;
}

/// A rehearsal of a whole day on a busy station: the sponsor plays as many times as it bought.
#[tokio::test(flavor = "multi_thread")]
async fn a_sponsor_in_a_rehearsal() {
    let Some(t) = trial("sponsor").await else { return };
    let mut ms = t.music(200, 100.0).await;
    for m in &mut ms[190..199] {
        m.length = 8.0;
        t.a.db.update(m, &["length"]).await.unwrap();
    }
    t.list(Playlist { name: "Rotation".into(), ..Default::default() }, &ms[..190]).await;
    let jingles = Playlist { name: "Jingles".into(), r#type: kind::PER_SONGS.into(), per_songs: 1, is_jingle: true, ..Default::default() };
    t.list(jingles, &ms[190..199]).await;
    let mut c = Campaign { station_id: t.st.id, name: "Sponsor".into(), is_enabled: true, per_day: 6, spots: vec![ms[199].id], ..Default::default() };
    t.a.db.insert(&mut c).await.unwrap();
    let day = Time::from(&Time::now().at(&t.e.zone()).tomorrow().unwrap().start_of_day().unwrap());
    let r = t.e.rehearse(day, day.plus(DAY - 3601.0)).await.unwrap();
    assert_eq!(r.items.iter().filter(|x| x.kind == "sponsor").count(), 6, "among {} things on air", r.items.len());
    t.end().await;
}

/// A track heard just before the time people ask about comes back too soon, like one heard during it.
#[tokio::test(flavor = "multi_thread")]
async fn a_rehearsal_remembers_what_was_before() {
    let Some(t) = trial("before").await else { return };
    let (ms, now) = (t.music(1, 7200.0).await, Time::now());
    t.list(Playlist { name: "Rotation".into(), ..Default::default() }, &ms).await;
    let m = &ms[0];
    t.aired(SongHistory {
        started_at: now.plus(-2400.0),
        song_id: m.song_id.clone(),
        media_id: Some(m.id),
        artist: m.artist.clone(),
        visible: true,
        ..Default::default()
    })
    .await;
    let r = t.e.rehearse(now, now.plus(3600.0)).await.unwrap();
    assert!(r.items.len() == 1 && r.remarks.iter().any(|x| x.kind == "repeat" && x.count == 1), "{r:?}");
    t.end().await;
}

/// A day of a station that plays something short after every track: what played this morning must still count tonight.
#[tokio::test(flavor = "multi_thread")]
async fn the_memory_of_a_busy_day() {
    let Some(t) = trial("memory").await else { return };
    let (ms, now) = (t.music(3, 180.0).await, Time::now());
    let mut ad = Campaign { station_id: t.st.id, name: "Sponsor".into(), is_enabled: true, per_day: 4, spots: vec![ms[1].id], ..Default::default() };
    t.a.db.insert(&mut ad).await.unwrap();
    let often = Playlist { name: "Every 20 hours".into(), r#type: kind::PER_MINUTES.into(), per_minutes: 20 * 60, ..Default::default() };
    let seldom = Playlist { name: "Every 900 tracks".into(), r#type: kind::PER_SONGS.into(), per_songs: 900, ..Default::default() };
    let (often, seldom) = (t.list(often, &[]).await, t.list(seldom, &[]).await);
    // 1,200 tracks, each with its jingle.
    let sql = "INSERT INTO song_histories (station_id, started_at, song_id, title, visible)
        SELECT $1, $2::timestamptz - n * interval '3 minutes' + j * interval '170 seconds', $3, 'x', j = 0 FROM generate_series(1, 1200) n, generate_series(0, 1) j";
    t.a.db.run(sql, &[&t.st.id, &now, &ms[0].song_id]).await.unwrap();
    for _ in 0..ad.per_day {
        t.aired(SongHistory { started_at: now.plus(-20.0 * 3600.0), campaign_id: Some(ad.id), ..Default::default() }).await;
    }
    for (p, hours) in [(&often, 18.0), (&seldom, 50.0)] {
        t.aired(SongHistory { started_at: now.plus(-hours * 3600.0), playlist_id: Some(p.id), visible: true, ..Default::default() }).await;
    }
    let p = t.e.planner(vec![often.clone(), seldom.clone()], &[]).await;
    assert_eq!(p.recent.iter().filter(|h| h.campaign == ad.id).count() as i64, ad.per_day);
    assert_eq!(p.due(&often, now), None, "it played 18 hours ago, and it should play every 20");
    assert!(p.due(&seldom, now).is_some(), "1,000 tracks later, a playlist that plays every 900 is not due");
    t.end().await;
}

/// A lineup every hour: once it has played, it waits its hour like any other playlist.
#[tokio::test(flavor = "multi_thread")]
async fn a_lineup_every_hour() {
    let Some(t) = trial("lineup").await else { return };
    let ms = t.music(40, 180.0).await;
    t.list(Playlist { name: "Rotation".into(), ..Default::default() }, &ms[..30]).await;
    let news = t.list(Playlist { name: "News".into(), ..Default::default() }, &ms[30..]).await;
    let lineup = Playlist {
        name: "Lineup".into(),
        r#type: kind::PER_MINUTES.into(),
        per_minutes: 60,
        source: kind::GROUP.into(),
        members: vec![GroupMember { playlist_id: news.id, count: 2 }],
        ..Default::default()
    };
    t.list(lineup, &[]).await;
    let mut played = vec![];
    for _ in 0..24 {
        // An hour and ten minutes of tracks, one at a time as they go on air.
        let q = t.fill().await.remove(0);
        t.aired(SongHistory {
            started_at: q.play_at,
            song_id: q.song_id.clone(),
            media_id: q.media_id,
            playlist_id: q.playlist_id,
            title: q.title.clone(),
            visible: true,
            ..Default::default()
        })
        .await;
        for sql in [
            "UPDATE song_histories SET started_at = started_at - interval '3 minutes' WHERE station_id = $1",
            "UPDATE queue_items SET play_at = play_at - interval '3 minutes' WHERE station_id = $1",
        ] {
            t.a.db.run(sql, &[&t.st.id]).await.unwrap();
        }
        t.a.db.delete::<QueueItem>(q.id).await.unwrap();
        played.push(q.title);
    }
    let n = played.iter().filter(|x| ms[30..].iter().any(|m| m.title == **x)).count();
    assert!((2..=4).contains(&n), "{n} tracks come from a lineup that plays 2 every hour: {played:?}"); // at the beginning, and after an hour
    t.end().await;
}

/// "Rebuild the queue" chooses other tracks: whoever presses it does not like the ones they see.
#[tokio::test(flavor = "multi_thread")]
async fn a_queue_chosen_again() {
    let Some(t) = trial("again").await else { return };
    let ms = t.music(60, 180.0).await;
    let p = t.list(Playlist { name: "Rotation".into(), ..Default::default() }, &ms).await;
    let titles = |l: Vec<QueueItem>| l.into_iter().map(|q| q.title).collect::<Vec<_>>();
    let was = titles(t.fill().await);
    t.e.queue_clear().await;
    let now = titles(t.e.rows().await);
    assert!(!was.is_empty() && !now.is_empty() && !was.iter().any(|x| now.contains(x)), "{was:?}, then {now:?}");
    let left = t.a.db.count::<PlaylistMedia>("WHERE playlist_id = $1 AND pending", &[&p.id]).await.unwrap();
    assert_eq!(left as usize, ms.len() - now.len());
    t.end().await;
}

/// The first track of the queue starts when the crossfade begins, not when the one on air is over.
#[tokio::test(flavor = "multi_thread")]
async fn when_the_next_one_starts() {
    let Some(t) = trial("next").await else { return };
    let ms = t.music(10, 200.0).await;
    t.list(Playlist { name: "Rotation".into(), order: kind::SEQUENTIAL.into(), ..Default::default() }, &ms).await;
    let start = Time::now().plus(-60.0);
    t.e.deck.lock().await.now = Some(crate::engine::OnAir { title: "x".into(), started_at: start, duration: 180.0, ..Default::default() });
    let (cross, rows) = (t.e.overlap(), t.fill().await);
    assert!(cross > 0.0 && rows.len() > 2);
    let near = |q: &QueueItem, want: f64| assert!((q.play_at.since(start) - want).abs() < 1.0, "{} at {:.1} instead of {want:.1}", q.title, q.play_at.since(start));
    for (i, q) in rows.iter().enumerate() {
        near(q, 180.0 - cross + i as f64 * (200.0 - cross));
    }
    // A jingle is not eaten by the crossfade: what comes after it waits for its end.
    t.a.db.run("UPDATE queue_items SET is_jingle = true, duration = 10 WHERE id = $1", &[&rows[0].id]).await.unwrap();
    t.e.deck.lock().await.now.as_mut().unwrap().is_jingle = true;
    let rows = t.fill().await;
    for (q, want) in rows.iter().zip([180.0 - 0.6, 180.0 - 0.6 + 10.0 - 0.6, 180.0 - 0.6 + 10.0 - 0.6 + 200.0 - cross]) {
        near(q, want);
    }
    // Almost over: never in the past.
    t.e.deck.lock().await.now.as_mut().unwrap().started_at = Time::now().plus(-179.0);
    assert!(t.fill().await[0].play_at.ago() < 1.0);
    t.end().await;
}

/// What is older than the radio wants to keep goes away: whoever is still listening and the rest stay.
#[tokio::test(flavor = "multi_thread")]
async fn what_is_old_goes_away() {
    let Some(t) = trial("old").await else { return };
    let keep = |s: &mut crate::Settings| {
        (s.listener_days, s.history_days) = (30, 60);
        Ok(())
    };
    t.a.update_settings(keep).await.unwrap();
    let stay = async |days: f64, ended_at: Option<Time>| {
        let mut l = Listener { station_id: t.st.id, started_at: Time::now().plus(-DAY * days), ended_at, ..Default::default() };
        t.a.db.insert(&mut l).await.unwrap();
    };
    for days in [10.0, 29.0, 31.0, 59.0, 61.0, 400.0] {
        let started_at = Time::now().plus(-DAY * days);
        stay(days, Some(started_at.plus(60.0))).await;
        t.aired(SongHistory { started_at, ended_at: Some(started_at.plus(60.0)), ..Default::default() }).await;
    }
    stay(90.0, None).await;
    t.a.clean_up().await.unwrap();
    let left = (t.a.db.count::<Listener>("", &[]).await.unwrap(), t.a.db.count::<SongHistory>("", &[]).await.unwrap());
    assert_eq!(left, (3, 4));
    t.end().await;
}
