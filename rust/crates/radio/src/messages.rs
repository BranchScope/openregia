//! What listeners write or say to the studio.

use crate::voice::voice_media;
use crate::{App, Engine, Noted, Result, either, other, refuse, token};
use base::note;
use data::{Media, QueueItem, StudioMessage, Time};
use std::path::{Path, PathBuf};
use std::time::Duration;

/// How long a listener can talk.
pub const MESSAGE_SECONDS: i64 = 60;

impl App {
    /// Where the voice of a listener is.
    pub fn message_path(&self, id: i64) -> PathBuf {
        self.path("messages").join(format!("{id}.mp3"))
    }

    /// Keeps what a listener recorded: always in the same format, at the volume of the other voices, and no longer than allowed. What a
    /// browser sends is never kept as it is.
    pub async fn voice_message(&self, m: &mut StudioMessage, sent: &Path) -> Result<()> {
        let _one = self.converting.lock().await; // one at a time: the music comes first
        tokio::fs::create_dir_all(self.path("messages")).await?;
        let tmp = self.tmp(&format!("{}.mp3", token(10)));
        let done = async {
            let mut args: Vec<String> = ["-y", "-v", "error"].map(String::from).into();
            args.extend(files::input(sent));
            let long = (MESSAGE_SECONDS + 2).to_string();
            args.extend(["-map", "0:a:0", "-t", &long, "-af", "highpass=f=80,loudnorm=I=-16:TP=-1.5:LRA=11", "-ac", "1", "-ar", "44100"].map(String::from));
            args.extend(["-c:a", "libmp3lame", "-b:a", "96k", "-map_metadata", "-1"].map(String::from));
            args.push(tmp.to_string_lossy().into_owned());
            if let Err(e) = files::run("ffmpeg", Duration::from_secs(40), &args).await {
                tracing::info!(err = %crate::Error::from(e), "voice message refused");
                refuse!("the_recording_cant_be_read");
            }
            let long = files::probe(&tmp).await.map_or(0.0, |i| i.duration);
            if long < 0.7 {
                refuse!("record_something_first");
            }
            m.length = (long * 10.0).round() / 10.0;
            m.writing = self.hears().able && self.engine(m.station_id).st().transcribe_messages;
            self.db.insert(m).await?;
            if let Err(e) = tokio::fs::rename(&tmp, self.message_path(m.id)).await {
                self.db.delete::<StudioMessage>(m.id).await?;
                return Err(e.into());
            }
            Ok(())
        }
        .await;
        let _ = tokio::fs::remove_file(&tmp).await;
        if done.is_ok() && m.writing {
            let (me, m) = (self.arc(), m.clone());
            tokio::spawn(async move { me.write_down(m).await });
        }
        done
    }

    /// Adds the words of a voice message, once they are ready.
    async fn write_down(&self, mut m: StudioMessage) {
        match self.words_of(&self.message_path(m.id)).await {
            Ok(t) => m.text = crate::short(&t.split_whitespace().collect::<Vec<_>>().join(" "), 1500),
            Err(e) => tracing::warn!(message = m.id, err = %e, "voice message not written down"),
        }
        m.writing = false;
        self.db.run("UPDATE studio_messages SET text = $2, writing = false WHERE id = $1", &[&m.id, &m.text]).await.noted("the words of a message");
        self.bus.tell(m.station_id, "message", &m, false);
        self.tell_message(&m).await;
    }

    /// Passes a message on to who follows the studio on Telegram.
    async fn tell_message(&self, m: &StudioMessage) {
        let n = m.length.round() as i64;
        let text = if n > 0 {
            format!("🎙 {}: {}", either(&m.name, "?"), format!("{}:{:02}  {}", n / 60, n % 60, m.text).trim())
        } else {
            format!("💬 {}: {}", either(&m.name, "?"), m.text)
        };
        self.tell(m.station_id, "studio", move |_| text.clone()).await;
    }

    /// Tells the studio that somebody wrote or talked.
    pub async fn new_message(&self, m: &StudioMessage) {
        self.bus.tell(m.station_id, "message", m, false);
        self.fire(m.station_id, "message", None).await;
        if !m.writing {
            self.tell_message(m).await;
        }
    }

    /// Takes note that a message was on air.
    pub async fn aired(&self, m: &mut StudioMessage) -> Result<()> {
        m.aired_at = Some(Time::now());
        self.db.update(m, &["aired_at"]).await?;
        Ok(())
    }

    /// Deletes a message with its recording.
    pub async fn drop_message(&self, m: &StudioMessage) -> Result<()> {
        if m.length > 0.0 {
            let _ = tokio::fs::remove_file(self.message_path(m.id)).await;
        }
        self.db.delete::<StudioMessage>(m.id).await?;
        Ok(())
    }

    /// Deletes the old ones, and the recordings left without their message.
    pub(crate) async fn clean_messages(&self, before: Time) -> Result<()> {
        for m in self.db.all::<StudioMessage>("WHERE created_at < $1", &[&before]).await? {
            self.drop_message(&m).await?;
        }
        for f in std::fs::read_dir(self.path("messages")).into_iter().flatten().flatten() {
            let old = f.metadata().and_then(|m| m.modified()).is_ok_and(|t| t.elapsed().is_ok_and(|a| a.as_secs() > 3600));
            let id = f.file_name().to_string_lossy().strip_suffix(".mp3").and_then(|n| n.parse::<i64>().ok());
            if let Some(id) = id.filter(|_| old)
                && self.db.count::<StudioMessage>("WHERE id = $1", &[&id]).await? == 0
            {
                let _ = std::fs::remove_file(f.path());
            }
        }
        // A restart interrupted it.
        self.db.run("UPDATE studio_messages SET writing = false WHERE writing AND created_at < now() - interval '6 hours'", &[]).await?;
        Ok(())
    }
}

impl Engine {
    /// Puts the voice of a listener on air, right away or after the track.
    pub async fn air_message(&self, m: &mut StudioMessage, now: bool) -> Result<()> {
        if m.length <= 0.0 {
            refuse!("this_message_has_no_voice");
        }
        let name = if m.name.is_empty() { self.app.t("a_listener", &[]) } else { m.name.clone() };
        let why = if now { "chosen_by_hand_right_away" } else { "chosen_by_hand_next_track" };
        let q = QueueItem {
            message_id: Some(m.id),
            title: self.app.t("voice_message_of_name", &[("name", name)]),
            duration: m.length,
            is_jingle: true,
            log: vec![note(why, &[])],
            ..Default::default()
        };
        self.play_first(vec![q], now && !self.is_live()).await?;
        self.app.aired(m).await
    }

    pub(crate) async fn message_sound(&self, id: i64) -> Result<(Media, PathBuf)> {
        let file = self.app.message_path(id);
        if !file.exists() {
            return Err(other("the message was deleted"));
        }
        Ok((voice_media(&file).await.0, file))
    }
}
