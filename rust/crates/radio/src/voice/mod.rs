//! The synthetic voice is the job of the optional container next to this one (`bots/voice.py`), because it needs Python.
//! The voices come from the Piper project. Only those that may also be used by a commercial station are here. Each one is
//! downloaded the first time somebody chooses it.

mod host;
mod natural;
mod news;
mod tongue;
mod words;

pub use host::{check_host, sayable};
pub use natural::{NATURAL_LANGS, Natural, check_pronunciations, named, natural, plain, pronounce, total_memory};
pub use news::{MAX_FEEDS, MAX_HEADLINES};
pub use words::{MAX_CITIES, spoken_time};

use crate::outside::Sum;
use crate::{App, Engine, Error, Result, other, refuse, said};
use data::{Media, QueueItem};
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use std::collections::BTreeMap;
use std::path::{Path, PathBuf};
use std::sync::{LazyLock, Mutex};
use std::time::{Duration, SystemTime};
use tokio::io::{AsyncRead, AsyncReadExt};
use tokio::sync::{Notify, oneshot};
use tokio::time::{Instant, timeout, timeout_at};

/// This program, as the containers next to it see it.
pub(crate) const INSIDE: &str = "http://openregia:8080";

#[derive(Clone, Debug, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct Voice {
    pub key: String,
    pub lang: String,
    pub name: String,
    pub size: u64,
    pub license: String,
    #[serde(skip_deserializing)]
    pub ready: bool,
    #[serde(skip_serializing)]
    path: String,
    #[serde(skip_serializing)]
    md5: String,
    #[serde(skip_serializing)]
    config_md5: String,
}

#[derive(Deserialize)]
struct List {
    source: String,
    voices: Vec<Voice>,
}

static LIST: LazyLock<List> = LazyLock::new(|| serde_json::from_str(include_str!("voices.json")).unwrap());

pub fn find_voice(key: &str) -> Option<Voice> {
    if let Some(p) = natural(key) {
        let v = Voice { key: key.into(), lang: p.lang.into(), name: p.name.into(), size: *natural::SIZE, license: natural::LICENSE.into(), ..Default::default() };
        return Some(v);
    }
    LIST.voices.iter().find(|v| v.key == key).cloned()
}

/// The language that a voice speaks, among those of OpenRegia.
pub fn voice_lang(key: &str) -> String {
    find_voice(key).and_then(|v| base::i18n::matching(&v.lang)).unwrap_or_else(|| "en".into())
}

/// A text to read, as the program of the voice receives it.
#[derive(Clone, Debug, Serialize)]
pub struct Work {
    id: u64,
    /// The addresses of its files start with this.
    voice: String,
    key: String,
    text: String,
    speed: f64,
    /// Of a natural voice, with its name and its mood.
    #[serde(skip_serializing_if = "String::is_empty")]
    lang: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    name: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    tone: String,
}

struct Job {
    work: Work,
    to: PathBuf,
    done: Option<oneshot::Sender<Result<()>>>,
}

#[derive(Default)]
struct Jobs {
    last: u64,
    all: BTreeMap<u64, Job>,
}

#[derive(Default)]
pub struct Speech {
    jobs: Mutex<Jobs>,
    one: tokio::sync::Mutex<()>, // one download at a time
    natural: natural::Arriving,
    came: Notify, // somebody has just asked for a text
    skies: words::Skies,
    news: news::Sites,
}

/// How long the queue waits for a voice. It asks when the track before has just started, so there is time.
pub(crate) const SPEAK_IN: Duration = Duration::from_secs(25);

/// Takes a text away from the list, also when whoever asked for it has gone.
struct Asked<'a>(&'a Speech, u64);

impl Drop for Asked<'_> {
    fn drop(&mut self) {
        self.0.jobs.lock().unwrap().all.remove(&self.1);
    }
}

impl App {
    /// What an announcement can be read with.
    pub fn voices(&self) -> Vec<Voice> {
        LIST.voices.iter().map(|v| Voice { ready: self.voice_path(&v.key).exists(), ..v.clone() }).collect()
    }

    fn voice_path(&self, key: &str) -> PathBuf {
        self.path("voices").join(format!("{key}.onnx"))
    }

