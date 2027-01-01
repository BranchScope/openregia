//! Short videos cut from the recordings of the shows, and recordings edited from their words. The words are written by whisper.cpp here on
//! the server: nothing of what is said on air goes to anybody else.

use crate::outside::Sum;
use crate::{App, Noted, Result, env, other, refuse, said, short, token};
use base::Time;
use data::{Clip, LiveSession, Show};
use film::{Size, short::Short, short::Word};
use regex::Regex;
use serde::{Deserialize, Serialize};
use std::collections::HashMap;
use std::os::unix::fs::FileExt;
use std::path::{Path, PathBuf};
use std::process::Stdio;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, LazyLock, Mutex};
use std::time::Duration;
use tokio::io::{AsyncBufReadExt, BufReader};

/// A file that recognizes speech. It is downloaded the first time that somebody asks for the words of a recording.
struct Ear {
    file: &'static str,
    size: i64,
    sum: &'static str,
}

const PRECISE: Ear = Ear { file: "ggml-small-q5_1.bin", size: 190085487, sum: "ae85e4a935d7a567bd102fe55afc16bb595bdb618e11b2fc7591bc08120411bb" };
const FAST: Ear = Ear { file: "ggml-base-q5_1.bin", size: 59707625, sum: "422f1ae452ade6f30a004d7e5c6a43195e4433bc370bf23fac9cc591f01a8898" };

/// Whether speech can be recognized here, and what each way of doing it has to download first.
#[derive(Default)]
pub struct Hears {
    pub able: bool,
    pub fast: i64,
    pub precise: i64,
}

/// A sentence of a recording, with the times of its words.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct Phrase {
    pub from: f64,
    pub to: f64,
    pub text: String,
    /// It is sung, or there is music under it.
    pub music: bool,
    pub words: Vec<Word>,
}

/// What was said in a recording.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct Transcript {
    pub language: String,
    pub length: f64,
    pub phrases: Vec<Phrase>,
    pub best: Vec<Moment>,
}

/// A piece that could make a good short video. Both are indexes of phrases, included.
#[derive(Clone, Copy, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Moment {
    pub from: usize,
    pub to: usize,
}

/// How a long job is going.
#[derive(Clone, Debug, Default, Serialize)]
pub struct Listening {
    /// none, waiting, downloading, listening, working, paused, ready, error
    pub status: &'static str,
    pub progress: f64,
    pub error: String,
    /// Somebody is waiting for it.
    #[serde(skip)]
    wanted: bool,
}

impl Listening {
    fn at(status: &'static str) -> Listening {
        Listening { status, ..Default::default() }
    }

    fn set(&mut self, status: &'static str, progress: f64) {
        self.status = status;
        if progress >= 0.0 {
            self.progress = progress;
        }
    }

    pub fn busy(&self) -> bool {
        !matches!(self.status, "none" | "ready" | "error")
    }
}

#[derive(Default)]
pub(crate) struct Clips {
    /// What is being listened to: see `recording_key`.
    pub(crate) listened: Mutex<HashMap<String, Listening>>,
    /// And the recordings being edited.
    edited: Mutex<HashMap<i64, Listening>>,
    /// One thing at a time, or the music would suffer.
    pub(crate) turn: tokio::sync::Mutex<()>,
    /// People who wait for the turn.
    pub(crate) asked: AtomicUsize,
    pub(crate) desk: crate::words::Desk,
}

/// Somebody who waits.
struct Asks<'a>(&'a AtomicUsize);

impl Drop for Asks<'_> {
    fn drop(&mut self) {
        self.0.fetch_sub(1, Ordering::Relaxed);
    }
}

impl Clips {
    /// Waits for the turn, for something that a person asked for: what the server does by itself steps aside.
    pub(crate) async fn mine(&self) -> tokio::sync::MutexGuard<'_, ()> {
        self.asked.fetch_add(1, Ordering::Relaxed);
        let _asks = Asks(&self.asked);
        self.turn.lock().await
    }

    /// Whether somebody has asked for words that the server was writing by itself.
    pub(crate) fn wanted(&self, key: &str) -> bool {
        self.listened.lock().unwrap().get(key).is_some_and(|x| x.wanted)
    }
}

/// Somebody is writing down the words of something. Left halfway, it is as if nobody had begun.
pub(crate) struct Hearing {
    app: Arc<App>,
    key: String,
    over: bool,
}

impl Hearing {
    pub(crate) fn tell(&self, status: &'static str, progress: f64) {
        if let Some(x) = self.app.clips.listened.lock().unwrap().get_mut(&self.key) {
            x.set(status, progress);
        }
    }

