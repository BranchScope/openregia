//! Writes each voice of a show on its own, as it arrived. All the files begin at the same moment, with silence until that person
//! speaks: put one below the other in any program, they are already together.

use crate::law;
use crate::rtp::Packet;
use sound::encode::{Names, ogg};
use std::collections::HashMap;
use std::fs::File;
use std::io::{BufWriter, Seek, Write};
use std::path::{Path, PathBuf};
use std::sync::Mutex;
use std::sync::mpsc::{Receiver, SyncSender, sync_channel};
use std::time::Instant;
use str0m::format::Codec;
use tokio::task::JoinHandle;

/// A finished file.
#[derive(Clone, Debug, PartialEq)]
pub struct Voice {
    pub name: String,
    pub path: PathBuf,
}

/// Something that may be recorded: who speaks, and their name.
pub(crate) trait Take {
    fn who(&self) -> Option<(&str, &str)>;
}

pub(crate) struct Tape {
    dir: PathBuf,
    begun: Instant,
    voices: Mutex<Option<HashMap<String, One>>>,
}

struct One {
    voice: Voice,
    tx: SyncSender<Packet>,
    done: JoinHandle<()>,
}

impl Tape {
    pub fn new(dir: PathBuf, begun: Instant) -> std::sync::Arc<Tape> {
        std::sync::Arc::new(Tape { dir, begun, voices: Mutex::new(Some(HashMap::new())) })
    }

    pub fn put(&self, o: &impl Take, p: Packet, codec: Codec) {
        let Some((id, name)) = o.who() else { return };
        let mut voices = self.voices.lock().unwrap();
        let Some(l) = voices.as_mut() else { return };
        if !l.contains_key(id) {
            match self.open(l.len(), name, codec) {
                Ok(v) => drop(l.insert(id.into(), v)),
                Err(e) => return tracing::warn!(error = %e, "a voice cannot be recorded"),
            }
        }
        let _ = l[id].tx.try_send(p); // when the disk is stuck, the hole becomes silence
    }

    fn open(&self, n: usize, name: &str, codec: Codec) -> std::io::Result<One> {
        let path = self.dir.join(format!("{n}.{}", if codec == Codec::Opus { "ogg" } else { "wav" }));
        let mut w: Box<dyn Form> = if codec == Codec::Opus { Box::new(Opus::new(&path)?) } else { Box::new(Wave::new(&path, codec == Codec::PCMA)?) };
        let (tx, rx) = sync_channel(500);
        let begun = self.begun;
        let done = tokio::task::spawn_blocking(move || {
            run(rx, begun, &mut *w);
            if let Err(e) = w.end() {
                tracing::warn!(error = %e, "the recording of a voice did not end well");
            }
        });
        Ok(One { voice: Voice { name: name.into(), path }, tx, done })
    }

    pub async fn stop(&self) -> Vec<Voice> {
        let l = self.voices.lock().unwrap().take().unwrap_or_default();
        let mut out = vec![];
        for (_, One { voice, tx, done }) in l {
            drop(tx);
            let _ = done.await;
            out.push(voice);
        }
        out.sort_by(|a, b| a.path.cmp(&b.path));
        out
    }
}

/// How a voice is written.
trait Form: Send {
    fn rate(&self) -> i64;
    /// How many samples a packet lasts.
    fn length(&self, b: &[u8]) -> i64;
    /// A packet, or a fiftieth of a second of silence.
    fn write(&mut self, b: Option<&[u8]>);
    fn end(&mut self) -> std::io::Result<()>;
}

/// Puts the packets in order and at their moment.
fn run(rx: Receiver<Packet>, begun: Instant, w: &mut dyn Form) {
    const WAIT: usize = 5; // packets that may arrive in the wrong order
    let (rate, mut held) = (w.rate(), Vec::<Packet>::new());
    let mut line = Moments { at: 0, first: None, rate };
    for p in &rx {
        let late = |q: &Packet| (-99..0).contains(&(p.seq.wrapping_sub(q.seq) as i16));
        let i = held.iter().rposition(|q| !late(q)).map_or(0, |i| i + 1);
        held.insert(i, p);
        if held.len() > WAIT {
            line.put(&held.remove(0), begun, w);
        }
    }
    held.iter().for_each(|p| line.put(p, begun, w));
    line.quiet((begun.elapsed().as_secs_f64() * rate as f64) as i64, w);
}

struct Moments {
    /// Samples written.
    at: i64,
    /// The mark of the first packet, and its moment.
    first: Option<(u32, i64)>,
    rate: i64,
}

impl Moments {
    fn quiet(&mut self, until: i64, w: &mut dyn Form) {
        while self.at + self.rate / 50 <= until {
            w.write(None);
            self.at += self.rate / 50;
        }
    }

