//! How a station is born, copied and deleted.

use crate::quality::{QUALITIES, apply_quality};
use crate::{App, Error, Result, refuse, slug, token};
use data::{
    BroadcastConfig, Clip, HlsStream, Mount, Pad, Playlist, PlaylistFolder, Record, STORE_MEDIA, STORE_PODCASTS, STORE_RECORDINGS, ScheduleItem, Station,
    StorageLocation, Streamer, StudioMessage, Time, Tx, Webhook, kind,
};
use jiff::tz::TimeZone;
use std::collections::{HashMap, HashSet};
use std::path::{Component, Path};

const RESERVED: &[&str] = &[
    "api", "listen", "hls", "assets", "login", "setup", "recover", "station", "stations", "system", "account", "embed", "dj", "podcast", "admin", "internal", "locales",
    "live", "docs",
];

pub fn valid_short_name(s: &str) -> Result<()> {
    if s.is_empty() || slug(s) != s {
        refuse!("the_short_address_can_only_contain");
    }
    if RESERVED.contains(&s) {
        refuse!("the_address_name_is_reserved_choose", "name" = s);
    }
    Ok(())
}

impl App {
    /// Creates a station, with a place for its files, an address and a playlist where all the music goes. What was not chosen gets its
    /// usual value.
    pub async fn create_station(&self, st: &mut Station) -> Result<()> {
        st.short_name = slug(if slug(&st.short_name).is_empty() { &st.name } else { &st.short_name });
        if st.short_name.is_empty() && !st.name.trim().is_empty() {
            st.short_name = self.free_short_name("radio").await?; // a name in letters that an address cannot have
        }
        valid_short_name(&st.short_name)?;
        if st.timezone.is_empty() || TimeZone::get(&st.timezone).is_err() {
            st.timezone = "UTC".into();
        }
        if st.broadcast.crossfade_type.is_empty() {
            st.broadcast = BroadcastConfig::standard();
            st.broadcast.live_message = self.t("live", &[]);
        }
        (st.id, st.uuid, st.api_secret, st.harbor_pass, st.created_at) = (0, String::new(), token(24), token(18), Time::now());
        let tx = self.db.begin().await?;
        for (what, to, name) in [
            (STORE_MEDIA, &mut st.media_storage_id, "station_music"),
            (STORE_RECORDINGS, &mut st.recordings_storage_id, "station_recordings"),
            (STORE_PODCASTS, &mut st.podcasts_storage_id, "station_podcasts"),
        ] {
            if *to == 0 {
                let mut l = StorageLocation {
                    r#type: what.into(),
                    name: self.t(name, &[("station", st.name.clone())]),
                    adapter: "local".into(),
                    path: self.path(what).join(&st.short_name).to_string_lossy().into_owned(),
                    ..Default::default()
                };
                tx.insert(&mut l).await?;
                *to = l.id;
            }
        }
        match tx.insert(st).await {
            Err(data::Error::Taken(_)) => refuse!("a_station_with_this_address_already"),
            r => r?,
        }
        apply_quality(&tx, st.id, &QUALITIES[0]).await?;
        let mut all = Playlist {
            station_id: st.id,
            name: self.t("general_rotation", &[]),
            description: self.t("all_the_uploaded_music_when_nothing", &[]),
            is_enabled: true,
            r#type: kind::DEFAULT.into(),
            source: kind::SONGS.into(),
            order: kind::SHUFFLE.into(),
            weight: 3,
            avoid_duplicates: true,
            in_requests: true,
            in_on_demand: true,
            color: "#2f6f73".into(),
            created_at: Time::now(),
            ..Default::default()
        };
        tx.insert(&mut all).await?;
        tx.insert(&mut PlaylistFolder { playlist_id: all.id, ..Default::default() }).await?; // the root: whatever gets uploaded goes on air by itself
        tx.commit().await?;
        self.engine(st.id).reload().await
    }

