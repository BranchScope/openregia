//! Sound that comes from another server: an address that carries it as it is, or something that goes on air.

use crate::master::Shown;
use crate::mount::{Mount, PIECE};
use crate::web::{self, Titled};
use sound::decode;
use sound::encode::{Names, ogg};
use sound::line::{Arrival, Line, line, pump};
use std::io::Read;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::mpsc::SyncSender;
use std::sync::{Arc, Mutex};
use std::time::Duration;

/// A line may stay silent for this long before it counts as broken.
const SILENCE: Duration = Duration::from_secs(20);
/// Many servers know that name, and the reports of 1.x have it.
const AGENT: &str = concat!("OpenRegia/", env!("CARGO_PKG_VERSION"), " (like Liquidsoap)");

fn sleep(stop: &AtomicBool, seconds: u64) {
    for _ in 0..seconds * 10 {
        if stop.load(Ordering::Relaxed) {
            return;
        }
        std::thread::sleep(Duration::from_millis(100));
    }
}

/// Carries somebody else's stream, without touching it, for as long as the address wants it.
pub fn carry(m: &Mount, url: &str, stop: &AtomicBool) {
    crate::limits::background(2);
    while !stop.load(Ordering::Relaxed) {
        if let Some(Err(e)) = base::guard::keep("outside", || carry_once(m, url, stop)) {
            tracing::warn!(mount = m.name, err = %e, "somebody else's stream stopped");
        }
        sleep(stop, 5);
    }
}

fn carry_once(m: &Mount, url: &str, stop: &AtomicBool) -> std::io::Result<()> {
    let a = web::get(url, AGENT, true, SILENCE)?;
    let kind = a.header("Content-Type").to_string();
    let every = a.header("icy-metaint").parse().unwrap_or(0);
    m.begin_outside(&kind);
    let shown = Mutex::new(Arc::new(Shown::default()));
    let mut from = Titled::new(a.body, every, |t| *shown.lock().unwrap() = Arc::new(Shown { names: Names { title: t.clone(), ..Names::default() }, text: t }));
    let size = (m.want().kbps.max(64) as f64 * 125.0 * PIECE) as usize;
    let mut data: Vec<u8> = vec![];
    let mut b = [0u8; 8192];
    let mut head = vec![];
    let mut pages = vec![];
    loop {
        let n = from.read(&mut b)?;
        if n == 0 {
            return Ok(());
        }
        data.extend_from_slice(&b[..n]);
        if !m.is_ogg() {
            if data.len() >= size {
                let now = shown.lock().unwrap().clone();
                if !m.push_outside(std::mem::take(&mut data), false, &now, stop) {
                    return Ok(());
                }
            }
            continue;
        }
        // The headers of an Ogg stream are set aside: whoever arrives in the middle of a track needs them.
        let now = shown.lock().unwrap().clone();
        while data.len() >= 27 {
            if &data[..4] != b"OggS" {
                data.remove(0);
                continue;
            }
            let Some(n) = ogg::page(&data) else { break };
            let page: Vec<u8> = data.drain(..n).collect();
            let (first, zero) = (page[5] & 2 != 0, page[6..14].iter().all(|b| *b == 0));
            if (first || !head.is_empty()) && zero {
                if !pages.is_empty() && !m.push_outside(std::mem::take(&mut pages), false, &now, stop) {
                    return Ok(());
                }
                head.extend_from_slice(&page);
                if head.len() > 8 << 20 {
                    return Err(web::bad("the headers never end"));
                }
                continue;
            }
            if !head.is_empty() && !m.push_outside(std::mem::take(&mut head), true, &now, stop) {
                return Ok(());
            }
            pages.extend_from_slice(&page);
            if pages.len() >= size && !m.push_outside(std::mem::take(&mut pages), false, &now, stop) {
                return Ok(());
            }
        }
    }
}

/// Something that comes from an address and goes on air. It keeps trying until it is dropped.
pub struct Source {
    stop: Arc<AtomicBool>,
}

impl Drop for Source {
    fn drop(&mut self) {
        self.stop.store(true, Ordering::Relaxed);
    }
}

/// Opens a line with a stream. `reserve` and `most` are the seconds it keeps before it goes on air.
pub fn source(url: &str, reserve: f64, most: f64) -> (Source, Line) {
    let (to, line) = line(reserve, most);
    let stop = Arc::new(AtomicBool::new(false));
    let (s, url) = (stop.clone(), url.to_string());
    crate::mount::thread("source", 512, move || {
        while !s.load(Ordering::Relaxed) {
            match base::guard::keep("source", || receive(&url, &to)).unwrap_or_else(|| Err("internal error".into())) {
                Ok(true) => {}
                Ok(false) => return, // the line is gone
                Err(why) => tracing::warn!(why, "a stream from outside stopped"),
            }
            let _ = to.send(Arrival::Ended);
            sleep(&s, 2);
        }
    });
    (Source { stop }, line)
}

fn receive(url: &str, to: &SyncSender<Arrival>) -> Result<bool, String> {
    let path = url.split(['?', '#']).next().unwrap_or_default().to_lowercase();
    let opened = if path.ends_with(".m3u8") { Err(String::new()) } else { open(url, to) };
    let mut d = match opened {
        Ok(d) => d,
        Err(why) => {
            if !why.is_empty() {
                tracing::debug!(why, "ffmpeg tries it");
            }
            decode::open(url, 0.0)?
        }
    };
    if to.send(Arrival::Began).is_err() {
        return Ok(false);
    }
    Ok(pump(&mut *d, to))
}

fn open(url: &str, to: &SyncSender<Arrival>) -> Result<Box<dyn decode::Decoder>, String> {
    let a = web::get(url, AGENT, true, SILENCE).map_err(|e| e.to_string())?;
    let kind = a.header("Content-Type").to_string();
    if kind.contains("mpegurl") || kind.contains("scpls") || kind.contains("text/") {
        return Err("a list, not a stream".into());
    }
    let every = a.header("icy-metaint").parse().unwrap_or(0);
    let to = to.clone();
    // Whoever reads this is the same thread that empties the line: it must never wait for itself.
    let from = Titled::new(a.body, every, move |t| drop(to.try_send(Arrival::Tags(vec![("title".into(), t)]))));
    decode::open_stream(from, &kind)
}
