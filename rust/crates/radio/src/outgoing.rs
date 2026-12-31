//! What leaves for the outside when something happens. To be written: webhooks, automations, Telegram, notices.

use crate::engine::Engine;
use crate::now::NowPlaying;
use crate::{App, Result, other};
use data::{LiveSession, Media, QueueItem, Streamer, Time};
use std::path::PathBuf;
use std::sync::Arc;

/// A connection of any kind.
pub trait Line: tokio::io::AsyncRead + tokio::io::AsyncWrite + Send + Unpin + 'static {}
impl<T: tokio::io::AsyncRead + tokio::io::AsyncWrite + Send + Unpin + 'static> Line for T {}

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
    pub async fn create_demo(&self, _zone: &str) -> (Option<data::Station>, Option<crate::Error>) {
        (None, Some(other("not here yet")))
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
    pub(crate) async fn drop_message(&self, m: &data::StudioMessage) -> Result<()> {
        self.db.delete::<data::StudioMessage>(m.id).await?;
        Ok(())
    }
    pub(crate) async fn tend_phones(&self) {}
    pub(crate) async fn fire(&self, _station: i64, _trigger: &str, _np: Option<Arc<NowPlaying>>) {}
    pub(crate) async fn tell(&self, _station: i64, _action: &str, _text: impl Fn(&str) -> String + Send + 'static) {}
    pub(crate) async fn automate(&self, _station: i64, _trigger: &str, _np: Option<Arc<NowPlaying>>, _s: Option<&LiveSession>) {}
    pub(crate) async fn publish_live(&self, _s: &LiveSession) {}
    pub(crate) async fn alert_live(&self, _station: i64, _streamer: i64) {}
    pub(crate) fn bots_on(&self) -> bool {
        false
    }
    pub(crate) async fn on_shift(&self, station: i64, s: &Streamer, at: Time) -> Result<bool> {
        Ok(base::schedule::active(&s.schedule, &at.at(&self.engine(station).zone())))
    }
}

impl Engine {
    /// Where the video of the public page is, if people can watch it.
    pub fn watch(&self) -> Option<PathBuf> {
        None
    }
    /// Tells whether some of its voices are made by a computer and sound like a person.
    pub async fn synthetic(&self) -> bool {
        false
    }
    pub(crate) fn page_here(&self) -> bool {
        false
    }
    pub(crate) async fn said(&self, _q: &QueueItem) -> Result<(Media, PathBuf)> {
        Err(other("the voices are not here yet"))
    }
}