    /// The first address that nobody has yet, beginning with the one given.
    pub(crate) async fn free_short_name(&self, base: &str) -> Result<String> {
        let taken: HashSet<String> = self.db.list("SELECT short_name FROM stations", &[]).await?.into_iter().collect();
        let all = std::iter::once(base.to_string()).chain((2..).map(|i| format!("{base}-{i}")));
        Ok(all.into_iter().find(|s| !taken.contains(s)).unwrap_or_default())
    }

    /// Stops the station before touching the database, so that nothing is left behind.
    pub async fn delete_station(&self, id: i64, files: bool) -> Result<()> {
        let db = &self.db;
        let st = db.get::<Station>(id).await?.ok_or(Error::Missing)?;
        self.drop_engine(id).await;
        for c in db.all::<Clip>("WHERE station_id = $1", &[&id]).await? {
            self.delete_clip(&c).await?;
        }
        for l in db.list::<i64>("SELECT id FROM live_sessions WHERE station_id = $1", &[&id]).await? {
            self.discard_words(&crate::clips::recording_key(l)).await;
        }
        for p in db.list::<i64>("SELECT id FROM podcasts WHERE station_id = $1", &[&id]).await? {
            self.forget_podcast_words(p).await?;
        }
        for m in db.all::<StudioMessage>("WHERE station_id = $1 AND length > 0", &[&id]).await? {
            self.drop_message(&m).await?;
        }
        self.drop_practices("station_id = $1", &[&id]).await?;
        self.drop_asks("station_id = $1", &[&id]).await?;
        for e in db.list::<i64>("SELECT id FROM events WHERE station_id = $1", &[&id]).await? {
            self.discard_local(&self.event_art(e)).await;
        }
        let tx = db.begin().await?;
        tx.run("UPDATE telegram_chats SET station_id = 0 WHERE station_id = $1", &[&id]).await?;
        tx.run("DELETE FROM episodes WHERE podcast_id IN (SELECT id FROM podcasts WHERE station_id = $1)", &[&id]).await?;
        let sql = "DELETE FROM schedule_items WHERE playlist_id IN (SELECT id FROM playlists WHERE station_id = $1) OR streamer_id IN (SELECT id FROM streamers WHERE station_id = $1)";
        tx.run(sql, &[&id]).await?;
        for table in OF_A_STATION {
            tx.run(&format!("DELETE FROM {table} WHERE station_id = $1"), &[&id]).await?;
        }
        tx.delete::<Station>(id).await?;
        tx.commit().await?;
        if self.settings().main_station_id == id {
            self.update_settings(|s| {
                (s.main_station_id, s.main_home) = (0, false);
                Ok(())
            })
            .await?;
        }
        self.discard_local(&self.path("stations").join(id.to_string())).await;
        self.discard_local(&self.path("tv").join(id.to_string())).await;
        self.tend_phones().await;
        self.drop_branding(&st).await;
        for s in HashSet::from([st.media_storage_id, st.recordings_storage_id, st.podcasts_storage_id]) {
            let used = db.count::<Station>("WHERE $1 IN (media_storage_id, recordings_storage_id, podcasts_storage_id)", &[&s]).await? > 0;
            let Some(l) = db.get::<StorageLocation>(s).await?.filter(|_| files && !used) else { continue };
            db.run("DELETE FROM media WHERE storage_id = $1", &[&s]).await?;
            db.run("DELETE FROM unprocessable_media WHERE storage_id = $1", &[&s]).await?;
            db.delete::<StorageLocation>(s).await?;
            if l.adapter == "local" && self.is_ours(Path::new(&l.path)) {
                let _ = tokio::fs::remove_dir_all(&l.path).await;
            }
        }
        self.tend_phones().await;
        Ok(())
    }

    /// Whether a folder is inside the one of OpenRegia.
    fn is_ours(&self, p: &Path) -> bool {
        p.starts_with(&self.cfg.data) && p != self.cfg.data && !p.components().any(|c| c == Component::ParentDir)
    }

