//! The newer codecs, HEVC and AV1, weigh half for a picture that looks almost the same. Only a computer with a graphics card makes them:
//! this server would be too slow. When the computer goes away the live goes on in H.264, which this server can make. A connection with a
//! platform keeps its codec from the beginning to the end, because none of them says that it takes another one halfway: the old one says
//! goodbye and a new one begins, and whoever watches waits for a couple of seconds.
//!
//! Going back costs them the same, so it happens when the live starts again, or after the computer has been there for a while.

use crate::encoder::{Encoder, Joined};
use crate::mix::{Fault, OPENING};
use base::flv::Codec;
use bytes::Bytes;
use film::make::{Made, Shown, Tick};
use film::trail::Trail;
use film::{Card, FPS, Look};
use std::sync::Arc;
use std::sync::mpsc::{RecvTimeoutError, TryRecvError, channel};
use std::time::{Duration, Instant};

/// How long a computer has to be there before the live goes back to the codec it had, longer every time.
const SETTLED: Duration = Duration::from_secs(600);
/// How long a live that begins waits for a computer that is about to come.
const ARRIVAL: Duration = Duration::from_secs(10);
/// The same, while the card is on air: OpenRegia has just started again, and the connection is still there.
const RETURNS: Duration = Duration::from_secs(60);
const LOOK: Duration = Duration::from_millis(200);

/// An encoder that somebody wants to receive. When it has started already there are also its pieces, and the first one.
pub(crate) struct Begun {
    pub x: Arc<Encoder>,
    pub started: Option<(Joined, Bytes)>,
}

impl Begun {
    pub fn of(x: &Arc<Encoder>) -> Begun {
        Begun { x: x.clone(), started: None }
    }

    /// Starts receiving from an encoder. None if it does not manage in time.
    fn within(x: &Arc<Encoder>, limit: Duration, over: &dyn Fn() -> bool) -> Option<Begun> {
        let (join, end) = (x.join(false), Instant::now() + limit);
        while !over() && Instant::now() < end {
            match join.pieces.recv_timeout(LOOK) {
                Ok(first) => return Some(Begun { x: x.clone(), started: Some((join, first)) }),
                Err(RecvTimeoutError::Timeout) => {}
                Err(RecvTimeoutError::Disconnected) => return None,
            }
        }
        None
    }
}

/// What a live that asked for a newer codec has to remember from one connection to the next.
pub(crate) struct Choice {
    /// The encoder of that codec.
    x: Arc<Encoder>,
    /// Whether this connection gets it, once it is decided.
    on: Option<bool>,
    /// What the next connection sends.
    next: Option<Begun>,
    /// How many times it had to do without.
    falls: u32,
    again: Instant,
    /// When it began on this connection.
    since: Instant,
    /// Connections that the platform closed before showing anything, one after the other.
    refused: u32,
    never: bool,
    /// It is getting ready to come back.
    ready: Option<(Joined, Instant)>,
    looked: Instant,
}

impl Choice {
    pub fn new(x: Arc<Encoder>) -> Choice {
        let now = Instant::now();
        Choice { x, on: None, next: None, falls: 0, again: now, since: now, refused: 0, never: false, ready: None, looked: now }
    }

    pub fn is(&self, x: &Arc<Encoder>) -> bool {
        Arc::ptr_eq(&self.x, x)
    }

    /// Whether a computer can make it now.
    fn able(&self) -> bool {
        self.x.shared.helper().is_some_and(|f| f.can_make(&self.x.q))
    }

    fn fell(&mut self) {
        self.falls += 1;
        self.again = Instant::now() + self.falls.min(6) * SETTLED;
    }

    /// Writes down which encoder a connection gets, and tells why it is not the one that the live asked for.
    pub fn on(&mut self, x: &Arc<Encoder>) -> &'static str {
        let good = self.is(x);
        self.on = Some(good);
        match () {
            _ if good => "",
            _ if self.never || self.refused > 1 => "platform",
            _ => "computer",
        }
    }

    /// Decides which encoder a connection gets. `was` is the codec that the platform has been receiving on it since before OpenRegia
    /// started again, if there is one.
    pub fn choose(&mut self, plain: &Arc<Encoder>, was: Option<Codec>, over: &dyn Fn() -> bool) -> Begun {
        self.on = None;
        if let Some(next) = self.next.take() {
            return next;
        }
        let wait = match was {
            Some(Codec::H264) => {
                self.fell(); // the computer was away already: no reason to interrupt it now
                return Begun::of(plain);
            }
            _ if self.never || Instant::now() < self.again => return Begun::of(plain),
            Some(_) => RETURNS,
            None if self.falls == 0 => ARRIVAL,
            None => Duration::ZERO,
        };
        let end = Instant::now() + wait;
        while !over() {
            if self.able() {
                self.since = Instant::now();
                return Begun::of(&self.x);
            }
            if !self.x.shared.expects() || Instant::now() > end {
                break;
            }
            std::thread::sleep(LOOK);
        }
        if !wait.is_zero() && !over() {
            self.fell();
        }
        Begun::of(plain)
    }

    /// Whether the encoder that the platform was receiving has nobody to make it any more. Then it gets the other one ready.
    pub fn lost(&mut self, x: &Arc<Encoder>, plain: &Arc<Encoder>, over: &dyn Fn() -> bool) -> bool {
        if !self.is(x) || x.by.lock().unwrap().is_some() {
            return false; // it was only too slow for the platform
        }
        if self.since.elapsed() > 6 * SETTLED {
            self.falls = 0;
        }
        self.fell();
        self.next = Begun::within(plain, OPENING, over);
        true
    }

    /// Whether it is worth interrupting the live to go back to it.
    fn back(&self) -> bool {
        let there = || self.x.shared.helper().is_some_and(|f| f.since.ago() > SETTLED.as_secs_f64());
        !self.never && Instant::now() >= self.again && self.able() && there()
    }

    /// When the moment comes to go back to the newer codec, it gets it ready before interrupting anything. To be called often: true when
    /// the next connection can have it.
    pub fn come_back(&mut self) -> bool {
        if let Some((join, since)) = &self.ready {
            match join.pieces.try_recv() {
                Ok(first) => {
                    let started = self.ready.take().map(|(j, _)| (j, first));
                    self.since = Instant::now();
                    self.next = Some(Begun { x: self.x.clone(), started });
                    return true;
                }
                Err(TryRecvError::Empty) if since.elapsed() < 2 * OPENING => {}
                Err(_) => {
                    self.ready = None;
                    self.fell();
                }
            }
        } else if self.looked.elapsed() > Duration::from_secs(1) {
            self.looked = Instant::now();
            if self.back() {
                self.ready = Some((self.x.join(false), Instant::now()));
            }
        }
        false
    }

    /// Counts the connections with the newer codec that did not last. After two it is H.264 for a while, and if later it goes the same
    /// way there is no point in insisting. When H.264 does not last either the codec has nothing to do with it.
    pub fn ended(&mut self, lasted: bool) {
        match self.on {
            Some(true) if lasted => self.refused = 0,
            Some(true) => {
                self.refused += 1;
                if self.refused.is_multiple_of(2) {
                    self.fell();
                    self.never = self.refused >= 4;
                }
            }
            Some(false) if !lasted && self.refused > 0 => (self.refused, self.never, self.again) = (0, false, Instant::now()),
            _ => {}
        }
    }

    /// Lets go of what was getting ready on a connection that is over.
    pub fn leave(&mut self) {
        self.ready = None;
    }

    /// Lets go of a connection that is over, and of what was ready for one that did not come.
    pub fn forget(&mut self) {
        (self.on, self.next, self.ready) = (None, None, None);
    }
}

