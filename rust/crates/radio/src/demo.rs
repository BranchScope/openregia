//! A station to try things with: its music is generated on the spot.

use crate::{App, Result, safe_name, token};
use data::{Branding, Playlist, Station, Time, kind};
use std::path::Path;

impl App {
    /// The station, when at least that was made, and what went wrong.
    pub async fn create_demo(&self, zone: &str) -> (Option<Station>, Option<crate::Error>) {
        let t = |id: &str| self.t(id, &[]);
        let mut st = Station {
            name: t("demo_radio"),
            short_name: "demo".into(),
            timezone: zone.into(),
            description: t("demo_station_the_music_is_generated"),
            genre: t("variety"),
            is_enabled: true,
            enable_public_page: true,
            enable_requests: true,
            request_threshold: 10,
            enable_streamers: true,
            enable_hls: true,
            enable_votes: true,
            enable_messages: true,
            history_items: 5,
            branding: Branding { accent: "#e4572e".into(), tagline: t("testing_one_two"), ..Default::default() },
            ..Default::default()
        };
        if let Err(e) = self.create_station(&mut st).await {
            return (None, Some(e));
        }
        let done = self.fill_demo(&st).await.err();
        (Some(st), done)
    }

    async fn fill_demo(&self, st: &Station) -> Result<()> {
        let songs: i64 = self.db.value("SELECT min(id) FROM playlists WHERE station_id = $1", &[&st.id]).await?;
        let mut jingles = Playlist {
            station_id: st.id,
            name: self.t("jingles", &[]),
            description: self.t("one_jingle_every_3_tracks", &[]),
            color: "#c7932a".into(),
            is_enabled: true,
            r#type: kind::PER_SONGS.into(),
            per_songs: 3,
            source: kind::SONGS.into(),
            order: kind::SHUFFLE.into(),
            weight: 3,
            is_jingle: true,
            created_at: Time::now(),
            ..Default::default()
        };
        self.db.insert(&mut jingles).await?;
        for t in files::demo_tracks() {
            let wav = self.tmp(&format!("{}.wav", token(8)));
            let tags = [("title", t.title), ("artist", t.artist), ("album", t.album), ("genre", t.genre)].map(|(k, v)| (k.to_string(), v.to_string()));
            let made = t.write(&wav).await;
            let name = format!("Demo/{}", safe_name(&format!("{} - {}.mp3", t.artist, t.title)));
            let r = match made {
                Ok(()) => self.keep_demo(st, &wav, &tags, &name, songs).await,
                Err(e) => Err(e.into()),
            };
            let _ = tokio::fs::remove_file(&wav).await;
            r?;
        }
        let wav = self.tmp(&format!("{}.wav", token(8)));
        files::demo_jingle(&wav).await?;
        let tags = [("title".to_string(), self.t("jingle", &[])), ("artist".to_string(), st.name.clone())];
        let r = self.keep_demo(st, &wav, &tags, "Demo/Jingle.mp3", jingles.id).await;
        let _ = tokio::fs::remove_file(&wav).await;
        r?;
        self.drop_jingles(st.id).await?;
        self.engine(st.id).start().await
    }

    async fn keep_demo(&self, st: &Station, wav: &Path, tags: &[(String, String)], name: &str, playlist: i64) -> Result<()> {
        let (mp3, out) = (self.tmp(&format!("{}.mp3", token(8))), self.tmp(&format!("{}.mp3", token(8))));
        let r = async {
            files::convert(wav, &mp3, "mp3", 192).await?;
            files::write_tags(&mp3, &out, tags, files::Cover::Keep).await?;
            let m = self.store_upload(st.media_storage_id, name, &out).await?;
            self.add_to_playlist(playlist, &[m.id], false).await?;
            Ok(())
        }
        .await;
        for f in [&mp3, &out] {
            let _ = tokio::fs::remove_file(f).await;
        }
        r
    }
}
