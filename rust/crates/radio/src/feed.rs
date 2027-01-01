//! Going live from a video program, such as OBS: the sound as the one of any DJ, the pictures as the camera of the host. It comes in by
//! RTMP, SRT or WebRTC, with a key instead of a password.

use crate::engine::Engine;
use crate::live::Coming;
use crate::live::dj_name;
use crate::{App, Error, Limiter, Result, hash_token, net_of, refuse, said, token};
use bytes::Bytes;
use data::{Feed, Streamer};
use film::{Camera, Turn};
use ingest::Piece;
use std::net::SocketAddr;
use std::os::unix::net::UnixStream as Pair;
use std::sync::{Arc, LazyLock, Mutex};
use std::time::Duration;
use tokio::io::AsyncWriteExt;
use tokio::net::UnixStream;
use tokio::sync::mpsc;
use tokio_util::sync::CancellationToken;

/// A connection of any kind.
pub trait Line: tokio::io::AsyncRead + tokio::io::AsyncWrite + Send + Unpin + 'static {}
impl<T: tokio::io::AsyncRead + tokio::io::AsyncWrite + Send + Unpin + 'static> Line for T {}

/// What DJs try, whichever way they come in.
pub static DJS: LazyLock<Limiter> = LazyLock::new(Limiter::default);

/// Bytes kept to begin again from the last complete picture.
const MOST: usize = 32 << 20;
/// Older than this, it is better to wait for the next one.
const RECENT: i64 = 4000;

impl App {
    /// The key with which a DJ comes in from a video program. The first time it makes one, and again on request.
    pub async fn feed_of(&self, s: &Streamer, renew: bool) -> Result<Feed> {
        let old = self.db.one::<Feed>("WHERE streamer_id = $1", &[&s.id]).await?;
        match old {
            Some(f) if !renew && !f.key.is_empty() => Ok(f),
            old => {
                let mut f = Feed { station_id: s.station_id, streamer_id: s.id, key: token(18), ..old.unwrap_or_default() };
                f.key_hash = hash_token(&f.key);
                self.db.save(&mut f).await?;
                Ok(f)
            }
        }
    }

    /// Lets a program in, if its key is good and nobody else is live. `leave` is how it is sent away.
    async fn open_feed(&self, how: &'static str, station: &str, key: &str, from: &str, leave: CancellationToken) -> Result<Incoming> {
        let from = net_of(from);
        if !DJS.allow(&from, 12, Duration::from_secs(60)) {
            refuse!("too_many_attempts_try_again");
        }
        let unknown = || said!("this_key_is_not_valid");
        let e = self.engines().into_iter().find(|e| e.st().short_name == station).filter(|_| !key.is_empty()).ok_or_else(unknown)?;
        let f = self.db.one::<Feed>("WHERE station_id = $1 AND key_hash = $2", &[&e.id, &hash_token(key)]).await?.ok_or_else(unknown)?;
        DJS.reset(&from);
        let s = self.db.get::<Streamer>(f.streamer_id).await?.ok_or_else(unknown)?;
        if !e.st().enable_streamers {
            refuse!("live_shows_are_turned_off");
        }
        if !s.is_active {
            refuse!("this_dj_account_is_turned_off");
        }
        if !e.running() {
            refuse!("the_station_is_off");
        }
        if let Some(l) = e.live().filter(|l| l.streamer != s.id) {
            refuse!("name_is_already_live", "name" = l.name.clone());
        }
        self.streamer_allowed(e.id, &s).await?;
        e.leave_live(s.id); // the connection dropped, and this one takes its place
        e.log(&format!("{how}: {} connected", dj_name(&s)));
        Ok(Incoming { e, s, how, leave, sound: None, film: Arc::new(Mutex::new(Reel { bare: f.bare, ..Default::default() })) })
    }

    /// Serves a program that uses RTMP.
    pub async fn rtmp(self: &Arc<Self>, c: Box<dyn Line>, peer: SocketAddr) {
        if let Err(e) = ingest::rtmp(c, peer, Door(self.clone())).await {
            tracing::debug!(err = %e, "RTMP");
        }
    }

    /// Takes in those who use SRT, at the port where the packets of WebRTC arrive too.
    pub(crate) fn open_srt(self: &Arc<Self>, r: &talk::rtc::Server) {
        let s = ingest::Srt::new(Door(self.clone()), r.sender());
        r.strangers(move |b, from| s.packet(b, from));
    }

    /// Takes in a program that uses WebRTC. It gives the answer, and how to send it away: that is over by itself when the program leaves.
    pub async fn whip(self: &Arc<Self>, station: &str, key: &str, offer: &str, host: &str, from: &str) -> Result<(String, CancellationToken)> {
        let Some(r) = self.rtc.get() else { refuse!("webrtc_is_not_available_on_this_server") };
        let leave = CancellationToken::new();
        let f = self.open_feed("WHIP", station, key, from, leave.clone()).await?;
        let (answer, line) = r.take(offer, &self.here(host).await, ingest::Program::new(f)).map_err(Error::Other)?;
        let gone = leave.clone();
        tokio::spawn(async move {
            gone.cancelled().await;
            line.leave();
        });
        Ok((answer, leave))
    }
}

#[derive(Clone)]
struct Door(Arc<App>);

impl ingest::Door for Door {
    type Feed = Incoming;

