//! Reads short texts aloud for the stations: with the simple voices of the Piper project, or with the natural ones. Those need a process
//! of their own: while they are ready to speak they take almost a gigabyte, and when they go the computer has it back.

use crate::api::{Api, Wrong};
use crate::{natural::Natural, onnx::wav, piper::Piper, shape::RATE};
use serde::{Deserialize, Serialize};
use std::collections::HashSet;
use std::io::{BufRead, Write};
use std::path::PathBuf;
use std::process::Stdio;
use std::sync::Arc;
use std::time::{Duration, Instant};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::process::{Child, Command};
use tokio::sync::Mutex;
use tokio::time::timeout;

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct Job {
    pub id: u64,
    pub key: String,
    /// Where its files are.
    pub voice: String,
    pub text: String,
    pub speed: f32,
    pub lang: String,
    /// Of a natural voice, with its mood.
    pub name: String,
    pub tone: String,
}

/// The process of the natural voices. It is there only while somebody needs it.
#[derive(Default)]
struct Reader {
    process: Option<Child>,
    used: Option<Instant>,
}

/// It did not come from the voice: there is not enough memory.
const MEMORY: &str = "memory";

impl Reader {
    const IDLE: Duration = Duration::from_secs(120);

    async fn ask(&mut self, program: &[PathBuf], job: &Job) -> Result<Vec<u8>, Wrong> {
        let gone = match &mut self.process {
            Some(p) => p.try_wait()?.is_some(),
            None => true,
        };
        if gone {
            self.process = Some(Command::new(&program[0]).args(&program[1..]).stdin(Stdio::piped()).stdout(Stdio::piped()).kill_on_drop(true).spawn()?);
        }
        let (Some(p), mut line) = (&mut self.process, serde_json::to_vec(job)?) else { return Err("no process".into()) };
        let (Some(to), Some(from)) = (&mut p.stdin, &mut p.stdout) else { return Err("no process".into()) };
        line.push(b'\n');
        let talk = async {
            to.write_all(&line).await?;
            let (good, size) = (from.read_u8().await?, from.read_u32_le().await?);
            let mut answer = vec![0; size as usize];
            from.read_exact(&mut answer).await?;
            Ok::<_, std::io::Error>((good == 1, answer))
        };
        let answer = timeout(Duration::from_secs(180), talk).await;
        self.used = Some(Instant::now());
        match answer {
            Ok(Ok((true, sound))) => Ok(sound),
            Ok(Ok((false, e))) => Err(String::from_utf8_lossy(&e).into()),
            e => {
                self.process = None; // its answer would be taken for the next one
                Err(if e.is_ok() { MEMORY } else { "the voice does not answer" }.into()) // the system stops who takes too much memory
            }
        }
    }

    /// soon: where its files are, when somebody is about to need it.
    async fn rest(&mut self, program: &[PathBuf], soon: &str) -> Result<(), Wrong> {
        if soon.is_empty() {
            if self.used.is_some_and(|u| u.elapsed() > Self::IDLE) {
                *self = Self::default();
            }
        } else if self.process.is_none() {
            self.ask(program, &Job { voice: soon.into(), ..Default::default() }).await?;
        } else {
            self.used = Some(Instant::now());
        }
        Ok(())
    }
}

pub struct Voices {
    api: Arc<Api>,
    seen: HashSet<u64>,
    /// One at a time: the processor is there for the radio first.
    desk: Arc<Mutex<Desk>>,
}

struct Desk {
    dir: PathBuf,
    program: Vec<PathBuf>,
    reader: Reader,
    /// The last ones, which take about 100 MB of memory each.
    loaded: Vec<(String, Piper)>,
}

impl Voices {
    pub fn new(api: Arc<Api>, program: Vec<PathBuf>) -> Self {
        let dir = std::env::temp_dir().join("voices");
        Self { api, seen: HashSet::new(), desk: Arc::new(Mutex::new(Desk { dir, program, reader: Reader::default(), loaded: vec![] })) }
    }

    pub fn take(&mut self, jobs: Vec<Job>, soon: String) {
        self.seen.retain(|id| jobs.iter().any(|j| j.id == *id)); // what OpenRegia no longer asks for is done
        for job in jobs.into_iter().filter(|j| self.seen.insert(j.id)) {
            let (api, desk) = (self.api.clone(), self.desk.clone());
            tokio::spawn(async move {
                let (sound, wrong) = match desk.lock().await.read(&api, &job).await {
                    Ok(s) => (s, String::new()),
                    Err(e) => (vec![], e.to_string().chars().take(200).collect()),
                };
                if !wrong.is_empty() {
                    tracing::warn!("voice: {wrong}");
                }
                if let Err(e) = api.spoke(job.id, sound, &wrong).await {
                    tracing::warn!("voice: {e}");
                }
            });
        }
        let desk = self.desk.clone();
        tokio::spawn(async move {
            if let Ok(mut d) = desk.try_lock() {
                let Desk { program, reader, .. } = &mut *d;
                if let Err(e) = reader.rest(program, &soon).await {
                    tracing::warn!("voice: {e}");
                }
            }
        });
    }
}

impl Desk {
    const KEEP: usize = 2;

