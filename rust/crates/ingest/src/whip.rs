//! Writes the pieces that arrive with WebRTC. Sound and pictures come from two places at once.

use crate::{Feed, Piece, mkv};
use sound::encode::ogg::Pages;
use sound::encode::{Names, opus};
use std::sync::Arc;
use std::time::Duration;
use tokio::sync::mpsc::{Sender, channel};

enum Bit {
    Sound(Duration, Arc<[u8]>),
    Picture(Duration, Vec<u8>),
}

/// A program that sends with WHIP.
pub struct Program(Sender<Bit>);

impl Program {
    pub fn new(to: impl Feed) -> Program {
        let (tx, mut rx) = channel(256);
        tokio::spawn(async move {
            let mut w = Writer { to, page: None, done: 0, conf: None, first: None };
            while let Some(b) = rx.recv().await {
                match b {
                    Bit::Sound(at, b) => w.sound(at, &b).await,
                    Bit::Picture(at, b) => w.picture(at, &b),
                }
            }
        });
        Program(tx)
    }
}

impl talk::whip::Sink for Program {
    // Whoever receives may be stuck: better a hole than a growing delay.
    fn opus(&mut self, at: Duration, b: &Arc<[u8]>) {
        let _ = self.0.try_send(Bit::Sound(at, b.clone()));
    }

    fn picture(&mut self, at: Duration, b: Vec<u8>) {
        let _ = self.0.try_send(Bit::Picture(at, b));
    }

    fn over(&mut self) {}
}

struct Writer<F> {
    to: F,
    page: Option<Pages>,
    /// Samples so far.
    done: u64,
    conf: Option<Vec<u8>>,
    first: Option<Duration>,
}

impl<F: Feed> Writer<F> {
    fn at(&mut self, t: Duration) -> i64 {
        t.saturating_sub(*self.first.get_or_insert(t)).as_millis() as i64
    }

    fn head(&mut self) {
        self.to.head(mkv::head(self.conf.as_deref()), Some("audio/ogg"));
    }

    async fn sound(&mut self, t: Duration, b: &[u8]) {
        let mut out = vec![];
        if self.page.is_none() {
            self.head();
            opus::opening(self.page.insert(Pages::default()), 0, &Names::default(), &mut out);
        }
        let at = self.at(t);
        self.done += opus::samples(b);
        if let Some(p) = &mut self.page {
            p.packet(b, self.done, &mut out);
            p.close(false, &mut out);
        }
        self.to.sound(out.into()).await;
        self.to.piece(Piece { at, picture: false, key: false, data: mkv::block(false, false, at, b) });
    }

    fn picture(&mut self, t: Duration, b: &[u8]) {
        let (conf, key) = look(b);
        if conf.is_some() && conf != self.conf {
            self.conf = conf;
            if self.page.is_some() {
                self.head();
            }
        }
        let at = self.at(t);
        if self.conf.is_some() {
            self.to.piece(Piece { at, picture: true, key, data: mkv::block(true, key, at, b) });
        }
    }
}

/// Reads the parts of an H.264 picture: how to read the ones that follow, and whether it is complete.
fn look(mut b: &[u8]) -> (Option<Vec<u8>>, bool) {
    let (mut sps, mut pps, mut key) = (&[][..], None, false);
    while b.len() > 4 {
        let n = u32::from_be_bytes(b[..4].try_into().unwrap()) as usize;
        let Some(part) = b.get(4..4 + n).filter(|p| !p.is_empty()) else { break };
        match part[0] & 0x1f {
            5 => key = true,
            7 => sps = part,
            8 => pps = Some(part),
            _ => {}
        }
        b = &b[4 + n..];
    }
    let Some(pps) = pps.filter(|_| sps.len() >= 4) else { return (None, key) };
    let long = |p: &[u8]| (p.len() as u16).to_be_bytes();
    (Some([&[1, sps[1], sps[2], sps[3], 0xff, 0xe1], &long(sps)[..], sps, &[1], &long(pps), pps].concat()), key)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn nothing_that_arrives_breaks_it() {
        noise::spoil(&[&[0, 0, 0, 5, 0x67, 66, 0, 31, 9, 0, 0, 0, 2, 0x68, 1, 0, 0, 0, 3, 0x65, 1, 2]], 50_000, |b| drop(look(b)));
    }

    #[test]
    fn a_picture() {
        let b = [&[0, 0, 0, 5, 0x67, 66, 0, 31, 9][..], &[0, 0, 0, 2, 0x68, 1], &[0, 0, 0, 3, 0x65, 1, 2]].concat();
        let (conf, key) = look(&b);
        assert_eq!(conf.unwrap(), [1, 66, 0, 31, 0xff, 0xe1, 0, 5, 0x67, 66, 0, 31, 9, 1, 0, 2, 0x68, 1]);
        assert!(key);
        assert_eq!(look(&[0, 0, 0, 2, 0x41, 1]), (None, false));
        assert_eq!(look(&[0, 0, 0, 0, 1]), (None, false));
    }
}
