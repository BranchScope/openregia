//! The live shows: who may go on air, what is on, and what is left of them.

use crate::engine::{Engine, OnAir};
use crate::leftover::{Kind, Leftover};
use crate::queue::by_id;
use crate::rescue::prefix;
use crate::text::safe_name;
use crate::{App, Noted, Result, check_password, hash_password, one_line, refuse, song_id};
use base::i18n;
use base64::prelude::{BASE64_STANDARD, Engine as _};
use data::{LiveSession, ScheduleItem, Streamer, Time};
use serde::{Deserialize, Serialize};
use sound::encode::Names;
use std::os::fd::{AsFd, OwnedFd};
use std::path::PathBuf;
use std::sync::atomic::{AtomicBool, AtomicI64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;
use tokio::time::sleep;
use wire::{Order, Show};

/// A track that was interrupted for longer than this does not come back: nobody remembers it.
const LONG: Duration = Duration::from_secs(600);
/// A recording smaller than this is a test of the connection.
const SMALLEST: u64 = 16 << 10;

/// A live show in progress. When the connection ends, the DJ counts as disconnected at once.
#[derive(Debug)]
pub struct Live {
    pub session: i64,
    pub streamer: i64,
    pub name: String,
    pub art_at: i64,
    pub client: String,
    pub started: Time,
    pub recording: bool,
    /// Seconds of reserve before it goes on air: see `line`.
    pub held: f64,
    pub bytes: AtomicI64,
    record: String,
    /// Their connection is kept here too, with what opens their sound: if the process of the station dies, the next one goes on with it.
    line: Mutex<Option<(OwnedFd, Show)>>,
    head: Mutex<Vec<u8>>,
    lost: AtomicBool,
    /// Something arrives, and nobody can hear it.
    pub deaf: AtomicBool,
    cut: AtomicBool,  // see `can_return`
    shut: AtomicBool, // somebody here closed it
    talk: Mutex<Talk>,
    over: tokio::sync::watch::Sender<bool>,
}

#[derive(Debug, Default)]
struct Talk {
    title: String,
    resume: bool, // the track that was on goes on at the end
    left: bool,   // too late for that: it has been thrown away
}

/// What the process of the station keeps for us, in case we start again.
#[derive(Default, Serialize, Deserialize)]
#[serde(default)]
struct Note {
    streamer: i64,
    name: String,
    art_at: i64,
    client: String,
    started: Time,
    recording: bool,
    held: f64,
    resume: bool,
}

#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct LiveView {
    pub session_id: i64,
    pub streamer_id: i64,
    pub name: String,
    pub client: String,
    pub title: String,
    pub started_at: Time,
    pub bytes: i64,
    pub kbps: i64,
    pub recording: bool,
}

/// How a show arrives.
pub struct Coming {
    /// Content type.
    pub kind: String,
    /// The program of the DJ.
    pub client: String,
    /// What follows: "resume", "next", or nothing to do as the station prefers.
    pub after: String,
    pub socket: OwnedFd,
    /// What the DJ has already sent.
    pub head: Vec<u8>,
    /// What to tell them once they are accepted.
    pub hello: Vec<u8>,
    pub held: f64,
    /// A show that was broken off and goes on as the same show.
    pub session: Option<LiveSession>,
    /// The recording is made by somebody else.
    pub recorded_elsewhere: bool,
}

impl Live {
    /// Whether the track that was interrupted goes on at the end.
    pub fn resumes(&self) -> bool {
        let t = self.talk.lock().unwrap();
        t.resume && !t.left
    }

    /// Whether the show was cut by the sound engine, not by a person: the studio connects again by itself.
    pub fn can_return(&self) -> bool {
        self.cut.load(Ordering::Relaxed)
    }

    /// Whether it ended because somebody here wanted so.
    pub fn closed_by_others(&self) -> bool {
        self.shut.load(Ordering::Relaxed)
    }

