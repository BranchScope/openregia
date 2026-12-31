//! What leaves for the outside when something happens. To be written: webhooks, automations, Telegram, notices.

use crate::engine::Engine;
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
    /// To be written with the rest of the video: the poster is only the picture, for now.
    pub(crate) async fn draw_poster(&self, st: &data::Station, sh: &data::Show, _shape: &str, _when: &str) -> Result<Vec<u8>> {
        let _ = st;
        Ok(tokio::fs::read(self.show_art(sh.id)).await.unwrap_or_default())
    }
    pub(crate) async fn tend_phones(&self) {}
}

/// Where the station is on air right now, besides its own addresses.
#[derive(Clone, Debug, serde::Serialize)]
pub struct Away {
    /// live, call
    pub kind: &'static str,
    pub platform: String,
    pub name: String,
    pub viewers: Option<i64>,
    /// Why the viewers are not known.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub why: String,
}

impl crate::App {
    pub fn elsewhere(&self, _station: i64) -> Vec<Away> {
        vec![]
    }
}

impl Engine {
    /// Where the video of the public page is, if people can watch it.
    pub fn watch(&self) -> Option<PathBuf> {
        None
    }
    pub(crate) fn air_video(&self) -> crate::Pictures {
        Default::default()
    }
    pub(crate) async fn check_platforms(&self) -> Vec<crate::Check> {
        vec![]
    }
    pub(crate) fn refresh_video(&self) {}
    pub(crate) fn page_here(&self) -> bool {
        false
    }
}

impl Engine {
    /// Frames of the video skipped because the processor could not keep up.
    pub fn video_late(&self) -> i64 {
        0
    }
    /// The lives of the station: number, platform, and whether the platform is receiving.
    pub(crate) fn lives_on_air(&self) -> Vec<(i64, String, bool)> {
        vec![]
    }
}

impl Engine {
    /// Ends the video of a show, and keeps it.
    pub(crate) async fn keep_show(&self, _s: &LiveSession) {}
}

pub(crate) const LIVES_KEPT: std::time::Duration = std::time::Duration::from_secs(30);

/// The qualities of a video, by their lines.
const VIDEO_QUALITIES: [&str; 6] = ["2160", "1440", "1080", "720", "480", "360"];

pub(crate) fn is_video_quality(id: &str) -> bool {
    VIDEO_QUALITIES.contains(&id)
}

/// Puts right the pictures a second that people chose.
pub(crate) fn clean_frames(choice: &str) -> &str {
    if ["50", "60", "auto"].contains(&choice) { choice } else { "" }
}

impl App {
    /// How many people watch one of the lives or of the calls, and why it is not known.
    pub fn watching(&self, _kind: &str, _id: i64) -> (Option<i64>, String) {
        (None, String::new())
    }
    /// Takes the comments that the account of a station has read.
    pub(crate) async fn bot_chat(&self, _account: i64, _l: &[crate::bots::BotMessage]) -> Result<()> {
        Ok(())
    }
}

impl Engine {
    /// Applies a change to the lives, to the calls or to the settings of the video.
    pub async fn sync_video(&self) {
        self.calls.forget();
    }
    pub(crate) async fn calls_pace(&self) -> i64 {
        30
    }
    pub(crate) async fn telegram_lives(&self) -> Vec<String> {
        vec![]
    }
}