    fn put(&mut self, p: &Packet, begun: Instant, w: &mut dyn Form) {
        let now = (begun.elapsed().as_secs_f64() * self.rate as f64) as i64;
        let known = self.first.map(|(first, base)| base + p.ts.wrapping_sub(first) as i32 as i64);
        let moment = known.filter(|m| (now - 10 * self.rate..=now + self.rate).contains(m)).unwrap_or_else(|| {
            // It began to count again: another browser, or the same after a while.
            let base = self.at.max(now);
            self.first = Some((p.ts, base));
            base
        });
        if moment < self.at - self.rate / 100 {
            return; // too late
        }
        self.quiet(moment, w);
        w.write(Some(&p.body));
        self.at += w.length(&p.body);
    }
}

struct Opus {
    f: BufWriter<File>,
    pages: ogg::Pages,
    page: Vec<u8>,
    moment: u64,
    held: usize,
}

/// What a decoder needs before the first sample that counts.
const SKIP: u16 = 312;

impl Opus {
    fn new(path: &Path) -> std::io::Result<Opus> {
        let mut x = Opus { f: BufWriter::with_capacity(64 << 10, File::create(path)?), pages: Default::default(), page: vec![], moment: SKIP as u64, held: 0 };
        let mut head = b"OpusHead\x01\x02".to_vec();
        head.extend(SKIP.to_le_bytes());
        head.extend(48000u32.to_le_bytes());
        head.extend([0; 3]);
        x.pages.packet(&head, 0, &mut x.page);
        x.pages.close(false, &mut x.page);
        let mut tags = b"OpusTags".to_vec();
        tags.extend(ogg::comments(&Names::default()));
        x.pages.packet(&tags, 0, &mut x.page);
        x.pages.close(false, &mut x.page);
        x.f.write_all(&x.page)?;
        x.page.clear();
        Ok(x)
    }
}

impl Form for Opus {
    fn rate(&self) -> i64 {
        48000
    }

    fn length(&self, b: &[u8]) -> i64 {
        let Some(c) = b.first() else { return 960 };
        // Tenths of a millisecond: the first byte says it.
        let one = match c >> 3 {
            k @ 0..12 => [100, 200, 400, 600][k as usize & 3],
            k @ 12..16 => [100, 200][k as usize & 1],
            k => [25, 50, 100, 200][k as usize & 3],
        };
        let n = match c & 3 {
            0 => 1,
            1 | 2 => 2,
            _ => b.get(1).map_or(1, |n| (n & 63) as i64),
        };
        n * one * 48 / 10
    }

    fn write(&mut self, b: Option<&[u8]>) {
        let b = b.unwrap_or(&[0xf8, 0xff, 0xfe]);
        self.moment += self.length(b) as u64;
        self.pages.packet(b, self.moment, &mut self.page);
        self.held += 1;
        if self.held == 50 {
            self.held = 0;
            self.pages.close(false, &mut self.page);
            let _ = self.f.write_all(&self.page);
            self.page.clear();
        }
    }

    fn end(&mut self) -> std::io::Result<()> {
        self.pages.close(true, &mut self.page);
        self.f.write_all(&self.page)?;
        self.f.flush()
    }
}

/// A WAV with the samples as the phone gave them.
struct Wave {
    f: BufWriter<File>,
    a: bool,
    n: u32,
}

impl Wave {
    fn new(path: &Path, a: bool) -> std::io::Result<Wave> {
        let mut x = Wave { f: BufWriter::with_capacity(16 << 10, File::create(path)?), a, n: 0 };
        x.head()?;
        Ok(x)
    }

    fn head(&mut self) -> std::io::Result<()> {
        let mut b = b"RIFF".to_vec();
        b.extend((self.n + 50).to_le_bytes());
        b.extend(b"WAVEfmt \x12\0\0\0");
        b.extend([if self.a { 6 } else { 7 }, 0, 1, 0]);
        b.extend(8000u32.to_le_bytes());
        b.extend(8000u32.to_le_bytes());
        b.extend(b"\x01\0\x08\0\0\0fact\x04\0\0\0");
        b.extend(self.n.to_le_bytes());
        b.extend(b"data");
        b.extend(self.n.to_le_bytes());
        self.f.write_all(&b)
    }
}

impl Form for Wave {
    fn rate(&self) -> i64 {
        8000
    }

    fn length(&self, b: &[u8]) -> i64 {
        b.len() as i64
    }

    fn write(&mut self, b: Option<&[u8]>) {
        let hush = [law::silence(if self.a { law::A } else { law::MU }); 160];
        let b = b.unwrap_or(&hush);
        self.n += b.len() as u32;
        let _ = self.f.write_all(b);
    }

    fn end(&mut self) -> std::io::Result<()> {
        self.f.rewind()?;
        self.head()?;
        self.f.flush()
    }
}