    /// Waits for the end.
    pub async fn ended(&self) {
        let _ = self.over.subscribe().wait_for(|o| *o).await;
    }

    pub fn view(&self) -> LiveView {
        let bytes = self.bytes.load(Ordering::Relaxed);
        let s = self.started.ago();
        LiveView {
            session_id: self.session,
            streamer_id: self.streamer,
            name: self.name.clone(),
            client: self.client.clone(),
            title: self.talk.lock().unwrap().title.clone(),
            started_at: self.started,
            bytes,
            kbps: if s > 1.0 { (bytes as f64 * 8.0 / 1000.0 / s) as i64 } else { 0 },
            recording: self.recording,
        }
    }
}

pub fn dj_name(s: &Streamer) -> &str {
    if s.display_name.is_empty() { &s.username } else { &s.display_name }
}

fn ending(kind: &str) -> &'static str {
    match kind {
        k if k.contains("webm") => "webm", // from a browser: see `mp3_of`
        k if k.contains("ogg") || k.contains("opus") => "ogg",
        k if k.contains("aac") => "aac",
        k if k.contains("flac") => "flac",
        k if k.contains("wav") => "wav",
        _ => "mp3",
    }
}

impl App {
    /// Checks who a DJ is, and explains why they cannot connect.
    pub async fn auth_streamer(&self, station: i64, user: &str, password: &str) -> Result<Streamer> {
        let s = self.known_streamer(station, user, password).await?;
        self.streamer_allowed(station, &s).await?;
        Ok(s)
    }

    /// Checks the password alone: whether they may go live right now is another matter.
    pub async fn known_streamer(&self, station: i64, user: &str, password: &str) -> Result<Streamer> {
        let (mut user, mut password) = (user.trim(), password.trim());
        // Many programs always send "source" as the user: then the password is "user:password".
        if let Some((u, p)) = password.split_once(':').filter(|_| user.is_empty() || user == "source") {
            (user, password) = (u, p);
        }
        if !self.engine(station).st().enable_streamers {
            refuse!("live_shows_are_turned_off");
        }
        let Some(mut s) = self.db.one::<Streamer>("WHERE station_id = $1 AND lower(username) = lower($2)", &[&station, &user]).await? else {
            hash_password(password).await; // the same time even if there is no such person
            refuse!("wrong_username_or_password");
        };
        if !check_password(&s.password_hash, password).await {
            refuse!("wrong_username_or_password");
        }
        if !s.is_active {
            refuse!("this_dj_account_is_turned_off");
        }
        s.schedule = self.db.all::<ScheduleItem>("WHERE streamer_id = $1 ORDER BY id", &[&s.id]).await?;
        Ok(s)
    }

    pub async fn streamer_allowed(&self, station: i64, s: &Streamer) -> Result<()> {
        let zone = self.engine(station).zone();
        if let Some(until) = s.blocked_until.filter(|t| *t > Time::now()) {
            refuse!("this_dj_account_is_blocked_until", "time" = i18n::clock(&until.at(&zone).strftime("%H:%M").to_string()));
        }
        if s.enforce_schedule && !self.on_shift(station, s, Time::now()).await? {
            refuse!("youre_outside_your_scheduled_times");
        }
        Ok(())
    }

    /// The DJs of some shows.
    pub(crate) async fn streamers(&self, ids: &[i64]) -> Result<std::collections::HashMap<i64, Streamer>> {
        Ok(by_id(self.db.all("WHERE id = ANY($1)", &[&ids]).await?, |s: &Streamer| s.id))
    }
}

impl Engine {
    pub fn live(&self) -> Option<Arc<Live>> {
        self.live.lock().unwrap().clone()
    }

    pub fn is_live(&self) -> bool {
        self.live.lock().unwrap().is_some()
    }