    pub(crate) fn end(mut self, how: Result<()>) {
        let Err(e) = how else { return };
        tracing::warn!(of = self.key, err = %e, "words not written down");
        self.app.clips.listened.lock().unwrap().insert(self.key.clone(), Listening { error: e.pack(), ..Listening::at("error") });
        self.over = true;
    }
}

impl Drop for Hearing {
    fn drop(&mut self) {
        if !self.over {
            self.app.clips.listened.lock().unwrap().remove(&self.key);
        }
    }
}

/// The words of a recording have its number for a name.
pub(crate) fn recording_key(id: i64) -> String {
    id.to_string()
}

/// Those of an episode with a sound of its own have an "e" in front.
pub(crate) fn episode_key(id: i64) -> String {
    format!("e{id}")
}

type Tell<'a> = &'a (dyn Fn(&'static str, f64) + Send + Sync);
/// Whether the server has nothing better to do.
type Free<'a> = &'a (dyn Fn() -> bool + Send + Sync);

/// Whether this server is strong enough for the precise way.
pub fn precise_suits() -> bool {
    crate::cores() >= 6
}

impl App {
    pub fn hears(&self) -> Hears {
        let need = |e: &Ear| if self.has(e) { 0 } else { e.size };
        Hears { able: whisper().exists(), fast: need(&FAST), precise: need(&PRECISE) }
    }

    fn has(&self, e: &Ear) -> bool {
        std::fs::metadata(self.path("speech").join(e.file)).is_ok_and(|m| m.len() == e.size as u64)
    }

    pub(crate) fn transcript_path(&self, key: &str) -> PathBuf {
        self.path("transcripts").join(format!("{key}.json"))
    }

    pub async fn transcript_of(&self, recording: i64) -> (Option<Transcript>, Listening) {
        self.transcript(&recording_key(recording)).await
    }

    pub(crate) async fn transcript(&self, key: &str) -> (Option<Transcript>, Listening) {
        if let Some(p) = self.clips.listened.lock().unwrap().get(key) {
            return (None, p.clone());
        }
        let t = tokio::fs::read(self.transcript_path(key)).await.ok().and_then(|b| serde_json::from_slice(&b).ok());
        let p = Listening { progress: 1.0, ..Listening::at("ready") };
        if t.is_some() { (t, p) } else { (None, Listening::at("none")) }
    }

    /// Says that somebody is writing down these words. Nothing when somebody is already at it.
    pub(crate) fn hearing(&self, key: &str) -> Option<Hearing> {
        let mut l = self.clips.listened.lock().unwrap();
        if let Some(x) = l.get_mut(key).filter(|x| x.status != "error") {
            x.wanted = true;
            return None;
        }
        l.insert(key.into(), Listening::at("waiting"));
        Some(Hearing { app: self.arc(), key: key.into(), over: false })
    }

    /// Writes down the words of one thing that somebody asked for, when its turn comes. `file` gives its sound.
    pub(crate) fn ask_words<F: Future<Output = Result<Copy>> + Send>(&self, key: &str, precise: bool, file: impl FnOnce(Arc<App>) -> F + Send + 'static) -> Result<()> {
        if !self.hears().able {
            refuse!("this_installation_cannot_recognize_speech");
        }
        if let Some(h) = self.hearing(key) {
            let me = self.arc();
            tokio::spawn(async move {
                let _one = me.clips.mine().await;
                let done = async {
                    let src = file(me.clone()).await?;
                    let t = me.words(&src.path, precise, &|what, n| h.tell(what, n), None).await?;
                    me.keep_words(&h.key, &t).await
                };
                let done = done.await;
                h.end(done);
            });
        }
        Ok(())
    }

    pub(crate) async fn keep_words(&self, key: &str, t: &Transcript) -> Result<()> {
        let dir = self.path("transcripts");
        tokio::fs::create_dir_all(&dir).await?;
        let tmp = dir.join(format!(".{key}.new")); // a search may be reading the old ones
        tokio::fs::write(&tmp, serde_json::to_vec(t)?).await?;
        Ok(tokio::fs::rename(&tmp, self.transcript_path(key)).await?)
    }

    /// Starts to write down what is said in a recording. It goes on by itself: ask `transcript_of` how it is going.
    pub fn listen_to(&self, s: &LiveSession, precise: bool) -> Result<()> {
        if s.recording_path.is_empty() {
            refuse!("this_show_was_not_recorded");
        }
        let l = s.clone();
        self.ask_words(&recording_key(s.id), precise, move |a| async move { a.recording(&l).await })
    }

    /// The recording of a show, or its cleaned copy, as a file of this server.
    async fn recording(&self, s: &LiveSession) -> Result<Copy> {
        self.near(s, s.sound()).await
    }

    /// A file of a show on this server. When it is somewhere else it is copied.
    pub(crate) async fn near(&self, s: &LiveSession, file: &str) -> Result<Copy> {
        self.near_file(self.engine(s.station_id).st().recordings_storage_id, file).await
    }

    pub(crate) async fn near_file(&self, storage: i64, file: &str) -> Result<Copy> {
        let d = self.driver(storage).await?;
        if let Some(path) = d.ready(file).await.filter(|p| p.exists()) {
            return Ok(Copy { path, mine: false });
        }
        let mut from = d.open(file, 0, None).await.map_err(|_| said!("the_recording_is_no_longer_there"))?;
        let c = Copy { path: self.tmp(&format!("recording-{}.{}", token(8), files::ending(file))), mine: true };
        let mut to = tokio::fs::File::create(&c.path).await?;
        tokio::io::copy(&mut from, &mut to).await?;
        tokio::io::AsyncWriteExt::flush(&mut to).await?;
        Ok(c)
    }

    /// The words of a voice message, all in a line.
    pub(crate) async fn words_of(&self, p: &Path) -> Result<String> {
        let _one = self.clips.mine().await;
        let h = self.hears();
        let t = self.words(p, h.precise == 0 && h.fast != 0, &|_, _| {}, None).await?;
        Ok(t.phrases.iter().map(|p| p.text.as_str()).collect::<Vec<_>>().join(" "))
    }

    /// Writes down what is said in a file, for who holds the turn. When it can wait, `free` tells whether the server has nothing better to
    /// do: the rest of the time it stands still.
    pub(crate) async fn words(&self, src: &Path, precise: bool, tell: Tell<'_>, free: Option<Free<'_>>) -> Result<Transcript> {
        let ear = self.ear(precise, tell).await?;
        tell("listening", 0.0);
        let dir = Folder(self.tmp(&format!("listen-{}", token(8))));
        tokio::fs::create_dir_all(&dir.0).await?;
        let (wav, out) = (dir.0.join("a.wav"), dir.0.join("a"));
        let mut args: Vec<String> = ["-y", "-v", "error"].map(String::from).into();
        args.extend(files::input(src));
        args.extend(["-vn", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le"].map(String::from));
        args.push(wav.to_string_lossy().into_owned());
        files::run("ffmpeg", Duration::from_secs(3600), &args).await?;
        let mut c = files::quietly(&whisper().to_string_lossy());
        c.arg("-m").arg(ear).arg("-f").arg(&wav).args(["-l", "auto", "-t", &(crate::cores() / 2).clamp(1, 8).to_string(), "-ojf", "-of"]).arg(&out);
        let mut c = c.args(["-np", "-pp", "-sns"]).stdout(Stdio::null()).stderr(Stdio::piped()).spawn()?;
        let mut lines = BufReader::new(c.stderr.take().unwrap()).split(b'\n');
        let (mut said, mut still) = (String::new(), false);
        let it = c.id().and_then(|id| rustix::process::Pid::from_raw(id as i32));
        let mut look = tokio::time::interval(Duration::from_secs(5));
        look.reset();
        loop {
            tokio::select! {
                l = lines.next_segment() => {
                    let Ok(Some(l)) = l else { break };
                    let l = String::from_utf8_lossy(&l).into_owned();
                    let n = l.split_once("progress =").and_then(|(_, n)| n.trim().strip_suffix('%')?.parse::<f64>().ok());
                    if let Some(n) = n { tell("listening", n / 100.0) } else { said = l }
                }
                _ = look.tick(), if free.is_some() => {
                    let (Some(free), Some(it)) = (free, it) else { continue };
                    if free() == still {
                        still = !still;
                        tell(if still { "paused" } else { "listening" }, -1.0);
                        let _ = rustix::process::kill_process(it, if still { rustix::process::Signal::STOP } else { rustix::process::Signal::CONT });
                    }
                }
            }
        }
        if !c.wait().await?.success() {
            return Err(other(format!("whisper: {}", short(&said, 300))));
        }
        let mut t = read_whisper(&tokio::fs::read(out.with_extension("json")).await?)?;
        let t = tokio::task::spawn_blocking(move || mark_music(&wav, &mut t).map(|_| t)).await.map_err(other)??;
        Ok(Transcript { best: best_moments(&t.phrases), ..t })
    }

    /// Downloads the file that recognizes speech, the first time.
    pub(crate) async fn ear(&self, precise: bool, tell: Tell<'_>) -> Result<PathBuf> {
        let e = if precise { &PRECISE } else { &FAST };
        let p = self.path("speech").join(e.file);
        if !self.has(e) {
            tell("downloading", 0.0);
            let from = env("SPEECH_URL", "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/");
            let got = self.download(&format!("{from}{}", e.file), &p, Sum::Sha256(e.sum), e.size as u64, &|n| tell("downloading", n as f64 / e.size as f64)).await;
            if let Err(e) = got {
                tracing::warn!(err = %e, "the file that recognizes speech did not arrive");
                refuse!("the_download_did_not_work");
            }
        }
        Ok(p)
    }

    // ------------------------------------------------------------ recordings without some pieces

    pub fn edit_of(&self, id: i64) -> Listening {
        self.clips.edited.lock().unwrap().get(&id).cloned().unwrap_or(Listening::at("none"))
    }

    /// Makes a copy of a recording without the pieces chosen from its words. The recording itself is never touched.
    pub fn edit(&self, s: &LiveSession, cuts: Vec<files::Cut>) -> Result<()> {
        if s.recording_path.is_empty() {
            refuse!("this_show_was_not_recorded");
        }
        {
            let mut l = self.clips.edited.lock().unwrap();
            if l.get(&s.id).is_some_and(|p| p.status != "error") {
                refuse!("wait_until_the_file_is_ready");
            }
            l.insert(s.id, Listening::at("waiting"));
        }
        let (me, mut s) = (self.arc(), s.clone());
        tokio::spawn(async move {
            let _one = me.clips.mine().await;
            let id = s.id;
            let tell = |status, n| {
                if let Some(p) = me.clips.edited.lock().unwrap().get_mut(&id) {
                    p.set(status, n);
                }
            };
            let done = me.cut(&mut s, cuts, &tell).await;
            let mut l = me.clips.edited.lock().unwrap();
            l.remove(&id);
            if let Err(e) = done {
                tracing::warn!(recording = id, err = %e, "recording not edited");
                l.insert(id, Listening { error: e.pack(), ..Listening::at("error") });
            }
        });
        Ok(())
    }

    async fn cut(&self, s: &mut LiveSession, cuts: Vec<files::Cut>, tell: Tell<'_>) -> Result<()> {
        tell("working", 0.0);
        *s = self.db.get(s.id).await?.ok_or(crate::Error::Missing)?; // it may have a cleaned copy by now
        let src = self.recording(s).await?;
        let end = files::format_of(&src.path).await?.ending();
        let to = Copy { path: self.tmp(&format!("edited-{}.{end}", token(8))), mine: true };
        files::take_out(&src.path, &to.path, &cuts, &|p| tell("working", p)).await?;
        let (length, size) = (files::probe(&to.path).await?.duration, tokio::fs::metadata(&to.path).await?.len());
        let storage = self.engine(s.station_id).st().recordings_storage_id;
        let d = self.driver(storage).await?;
        let whole = Path::new(&s.recording_path).with_extension("").to_string_lossy().into_owned();
        let place = format!("{whole}-edited-{}.{end}", crate::text::base36(Time::now().unix() as u64));
        d.put(&place, &to.path).await?;
        let old = std::mem::replace(&mut s.edited_path, place.clone());
        (s.edited_size, s.edited_length, s.cuts) = (size as i64, length, serde_json::from_value(serde_json::to_value(cuts)?)?);
        // It may have been deleted in the meantime.
        let there = self.db.value::<bool>("SELECT EXISTS (SELECT 1 FROM live_sessions WHERE id = $1 AND recording_path <> '')", &[&s.id]).await;
        let kept = match there {
            Ok(true) => self.db.update(s, &["edited_path", "edited_size", "edited_length", "cuts"]).await.map(|_| true),
            other => other,
        };
        if !matches!(kept, Ok(true)) {
            let _ = d.delete(&place).await;
        } else if !old.is_empty() && old != place {
            let _ = self.discard(storage, &d, &old).await; // two edits in the same second have the same name
        }
        Ok(kept.map(|_| ())?)
    }

    /// Deletes the edited copy of a recording.
    pub async fn forget_edit(&self, st: &data::Station, s: &mut LiveSession) -> Result<()> {
        if !s.edited_path.is_empty() {
            self.discard_recording(st, &s.edited_path).await?;
        }
        (s.edited_path, s.edited_size, s.edited_length, s.cuts) = Default::default();
        self.db.update(s, &["edited_path", "edited_size", "edited_length", "cuts"]).await?;
        Ok(())
    }

    // ------------------------------------------------------------ the short videos

    pub fn clip_path(&self, id: i64) -> PathBuf {
        self.path("clips").join(format!("{id}.mp4"))
    }

    /// Draws the video of a piece of a recording, when its turn comes.
    pub fn make_clip(&self, c: Clip) {
        let me = self.arc();
        tokio::spawn(async move {
            let _one = me.clips.mine().await;
            me.tell_clip(&c, "status = 'working'").await;
            let how = match me.draw_clip(&c).await {
                Ok(size) => me.db.run("UPDATE clips SET status = 'ready', progress = 1, size = $2, error = '' WHERE id = $1", &[&c.id, &size]).await,
                Err(e) => {
                    tracing::warn!(clip = c.id, err = %e, "clip not made");
                    me.db.run("UPDATE clips SET status = 'error', error = $2 WHERE id = $1", &[&c.id, &e.pack()]).await
                }
            };
            how.noted("a short video");
            me.bus.tell(c.station_id, "clips", &c.id, false);
        });
    }

    async fn tell_clip(&self, c: &Clip, how: &str) {
        self.db.run(&format!("UPDATE clips SET {how} WHERE id = $1"), &[&c.id]).await.noted("a short video");
        self.bus.tell(c.station_id, "clips", &c.id, false);
    }

    async fn draw_clip(&self, c: &Clip) -> Result<i64> {
        let gone = || said!("the_recording_is_no_longer_there");
        let l = self.db.get::<LiveSession>(c.session_id).await?.ok_or_else(gone)?;
        let t = self.transcript_of(l.id).await.0.ok_or_else(gone)?;
        let src = self.recording(&l).await?;
        let from = (c.from - 0.15).max(0.0);
        let mut v = Short {
            look: self.engine(c.station_id).video_scene().await.0,
            audio: src.path.clone(),
            from,
            long: (c.to + 0.35).min(t.length + 0.5) - from,
            size: if c.shape == "wide" { Size::new(1920, 1080) } else { Size::new(1080, 1920) },
            ..Default::default()
        };
        let words = t.phrases.into_iter().flat_map(|p| p.words).filter(|w| w.from >= c.from - 0.05 && w.to <= c.to + 0.3);
        v.words = words.map(|w| Word { from: w.from - from, to: w.to - from, ..w }).collect();
        let host = serde_json::json!([l.streamer_id]);
        if let Some(sh) = self.db.one::<Show>("WHERE station_id = $1 AND streamers @> $2 ORDER BY id", &[&c.station_id, &host]).await? {
            v.show = sh.name;
            v.cover = tokio::task::spawn_blocking({
                let p = self.show_art(sh.id);
                move || film::open(&p)
            })
            .await
            .map_err(other)?;
        }
        tokio::fs::create_dir_all(self.path("clips")).await?;
        let to = self.clip_path(c.id);
        let part = Copy { path: to.with_extension("mp4.part"), mine: true };
        let (stop, now) = (film::program::Stop::default(), tokio::sync::watch::Sender::new(0.0));
        let (mut seen, halt, out) = (now.subscribe(), stop.clone(), part.path.clone());
        let draw = tokio::task::spawn_blocking(move || {
            v.render(&out, &halt, |p| {
                let _ = now.send(p);
            })
        });
        let tell = async {
            while seen.changed().await.is_ok() {
                let p = *seen.borrow_and_update();
                self.tell_clip(c, &format!("progress = {p:.4}")).await;
                tokio::time::sleep(Duration::from_millis(500)).await;
            }
        };
        match tokio::time::timeout(Duration::from_secs(20 * 60), async { tokio::join!(draw, tell).0 }).await {
            Err(_) => {
                stop.stop();
                refuse!("it_took_too_long");
            }
            Ok(r) => r.map_err(other)?.map_err(other)?,
        }
        tokio::fs::rename(&part.path, &to).await?;
        Ok(tokio::fs::metadata(&to).await?.len() as i64)
    }

    /// Starts again the videos that were interrupted when the server went off.
    pub(crate) async fn resume_clips(&self) {
        let l = self.db.all::<Clip>("WHERE status IN ('waiting', 'working') ORDER BY id", &[]).await;
        l.noted("the short videos").into_iter().flatten().for_each(|c| self.make_clip(c));
    }

    pub async fn delete_clip(&self, c: &Clip) -> Result<()> {
        self.discard_local(&self.clip_path(c.id)).await;
        self.db.delete::<Clip>(c.id).await?;
        Ok(())
    }
}

fn whisper() -> &'static Path {
    static AT: LazyLock<PathBuf> = LazyLock::new(|| env("WHISPER", "/opt/whisper/whisper-cli").into());
    &AT
}

/// A file to work on. When it is only ours it goes away with this.
pub(crate) struct Copy {
    pub path: PathBuf,
    mine: bool,
}

impl Drop for Copy {
    fn drop(&mut self) {
        if self.mine {
            let _ = std::fs::remove_file(&self.path);
        }
    }
}

pub(crate) struct Folder(pub PathBuf);

impl Drop for Folder {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(&self.0);
    }
}

// ---------------------------------------------------------------- the words

/// Takes the words from the JSON of whisper.cpp and puts them back together in sentences.
fn read_whisper(b: &[u8]) -> Result<Transcript> {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct Span {
        from: i64,
        to: i64,
    }
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct Bit {
        text: String,
        offsets: Span,
    }
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct Row {
        offsets: Span,
        tokens: Vec<Bit>,
    }
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct Head {
        language: String,
    }
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct All {
        result: Head,
        transcription: Vec<Row>,
    }
    let all: All = serde_json::from_str(&hide(b))?;
    let mut t = Transcript { language: all.result.language, ..Default::default() };
    let mut now: Vec<Word> = vec![];
    let mut end = |now: &mut Vec<Word>| {
        let mut words = std::mem::take(now);
        words.iter_mut().for_each(|w| w.text = unhide(&w.text));
        let (Some(a), Some(b)) = (words.first(), words.last()) else { return };
        let text = words.iter().map(|w| w.text.as_str()).collect::<Vec<_>>().join(" ");
        t.phrases.push(Phrase { from: a.from, to: b.to, text, music: false, words });
    };
    for row in all.transcription {
        t.length = t.length.max(row.offsets.to as f64 / 1000.0);
        let mut fresh = true;
        for k in row.tokens.iter().filter(|k| !k.text.is_empty() && !k.text.starts_with("[_")) {
            let (from, to) = (k.offsets.from as f64 / 1000.0, k.offsets.to as f64 / 1000.0);
            let text = k.text.trim();
            let joined = !fresh && !k.text.starts_with(' ') && !cjk(&k.text);
            fresh = false;
            if text.is_empty() {
                continue;
            }
            match now.last_mut().filter(|_| joined) {
                Some(w) => {
                    w.text += text;
                    w.to = w.to.max(to);
                }
                None => {
                    if let (Some(a), Some(b)) = (now.first(), now.last())
                        && (ends(&b.text) || from - b.to > 1.6 || b.to - a.from > 14.0)
                    {
                        end(&mut now);
                    }
                    now.push(Word { from, to: to.max(from + 0.05), text: text.into() });
                }
            }
        }
    }
    end(&mut now);
    // "[Music]", "(applause)", "♪"
    static NOISE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"^\s*([\[(*♪].*[\])*♪]|[\p{P}\p{S}\s]*)\s*$").unwrap());
    t.phrases.retain(|p| !NOISE.is_match(&p.text));
    tighten(&mut t);
    Ok(t)
}