    /// Gives the container of the voice one of the files of a voice.
    pub fn voice_file(&self, name: &str) -> Option<PathBuf> {
        if let Some(n) = name.strip_prefix("st3_") {
            return self.natural_file(n);
        }
        let key = name.strip_suffix(".json").unwrap_or(name).strip_suffix(".onnx")?;
        LIST.voices.iter().any(|v| v.key == key).then(|| self.path("voices").join(name))
    }

    /// Downloads a voice, unless it is already here.
    pub async fn prepare_voice(&self, key: &str, limit: Duration) -> Result<()> {
        let until = Instant::now() + limit;
        if natural(key).is_some() {
            return self.prepare_natural(until).await;
        }
        let v = find_voice(key).ok_or_else(|| said!("choose_a_voice"))?;
        let get = async {
            let _one = self.speech.one.lock().await;
            let to = self.voice_path(key);
            if to.exists() {
                return Ok(());
            }
            // The voice itself last: once it is there, all is there.
            for (ext, sum) in [(".json", &v.config_md5), ("", &v.md5)] {
                let from = format!("{}{}{ext}", LIST.source, v.path);
                let file = PathBuf::from(format!("{}{ext}", to.display()));
                self.download(&from, &file, Sum::Md5(sum), 300 << 20, &|_| {}).await.map_err(|e| said!("the_voice_could_not_be_downloaded", "error" = e.pack()))?;
            }
            Ok(())
        };
        timeout_at(until, get).await.unwrap_or_else(|_| Err(said!("the_voice_did_not_answer")))
    }

    /// Reads a text aloud into a WAV file. The same text is read only once.
    pub async fn speak(&self, key: &str, text: &str, speed: f64, limit: Duration) -> Result<PathBuf> {
        let until = Instant::now() + limit;
        let text = text.trim();
        if text.is_empty() {
            refuse!("write_what_the_voice_should_say");
        }
        let speed = if (0.5..=2.0).contains(&speed) { speed } else { 1.0 };
        let who = natural(key);
        let text = if who.is_some() { text.to_string() } else { plain(text) };
        let id = hex::encode(&Sha256::digest(format!("{key}|{speed:.2}|{text}"))[..12]);
        let to = self.path("cache/speech").join(format!("{id}.wav"));
        if let Ok(f) = std::fs::File::open(&to) {
            let _ = f.set_modified(SystemTime::now()); // it stays for another day
            return Ok(to);
        }
        if !self.bots_on() {
            refuse!("the_voice_needs_the_extra_container");
        }
        self.prepare_voice(key, limit).await?;
        let folder = self.path("cache/speech");
        tokio::fs::create_dir_all(&folder).await?;
        clean_speech(&folder);
        let (tx, rx) = oneshot::channel();
        let (lang, name, tone) = who.map_or_else(Default::default, |p| (p.lang.into(), p.name.into(), p.tone.into()));
        let asked = {
            let mut j = self.speech.jobs.lock().unwrap();
            j.last += 1;
            let id = j.last;
            let work = Work { id, voice: String::new(), key: key.into(), text, speed, lang, name, tone };
            j.all.insert(id, Job { work, to: to.clone(), done: Some(tx) });
            Asked(&self.speech, id)
        };
        self.speech.came.notify_one();
        let said = timeout_at(until, rx).await;
        drop(asked);
        match said {
            Ok(Ok(r)) => r.map(|_| to),
            _ => Err(said!("the_voice_did_not_answer")),
        }
    }

    /// Returns as soon as somebody asks for a text, and in any case after this long: the voice begins at once.
    pub async fn await_speech(&self, most: Duration) {
        if timeout(most, self.speech.came.notified()).await.is_ok() {
            tokio::time::sleep(Duration::from_millis(20)).await; // the others that come with it
        }
    }

    /// Where the natural voices are, if one of them is about to speak somewhere. Empty: nobody needs them.
    pub async fn natural_soon(&self) -> String {
        if self.natural_ready() {
            for e in self.engines() {
                if e.voice_soon().await {
                    return format!("{INSIDE}/api/bots/voice/{}/st3_", self.bots.token());
                }
            }
        }
        String::new()
    }