    /// Chooses what follows the show in progress: the track that it interrupted, or a new one. It tells what is going to happen, because a
    /// track that has been thrown away does not come back.
    pub async fn after_live(self: &Arc<Self>, l: &Arc<Live>, resume: bool) -> bool {
        let (leave, back) = {
            let mut t = l.talk.lock().unwrap();
            t.resume = resume;
            let leave = !resume && !t.left;
            t.left |= leave;
            (leave, !t.left)
        };
        if leave {
            self.deck.lock().await.paused = None;
            let (me, wait) = (self.clone(), base::time::seconds(3.0 - l.started.ago())); // not while it fades away
            tokio::spawn(async move {
                sleep(wait).await;
                me.order(&Order::Leave);
            });
        }
        back
    }

    pub(crate) fn close_live(&self, l: &Live) {
        l.shut.store(true, Ordering::Relaxed);
        self.order(&Order::LiveOver);
    }

    /// Closes the connection that a DJ has lost and is about to open again: it may look alive for a while.
    pub fn leave_live(&self, streamer: i64) {
        if self.live().is_some_and(|l| l.streamer == streamer) {
            self.order(&Order::LiveOver);
        }
    }

    /// Disconnects the DJ because the station stops.
    pub(crate) fn cut_live(&self) {
        if let Some(l) = self.live() {
            l.cut.store(true, Ordering::Relaxed);
            self.close_live(&l);
        }
    }

    /// Disconnects the DJ and, if asked, keeps them out for some seconds.
    pub async fn kick_live(&self, ban: i64) -> bool {
        let Some(l) = self.live() else { return false };
        if ban > 0 {
            let until = Time::now().plus(ban as f64);
            self.app.db.run("UPDATE streamers SET blocked_until = $2 WHERE id = $1", &[&l.streamer, &until]).await.noted("a DJ who was sent away");
        }
        self.close_live(&l);
        true
    }

    /// Puts a DJ on air. From here on their connection belongs to the process of the station.
    pub async fn go_live(self: &Arc<Self>, s: &Streamer, c: Coming) -> Result<Arc<Live>> {
        if !self.running() || self.parting.load(Ordering::Relaxed) {
            refuse!("the_station_is_off");
        }
        let st = self.st();
        let kind = if c.kind.is_empty() { "audio/mpeg".to_string() } else { c.kind };
        let started = c.session.as_ref().map_or(Time::now(), |s| s.started_at);
        let resume = crate::either(&c.after, &st.broadcast.after_live) != "next";
        let recording = st.broadcast.record_streams && self.app.fits(&st, 0).await;
        let mut l = Live {
            session: 0,
            streamer: s.id,
            name: dj_name(s).into(),
            art_at: s.art_at,
            client: c.client.clone(),
            started,
            recording,
            held: c.held,
            bytes: AtomicI64::new(0),
            line: Mutex::default(),
            head: Mutex::default(),
            lost: AtomicBool::new(false),
            deaf: AtomicBool::new(false),
            record: String::new(),
            cut: AtomicBool::new(false),
            shut: AtomicBool::new(false),
            talk: Mutex::new(Talk { title: String::new(), resume, left: !resume }),
            over: tokio::sync::watch::Sender::new(false),
        };
        // The show of before may be ending right now.
        let mut waited = 0;
        while let Some(other) = self.live() {
            waited += 1;
            if waited > 40 {
                refuse!("name_is_already_live", "name" = other.name);
            }
            sleep(Duration::from_millis(150)).await;
        }
        let new = c.session.is_none();
        let session = match c.session {
            Some(s) => {
                self.app.db.run("UPDATE live_sessions SET ended_at = NULL WHERE id = $1", &[&s.id]).await?;
                s
            }
            None => {
                let mut n = LiveSession { station_id: self.id, streamer_id: s.id, started_at: started, client: c.client, ..Default::default() };
                self.app.db.insert(&mut n).await?;
                n
            }
        };
        l.session = session.id;
        if recording && !c.recorded_elsewhere {
            let name = format!("{}-{}-{}.{}", prefix(Kind::Recording), session.id, crate::token(8), ending(&kind));
            l.record = self.app.path("tmp").join(name).to_string_lossy().into_owned();
        }
        let note = Note { streamer: l.streamer, name: l.name.clone(), art_at: l.art_at, client: l.client.clone(), started, recording, held: l.held, resume };
        let show =
            Show { id: session.id, kind, patience: st.broadcast.dj_timeout.max(5) as f64, record: l.record.clone(), again: None, note: serde_json::to_value(&note)? };
        *l.line.lock().unwrap() = Some((c.socket.as_fd().try_clone_to_owned()?, show.clone()));
        let l = Arc::new(l);
        let taken = {
            let mut now = self.live.lock().unwrap();
            let taken = now.is_some(); // two at the same moment: the first one wins
            if !taken {
                *now = Some(l.clone());
            }
            taken
        };
        let given = !taken && {
            self.order(&Order::Resume(resume));
            let said = c.hello.is_empty() || rustix::io::write(&c.socket, &c.hello).is_ok_and(|n| n == c.hello.len());
            said && self.process().is_some_and(|p| p.give(&Order::Live(show), c.head, c.socket))
        };
        if !given {
            if new {
                self.app.db.delete::<LiveSession>(session.id).await?;
            }
            if !taken {
                *self.live.lock().unwrap() = None;
            }
            refuse!("the_audio_engine_isnt_accepting_live");
        }
        self.log(&format!("Live: {} connected ({})", l.name, l.client));
        self.set_live_title(&l, "").await;
        self.watch_long(&l);
        if let Some(s) = self.app.phones.studio.get() {
            s.live(l.streamer);
        }
        let me = self.clone();
        let l2 = l.clone();
        tokio::spawn(async move {
            me.app.fire(me.id, "live_connect", None).await;
            if new {
                me.app.alert_live(me.id, l2.streamer).await;
            }
        });
        let me = self.clone();
        tokio::spawn(async move { me.film_show(session.id).await });
        Ok(l)
    }