/// Corrects the sentences next to a song or a long silence: the recognizer stretches them over it, and whoever takes the song out would
/// leave a piece of it.
fn tighten(t: &mut Transcript) {
    const GAP: f64 = 2.0;
    // Seconds to say it, slowly.
    let need = |w: &Word| 0.3 + if cjk(&w.text) { 0.3 } else { 0.09 } * w.text.chars().count() as f64;
    for i in 0..t.phrases.len() {
        let (last, next) = (i.checked_sub(1).map_or(0.0, |i| t.phrases[i].to), t.phrases.get(i + 1).map_or(t.length, |p| p.from));
        let p = &mut t.phrases[i];
        let (before, after) = (p.from - last > GAP, next - p.to > GAP);
        if before == after {
            continue;
        }
        let w = &mut p.words;
        if before {
            // Its end is right: from there backwards, until a word lasts what it should.
            let mut to = p.to;
            for j in (0..w.len()).rev() {
                w[j].to = to;
                w[j].from = w[j].from.max(to - need(&w[j]));
                to = w[j].from;
                if let Some(b) = j.checked_sub(1).map(|j| &w[j]).filter(|b| b.to < to - 0.01 && b.to - b.from > 0.1) {
                    to = b.to;
                }
            }
            p.from = w.first().map_or(p.from, |w| w.from);
            continue;
        }
        let mut from = p.from;
        for w in w.iter_mut() {
            w.from = from.max(w.from.min(w.to));
            w.to = w.to.min(w.from + need(w));
            from = w.to;
        }
        p.to = w.last().map_or(p.to, |w| w.to);
    }
}