/// Makes a couple of seconds of the card in a newer codec. They come from the same computer that makes the live: they are read the same
/// way, so the platform does not notice.
pub(crate) fn card(x: &Encoder, look: Look, card: Card, over: &dyn Fn() -> bool) -> Result<Vec<u8>, Fault> {
    let Some(far) = x.by.lock().unwrap().clone() else { return Err(Fault::Away) };
    let trail = Arc::new(Trail::default());
    let at = card.started;
    let show = Arc::new(Shown { look, card, ..Default::default() });
    for n in 0..4 * FPS {
        // Some more than needed: an encoder looks ahead before it lets the first ones go.
        trail.add(Tick { n, levels: None, smooth: None, after: 0.0, at, show: show.clone(), camera: None });
    }
    let (to, pictures) = channel();
    let stop = far.makes(x.q, trail.clone(), 0, true, Box::new(move |p| drop(to.send(p))));
    let (live, end, mut out) = (x.setup(), Instant::now() + Duration::from_secs(20), vec![]);
    let made = loop {
        match pictures.recv_timeout(LOOK) {
            Ok(Some(Made::Picture(n, _))) if n >= 2 * x.q.fps() => break Ok(out),
            Ok(Some(Made::Picture(_, t))) => out.extend_from_slice(&t.0),
            Ok(Some(Made::Setup(t))) if live.as_ref().is_some_and(|s| s.content() != t.content()) => {
                break Err(Fault::Broken("the card is not like the live".into()));
            }
            Ok(Some(Made::Setup(_))) => {}
            Ok(None) | Err(RecvTimeoutError::Disconnected) => break Err(Fault::Away),
            Err(RecvTimeoutError::Timeout) if over() || Instant::now() > end => break Err(Fault::Broken("the card did not arrive".into())),
            Err(RecvTimeoutError::Timeout) => {}
        }
    };
    stop.stop();
    trail.end();
    made
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::engine::Shared;
    use film::{Quality, Size};

    /// How a live behaves with a platform that does not take the codec, and with one that is not there.
    #[test]
    fn refused() {
        let q = Quality { size: Size::new(640, 360), video: 500, codec: Codec::Hevc, ..Default::default() };
        let shared = Arc::new(Shared::default());
        let (x, plain) = (Encoder::new(q, shared.clone(), crate::LONGEST), Encoder::new(q.plain(), shared, crate::LONGEST));
        let mut c = Choice::new(x.clone());
        assert_eq!((c.on(&x), c.on(&plain)), ("", "computer"));
        // Nobody can make it, and nobody is expected: it does not wait.
        let at = Instant::now();
        let b = c.choose(&plain, None, &|| false);
        assert!(Arc::ptr_eq(&b.x, &plain) && at.elapsed() < Duration::from_secs(1) && c.again > Instant::now());
        // Twice closed at once: for a while it is H.264, and the page says that it is the platform.
        let mut c = Choice::new(x.clone());
        for n in 1..=2 {
            c.on(&x);
            c.ended(false);
            assert_eq!((c.refused, c.again > Instant::now(), c.never), (n, n == 2, false));
            c.forget();
        }
        assert_eq!(c.on(&plain), "platform");
        // H.264 does not last either: it was not the codec.
        c.ended(false);
        assert_eq!((c.refused, c.again > Instant::now(), c.on(&plain)), (0, false, "computer"));
        // After four there is no point in insisting, but a good connection clears everything.
        for _ in 0..4 {
            c.on(&x);
            c.ended(false);
        }
        assert!(c.never && c.refused == 4 && !c.back());
        c.on(&x);
        c.ended(true);
        assert_eq!(c.refused, 0);
        x.close();
        plain.close();
    }
}