    fn watch_long(self: &Arc<Self>, l: &Arc<Live>) {
        let (me, l) = (self.clone(), l.clone());
        tokio::spawn(async move {
            let left = LONG.saturating_sub(base::time::seconds(l.started.ago()));
            if tokio::time::timeout(left, l.ended()).await.is_err() {
                me.after_live(&l, false).await;
            }
        });
    }

    /// Finds again a show that was on when this process ended.
    pub(crate) async fn live_again(self: &Arc<Self>, s: Show) {
        let Ok(n) = serde_json::from_value::<Note>(s.note) else { return };
        let title = self.deck.lock().await.now.as_ref().map(|o| crate::song_text(&o.artist, &o.title)).unwrap_or_default();
        let l = Arc::new(Live {
            session: s.id,
            streamer: n.streamer,
            name: n.name,
            art_at: n.art_at,
            client: n.client,
            started: n.started,
            recording: n.recording,
            held: n.held,
            bytes: AtomicI64::new(0),
            line: Mutex::default(),
            head: Mutex::default(),
            lost: AtomicBool::new(false),
            deaf: AtomicBool::new(false),
            record: s.record,
            cut: AtomicBool::new(false),
            shut: AtomicBool::new(false),
            talk: Mutex::new(Talk { title, resume: n.resume, left: !n.resume }),
            over: tokio::sync::watch::Sender::new(false),
        });
        *self.live.lock().unwrap() = Some(l.clone());
        self.watch_long(&l);
        let me = self.clone();
        tokio::spawn(async move { me.film_show(l.session).await });
    }

    /// The process of the station died in the middle of a show. Whoever is live stays connected, and the next one goes on with their sound.
    pub(crate) async fn live_lost(self: &Arc<Self>) {
        let Some(l) = self.live() else { return };
        if l.shut.load(Ordering::Relaxed) || l.line.lock().unwrap().is_none() || !self.wanted() {
            return self.live_dropped(&l).await;
        }
        l.lost.store(true, Ordering::Relaxed);
        let me = self.clone();
        tokio::spawn(async move {
            sleep(Duration::from_secs(60)).await;
            if l.lost.load(Ordering::Relaxed) {
                me.live_dropped(&l).await;
            }
        });
    }