    /// Copies a station: only the chosen parts, and never the music.
    pub async fn clone_station(&self, from: i64, name: &str, short: &str, parts: &HashSet<String>) -> Result<Station> {
        let old = self.db.get::<Station>(from).await?.ok_or(Error::Missing)?;
        // The skill of Alexa is not copied: it belongs to one station.
        let mut new = Station {
            name: name.into(),
            short_name: crate::either(short, &slug(name)).into(),
            recordings_storage_id: 0,
            podcasts_storage_id: 0,
            alexa: Default::default(),
            words: Default::default(),
            ..old.clone()
        };
        // The questions are the same, the answers belong to who gave them to the other station.
        new.consent.since = new.consent.on.then(Time::now);
        let has = |p: &str| parts.contains(p);
        if !has("media") {
            new.media_storage_id = 0;
        }
        self.create_station(&mut new).await?;
        self.copy_branding(&old, &new).await;
        if let Err(e) = self.copy_parts(&old, &mut new, has).await {
            let _ = self.delete_station(new.id, true).await; // half a copy is of no use
            return Err(e);
        }
        if has("mounts") {
            self.copy_intros(old.id, new.id).await?;
        }
        // An emergency track of its own: who changes one does not change the other.
        let to = self.path("stations").join(format!("{}/courtesy-{}.mp3", new.id, token(8)));
        new.fallback_path = String::new();
        if !old.fallback_path.is_empty() {
            let _ = tokio::fs::create_dir_all(to.parent().unwrap_or(Path::new("/"))).await;
            if tokio::fs::copy(&old.fallback_path, &to).await.is_ok() {
                new.fallback_path = to.to_string_lossy().into();
            }
        }
        self.db.update(&mut new, &["fallback_path"]).await?;
        self.engine(new.id).reload().await?;
        Ok(new)
    }

    async fn copy_parts(&self, old: &Station, new: &mut Station, has: impl Fn(&str) -> bool) -> Result<()> {
        let tx = self.db.begin().await?;
        let c = Copier { tx: &tx, from: old.id, to: new.id };
        let mut playlists = HashMap::new(); // the original and its copy
        if has("mounts") {
            c.clear("mounts").await?;
            c.clear("hls_streams").await?;
            c.rows(|m: &mut Mount| (m.id, m.station_id, m.intro_path) = (0, new.id, String::new())).await?;
            c.rows(|h: &mut HlsStream| (h.id, h.station_id) = (0, new.id)).await?;
        }
        if has("playlists") {
            playlists = c.playlists(has("media")).await?;
        }
        // Without the copy of that playlist, from all the others.
        new.next_vote.playlist_id = playlists.get(&old.next_vote.playlist_id).copied().unwrap_or(0);
        tx.update(new, &["next_vote"]).await?;
        if has("media") {
            c.rows(|p: &mut Pad| (p.id, p.station_id) = (0, new.id)).await?;
        }
        if has("streamers") {
            for mut s in tx.all::<Streamer>("WHERE station_id = $1 ORDER BY id", &[&old.id]).await? {
                let was = s.id;
                (s.id, s.station_id, s.art_at) = (0, new.id, 0);
                tx.insert(&mut s).await?;
                c.schedule("streamer_id", was, |x| x.streamer_id = Some(s.id)).await?;
            }
        }
        if has("webhooks") {
            // Copied turned off: it avoids double announcements.
            let change = |w: &mut Webhook| (w.id, w.station_id, w.last_sent, w.last_error, w.is_enabled) = (0, new.id, None, String::new(), false);
            c.rows(change).await?;
        }
        Ok(tx.commit().await?)
    }
}

