//! A sound is set by ear while some music plays, and only who sets it hears it: the music goes through the same pieces as the station, in an
//! engine of its own, twice at the same moment. One is how it sounds now, the other how it would.

use crate::engine::{ear_of, sound_of, tone_of};
use crate::handover::gain;
use crate::queue::cues;
use crate::{Engine, Error, Result, base_name, either, other, refuse, said};
use data::Media;
use serde::{Deserialize, Serialize};
pub use sound::ear::{HZ, SPLIT};
use sound::ear::{Tone, Toner};
use sound::level::Meter;
use sound::{Event, RATE, SILENCE, Track, to_16};
use std::collections::{HashMap, VecDeque};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::mpsc::{Receiver, Sender, channel};
use std::sync::{Arc, LazyLock, Mutex};
use std::time::{Duration, Instant};
use tokio::sync::mpsc;
use tokio::time::timeout;

/// A place to start from.
#[derive(Serialize)]
pub struct Start {
    pub id: &'static str,
    pub ear: data::Ear,
}

pub fn starts() -> [Start; 4] {
    let ear = |id, eq, squeeze, speed, louder| Start { id, ear: data::Ear { eq, squeeze, speed, louder, even: true } };
    [
        ear("clear", [-10.0, -3.0, -2.0, 1.0, 4.0, 1.5], [3.0, 6.0, 4.0], 6.0, 1.0),
        ear("warm", [1.0, 3.0, 1.5, -0.5, -2.0, -2.5], [4.0, 3.0, 4.0], 4.0, 0.0),
        ear("fm", [2.0, 1.5, -1.0, 0.0, 2.0, 2.5], [6.0, 6.0, 6.0], 6.0, 3.0),
        ear("soft", [0.0; 6], [3.0, 3.0, 3.0], 3.0, 0.0),
    ]
}

/// The name of the sound of the station, among those that can be set.
pub const STATION: &str = "station";

/// What somebody wants to hear.
#[derive(Clone, Debug, Default, Deserialize)]
#[serde(default)]
pub struct Trial {
    /// `STATION`, `wire::AUTO` or the number of an address.
    pub target: String,
    /// As in `Mount`.
    pub sound: String,
    pub ear: data::Ear,
    /// A track to begin with. 0: the one on air.
    pub media: i64,
}

/// What people see while they listen.
#[derive(Clone, Debug, Default, Serialize)]
pub struct TryState {
    /// LUFS, in the last three seconds.
    pub before: f64,
    pub after: f64,
    /// Samples of the second one at full scale.
    pub cut: i64,
    pub title: String,
    pub artist: String,
    pub media: i64,
}

enum Do {
    Sound(Tone),
    Play(Option<Box<(Track, Media)>>),
}

/// Somebody who listens. It is over when they let go of it.
pub struct Tryout {
    engine: Arc<Engine>,
    orders: Sender<Do>,
    /// Pieces of both sounds: for each sample the two sides of the first, then those of the second. None: it is over.
    pub sound: mpsc::Receiver<Vec<u8>>,
    state: Arc<Mutex<(TryState, Option<Error>)>>,
    stop: Arc<AtomicBool>,
}

/// At the same time, on a server.
const MOST: usize = 3;
const LONG: Duration = Duration::from_secs(30 * 60);
/// Samples that travel together: 80 ms.
const PIECE: usize = 3528;
/// Pieces that wait on the way, two seconds of them: what one hears must follow the hand that moves a slider. And how many can be lost in a row.
const WAIT: usize = 25;
const LOST: usize = 50;

/// By user: one each.
static ALL: LazyLock<tokio::sync::Mutex<HashMap<i64, Arc<AtomicBool>>>> = LazyLock::new(Default::default);

/// Says that it is over, even if the thread ends badly.
struct Over(Arc<AtomicBool>);

impl Drop for Over {
    fn drop(&mut self) {
        self.0.store(true, Ordering::Release);
    }
}