    async fn live_dropped(self: &Arc<Self>, l: &Live) {
        self.live_over(l.session, l.bytes.load(Ordering::Relaxed) as u64, "the sound engine stopped", !l.record.is_empty()).await;
    }

    /// The station is stopping before they are heard again.
    pub(crate) async fn forget_lost(self: &Arc<Self>) {
        if let Some(l) = self.live().filter(|l| l.lost.swap(false, Ordering::Relaxed)) {
            self.live_dropped(&l).await;
        }
    }

    /// The station is on again: who was live is heard again.
    pub(crate) fn live_found(&self, p: &crate::process::Process) {
        let Some(l) = self.live().filter(|l| l.lost.swap(false, Ordering::Relaxed)) else { return };
        let Some((socket, mut show)) = l.line.lock().unwrap().as_ref().and_then(|(s, w)| Some((s.try_clone().ok()?, w.clone()))) else { return };
        show.again = Some(l.bytes.load(Ordering::Relaxed) as u64);
        p.order(&Order::Resume(l.resumes()));
        let head = l.head.lock().unwrap().clone();
        if p.give(&Order::Live(show), head, socket) {
            self.log(&format!("Live: {} goes on after the sound engine stopped", l.name));
        }
    }

    pub(crate) fn live_head(&self, id: i64, head: &str) {
        if let Some(l) = self.live().filter(|l| l.session == id) {
            *l.head.lock().unwrap() = BASE64_STANDARD.decode(head).unwrap_or_default();
        }
    }

    pub(crate) fn live_deaf(&self, id: i64, deaf: bool) {
        if let Some(l) = self.live().filter(|l| l.session == id) {
            l.deaf.store(deaf, Ordering::Relaxed);
            if deaf {
                self.log(&format!("Live: nobody hears {}, what they send cannot be read", l.name));
            }
        }
    }

    pub(crate) fn live_bytes(&self, id: i64, bytes: u64) {
        if let Some(l) = self.live().filter(|l| l.session == id) {
            l.bytes.store(bytes as i64, Ordering::Relaxed);
        }
    }

    /// The connection of the DJ has ended.
    pub(crate) async fn live_over(self: &Arc<Self>, id: i64, bytes: u64, why: &str, recorded: bool) {
        let Some(l) = self.live().filter(|l| l.session == id) else { return };
        l.bytes.store(bytes as i64, Ordering::Relaxed);
        l.line.lock().unwrap().take();
        *self.live.lock().unwrap() = None;
        self.close_song().await;
        if l.resumes() {
            // In case the station does not say that the track is back.
            let me = self.clone();
            tokio::spawn(async move {
                sleep(Duration::from_secs(6)).await;
                me.go_on(0).await;
            });
        }
        self.app.db.run("UPDATE live_sessions SET ended_at = now() WHERE id = $1", &[&id]).await.noted("the end of a show");
        l.over.send_replace(true);
        self.log(&format!(
            "Live: {} {}",
            l.name,
            match why {
                "silent" => format!("sent no audio for {} s", self.st().broadcast.dj_timeout.max(5)),
                "sent" => "was disconnected".into(),
                w => w.to_string(),
            }
        ));
        self.app.bus.tell(self.id, "live", &(), false);
        self.publish().await;
        if !self.show_goes_on(id) {
            let me = self.clone();
            tokio::spawn(async move {
                if let Some(s) = me.app.db.get::<LiveSession>(id).await.noted("the show that has ended").flatten() {
                    me.keep_show(&s).await;
                }
            });
        }
        let me = self.clone();
        tokio::spawn(async move {
            me.app.fire(me.id, "live_disconnect", None).await;
            if recorded && !l.record.is_empty() {
                let _ = me.save_recording(id, l.streamer, PathBuf::from(&l.record)).await; // it has said why
            }
        });
    }