/// A letter can be split between two pieces, and JSON does not carry half letters: those bytes travel as other signs, and are put back
/// once the words are whole.
const HIDDEN: u32 = 0xE000;

fn hide(b: &[u8]) -> String {
    let mut out = String::with_capacity(b.len());
    for c in b.utf8_chunks() {
        out.push_str(c.valid());
        out.extend(c.invalid().iter().filter_map(|b| char::from_u32(HIDDEN + *b as u32)));
    }
    out
}

fn unhide(s: &str) -> String {
    let byte = |c: char| (c as u32).checked_sub(HIDDEN).and_then(|b| u8::try_from(b).ok());
    if !s.chars().any(|c| byte(c).is_some()) {
        return s.into();
    }
    let mut b = vec![];
    for c in s.chars() {
        match byte(c) {
            Some(x) => b.push(x),
            None => b.extend_from_slice(c.encode_utf8(&mut [0; 4]).as_bytes()),
        }
    }
    b.utf8_chunks().map(|c| c.valid()).collect()
}

fn ends(s: &str) -> bool {
    s.trim_end_matches(['"', '\'', '»', '”', ')']).ends_with(['.', '?', '!', '…', '。', '？', '！'])
}

fn cjk(s: &str) -> bool {
    s.chars().any(|c| matches!(c as u32, 0x3040..=0x30ff | 0x4e00..=0x9fff))
}