impl Engine {
    /// Begins.
    pub async fn try_sound(self: &Arc<Self>, user: i64, t: &Trial) -> Result<Tryout> {
        let (st, mounts) = (self.st(), self.mounts());
        let b = &st.broadcast;
        let before = match &*t.target {
            STATION => Tone::Station,
            wire::AUTO => tone_of(&b.hls_sound, &b.hls_ear, b),
            id => {
                let m = mounts.iter().find(|m| m.id.to_string() == id).ok_or_else(|| said!("item_not_found"))?;
                tone_of(&m.sound, &m.ear, b)
            }
        };
        let mut all = ALL.lock().await;
        all.retain(|_, over| Arc::strong_count(over) > 1);
        if let Some(old) = all.remove(&user) {
            old.store(true, Ordering::Release);
        } else if all.len() >= MOST {
            refuse!("too_many_people_are_trying_a_sound");
        }
        let stop = Arc::new(AtomicBool::new(false));
        all.insert(user, stop.clone());
        drop(all);
        let mut tracks = VecDeque::new();
        for m in self.try_tracks(t.media).await? {
            tracks.extend(self.try_track(m).await.ok());
        }
        if tracks.is_empty() {
            refuse!("there_is_no_track_to_try_a_sound_with");
        }
        let (orders, work) = channel();
        let (give, sound) = mpsc::channel(WAIT);
        let state = Arc::new(Mutex::default());
        let settings = sound::Settings { untouched: true, ..sound_of(b) };
        let play = Play { stop: stop.clone(), state: state.clone(), give, work, tracks, before: Toner::new(before), after: Toner::new(self.tone_tried(t)) };
        let (id, over) = (self.id, Over(stop.clone()));
        std::thread::Builder::new().name("try".into()).spawn(move || {
            let _over = over;
            station::limits::background(10); // the radio comes first
            if let Err(e) = play.run(settings) {
                tracing::warn!(station = id, err = %e, "trying a sound stopped by itself");
            }
        })?;
        Ok(Tryout { engine: self.clone(), orders, sound, state, stop })
    }

    fn tone_tried(&self, t: &Trial) -> Tone {
        match &*t.sound {
            "ear" => Tone::Ear(ear_of(&t.ear, &self.st().broadcast)),
            "plain" => Tone::Plain,
            _ => Tone::Station,
        }
    }

    /// Some tracks of the station: the one that somebody chose, or the one on air, and two more.
    async fn try_tracks(&self, chosen: i64) -> Result<Vec<Media>> {
        let (db, storage) = (&self.app.db, self.st().media_storage_id);
        let first = if chosen > 0 { Some(chosen) } else { self.on_air_now().await.filter(|o| !o.is_jingle).and_then(|o| o.media_id) };
        let mut out: Vec<Media> = db.one("WHERE storage_id = $1 AND id = $2", &[&storage, &first.unwrap_or_default()]).await?.into_iter().collect();
        let sql = "WHERE length > 30 AND id IN (SELECT pm.media_id FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id
            WHERE p.station_id = $1 AND p.is_enabled AND NOT p.is_jingle AND p.type = 'default') ORDER BY random() LIMIT 2";
        out.extend(db.all::<Media>(sql, &[&self.id]).await?);
        if out.is_empty() {
            out = db.all("WHERE storage_id = $1 AND length > 30 ORDER BY random() LIMIT 2", &[&storage]).await?;
        }
        Ok(out)
    }

    /// One of them as the station would play it. It begins where the music is in full swing.
    async fn try_track(&self, m: Media) -> Result<(Track, Media)> {
        let d = self.app.driver(m.storage_id).await?;
        let file = timeout(Duration::from_secs(20), d.local(&m.path)).await.map_err(other)??;
        let (st, name) = (self.st(), either(&m.title, base_name(&m.path)).to_string());
        let ((from, to), gain) = (cues(&m, &st.broadcast), gain(&m, &st.broadcast));
        let t = Track {
            id: m.id,
            file: file.to_string_lossy().into_owned(),
            title: name,
            artist: m.artist.clone(),
            from: from + (to - from) / 3.0,
            to,
            gain,
            ..Default::default()
        };
        Ok((t, m))
    }
}

impl Tryout {
    /// What one hears after.
    pub fn change(&self, t: &Trial) {
        let _ = self.orders.send(Do::Sound(self.engine.tone_tried(t)));
    }

    /// Goes to another track. 0: any.
    pub async fn play(&self, id: i64) -> Result<()> {
        let now = self.state().media;
        for m in self.engine.try_tracks(id).await? {
            if id == 0 && m.id == now {
                continue;
            }
            if let Ok(t) = self.engine.try_track(m).await {
                let _ = self.orders.send(Do::Play(Some(Box::new(t))));
                return Ok(());
            }
        }
        let _ = self.orders.send(Do::Play(None));
        Ok(())
    }

