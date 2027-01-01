//! The jingle factory: a sentence, a voice, some music and a sound become a track of the library. The sentence can say {tagline} and
//! {station}: when one of them changes, the jingles that say it are made again in the same files, so that nothing else has to change.

use crate::media::free_name;
use crate::text::{safe_name, song_id};
use crate::{App, Engine, Result, ext, other, refuse, token};
use base::note;
use data::change::{self, Change};
use data::{Jingle, Media, User};
use serde::Serialize;
use sha2::{Digest, Sha256};
use std::collections::HashMap;
use std::path::PathBuf;
use std::sync::{Arc, LazyLock, Mutex};
use std::time::{Duration, SystemTime};
use tokio::time::timeout;

const FOLDER: &str = "Jingles";
/// How long a voice can take: the first time it has to be downloaded.
pub const PATIENCE: Duration = Duration::from_secs(180);

/// How it is going, when the jingles of a station are made again together.
#[derive(Clone, Debug, Default, Serialize)]
pub struct Making {
    pub going: bool,
    pub done: usize,
    pub total: usize,
    /// By jingle: why.
    pub failed: HashMap<i64, String>,
}

static MAKING: LazyLock<Mutex<HashMap<i64, Making>>> = LazyLock::new(Default::default);

pub fn making(station: i64) -> Making {
    MAKING.lock().unwrap().get(&station).cloned().unwrap_or_default()
}

/// For a jingle that was put right, or deleted.
pub fn forget_failed(j: &Jingle) {
    if let Some(m) = MAKING.lock().unwrap().get_mut(&j.station_id) {
        m.failed.remove(&j.id);
    }
}

impl Engine {
    /// What a jingle says now.
    fn jingle_words(&self, j: &Jingle) -> Result<String> {
        let st = self.st();
        let tagline = st.branding.tagline.trim();
        if tagline.is_empty() && j.text.contains("{tagline}") {
            refuse!("write_the_tagline_first");
        }
        // In one go: a tagline with {station} in it stays as it is.
        let (mut out, mut rest) = (String::new(), &*j.text);
        while let Some(i) = rest.find('{') {
            out += &rest[..i];
            rest = &rest[i..];
            let (word, by) = [("{tagline}", tagline), ("{station}", &st.name)].into_iter().find(|w| rest.starts_with(w.0)).unwrap_or(("{", "{"));
            out += by;
            rest = &rest[word.len()..];
        }
        Ok((out + rest).trim().to_string())
    }

    /// Makes the sound of a jingle, and nothing else: a WAV that is kept for a while.
    pub async fn hear_jingle(&self, j: &Jingle) -> Result<PathBuf> {
        let words = self.jingle_words(j)?;
        let bed = self.under(j.bed_id).await;
        if j.bed_id.is_some() && bed.is_none() {
            refuse!("the_music_under_the_voice_is_gone");
        }
        let voice = self.speak(&j.voice, &words, j.speed, PATIENCE).await?;
        let gain = bed.as_ref().map_or(0.0, |b| b.gain);
        let x = files::effects::Jingle { voice, bed: bed.map(|b| b.file), bed_from: j.bed_from, bed_gain: gain, tone: j.tone.clone(), effect: j.effect.clone() };
        let id = hex::encode(&Sha256::digest(format!("jingle 1|{x:?}"))[..12]);
        let to = self.app.path("cache/speech").join(format!("{id}.wav"));
        if let Ok(f) = std::fs::File::open(&to) {
            let _ = f.set_modified(SystemTime::now());
            return Ok(to);
        }
        let dir = self.app.tmp("-jingle");
        tokio::fs::create_dir_all(&dir).await?;
        let (made, tmp) = (dir.join("jingle.wav"), to.with_extension(format!("{}.tmp", token(4))));
        let done = async {
            x.make(&dir, &made).await?;
            tokio::fs::create_dir_all(self.app.path("cache/speech")).await?;
            tokio::fs::copy(&made, &tmp).await?; // it may be another disk
            tokio::fs::rename(&tmp, &to).await?;
            Result::<()>::Ok(())
        };
        let done = done.await;
        let _ = tokio::fs::remove_dir_all(&dir).await;
        done.map(|()| to)
    }

    /// Those of the station, with what they would say now.
    pub async fn jingles(&self) -> Result<Vec<Jingle>> {
        let mut l = self.app.db.all::<Jingle>("WHERE station_id = $1 ORDER BY name, id", &[&self.id]).await?;
        self.look_at(&mut l);
        Ok(l)
    }

