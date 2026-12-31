//! What leaves for the outside when something happens. To be written: webhooks, automations, Telegram, notices.

use crate::engine::Engine;
use crate::now::NowPlaying;
use crate::{App, Result, other};
use data::LiveSession;
use std::path::PathBuf;
use std::sync::Arc;

/// A connection of any kind.
pub trait Line: tokio::io::AsyncRead + tokio::io::AsyncWrite + Send + Unpin + 'static {}
impl<T: tokio::io::AsyncRead + tokio::io::AsyncWrite + Send + Unpin + 'static> Line for T {}

#[derive(Default)]
pub struct Hears {
    pub able: bool,
    pub fast: i64,
    pub precise: i64,
}

impl App {
    /// A show of ours that another radio takes: how it is counted, and whether it is on now.
    pub async fn given_part(&self, _station: i64, _key: &str) -> Option<(String, bool)> {
        None
    }
    /// Where people find the second server.
    pub fn standby_address(&self) -> String {
        String::new()
    }
    pub async fn rtmp(&self, _c: Box<dyn Line>, _peer: std::net::SocketAddr) {}
    pub async fn rtc_line(&self, _c: tokio::net::TcpStream, _peer: std::net::SocketAddr) {}
    /// Whether speech can be recognized here, and what is still to be downloaded for it.
    pub fn hears(&self) -> Hears {
        Hears::default()
    }
    pub(crate) async fn words_of(&self, _p: &std::path::Path) -> Result<String> {
        Err(other("not here yet"))
    }
    pub fn passive(&self) -> bool {
        false
    }
    /// Tells this installation from the others, without saying anything of it.
    pub fn instance_id(&self) -> String {
        crate::hash_token(&format!("instance {}", self.settings().secret))[..16].into()
    }
    /// What the second server knows of itself, if this is one.
    pub fn standby(&self) -> Option<serde_json::Value> {
        None
    }
    pub async fn drop_voices(&self, st: &data::Station, s: &mut LiveSession) -> Result<()> {
        if s.voices_path.is_empty() {
            return Ok(());
        }
        self.driver(st.recordings_storage_id).await?.delete(&s.voices_path).await?;
        (s.voices_path, s.voices_size) = Default::default();
        self.db.update(s, &["voices_path", "voices_size"]).await?;
        Ok(())
    }
    /// Deletes the edited copy of a recording.
    pub async fn forget_edit(&self, st: &data::Station, s: &mut LiveSession) -> Result<()> {
        if !s.edited_path.is_empty() {
            self.driver(st.recordings_storage_id).await?.delete(&s.edited_path).await?;
        }
        (s.edited_path, s.edited_size, s.edited_length, s.cuts) = Default::default();
        self.db.update(s, &["edited_path", "edited_size", "edited_length", "cuts"]).await?;
        Ok(())
    }
    pub(crate) fn transcript_path(&self, id: i64) -> PathBuf {
        self.path("transcripts").join(format!("{id}.json"))
    }
    pub async fn delete_clip(&self, c: &data::Clip) -> Result<()> {
        let _ = tokio::fs::remove_file(self.path("clips").join(format!("{}.mp4", c.id))).await;
        self.db.delete::<data::Clip>(c.id).await?;
        Ok(())
    }
    pub(crate) async fn tend_phones(&self) {}
    pub(crate) async fn fire(&self, _station: i64, _trigger: &str, _np: Option<Arc<NowPlaying>>) {}
    pub(crate) async fn tell(&self, _station: i64, _action: &str, _text: impl Fn(&str) -> String + Send + 'static) {}
    pub(crate) async fn automate(&self, _station: i64, _trigger: &str, _np: Option<Arc<NowPlaying>>, _s: Option<&LiveSession>) {}
    pub(crate) async fn publish_live(&self, _s: &LiveSession) {}
    pub(crate) async fn alert_live(&self, _station: i64, _streamer: i64) {}
    pub fn telegram_name(&self) -> String {
        String::new()
    }
    pub fn has_telegram(&self) -> bool {
        false
    }
    pub(crate) async fn tell_dj(&self, _c: &data::DjChat, _text: &str) {}
}

impl Engine {
    /// Where the video of the public page is, if people can watch it.
    pub fn watch(&self) -> Option<PathBuf> {
        None
    }
    pub(crate) fn air_video(&self) -> crate::Pictures {
        Default::default()
    }
    /// Where the station is on air right now, besides its own addresses.
    pub fn elsewhere(&self) -> Vec<serde_json::Value> {
        vec![]
    }
    pub(crate) async fn check_platforms(&self) -> Vec<crate::Check> {
        vec![]
    }
    pub(crate) fn refresh_video(&self) {}
    pub(crate) fn page_here(&self) -> bool {
        false
    }
}