    async fn open(&self, how: &'static str, station: &str, key: &str, from: SocketAddr, leave: CancellationToken) -> Result<Incoming, String> {
        self.0.open_feed(how, station, key, &from.ip().to_string(), leave).await.map_err(|e| {
            let why = e.say("en");
            tracing::info!(how, station, reason = why, "video program refused");
            why
        })
    }
}

/// Puts on air what a video program sends.
struct Incoming {
    e: Arc<Engine>,
    s: Streamer,
    how: &'static str,
    leave: CancellationToken,
    /// The way to the station, once they are live.
    sound: Option<mpsc::Sender<Bytes>>,
    film: Arc<Mutex<Reel>>,
}

/// Pieces of sound that wait for the station, half a minute or more: while its process starts again, nothing is lost.
const WAITING: usize = 2048;

/// Takes the sound to the station.
async fn carry(mut from: mpsc::Receiver<Bytes>, mut to: UnixStream) {
    let mut l = vec![];
    while from.recv_many(&mut l, 64).await > 0 {
        if to.write_all(&l.concat()).await.is_err() {
            return;
        }
        l.clear();
    }
}

#[derive(Default)]
struct Reel {
    bare: bool,
    head: Bytes,
    /// From the last complete picture.
    group: Vec<Piece>,
    size: usize,
    cam: Option<Arc<Camera>>,
    /// A recording begins with the next complete picture.
    fresh: bool,
    over: bool,
}

impl Reel {
    /// Starts a recording from the last complete picture.
    fn begin(&mut self) {
        let (Some(c), Some(first)) = (&self.cam, self.group.first()) else { return };
        self.fresh = false;
        c.start(first.at as f64 / 1000.0);
        c.write(self.head.clone());
        self.group.iter().for_each(|p| c.write(p.data.clone()));
    }

    /// For who begins to watch now: at once when a complete picture passed a moment ago, otherwise from the next one.
    fn again(&mut self) {
        match (self.group.first(), self.group.last()) {
            (Some(a), Some(b)) if b.at - a.at < RECENT && !self.over => self.begin(),
            _ => self.fresh = true,
        }
    }
}

impl Incoming {
    /// Goes on air, as soon as it is known what the sound is.
    fn start(&mut self, kind: &str) -> std::io::Result<()> {
        let (ours, theirs) = Pair::pair()?;
        ours.set_nonblocking(true)?;
        let (to, from) = mpsc::channel(WAITING);
        tokio::spawn(carry(from, UnixStream::from_std(ours)?));
        self.sound = Some(to);
        let (e, s, leave) = (self.e.clone(), self.s.clone(), self.leave.clone());
        let show = Coming {
            kind: kind.into(),
            client: self.how.into(),
            after: String::new(),
            socket: theirs.into(),
            head: vec![],
            hello: vec![],
            held: 0.0,
            session: None,
            recorded_elsewhere: false,
        };
        tokio::spawn(async move {
            match e.go_live(&s, show).await {
                Ok(l) => l.ended().await,
                Err(why) => e.log(&format!("Live show refused for {:?}: {why}", s.username)),
            }
            leave.cancel();
        });
        Ok(())
    }
}

impl ingest::Feed for Incoming {
    fn head(&mut self, b: Bytes, sound: Option<&'static str>) {
        {
            let mut r = self.film.lock().unwrap();
            (r.head, r.fresh) = (b, true);
        }
        if let Some(kind) = sound
            && self.sound.is_none()
            && let Err(e) = self.start(kind)
        {
            tracing::error!(err = %e, "live show from a video program");
        }
    }

    async fn sound(&mut self, b: Bytes) {
        if let Some(s) = &self.sound {
            let _ = s.send(b).await;
        }
    }

    fn piece(&mut self, p: Piece) {
        if self.sound.is_none() {
            return; // a video without sound cannot be a radio show
        }
        let mut r = self.film.lock().unwrap();
        if p.picture && p.key {
            (r.size, r.group) = (p.data.len(), vec![p.clone()]);
            if r.cam.is_none() {
                let me = Arc::downgrade(&self.film);
                let c = self.e.new_camera(move || {
                    if let Some(r) = me.upgrade() {
                        r.lock().unwrap().again();
                    }
                });
                c.show(Turn { on: true, bare: r.bare, ..Default::default() });
                r.cam = Some(c.clone());
                let e = self.e.clone();
                tokio::spawn(async move { e.film(Some(c), None).await });
            }
            if r.fresh {
                return r.begin();
            }
        } else if r.group.is_empty() {
            return;
        } else {
            r.size += p.data.len();
            if r.size > MOST {
                (r.group, r.size) = Default::default();
            } else {
                r.group.push(p.clone());
            }
        }
        if let Some(c) = r.cam.as_ref().filter(|_| !r.fresh) {
            c.write(p.data);
        }
    }
}

impl Drop for Incoming {
    fn drop(&mut self) {
        let c = {
            let mut r = self.film.lock().unwrap();
            r.over = true;
            r.group.clear();
            r.cam.take()
        };
        if let Some(c) = c {
            let e = self.e.clone();
            let how = self.how;
            tokio::spawn(async move {
                e.film_ends(&c).await;
                let (sound, pictures, said) = c.report();
                tracing::info!(station = e.id, kind = how, sound, pictures, matched = c.lag().is_some(), delay = (c.delay() * 100.0).round() / 100.0, said, "camera");
            });
        }
        // The show ends when the station has played what it received: only who never went live has nothing to wait for.
        if self.sound.is_none() {
            self.leave.cancel();
        }
    }
}
