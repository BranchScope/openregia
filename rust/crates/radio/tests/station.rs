//! A whole radio, with a real database and a real process that plays: TEST_DATABASE=postgres://user:password@host/postgres (without,
//! these tests do nothing).

use data::{Media, SongHistory, Station, Time};
use radio::{App, Config, Engine, env};
use std::io::Read;
use std::os::unix::net::UnixStream;
use std::path::Path;
use std::process::Command;
use std::sync::Arc;
use std::time::{Duration, Instant};
use wire::Visitor;

/// This is not a test: it is the process of a station, when the others start it.
#[test]
fn child() {
    if std::env::var("OMEGA_STATION").is_ok() {
        station::run(&std::env::current_dir().unwrap(), 1024).unwrap();
    }
}

async fn config(name: &str, data: &Path) -> Option<Config> {
    let at = std::env::var("TEST_DATABASE").ok()?;
    let db = data::Db::open(&at, Arc::new(data::Vault::open(&data.join("k")).unwrap().0)).await.unwrap();
    db.script(&format!("DROP DATABASE IF EXISTS {name} WITH (FORCE)")).await.unwrap();
    db.script(&format!("CREATE DATABASE {name}")).await.unwrap();
    Some(Config {
        data: data.join("data"),
        keys: data.join("keys"),
        database: format!("{}/{name}", at.rsplit_once('/').unwrap().0),
        station: ["env", "OMEGA_STATION=1", std::env::current_exe().unwrap().to_str().unwrap(), "child", "--exact", "--nocapture"].map(String::from).to_vec(),
        locales: env("LOCALES_DIR", concat!(env!("CARGO_MANIFEST_DIR"), "/../../../locales")).into(),
        ..Config::from_env()
    })
}

fn tone(folder: &Path, name: &str, hz: u32, seconds: u32) {
    std::fs::create_dir_all(folder).unwrap();
    let out = folder.join(name);
    let args = format!("ffmpeg -nostdin -v error -y -f lavfi -i sine={hz}:r=44100:d={seconds} -af volume=3 -ac 2 -b:a 192k '{}'", out.display());
    assert!(Command::new("sh").args(["-c", &args]).status().unwrap().success());
}

async fn until<T>(what: &str, seconds: u64, mut f: impl AsyncFnMut() -> Option<T>) -> T {
    let end = Instant::now() + Duration::from_secs(seconds);
    loop {
        if let Some(v) = f().await {
            return v;
        }
        assert!(Instant::now() < end, "it did not happen: {what}");
        tokio::time::sleep(Duration::from_millis(50)).await;
    }
}

async fn title(e: &Engine) -> String {
    e.deck.lock().await.now.as_ref().map(|n| n.title.clone()).unwrap_or_default()
}

fn listen(a: &App, station: i64, ip: &str) -> UnixStream {
    let (mine, theirs) = UnixStream::pair().unwrap();
    let v = Visitor { mount: "radio.mp3".into(), ip: ip.into(), agent: "test".into(), burst: 2.0, ..Default::default() };
    assert!(a.welcome(station, v, b"HELLO\r\n\r\n".to_vec(), theirs.into()));
    mine.set_read_timeout(Some(Duration::from_secs(5))).unwrap();
    mine
}

fn hear(s: &mut UnixStream, bytes: usize) {
    let mut b = vec![0; bytes];
    s.read_exact(&mut b).unwrap();
}