    pub fn state(&self) -> TryState {
        self.state.lock().unwrap().0.clone()
    }

    /// Why it ended.
    pub fn why(&self) -> Error {
        self.state.lock().unwrap().1.take().unwrap_or_else(|| said!("the_sound_stopped_try_again"))
    }
}

impl Drop for Tryout {
    fn drop(&mut self) {
        self.stop.store(true, Ordering::Release);
    }
}

struct Play {
    stop: Arc<AtomicBool>,
    state: Arc<Mutex<(TryState, Option<Error>)>>,
    give: mpsc::Sender<Vec<u8>>,
    work: Receiver<Do>,
    tracks: VecDeque<(Track, Media)>,
    before: Toner,
    after: Toner,
}

impl Play {
    /// Plays at the pace of the clock, around and around.
    fn run(mut self, settings: sound::Settings) -> Result<()> {
        let began = Instant::now();
        let mut e = sound::Engine::new(settings, true);
        let (mut meters, mut events) = ([Meter::default(), Meter::default()], vec![]);
        let (mut due, mut lost, mut failed) = (began, 0, 0);
        while !self.stop.load(Ordering::Acquire) && began.elapsed() < LONG {
            let mut out = Vec::with_capacity(PIECE * 8);
            while out.len() < PIECE * 8 {
                while let Ok(w) = self.work.try_recv() {
                    match w {
                        Do::Sound(t) => self.after.set(t),
                        Do::Play(t) => {
                            if let Some(t) = t {
                                self.tracks.retain(|x| x.0.id != t.0.id);
                                self.tracks.push_front(*t);
                            }
                            e.refresh();
                            e.skip();
                        }
                    }
                }
                let mut station = [SILENCE; PIECE / 8];
                e.render(&mut station, &mut events);
                for x in events.drain(..) {
                    match x {
                        Event::Want(n) => {
                            self.tracks.rotate_left(1); // the first one will be the last
                            e.load(n, self.tracks.back().map(|t| t.0.clone()));
                        }
                        Event::OnAir { id, .. } => {
                            failed = 0;
                            if let Some((t, _)) = self.tracks.iter().find(|t| Some(t.0.id) == id) {
                                let mut s = self.state.lock().unwrap();
                                (s.0.title, s.0.artist, s.0.media) = (t.title.clone(), t.artist.clone(), t.id);
                            }
                        }
                        Event::Failed { why, .. } => {
                            failed += 1;
                            if failed > 2 * self.tracks.len() {
                                return Err(other(why));
                            }
                        }
                        _ => {}
                    }
                }
                let raw = e.untouched().unwrap_or(&station);
                let (mut a, mut b) = (Vec::with_capacity(station.len()), Vec::with_capacity(station.len()));
                to_16(self.before.apply(&station, raw), &mut a);
                to_16(self.after.apply(&station, raw), &mut b);
                let mut read = [None, None];
                for ((m, pcm), r) in meters.iter_mut().zip([&a, &b]).zip(&mut read) {
                    m.add(pcm, |x| *r = Some(x));
                }
                let mut s = self.state.lock().unwrap();
                if let Some(r) = read[0] {
                    s.0.before = r.loudness;
                }
                if let Some(r) = read[1] {
                    (s.0.after, s.0.cut) = (r.loudness, r.full);
                }
                drop(s);
                out.extend(a.iter().zip(&b).flat_map(|(a, b)| [a[0], a[1], b[0], b[1]]).flat_map(i16::to_le_bytes));
            }
            match self.give.try_send(out) {
                Ok(()) => lost = 0,
                Err(mpsc::error::TrySendError::Closed(_)) => return Ok(()),
                Err(mpsc::error::TrySendError::Full(_)) => {
                    lost += 1;
                    if lost > LOST {
                        self.state.lock().unwrap().1 = Some(said!("your_connection_is_too_slow_to_hear_a_sound"));
                        return Ok(());
                    }
                }
            }
            due = (due + Duration::from_secs_f64(PIECE as f64 / RATE as f64)).max(Instant::now() - Duration::from_secs(1));
            std::thread::sleep(due.saturating_duration_since(Instant::now()));
        }
        Ok(())
    }
}
