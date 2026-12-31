//! What happens, on the screen and in a file that the management area shows. Nobody waits for the disk: neither does the sound.

use std::fmt::{Debug, Write as _};
use std::fs::{File, OpenOptions};
use std::io::Write;
use std::path::{Path, PathBuf};
use std::sync::OnceLock;
use std::sync::mpsc::{Receiver, SyncSender, sync_channel};
use std::time::{Duration, Instant};
use tracing::field::{Field, Visit};
use tracing::{Event, Level, Metadata, Subscriber};
use tracing_subscriber::layer::{Context, SubscriberExt};
use tracing_subscriber::{Layer, registry};

const LONGEST: u64 = 5 << 20;

struct Kept {
    path: PathBuf,
    file: Option<(File, u64)>,
}

impl Kept {
    /// A full disk must not stop the radio: what cannot be written is lost.
    fn write(&mut self, b: &[u8]) {
        if self.file.as_ref().is_none_or(|f| f.1 > LONGEST) {
            if self.file.take().is_some() {
                let _ = std::fs::rename(&self.path, self.path.with_extension("log.1"));
            }
            let Ok(f) = OpenOptions::new().create(true).append(true).open(&self.path) else { return };
            let size = f.metadata().map_or(0, |m| m.len());
            self.file = Some((f, size));
        }
        if let Some((f, size)) = &mut self.file {
            let _ = f.write_all(b);
            *size += b.len() as u64;
        }
    }
}

/// How the time is written: with its zone, or as the other lines of a station.
struct Log(&'static str);

enum Said {
    Line(String),
    /// Nothing else comes: it answers when all is written.
    End(SyncSender<()>),
}

/// The way to the thread that writes.
static WRITER: OnceLock<SyncSender<Said>> = OnceLock::new();

/// name=value, with quotation marks only where they are needed.
struct Line(String);

impl Line {
    fn add(&mut self, name: &str, v: &str) {
        let plain = !v.is_empty() && !v.contains(|c: char| c.is_whitespace() || c.is_control() || matches!(c, '"' | '='));
        let _ = if plain { write!(self.0, " {name}={v}") } else { write!(self.0, " {name}={v:?}") };
    }
}

impl Visit for Line {
    fn record_debug(&mut self, f: &Field, v: &dyn Debug) {
        let v = format!("{v:?}");
        self.add(if f.name() == "message" { "msg" } else { f.name() }, &v);
    }
    fn record_str(&mut self, f: &Field, v: &str) {
        self.add(f.name(), v);
    }
}

impl<S: Subscriber> Layer<S> for Log {
    /// The libraries speak only when something is wrong.
    fn enabled(&self, m: &Metadata<'_>, _: Context<'_, S>) -> bool {
        const OURS: [&str; 10] = ["openregia", "radio", "api", "data", "store", "files", "station", "vault", "wire", "video"];
        let of = m.target().split("::").next().unwrap_or_default();
        *m.level() <= if OURS.contains(&of) { Level::INFO } else { Level::WARN }
    }

    fn on_event(&self, e: &Event<'_>, _: Context<'_, S>) {
        let level = match *e.metadata().level() {
            Level::ERROR => "ERROR",
            Level::WARN => "WARN",
            Level::INFO => "INFO",
            _ => "DEBUG",
        };
        let mut l = Line(if self.0.is_empty() {
            format!("time={} level={level}", jiff::ZonedDateTime::now().strftime("%Y-%m-%dT%H:%M:%S%.3f%:z"))
        } else {
            format!("{} {level}", jiff::ZonedDateTime::now().strftime(self.0))
        });
        // The message comes first.
        struct First<'a>(&'a mut Line, bool);
        impl Visit for First<'_> {
            fn record_debug(&mut self, f: &Field, v: &dyn Debug) {
                if (f.name() == "message") == self.1 {
                    self.0.record_debug(f, v);
                }
            }
            fn record_str(&mut self, f: &Field, v: &str) {
                if (f.name() == "message") == self.1 {
                    self.0.add(if self.1 { "msg" } else { f.name() }, v);
                }
            }
        }
        e.record(&mut First(&mut l, true));
        e.record(&mut First(&mut l, false));
        l.0.push('\n');
        if let Some(to) = WRITER.get() {
            let _ = to.try_send(Said::Line(l.0)); // a disk that does not answer for a while makes some of them go lost
        }
    }
}

fn write(from: Receiver<Said>, mut file: Option<Kept>) {
    for s in from {
        match s {
            Said::Line(l) => {
                let _ = std::io::stdout().write_all(l.as_bytes());
                if let Some(f) = &mut file {
                    f.write(l.as_bytes());
                }
            }
            Said::End(done) => _ = done.send(()),
        }
    }
}

fn begin(time: &'static str, file: Option<Kept>) {
    let (to, from) = sync_channel(1024);
    if WRITER.set(to).is_ok() && std::thread::Builder::new().name("log".into()).spawn(move || write(from, file)).is_ok() {
        let _ = tracing::subscriber::set_global_default(registry().with(Log(time)));
    }
}

pub fn start(data: &Path) {
    begin("", Some(Kept { path: data.join("openregia.log"), file: None }));
}

/// What a station writes goes to its own log, next to what happens on air.
pub fn station() {
    begin("%Y/%m/%d %H:%M:%S", None);
}

/// Writes what is left, unless the disk does not answer.
pub fn finish() {
    let (done, wait) = sync_channel(1);
    let until = Instant::now() + Duration::from_secs(2);
    let mut end = Some(Said::End(done));
    while let (Some(w), Some(e)) = (WRITER.get(), end.take()) {
        match w.try_send(e) {
            Err(std::sync::mpsc::TrySendError::Full(e)) if Instant::now() < until => {
                end = Some(e);
                std::thread::sleep(Duration::from_millis(20));
            }
            Ok(()) => _ = wait.recv_timeout(until.saturating_duration_since(Instant::now())),
            _ => {}
        }
    }
}