/// Tells the talking from the music. Who talks stops all the time, between a word and the next: music does not.
fn mark_music(wav: &Path, t: &mut Transcript) -> Result<()> {
    const RATE: f64 = 16000.0;
    const STEP: usize = 320; // 20 ms
    let f = std::fs::File::open(wav)?;
    let read = |from: f64, to: f64| -> Vec<f64> {
        let n = ((to - from) * RATE) as usize / STEP;
        if n < 25 {
            return vec![];
        }
        let (mut b, mut got) = (vec![0; n * STEP * 2], 0);
        while let Ok(n @ 1..) = f.read_at(&mut b[got..], 44 + (from * RATE) as u64 * 2 + got as u64) {
            got += n;
        }
        let loud = |c: &[u8]| c.chunks_exact(2).map(|s| (i16::from_le_bytes([s[0], s[1]]) as f64 / 32768.0).powi(2)).sum::<f64>();
        b[..got].chunks_exact(STEP * 2).map(|c| (loud(c) / STEP as f64).sqrt()).collect()
    };
    for p in &mut t.phrases {
        let (mut from, mut to) = (p.from, p.to);
        if to - from < 4.0 {
            // Too short to tell: some of what is around it helps.
            (from, to) = ((from - 1.5).max(0.0), to + 1.5);
        }
        p.music = !talking(&read(from, to));
    }
    // One sentence alone, different from those around it, is a mistake.
    for i in 1..t.phrases.len().saturating_sub(1) {
        let (a, b) = (t.phrases[i - 1].music, t.phrases[i + 1].music);
        if a == b {
            t.phrases[i].music = a;
        }
    }
    Ok(())
}

