//! What a program sends with WHIP: sound and pictures.

use crate::rtc::{self, Line, Server, Work};
use std::net::Ipv4Addr;
use std::sync::Arc;
use std::time::{Duration, Instant, SystemTime};
use str0m::media::{KeyframeRequestKind, MediaData, MediaKind, MediaTime};
use str0m::rtp::rtcp::SenderInfo;
use str0m::{Event, Rtc};

/// Receives the sound and the pictures of a program, whole and in order.
pub trait Sink: Send + 'static {
    fn opus(&mut self, at: Duration, b: &Arc<[u8]>);
    /// H.264, each part with its length in front.
    fn picture(&mut self, at: Duration, b: Vec<u8>);
    fn over(&mut self);
}

/// Who sends: it goes away with `leave`.
#[derive(Clone)]
pub struct Sender(Line);

impl Sender {
    pub fn leave(&self) {
        self.0.end();
    }
}

impl Server {
    /// Receives what a program sends until it leaves.
    pub fn take(&self, offer: &str, at: &[Ipv4Addr], to: impl Sink) -> Result<(String, Sender), String> {
        let work = Taking { to, born: Instant::now(), sound: Clock::default(), view: Clock::default(), asked: None };
        self.open(rtc::program(), offer, at, work).map(|(answer, line)| (answer, Sender(line)))
    }
}

/// Gives a moment to what arrives in a track. Both tracks count from the same beginning.
#[derive(Default)]
struct Clock {
    /// Seconds, by the count of the track.
    first: Option<f64>,
    offset: f64,
    /// When the first one was made, by the clock of the program.
    made: Option<SystemTime>,
}

impl Clock {
    fn at(&mut self, t: MediaTime, born: Instant) -> Duration {
        let first = *self.first.get_or_insert_with(|| {
            self.offset = born.elapsed().as_secs_f64();
            t.as_seconds()
        });
        Duration::from_secs_f64((self.offset + t.as_seconds() - first).max(0.0))
    }

    /// The program says when it made each track: so voice and lips stay together.
    fn report(&mut self, r: Option<SenderInfo>) -> bool {
        let (None, Some(r), Some(first)) = (self.made, r, self.first) else { return false };
        let since = r.rtp_time.as_seconds() - first;
        let d = Duration::from_secs_f64(since.abs());
        self.made = if since < 0.0 { r.ntp_time.checked_add(d) } else { r.ntp_time.checked_sub(d) };
        self.made.is_some()
    }
}

fn apart(a: SystemTime, b: SystemTime) -> f64 {
    a.duration_since(b).map_or_else(|e| -e.duration().as_secs_f64(), |d| d.as_secs_f64())
}

struct Taking<S> {
    to: S,
    born: Instant,
    sound: Clock,
    view: Clock,
    asked: Option<Instant>,
}

impl<S: Sink> Taking<S> {
    fn data(&mut self, rtc: &mut Rtc, d: MediaData) {
        let sound = rtc.media(d.mid).is_some_and(|m| m.kind() == MediaKind::Audio);
        let c = if sound { &mut self.sound } else { &mut self.view };
        c.at(d.time, self.born);
        if c.report(d.last_sender_info)
            && let (Some(a), Some(v)) = (self.sound.made, self.view.made)
        {
            let d = apart(v, a);
            if d.abs() < 5.0 {
                self.view.offset = self.sound.offset + d;
            }
        }
        if sound {
            return self.to.opus(self.sound.at(d.time, self.born), &d.data);
        }
        if !d.contiguous && self.asked.is_none_or(|t| t.elapsed().as_secs() >= 1) {
            self.asked = Some(Instant::now());
            if let Some(mut w) = rtc.writer(d.mid) {
                let _ = w.request_keyframe(None, KeyframeRequestKind::Pli);
            }
        }
        self.to.picture(self.view.at(d.time, self.born), lengths(&d.data));
    }
}

impl<S: Sink> Work for Taking<S> {
    fn event(&mut self, rtc: &mut Rtc, e: Event) {
        if let Event::MediaData(d) = e
            && !d.data.is_empty()
        {
            self.data(rtc, d);
        }
    }

    fn over(&mut self) {
        self.to.over();
    }
}

/// Puts the length in front of each part of a picture, in place of the mark where it begins.
fn lengths(b: &[u8]) -> Vec<u8> {
    let starts: Vec<usize> = b.windows(4).enumerate().filter(|(_, w)| *w == [0, 0, 0, 1]).map(|(i, _)| i).collect();
    let mut out = Vec::with_capacity(b.len());
    for (i, s) in starts.iter().enumerate() {
        let part = &b[s + 4..starts.get(i + 1).copied().unwrap_or(b.len())];
        out.extend((part.len() as u32).to_be_bytes());
        out.extend_from_slice(part);
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parts_of_a_picture() {
        assert_eq!(lengths(&[0, 0, 0, 1, 7, 8, 0, 0, 0, 1, 9]), [0, 0, 0, 2, 7, 8, 0, 0, 0, 1, 9]);
        assert!(lengths(&[1, 2]).is_empty());
    }
}
