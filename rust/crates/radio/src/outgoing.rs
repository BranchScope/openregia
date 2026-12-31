//! What leaves for the outside when something happens. To be written: webhooks, automations, Telegram, notices.

use crate::{App, Result};
use data::LiveSession;

/// A connection of any kind.
pub trait Line: tokio::io::AsyncRead + tokio::io::AsyncWrite + Send + Unpin + 'static {}
impl<T: tokio::io::AsyncRead + tokio::io::AsyncWrite + Send + Unpin + 'static> Line for T {}

impl App {
    pub async fn drop_voices(&self, st: &data::Station, s: &mut LiveSession) -> Result<()> {
        if s.voices_path.is_empty() {
            return Ok(());
        }
        self.driver(st.recordings_storage_id).await?.delete(&s.voices_path).await?;
        (s.voices_path, s.voices_size) = Default::default();
        self.db.update(s, &["voices_path", "voices_size"]).await?;
        Ok(())
    }
    /// To be written with the rest of the video: the poster is only the picture, for now.
    pub(crate) async fn draw_poster(&self, st: &data::Station, sh: &data::Show, _shape: &str, _when: &str) -> Result<Vec<u8>> {
        let _ = st;
        Ok(tokio::fs::read(self.show_art(sh.id)).await.unwrap_or_default())
    }
}