    /// Says which ones have to be made again.
    pub fn look_at(&self, l: &mut [Jingle]) {
        for j in l {
            let now = self.jingle_words(j).ok().filter(|w| *w != j.said);
            (j.words, j.old, j.next) = (j.said.clone(), now.is_some(), now.unwrap_or_default());
        }
    }
}

impl App {
    /// Puts the sound in the library. The first time it is a new track; then it takes the place of the one that is there.
    pub async fn make_jingle(&self, j: &mut Jingle) -> Result<()> {
        let e = self.engine(j.station_id);
        let st = e.st();
        let words = e.jingle_words(j)?;
        let wav = e.hear_jingle(j).await?;
        let mut there: Option<Media> = match j.media_id {
            Some(id) => self.db.one("WHERE storage_id = $1 AND id = $2", &[&st.media_storage_id, &id]).await?,
            None => None,
        };
        let tmp = self.tmp(".mp3");
        let done = async {
            files::effects::save_jingle(&wav, &tmp, &j.name, &st.name).await?;
            let id = match there.take_if(|m| ext(&m.path).eq_ignore_ascii_case(".mp3")) {
                Some(mut m) => {
                    self.overwrite(m.storage_id, &m.path, &tmp).await?;
                    self.import(m.storage_id, &m.path).await?;
                    // What people wrote about the track stays, with a new name for the jingle too. The points they put on the old sound mean
                    // nothing on this one.
                    if self.db.get::<Jingle>(j.id).await?.is_some_and(|was| was.name != j.name) {
                        m.title = j.name.clone();
                    }
                    m.song_id = song_id(&m.artist, &m.title);
                    (m.cue_in, m.cue_out, m.start_next, m.vocals) = (None, None, None, None);
                    let cols = ["title", "artist", "artists", "album", "genre", "year", "label", "composer", "isrc", "lyrics", "song_id", "cue_in", "cue_out", "start_next", "vocals"];
                    self.db.update(&mut m, &cols).await?;
                    self.save_tags(&mut m, true).await?;
                    m.id
                }
                None => {
                    let d = self.driver(st.media_storage_id).await?;
                    let to = free_name(&d, &store::clean(&format!("{FOLDER}/{}.mp3", safe_name(&j.name)))).await?;
                    let m = self.store_upload(st.media_storage_id, &to, &tmp).await?;
                    // It is not a song: see `leave_out_jingles`.
                    let sql = "DELETE FROM playlist_media pm USING playlist_folders f WHERE f.playlist_id = pm.playlist_id AND f.path = '' AND pm.from_folder AND pm.media_id = $1";
                    self.db.run(sql, &[&m.id]).await?;
                    m.id
                }
            };
            self.analyze_media(id).await?; // at once: on air it would end where the old one ended
            Result::<i64>::Ok(id)
        }
        .await;
        let _ = tokio::fs::remove_file(&tmp).await;
        (j.media_id, j.said) = (Some(done?), words);
        self.storage_changed(st.media_storage_id).await;
        Ok(())
    }

    /// Makes again those that say something else by now, one after the other, in the background. It is one change: it can be put back with one
    /// button.
    pub async fn remake_jingles(self: &Arc<Self>, station: i64, user: User) -> Result<()> {
        let todo: Vec<Jingle> = self.engine(station).jingles().await?.into_iter().filter(|j| j.old && j.media_id.is_some()).collect();
        {
            let mut all = MAKING.lock().unwrap();
            if all.get(&station).is_some_and(|m| m.going) {
                refuse!("the_jingles_are_already_being_made");
            }
            all.insert(station, Making { going: true, total: todo.len(), ..Default::default() });
        }
        let (me, change) = (self.clone(), Change::new("station:media"));
        tokio::spawn(async move {
            change::within(change.clone(), async {
                for mut j in todo {
                    let work = async {
                        timeout(Duration::from_secs(240), me.make_jingle(&mut j)).await.unwrap_or_else(|_| Err(other("too slow")))?;
                        Ok(me.db.update(&mut j, &["media_id", "said"]).await?)
                    };
                    let done: Result<()> = work.await;
                    let mut all = MAKING.lock().unwrap();
                    let Some(m) = all.get_mut(&station) else { return };
                    m.done += 1;
                    if let Err(e) = done {
                        tracing::warn!(jingle = j.id, err = %e, "jingle not made again");
                        m.failed.insert(j.id, e.pack());
                    }
                }
            })
            .await;
            if let Some(m) = MAKING.lock().unwrap().get_mut(&station) {
                m.going = false;
            }
            me.closed(&change, Some(&user), &note("the_jingles_were_made_again", &[]), station).await;
            me.bus.tell(station, "media", &(), false);
        });
        Ok(())
    }
}