/// What belongs to a station and goes away with it.
const OF_A_STATION: &[&str] = &[
    "board_items",
    "guest_consents",
    "practices",
    "sponsor_asks",
    "sponsor_doors",
    "heart_lists",
    "room_messages",
    "room_people",
    "events",
    "month_posts",
    "month_sponsors",
    "month_pages",
    "month_sents",
    "station_apps",
    "tv_airings",
    "tv_channels",
    "tv_lists",
    "tv_videos",
    "extension_notes",
    "queue_items",
    "playlists",
    "live_sessions",
    "feeds",
    "phone_lines",
    "streamers",
    "clocks",
    "rotation_dates",
    "passages",
    "rundowns",
    "goals",
    "gifts",
    "gift_doors",
    "computers",
    "fetches",
    "mounts",
    "hls_streams",
    "relays",
    "song_histories",
    "song_requests",
    "song_votes",
    "chart_weeks",
    "given_shows",
    "taken_shows",
    "quizzes",
    "campaigns",
    "announcements",
    "studio_messages",
    "pads",
    "jingles",
    "auditions",
    "shifts",
    "dj_chats",
    "automations",
    "alarms",
    "listeners",
    "analytics",
    "webhooks",
    "live_videos",
    "viewer_samples",
    "shows",
    "push_subs",
    "bot_calls",
    "bot_accounts",
    "sftp_users",
    "podcasts",
    "role_permissions",
];

/// Copies the parts of a station.
struct Copier<'a> {
    tx: &'a Tx,
    from: i64,
    to: i64,
}

impl Copier<'_> {
    async fn clear(&self, table: &str) -> Result<()> {
        self.tx.run(&format!("DELETE FROM {table} WHERE station_id = $1"), &[&self.to]).await?;
        Ok(())
    }

    /// Copies what belongs to the station, after `change` has made it a thing of the new one.
    async fn rows<T: Record>(&self, change: impl Fn(&mut T)) -> Result<()> {
        for mut r in self.tx.all::<T>("WHERE station_id = $1 ORDER BY id", &[&self.from]).await? {
            change(&mut r);
            self.tx.insert(&mut r).await?;
        }
        Ok(())
    }

    async fn schedule(&self, of: &str, was: i64, change: impl Fn(&mut ScheduleItem)) -> Result<()> {
        // The night of an event is of the other station.
        for mut x in self.tx.all::<ScheduleItem>(&format!("WHERE {of} = $1 AND event_id IS NULL ORDER BY id"), &[&was]).await? {
            x.id = 0;
            change(&mut x);
            self.tx.insert(&mut x).await?;
        }
        Ok(())
    }

    /// Copies the playlists, with their tracks when the music is the same. It tells which copy each one has.
    async fn playlists(&self, tracks: bool) -> Result<HashMap<i64, i64>> {
        self.clear("playlists").await?;
        let (mut copies, mut groups) = (HashMap::new(), vec![]);
        for mut p in self.tx.all::<Playlist>("WHERE station_id = $1 ORDER BY id", &[&self.from]).await? {
            let was = p.id;
            (p.id, p.station_id, p.queue_reset_at) = (0, self.to, Time::default());
            self.tx.insert(&mut p).await?;
            copies.insert(was, p.id);
            self.schedule("playlist_id", was, |x| x.playlist_id = Some(p.id)).await?;
            for mut f in self.tx.all::<PlaylistFolder>("WHERE playlist_id = $1 ORDER BY id", &[&was]).await? {
                (f.id, f.playlist_id) = (0, p.id);
                self.tx.insert(&mut f).await?;
            }
            if tracks {
                let sql = "INSERT INTO playlist_media (playlist_id, media_id, position, shuffle_pos, pending, from_folder, from_rules)
					SELECT $1, media_id, position, shuffle_pos, true, from_folder, from_rules FROM playlist_media WHERE playlist_id = $2";
                self.tx.run(sql, &[&p.id, &was]).await?;
            }
            if p.source == kind::GROUP {
                groups.push(p);
            }
        }
        for mut g in groups {
            for m in &mut g.members {
                m.playlist_id = copies.get(&m.playlist_id).copied().unwrap_or(0); // lineups must point to the copies, not to the originals
            }
            self.tx.update(&mut g, &["members"]).await?;
        }
        Ok(copies)
    }
}

#[test]
fn addresses_of_a_station() {
    for (s, good) in [("radio", true), ("my-radio", true), ("api", false), ("My Radio", false), ("", false)] {
        assert_eq!(valid_short_name(s).is_ok(), good, "{s}");
    }
}
