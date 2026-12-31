//! What leaves for the outside when something happens. To be written: webhooks, automations, Telegram, notices.

use crate::engine::Engine;
use crate::now::NowPlaying;
use crate::{App, Result, other};
use data::{LiveSession, Media, QueueItem, Streamer, Time};
use std::path::PathBuf;
use std::sync::Arc;

impl App {
    pub(crate) fn passive(&self) -> bool {
        false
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
    pub(crate) fn page_here(&self) -> bool {
        false
    }
    pub(crate) async fn said(&self, _q: &QueueItem) -> Result<(Media, PathBuf)> {
        Err(other("the voices are not here yet"))
    }
}