/// Looks at how often the sound almost stops.
fn talking(loud: &[f64]) -> bool {
    if loud.len() < 25 {
        return true;
    }
    let (mut quiet, mut all) = (0, 0);
    for i in (0..=loud.len() - 25).step_by(25) {
        let part = &loud[i..loud.len().min(i + 50)]; // a second at a time
        let mean = part.iter().sum::<f64>() / part.len() as f64;
        quiet += part.iter().filter(|v| **v < mean * 0.35).count();
        all += part.len();
    }
    quiet as f64 / all as f64 > 0.12
}

/// Looks for pieces that stand on their own: somebody talks without long stops, from the beginning of a sentence to the end of another,
/// for half a minute or so.
pub(crate) fn best_moments(p: &[Phrase]) -> Vec<Moment> {
    let mut all: Vec<(f64, Moment)> = vec![];
    for i in 0..p.len() {
        if p[i].music || p[i].words.len() < 3 {
            continue;
        }
        let (mut words, mut asks) = (0, 0);
        for j in i..p.len() {
            let long = p[j].to - p[i].from;
            if p[j].music || j > i && p[j].from - p[j - 1].to > 2.2 || long > 62.0 {
                break;
            }
            words += p[j].words.len();
            asks += p[j].text.ends_with(['?', '!']) as i32;
            if long < 14.0 || !ends(&p[j].text) {
                continue;
            }
            let mut s = 2.0 - (words as f64 / long / 2.6).ln().abs() * 1.6 - (long / 30.0).ln().abs() * 0.9 + asks.min(3) as f64 * 0.25;
            if i == 0 || ends(&p[i - 1].text) {
                s += 0.4;
            }
            if i > 0 {
                s += (p[i].from - p[i - 1].to).min(1.5) * 0.4; // it begins after a breath
            }
            if let Some(n) = p.get(j + 1) {
                s += (n.from - p[j].to).min(1.5) * 0.5; // and ends on one
            }
            if p[i].text.ends_with('?') {
                s += 0.4; // a question makes people stay
            }
            all.push((s, Moment { from: i, to: j }));
        }
    }
    all.sort_by(|a, b| b.0.total_cmp(&a.0));
    let mut out: Vec<Moment> = vec![];
    for (_, x) in all {
        if out.len() == 6 {
            break;
        }
        if !out.iter().any(|y| p[x.from].from < p[y.to].to + 5.0 && p[y.from].from < p[x.to].to + 5.0) {
            out.push(x);
        }
    }
    out.sort_by_key(|m| m.from);
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn sentences_from_pieces() {
        // The last letter of "perché" arrives split between two pieces, and "[_BEG_]" is not a word.
        let doc = [
            &br#"{"result":{"language":"it"},"transcription":[
            {"offsets":{"from":0,"to":3000},"text":"x","tokens":[
                {"text":"[_BEG_]","offsets":{"from":0,"to":0}},{"text":" Ciao","offsets":{"from":100,"to":400}},{"text":",","offsets":{"from":400,"to":450}},
                {"text":" perch","offsets":{"from":500,"to":800}},{"text":""#[..],
            b"\xc3",
            br#"","offsets":{"from":800,"to":850}},{"text":""#,
            b"\xa9",
            br#"","offsets":{"from":850,"to":900}},{"text":"?","offsets":{"from":900,"to":950}},
                {"text":" Bene","offsets":{"from":1200,"to":1500}},{"text":".","offsets":{"from":1500,"to":1550}}]},
            {"offsets":{"from":3000,"to":6000},"text":"x","tokens":[{"text":" [","offsets":{"from":3000,"to":3100}},{"text":"Musica","offsets":{"from":3100,"to":5000}},{"text":"]","offsets":{"from":5000,"to":5100}}]}]}"#,
        ]
        .concat();
        let t = read_whisper(&doc).unwrap();
        assert_eq!(t.phrases.iter().map(|p| p.text.as_str()).collect::<Vec<_>>(), ["Ciao, perché?", "Bene."]);
        assert_eq!((t.language.as_str(), t.length), ("it", 6.0));
        let w = &t.phrases[0].words;
        assert_eq!((w.len(), w[1].from, w[1].to), (2, 0.5, 0.95));
    }

    #[test]
    fn voice_and_music() {
        let noise = |i: usize| (i * 7919 % 100) as f64 / 100.0;
        let voice: Vec<f64> = (0..500).map(|i| if i % 14 > 9 { 0.01 } else { 0.2 + 0.1 * noise(i) }).collect();
        let music: Vec<f64> = (0..500).map(|i| 0.2 + 0.08 * (i as f64 / 8.0).sin() + 0.02 * noise(i)).collect();
        assert!(talking(&voice) && !talking(&music));
    }

    #[test]
    fn good_moments() {
        let (mut p, mut at) = (vec![], 0.0);
        let mut say = |times: usize, n: usize, music: bool, end: &str, wait: f64| {
            at += wait;
            for _ in 0..times {
                let from = at;
                let words = (0..n).map(|i| Word { from: from + i as f64 * 0.4, to: from + i as f64 * 0.4 + 0.35, text: "word".into() }).collect();
                at += n as f64 * 0.4;
                p.push(Phrase { from, to: at, text: format!("{}{end}", vec!["word"; n].join(" ")), music, words });
                at += 0.3;
            }
        };
        say(12, 10, false, ".", 0.0);
        say(8, 10, true, ".", 0.0);
        say(12, 9, false, "?", 5.0);
        let l = best_moments(&p);
        assert!(l.len() >= 2, "{l:?}");
        for m in &l {
            assert!((14.0..=62.0).contains(&(p[m.to].to - p[m.from].from)) && !p[m.from..=m.to].iter().any(|p| p.music), "{m:?}");
        }
        assert!(l.windows(2).all(|w| w[1].from > w[0].to), "they overlap: {l:?}");
        assert!(best_moments(&[]).is_empty());
    }

    #[test]
    fn next_to_a_song() {
        let w = |from: f64, to: f64, text: &str| Word { from, to, text: text.into() };
        let p = |from: f64, to: f64, words: Vec<Word>| Phrase { from, to, words, ..Default::default() };
        let mut t = Transcript {
            length: 60.0,
            phrases: vec![
                p(1.0, 3.0, vec![w(1.0, 1.5, "after"), w(1.5, 3.0, "this.")]),          // the song begins under the last word
                p(31.0, 34.0, vec![w(31.0, 31.05, "Welcome"), w(31.0, 34.0, "back!")]), // it is under the first ones
                p(34.0, 35.0, vec![w(34.0, 34.4, "We"), w(34.4, 35.0, "are")]),
                p(35.0, 36.0, vec![w(35.0, 35.4, "here,"), w(35.4, 36.0, "everybody.")]),
            ],
            ..Default::default()
        };
        tighten(&mut t);
        let [a, b, c, d] = &t.phrases[..] else { panic!() };
        assert!(a.from == 1.0 && (1.8..2.4).contains(&a.to) && a.words[0].to == 1.5, "{a:?}");
        assert!(b.to == 34.0 && b.from >= 32.0 && b.from == b.words[0].from && b.words[0].to == b.words[1].from, "{b:?}");
        assert!((c.from, c.to, c.words[1].from) == (34.0, 35.0, 34.4), "{c:?}");
        assert!((d.from, d.to) == (35.0, 36.0), "{d:?}");
    }
}
