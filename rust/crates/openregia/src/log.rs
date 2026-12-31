//! What happens, on the screen and in a file that the management area shows.

use std::fmt::{Debug, Write as _};
use std::fs::{File, OpenOptions};
use std::io::Write;
use std::path::{Path, PathBuf};
use std::sync::Mutex;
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

struct Log(Mutex<Kept>);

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
        let mut l = Line(format!("time={} level={level}", jiff::ZonedDateTime::now().strftime("%Y-%m-%dT%H:%M:%S%.3f%:z")));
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
        let _ = std::io::stdout().write_all(l.0.as_bytes());
        self.0.lock().unwrap().write(l.0.as_bytes());
    }
}

pub fn start(data: &Path) {
    let k = Kept { path: data.join("openregia.log"), file: None };
    let _ = tracing::subscriber::set_global_default(registry().with(Log(Mutex::new(k))));
}