    /// Moves the recording of a show to where the station keeps them. If that cannot be, the file stays where it is.
    pub(crate) async fn save_recording(&self, id: i64, streamer: i64, tmp: PathBuf) -> Result<()> {
        self.app.leaving.filing(id, Kind::Recording);
        let done = self.try_save(id, streamer, &tmp).await;
        self.app.leaving.filed(id, Kind::Recording);
        match &done {
            Ok(()) => crate::rescue::remove(&tmp),
            Err(e) => {
                tracing::error!(station = self.id, err = %e, "recording not saved");
                self.log(&format!("Recording not saved: {e}"));
            }
        }
        done
    }

    async fn try_save(&self, id: i64, streamer: i64, tmp: &std::path::Path) -> Result<()> {
        if tokio::fs::metadata(tmp).await?.len() < SMALLEST {
            return Ok(()); // a test connection: not worth a recording
        }
        let db = &self.app.db;
        let (Some(s), Some(dj)) = (db.get::<LiveSession>(id).await?, db.get::<Streamer>(streamer).await?) else { return Ok(()) };
        let made = self.mp3_of(tmp).await.noted("a recording stays as the browser sent it").flatten();
        let tmp = made.as_ref().map_or(tmp, |p| &p.0);
        let ext = tmp.extension().unwrap_or_default().to_string_lossy();
        let to = format!("{}/{}.{ext}", safe_name(&dj.username), s.started_at.at(&self.zone()).strftime("%Y-%m-%d_%H-%M-%S"));
        self.app.keep(Leftover { station: self.id, session: id, kind: Kind::Recording, to }, tmp).await
    }

    /// What a browser sends can be played only by browsers: it becomes a common file.
    async fn mp3_of(&self, p: &std::path::Path) -> Result<Option<crate::transfer::Passing>> {
        if p.extension().is_none_or(|e| e != "webm") {
            return Ok(None);
        }
        let out = crate::transfer::Passing(self.app.path("tmp").join(format!("made-{}.mp3", crate::token(8))));
        files::convert(p, &out.0, "mp3", 320).await?;
        Ok(Some(out))
    }

    /// Writes down the track that a DJ announced. When the program sends no titles, the name of whoever is on air is shown instead of an
    /// empty field.
    pub async fn set_live_title(self: &Arc<Self>, l: &Arc<Live>, title: &str) {
        let title = one_line(title);
        {
            let mut t = l.talk.lock().unwrap();
            if !title.is_empty() && title == t.title {
                return;
            }
            t.title.clone_from(&title);
        }
        let mut o = OnAir { is_live: true, streamer_id: Some(l.streamer), ..Default::default() };
        if l.streamer == 0 {
            o.playlist.clone_from(&l.name); // the radio in the backpack: in the reports it is like another radio
        }
        (o.artist, o.title) = match title.split_once(" - ") {
            _ if title.is_empty() => (l.name.clone(), self.st().broadcast.live_message.clone()),
            Some((a, t)) => (a.trim().into(), t.trim().into()),
            None => (String::new(), title),
        };
        o.song_id = song_id(&o.artist, &o.title);
        let names = Names { title: o.title.clone(), artist: o.artist.clone(), album: String::new() };
        {
            let mut d = self.deck.lock().await;
            if let Some(n) = d.now.clone().filter(|n| !n.is_live) {
                (d.held, d.paused, d.paused_at) = (n.item, None, Time::now());
                if n.item != 0 && l.resumes() {
                    d.paused = Some(n);
                }
            }
            self.start_song(&mut d, o).await.noted("the title of a show");
        }
        self.order(&Order::LiveTitle(names));
        self.app.bus.tell(self.id, "live", &(), false);
        self.announce_song().await;
    }
}

/// How a program introduces itself.
pub fn client_name(agent: &str) -> String {
    if agent.is_empty() { base::note("unknown_program", &[]) } else { crate::clip(&one_line(agent), 80).into() }
}