    async fn read(&mut self, api: &Api, job: &Job) -> Result<Vec<u8>, Wrong> {
        if !job.name.is_empty() {
            return self.reader.ask(&self.program, job).await;
        }
        let mut voice = match self.loaded.iter().position(|l| l.0 == job.key) {
            Some(i) => self.loaded.remove(i),
            None => {
                let file = self.dir.join(format!("{}.onnx", job.key));
                tokio::fs::create_dir_all(&self.dir).await?;
                for end in [".onnx.json", ".onnx"] {
                    let to = self.dir.join(format!("{}{end}", job.key));
                    if !tokio::fs::try_exists(&to).await? {
                        let mut r = api.http.get(format!("{}{end}", job.voice)).timeout(Duration::from_secs(120)).send().await?.error_for_status()?;
                        let part = self.dir.join("part");
                        let mut f = tokio::fs::File::create(&part).await?;
                        while let Some(piece) = r.chunk().await? {
                            f.write_all(&piece).await?;
                        }
                        f.flush().await?;
                        tokio::fs::rename(&part, &to).await?;
                    }
                }
                (job.key.clone(), tokio::task::spawn_blocking(move || Piper::load(&file)).await??)
            }
        };
        let (text, speed) = (job.text.clone(), job.speed);
        let (voice, sound) = tokio::task::spawn_blocking(move || {
            let sound = voice.1.read(&text, speed);
            (voice, sound)
        })
        .await?;
        self.loaded.push(voice);
        while self.loaded.len() > Self::KEEP {
            let old = self.loaded.remove(0).0;
            for end in [".onnx.json", ".onnx"] {
                let _ = tokio::fs::remove_file(self.dir.join(format!("{old}{end}"))).await;
            }
        }
        let (x, rate) = sound?;
        Ok(wav(&x, rate))
    }
}

/// Is there enough memory for the natural voices? The container may have less of it than the computer.
fn room() -> bool {
    const NEEDS: u64 = 1100 << 20;
    let read = |f: &str| std::fs::read_to_string(f).ok();
    let number = |f: &str| read(f).and_then(|s| s.trim().parse::<u64>().ok());
    let tight = number("/sys/fs/cgroup/memory.max").zip(number("/sys/fs/cgroup/memory.current")).is_some_and(|(most, now)| most.saturating_sub(now) < NEEDS);
    let free = read("/proc/meminfo").and_then(|m| m.lines().find_map(|l| l.strip_prefix("MemAvailable:")?.split_whitespace().next()?.parse::<u64>().ok()));
    !tight && free.is_none_or(|k| k << 10 >= NEEDS)
}

/// The process: it reads requests from its input, one on each line, and answers with sound.
pub fn reader() -> Result<(), Wrong> {
    // SAFETY: two calls of the system without pointers.
    unsafe { libc::setpriority(libc::PRIO_PROCESS, 0, 10) }; // the radio first
    let wait = tokio::runtime::Builder::new_current_thread().enable_all().build()?;
    let http = reqwest::Client::builder().timeout(Duration::from_secs(60)).build()?;
    let (mut voice, at) = (None, std::cell::RefCell::new(String::new()));
    for line in std::io::stdin().lock().lines() {
        let job: Job = serde_json::from_str(&line?)?;
        at.replace(job.voice.clone()); // OpenRegia may have given them another address

        let mut answer = || {
            if voice.is_none() {
                if !room() {
                    return Err(MEMORY.into());
                }
                let (at, http, wait) = (&at, &http, &wait);
                let get =
                    move |name: &str| Ok(wait.block_on(async { http.get(format!("{}{name}", at.borrow())).send().await?.error_for_status()?.bytes().await })?.to_vec());
                voice = Some(Natural::new(get)?);
                // SAFETY: as above. The files it was made from are not needed any more.
                unsafe { libc::malloc_trim(0) };
            }
            let Some(v) = voice.as_mut().filter(|_| !job.text.is_empty()) else { return Ok(vec![]) };
            Ok::<_, Wrong>(wav(&v.read(&job.text, &job.lang, &job.name, job.speed, &job.tone)?, RATE as u32))
        };
        let (good, answer) = match answer() {
            Ok(s) => (1, s),
            Err(e) => (0, e.to_string().chars().take(200).collect::<String>().into_bytes()),
        };
        let mut out = std::io::stdout().lock();
        out.write_all(&[good])?;
        out.write_all(&(answer.len() as u32).to_le_bytes())?;
        out.write_all(&answer)?;
        out.flush()?;
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    /// It answers, says what went wrong, starts again after a crash, and goes away when nobody needs it.
    #[tokio::test]
    async fn the_process() {
        let fake =
            r#"while read -r l; do case "$l" in *die*) exit 9 ;; *'"no"'*) printf '\000\006\000\000\000memory' ;; *) printf '\001\004\000\000\000ciao' ;; esac; done"#;
        let program = ["sh", "-c", fake].map(PathBuf::from);
        let say = |t: &str| Job { text: t.into(), ..Default::default() };
        let mut r = Reader::default();
        assert_eq!(r.ask(&program, &say("hi")).await.unwrap(), b"ciao");
        let first = r.process.as_ref().unwrap().id();
        for bad in ["no", "die"] {
            assert_eq!(r.ask(&program, &say(bad)).await.unwrap_err().to_string(), MEMORY);
        }
        assert_eq!(r.ask(&program, &say("again")).await.unwrap(), b"ciao");
        assert_ne!(r.process.as_ref().unwrap().id(), first);
        r.rest(&program, "").await.unwrap();
        assert!(r.process.is_some());
        let old = Instant::now().checked_sub(Duration::from_secs(1000));
        r.used = old;
        r.rest(&program, "http://somewhere/").await.unwrap();
        assert!(r.process.is_some());
        r.used = old;
        r.rest(&program, "").await.unwrap();
        assert!(r.process.is_none());
    }
}
