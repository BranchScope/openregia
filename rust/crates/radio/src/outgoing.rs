//! What leaves for the outside when something happens. To be written: webhooks, automations, Telegram, notices.

use crate::{App, Result, other};
use data::LiveSession;
use std::path::PathBuf;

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
    pub async fn rtmp(&self, _c: Box<dyn Line>, _peer: std::net::SocketAddr) {}
    /// Whether speech can be recognized here, and what is still to be downloaded for it.
    pub fn hears(&self) -> Hears {
        Hears::default()
    }
    pub(crate) async fn words_of(&self, _p: &std::path::Path) -> Result<String> {
        Err(other("not here yet"))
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
    /// To be written with the rest of the video: the poster is only the picture, for now.
    pub(crate) async fn draw_poster(&self, st: &data::Station, sh: &data::Show, _shape: &str, _when: &str) -> Result<Vec<u8>> {
        let _ = st;
        Ok(tokio::fs::read(self.show_art(sh.id)).await.unwrap_or_default())
    }
}
