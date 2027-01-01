//! With a real PostgreSQL: TEST_DATABASE=postgres://user:password@host/postgres (without, these tests do nothing).

use data::*;
use std::sync::Arc;

/// A new database, and the folder of its key.
async fn fresh(name: &str) -> Option<(Db, tempfile::TempDir)> {
    let at = std::env::var("TEST_DATABASE").ok()?;
    let folder = tempfile::tempdir().unwrap();
    let vault = Arc::new(Vault::open(folder.path()).unwrap().0);
    let first = Db::open(&at, vault.clone()).await.unwrap();
    first.script(&format!("DROP DATABASE IF EXISTS {name}")).await.unwrap();
    first.script(&format!("CREATE DATABASE {name}")).await.unwrap();
    let to = format!("{}/{name}", at.rsplit_once('/').unwrap().0);
    Some((Db::open(&to, vault).await.unwrap(), folder))
}

#[tokio::test]
async fn an_empty_database_becomes_whole_once() {
    let Some((db, _f)) = fresh("omega_whole").await else { return };
    assert!(upgrade(&db).await.unwrap() > 100);
    assert_eq!(upgrade(&db).await.unwrap(), 0);
    // An old one: some things are not there yet.
    db.script("ALTER TABLE stations DROP COLUMN chart; DROP TABLE goals; DROP INDEX idx_hist_todo; ALTER TABLE podcasts DROP COLUMN allow_download").await.unwrap();
    let mut s = Station { name: "Old".into(), short_name: "demo".into(), enable_on_demand: true, ..Default::default() };
    s.timezone = "Europe/Rome".into();
    let e = db.insert(&mut s).await.unwrap_err();
    assert!(e.to_string().contains("chart"), "{e}");
    db.run("INSERT INTO stations (name, short_name, enable_on_demand, broadcast) VALUES ('Old', 'demo', true, '{\"dj_buffer\": 4}')", &[]).await.unwrap();
    assert!(upgrade(&db).await.unwrap() >= 4);
    let s = db.one::<Station>("WHERE short_name = 'demo'", &[]).await.unwrap().unwrap();
    assert!(!s.enable_on_demand && s.broadcast.listen_buffer == 2.0 && s.broadcast.dj_buffer == 1.0);
    assert_eq!(s.uuid.len(), 36);
}

#[tokio::test]
async fn what_goes_in_comes_out() {
    let Some((db, _f)) = fresh("omega_rows").await else { return };
    upgrade(&db).await.unwrap();
    let mut s = Station { name: "Radio".into(), short_name: "radio".into(), api_secret: "secret words".into(), ..Default::default() };
    s.pronunciations = vec![Default::default()];
    s.broadcast.crossfade_seconds = 2.5;
    db.insert(&mut s).await.unwrap();
    assert!(s.id > 0 && s.uuid.len() == 36 && !s.created_at.is_zero());
    let kept: String = db.value("SELECT api_secret FROM stations WHERE id = $1", &[&s.id]).await.unwrap();
    assert!(kept.starts_with("enc1:"));
    assert_eq!(db.get::<Station>(s.id).await.unwrap().unwrap(), s);
    s.name = "Other".into();
    s.description = "not written".into();
    db.update(&mut s, &["name"]).await.unwrap();
    let again = db.get::<Station>(s.id).await.unwrap().unwrap();
    assert_eq!((again.name.as_str(), again.description.as_str()), ("Other", ""));

    let mut m = Media { storage_id: 1, path: "a.mp3".into(), length: 12.345, amplify: Some(-3.5), artists: vec!["A".into(), "B".into()], ..Default::default() };
    db.insert(&mut m).await.unwrap();
    let got = db.get::<Media>(m.id).await.unwrap().unwrap();
    assert_eq!((got.length, got.amplify, got.artists.len()), (12.345, Some(-3.5), 2));

    let twice = db.insert(&mut Media { storage_id: 1, path: "a.mp3".into(), ..Default::default() }).await;
    assert!(matches!(twice, Err(Error::Taken(_))), "{twice:?}");
    let tx = db.begin().await.unwrap();
    tx.run("DELETE FROM media", &[]).await.unwrap();
    assert_eq!(tx.count::<Media>("", &[]).await.unwrap(), 0);
    drop(tx);
    assert_eq!(db.count::<Media>("", &[]).await.unwrap(), 1);

    db.put_setting("x", &serde_json::json!({"a": 1})).await.unwrap();
    db.put_setting("x", &serde_json::json!({"a": 2})).await.unwrap();
    assert_eq!(db.setting::<serde_json::Value>("x").await.unwrap().unwrap()["a"], 2);

    // Every table can be written and read, whatever is in it.
    macro_rules! all {
        ($($t:ident)*) => { $({
            let mut r = $t::default();
            if let Err(e) = db.insert(&mut r).await {
                assert!(e.to_string().contains("foreign key") || matches!(e, Error::Taken(_)), "{}: {e}", stringify!($t));
            }
            db.all::<$t>("LIMIT 1", &[]).await.unwrap_or_else(|e| panic!("{}: {e}", stringify!($t)));
        })* };
    }
    all![
        User Role RolePermission Session ApiKey Passkey SignIn Identity LoginToken SettingRow AuditLog StorageLocation Mount HlsStream Relay TrackLyrics UnprocessableMedia CustomField Playlist
        PlaylistMedia PlaylistFolder Clock Rundown Goal Gift GiftDoor Computer Streamer Feed PhoneLine ScheduleItem LiveSession QueueItem SongHistory SongRequest SongVote Campaign
        Announcement StudioMessage Pad Shift DjChat Automation Alarm Listener Analytics Webhook LiveVideo ViewerSample ChartWeek GivenShow TakenShow Quiz QuizAnswer BotAccount BotCall
        SftpUser Podcast Episode Show Clip PushSub TelegramChat Vital MusicSource Fetch Extension ExtensionProgram ExtensionNote
    ];
}