#[tokio::test(flavor = "multi_thread")]
async fn a_station_from_its_birth_on() {
    let _ = tracing_subscriber::fmt().with_env_filter("info").try_init();
    let dir = tempfile::tempdir().unwrap();
    let Some(cfg) = config("omega_station", dir.path()).await else { return };
    let a = App::open(cfg.clone()).await.unwrap();
    a.start().await.unwrap();

    let mut st = Station { name: "Radio Uno".into(), is_enabled: true, history_items: 5, timezone: "Europe/Rome".into(), ..Default::default() };
    a.create_station(&mut st).await.unwrap();
    assert_eq!(st.short_name, "radio-uno");
    let music = cfg.data.join("media/radio-uno");
    for (i, name) in ["One", "Two", "Three", "Four"].iter().enumerate() {
        tone(&music, &format!("Band {i} - {name}.mp3"), 300 + 100 * i as u32, 40);
    }
    let r = a.sync_storage(st.media_storage_id, true).await.unwrap();
    assert_eq!((r.found, r.added, r.failed), (4, 4, 0));
    assert_eq!(a.sync_storage(st.media_storage_id, true).await.unwrap().added, 0);

    let e = a.engine(st.id);
    let began = Instant::now();
    e.start().await.unwrap();
    let first = until("a track on air", 10, async || Some(title(&e).await).filter(|t| !t.is_empty())).await;
    println!("the first track was on air after {} ms", began.elapsed().as_millis());
    assert!(e.status().running && ["One", "Two", "Three", "Four"].contains(&&*first), "{first}");

    // Somebody listens, and is written down.
    let mut one = listen(&a, st.id, "192.0.2.1");
    hear(&mut one, 60_000);
    assert_eq!(a.hub.count(st.id).total, 1);
    until("the listener is written down", 5, async || (a.db.count::<data::Listener>("WHERE ended_at IS NULL", &[]).await.unwrap() == 1).then_some(())).await;

    // What people are told.
    let np = until("the next track", 5, async || Some(e.now_playing().await).filter(|n| n.next.is_some())).await;
    assert!(np.online && np.now.as_ref().unwrap().title == first && np.listen_url.ends_with("/listen/radio-uno/radio.mp3") && np.listeners.total == 1, "{np:?}");
    assert_eq!((np.mounts.len(), np.hls_url.is_empty()), (1, true));

    // Another one, right now. A track that was skipped at once does not stay in the history.
    tokio::time::sleep(Duration::from_millis(2100)).await;
    e.skip().await.unwrap();
    let second = until("another track", 5, async || Some(title(&e).await).filter(|t| *t != first && !t.is_empty())).await;
    tokio::time::sleep(Duration::from_millis(2100)).await;
    let chosen = a.db.all::<Media>("WHERE title <> $1 AND title <> $2 LIMIT 1", &[&first, &second]).await.unwrap().remove(0);
    e.queue_media(&chosen, "now").await.unwrap();
    until("the chosen track", 5, async || (title(&e).await == chosen.title).then_some(())).await;
    hear(&mut one, 40_000);
    let past: Vec<SongHistory> = a.db.all("WHERE station_id = $1 ORDER BY id", &[&st.id]).await.unwrap();
    assert_eq!((past.len(), past[0].ended_at.is_some(), past[2].ended_at), (3, true, None));
    assert_eq!(past[1].title, second);

    assert_eq!(a.do_everything().await, [""; 0]);

    // The control goes away and comes back: nobody hears it.
    a.leave().await;
    hear(&mut one, 40_000);
    let a = App::open(cfg.clone()).await.unwrap();
    a.know().await.unwrap();
    a.start().await.unwrap();
    let e = a.engine(st.id);
    until("the station is found again", 5, async || e.running().then_some(())).await;
    until("the same track is on", 5, async || (title(&e).await == chosen.title).then_some(())).await;
    hear(&mut one, 40_000);
    assert_eq!((a.hub.count(st.id).total, a.db.count::<data::Listener>("WHERE ended_at IS NULL", &[]).await.unwrap()), (1, 1));
    assert_eq!(a.db.count::<SongHistory>("WHERE station_id = $1 AND ended_at IS NULL", &[&st.id]).await.unwrap(), 1);
    e.skip().await.unwrap();
    until("yet another track", 5, async || Some(title(&e).await).filter(|t| *t != chosen.title && !t.is_empty())).await;

    // The listener leaves.
    drop(one);
    let left = until("the listener left", 5, async || a.db.one::<data::Listener>("WHERE ended_at IS NOT NULL", &[]).await.unwrap()).await;
    assert!(left.bytes > 150_000, "{}", left.bytes);

    // The process of the station dies: another one takes its place.
    let pid = pid_of(&e.folder());
    Command::new("kill").args(["-9", &pid.to_string()]).status().unwrap();
    until("another process", 15, async || (e.running() && e.status().restarts == 1 && pid_of(&e.folder()) != pid && !title(&e).await.is_empty()).then_some(())).await;
    hear(&mut listen(&a, st.id, "192.0.2.2"), 40_000);

    e.stop().await;
    assert!(!e.running() && a.db.count::<SongHistory>("WHERE ended_at IS NULL", &[]).await.unwrap() == 0);
    let copy = a.clone_station(st.id, "Radio Due", "", &["playlists", "mounts", "media"].map(String::from).into()).await.unwrap();
    assert_eq!(a.db.count::<data::PlaylistMedia>("WHERE playlist_id IN (SELECT id FROM playlists WHERE station_id = $1)", &[&copy.id]).await.unwrap(), 4);
    a.delete_station(st.id, true).await.unwrap();
    assert!(music.exists() && a.db.count::<Station>("", &[]).await.unwrap() == 1); // the copy still plays that music
    a.delete_station(copy.id, true).await.unwrap();
    assert!(!music.exists() && a.db.count::<Media>("", &[]).await.unwrap() == 0);
    a.stop().await;
    assert!(Time::now().since(st.created_at) > 1.0);
}

/// The process that plays the station of a folder.
fn pid_of(folder: &Path) -> u32 {
    let is = |p: &Path| std::fs::read_link(p.join("cwd")).is_ok_and(|c| c == folder) && std::fs::read(p.join("cmdline")).is_ok_and(|c| !c.is_empty());
    std::fs::read_dir("/proc").unwrap().flatten().map(|d| d.path()).filter(|p| is(p)).find_map(|p| p.file_name()?.to_str()?.parse().ok()).unwrap_or(0)
}