    /// What the voice has to read now.
    pub fn speech_work(&self) -> Vec<Work> {
        let from = format!("{INSIDE}/api/bots/voice/{}/", self.bots.token());
        let jobs = self.speech.jobs.lock().unwrap();
        let all = jobs.all.values().map(|j| {
            let voice = if j.work.name.is_empty() { format!("{from}{}", j.work.key) } else { format!("{from}st3_") };
            Work { voice, ..j.work.clone() }
        });
        all.collect()
    }

    /// Receives the sound of a text, or what went wrong.
    pub async fn spoken(&self, id: u64, sound: impl AsyncRead + Unpin, wrong: &str) -> Result<()> {
        let Some((to, done)) = self.speech.jobs.lock().unwrap().all.get_mut(&id).and_then(|j| Some((j.to.clone(), j.done.take()?))) else {
            return Ok(()); // too late, or already done
        };
        let r = match wrong {
            "" => keep(sound, &to, id).await,
            "memory" => Err(said!("the_natural_voices_need_memory")),
            w => Err(other(w)),
        };
        let _ = done.send(r.clone());
        r
    }
}

async fn keep(sound: impl AsyncRead + Unpin, to: &Path, id: u64) -> Result<()> {
    let tmp = to.with_extension(format!("wav.{id}"));
    let r = async {
        let mut f = tokio::fs::File::create(&tmp).await?;
        tokio::io::copy(&mut sound.take(60 << 20), &mut f).await?;
        f.sync_all().await?;
        tokio::fs::rename(&tmp, to).await
    }
    .await;
    if r.is_err() {
        let _ = tokio::fs::remove_file(&tmp).await;
    }
    Ok(r?)
}

/// Forgets what was said more than a day ago.
fn clean_speech(folder: &Path) {
    let day = Duration::from_secs(86400);
    for f in std::fs::read_dir(folder).into_iter().flatten().flatten() {
        if f.metadata().and_then(|m| m.modified()).is_ok_and(|t| t.elapsed().is_ok_and(|a| a > day)) {
            let _ = std::fs::remove_file(f.path());
        }
    }
}

/// How long a voice is and how loud, as if it were a track.
pub(crate) async fn voice_media(file: &Path) -> (Media, f64) {
    let mut m = Media { length: files::probe(file).await.map_or(0.0, |i| i.duration), ..Default::default() };
    let mut said = m.length;
    if let Ok(a) = files::analyze(file, m.length).await {
        (m.loudness, m.true_peak, said) = (Some(a.loudness), Some(a.true_peak), a.cue_out);
    }
    (m, said)
}

impl Engine {
    /// Reads a text aloud with the pronunciations of the station.
    pub async fn speak(&self, voice: &str, text: &str, speed: f64, limit: Duration) -> Result<PathBuf> {
        self.app.speak(voice, &pronounce(text, &self.st().pronunciations), speed, limit).await
    }

    /// The sound of an item of the queue that somebody has to say.
    pub(crate) async fn said(&self, q: &QueueItem) -> Result<(Media, PathBuf)> {
        if let Some(id) = q.message_id {
            return self.message_sound(id).await;
        }
        let (mut m, file, over) = if q.host {
            let (file, track) = self.host_break(q).await?;
            let (mut m, said) = voice_media(&file).await;
            let host = &self.st().host;
            if let Some(next) = track.filter(|_| host.vocals)
                && self.talk_up(&mut m, said, next).await?
            {
                return Ok((m, file));
            }
            (m, file, host.over)
        } else if let Some(s) = &q.says {
            let file = self.speak(&s.voice, &s.text, s.speed, SPEAK_IN).await?;
            (voice_media(&file).await.0, file, self.st().host.over.min(4.0))
        } else {
            let id = q.announce_id.ok_or(Error::Missing)?;
            let n = self.app.db.get(id).await?.ok_or(Error::Missing)?;
            let (_, file) = self.prepare_announcement(&n, q.play_at, SPEAK_IN).await?;
            (voice_media(&file).await.0, file, 0.0)
        };
        if over > 0.0 && m.length > over + 1.5 {
            // Its last words go over the beginning of the track.
            (m.start_next, m.path) = (Some(m.length - over), format!("{}/", crate::queue::VOICES));
        }
        Ok((m, file))
    }
}
