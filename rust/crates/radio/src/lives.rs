//! The live video of a station, as the radio sees it: who gets it, how good, with how many pictures a second, and when it starts and stops.

use crate::engine::Engine;
use crate::platforms::{
    AUTOMATIC, Platform, QUICKEST, SharedVideo, address, clean_frames, codec_of, explain_video, in_codec, light, platform, shared_videos, usual_quality,
};
use crate::transmission::Pictures;
use crate::viewers::telegram_chat;
use crate::{App, Check, Kept, films};
use base::flv::Codec;
use base::note;
use data::{Computer, LiveVideo, Station, Time};
use film::{Camera, Comment, Goal, Quality};
use std::collections::HashMap;
use std::path::PathBuf;
use std::sync::atomic::{AtomicI64, AtomicU64, Ordering};
use std::sync::{Arc, Mutex, OnceLock};
use std::time::{Duration, Instant};
use video::{Output, State, Status, To};
use wire::Tap;

/// The output people watch on the public page.
pub(crate) const PAGE: &str = "page";
/// The one of the calls.
const CALLS: &str = "calls";
/// The one of a show that is being kept.
pub(crate) const SHOW: &str = "show";

/// How long the lives stay in memory when nobody touches them.
pub(crate) const LIVES_KEPT: Duration = Duration::from_secs(30);
/// How long a live waits for a station that starts again.
const RESTART: Duration = Duration::from_secs(120);
/// Percent of the processor in use: over this, automatic stays at 30 pictures a second.
const ROOMY: f64 = 50.0;

/// What a station keeps about its video.
#[derive(Default)]
pub(crate) struct Screen {
    works: OnceLock<Arc<video::Engine>>,
    lives: Kept<Arc<Vec<LiveVideo>>>,
    computers: Kept<i64>,
    /// One change at a time.
    turn: tokio::sync::Mutex<()>,
    pub(crate) s: Mutex<Showing>,
    /// Devices that draw the video by themselves, and those among them that cannot show a camera.
    watchers: AtomicI64,
    wholes: AtomicI64,
    /// When the last one left, in milliseconds.
    watched_at: AtomicI64,
    /// The scenes asked for so far, and the last one that was shown.
    pub(crate) scenes: AtomicU64,
    pub(crate) shown: AtomicU64,
    pub(crate) pictures: crate::scene::Album,
}

#[derive(Default)]
pub(crate) struct Showing {
    pub camera: Option<Arc<Camera>>,
    /// How late the last camera was, and with how much sound in reserve.
    pub delay: f64,
    pub delay_held: f64,
    /// When the last camera went away.
    pub filmed: Option<Instant>,
    /// The page needs the video of this server too, for the devices that cannot show the camera.
    whole: bool,
    /// The last time that the station was on air.
    on: Option<Instant>,
    page_told: bool,
    pub show: Option<films::Filmed>,
    paces: Paces,
    /// The comment and the goal that were drawn last.
    drawn: (Option<Comment>, Option<Goal>),
}

/// The pictures a second that every output got. What automatic decides stays until the output is turned off, because a change interrupts
/// it. The exception is a processor that cannot keep up: there the interruption is worth it.
#[derive(Default)]
struct Paces {
    got: HashMap<String, u32>,
    /// Pictures, at the last look.
    lost: HashMap<Quality, i64>,
}

/// Somebody whose device draws the video of the public page. They are there until this is dropped.
pub struct Watching {
    e: Arc<Engine>,
    whole: bool,
}

impl Drop for Watching {
    fn drop(&mut self) {
        let s = &self.e.screen;
        s.watched_at.store(Time::now().millis(), Ordering::Relaxed);
        s.watchers.fetch_sub(1, Ordering::Relaxed);
        if self.whole {
            s.wholes.fetch_sub(1, Ordering::Relaxed);
        }
    }
}

/// What the outputs depend on.
struct Facts {
    st: Arc<Station>,
    lives: Arc<Vec<LiveVideo>>,
    calls: Option<(String, String)>,
}

impl Engine {
    /// What makes the videos, once somebody has needed it.
    pub fn video(&self) -> Option<Arc<video::Engine>> {
        self.screen.works.get().cloned()
    }

    /// The same, started if it is not there yet.
    pub fn video_works(self: &Arc<Self>) -> Arc<video::Engine> {
        let mut new = false;
        let v = self.screen.works.get_or_init(|| {
            new = true;
            let (me, rt) = (Arc::downgrade(self), tokio::runtime::Handle::current());
            let v = video::Engine::new(Box::new(move || {
                let me = me.upgrade().filter(|e| e.running())?;
                let _here = rt.enter();
                me.plug(Tap::Samples, 1.0)
            }));
            v.film(self.camera());
            Arc::new(v)
        });
        if new {
            self.refresh_video();
        }
        v.clone()
    }

    pub(crate) fn video_folder(&self) -> PathBuf {
        self.app.quick.at(&self.folder().join("video"))
    }

    /// Where the video of the calls is.
    pub fn calls_folder(&self) -> PathBuf {
        self.app.quick.at(&self.folder().join("calls"))
    }

    /// Finds a place for the pieces of a video: there are eighteen of them, of two seconds at most, and one is being made.
    fn room_for(&self, name: &str, q: &Quality) -> PathBuf {
        let kbps = (q.video + q.audio + 100) as u64;
        self.app.quick.take(&self.folder().join(name), kbps * 125 * 2 * 20 * 5 / 4)
    }

    // ------------------------------------------------------------ who gets it

    async fn all_lives(&self) -> Arc<Vec<LiveVideo>> {
        self.screen
            .lives
            .get(LIVES_KEPT, || async {
                let mut l: Vec<LiveVideo> = self.app.db.all("WHERE station_id = $1 ORDER BY id", &[&self.id]).await?;
                l.retain(|v| ![&v.key, &v.app_secret, &v.address].into_iter().any(|s| vault::locked(s))); // without its key it cannot start: the panel says so
                Ok(Arc::new(l))
            })
            .await
    }

    /// The live videos that are turned on.
    pub async fn lives(&self) -> Vec<LiveVideo> {
        self.all_lives().await.iter().filter(|v| v.is_enabled).cloned().collect()
    }

    /// The ones that a platform is receiving.
    pub(crate) async fn live_ones(&self) -> Vec<LiveVideo> {
        let now = self.video_states();
        if now.is_empty() {
            return vec![];
        }
        let mut l = self.lives().await;
        l.retain(|l| now.get(&l.id.to_string()).is_some_and(|s| s.status == Status::OnAir));
        l
    }

    /// The Telegram chats whose lives an account has to count.
    pub(crate) async fn telegram_lives(&self) -> Vec<String> {
        let mut out: Vec<String> = vec![];
        for l in self.lives().await.iter().filter(|l| l.platform == "telegram") {
            let c = telegram_chat(l);
            if !c.is_empty() && !out.contains(&c) {
                out.push(c);
            }
        }
        out
    }

    async fn facts(&self) -> Facts {
        let (away, st) = (self.app.may_leave().is_ok(), self.st());
        Facts { lives: if away && !st.limits.no_lives { self.all_lives().await } else { Arc::default() }, calls: if away { self.bots_video().await } else { None }, st }
    }

    /// The places that must get the video now.
    fn outputs(&self, s: &mut Showing, f: &Facts) -> Vec<Output> {
        let st = &f.st;
        let mut out = vec![];
        let on = || f.lives.iter().filter(|l| l.is_enabled && l.source.is_empty());
        let mut used = HashMap::new(); // what automatic decided, only for who is still there
        let mut pace = |id: &str, choice: &str| {
            let n = self.pace(&mut s.paces, id, choice);
            if choice == AUTOMATIC {
                used.insert(id.to_string(), n);
            }
            n
        };
        let mut shared: HashMap<i64, Quality> = HashMap::new();
        if st.video.one_video {
            for x in shared_videos(&f.lives).iter().filter(|x| on().any(|l| x.lives.contains(&l.id))) {
                let SharedVideo { encoded, quick, .. } = x;
                let q = match pace(&format!("shared-{}{}", x.shape, x.codec), x.frames) {
                    0 => *encoded,
                    n => Quality { frames: n, ..*quick },
                };
                shared.extend(x.lives.iter().map(|id| (*id, q)));
            }
        }
        for l in on() {
            let Some(p) = platform(&l.platform) else { continue };
            let id = l.id.to_string();
            let q = shared.get(&l.id).copied().unwrap_or_else(|| {
                let mut l = l.clone();
                usual_quality(&mut l);
                in_codec(p.send(&l.quality, &l.shape, pace(&id, &l.frames)), codec_of(&l))
            });
            out.push(Output { id, quality: q, to: To::Platform(address(p, l)), secret: l.key.clone() });
        }
        let to = |id: &str, quality, to| Output { id: id.into(), quality, to, secret: String::new() };
        if st.enable_public_page && (st.video.from_server() || s.whole && self.watched(st)) {
            let q = light(&st.video.page_quality, pace(PAGE, &st.video.page_frames));
            out.push(to(PAGE, q, To::Page(self.room_for("video", &q))));
        }
        if let Some(f) = s.show.as_ref().filter(|f| !f.full) {
            out.push(to(SHOW, f.quality, To::File(f.file.clone())));
        }
        if let Some((q, frames)) = &f.calls {
            let same = light(q, pace(CALLS, frames));
            let mine = Quality { even: true, ..same };
            // One encoder is enough for the page and the calls.
            out.iter_mut().filter(|o| o.quality == same).for_each(|o| o.quality = mine);
            out.push(to(CALLS, mine, To::Calls(self.room_for("calls", &mine))));
        }
        s.paces.got = used;
        out
    }

    /// The quality for a show that is kept: the best one that is already being made, or else what the station chose.
    pub(crate) async fn show_quality(&self) -> Quality {
        let f = self.facts().await;
        let mut s = self.screen.s.lock().unwrap();
        let out = self.outputs(&mut s, &f);
        let wide = out.iter().filter(|o| matches!(o.to, To::Platform(_)) && o.quality.codec == Codec::H264 && o.quality.size.w >= o.quality.size.h);
        wide.map(|o| o.quality).max_by_key(|q| q.video).unwrap_or_else(|| {
            let n = self.pace(&mut s.paces, SHOW, &f.st.video.show_frames);
            light(&f.st.video.show_quality, n)
        })
    }

    // ------------------------------------------------------------ when

    /// Applies a change to the lives, to the calls or to the settings of the video.
    pub async fn sync_video(self: &Arc<Self>) {
        self.screen.lives.forget();
        self.calls.forget();
        self.screen.computers.forget();
        self.tend_video().await;
        self.send_tv().await;
    }

    /// Starts and stops the video according to the settings and to the station. It runs every few seconds.
    pub(crate) async fn tend_video(self: &Arc<Self>) {
        let _turn = self.screen.turn.lock().await;
        let f = self.facts().await;
        let running = self.running();
        let watched = running && self.watched(&f.st);
        let want = {
            let mut s = self.screen.s.lock().unwrap();
            if s.camera.is_some() {
                s.whole |= self.screen.wholes.load(Ordering::Relaxed) > 0;
            } else if s.filmed.is_none_or(|t| t.elapsed() > Duration::from_secs(12)) {
                s.whole = false; // who watches from here is some seconds behind
            }
            if let Some(f) = s.show.as_mut().filter(|f| !f.full)
                && crate::machine::disk(&self.app.cfg.data).is_some_and(|(free, ..)| !f.fits(free))
            {
                f.full = true;
                tracing::warn!(station = self.id, "the video of the show ends here: the disk is almost full");
            }
            // A restart does not end the live.
            let want = if running || s.on.is_some_and(|t| t.elapsed() < RESTART) { self.outputs(&mut s, &f) } else { vec![] };
            if running {
                s.on = Some(Instant::now());
            }
            want
        };
        let cores = self.cores();
        if !want.is_empty() || watched {
            station::limits::within(cores.as_ref(), || self.video_works());
        }
        if let Some(v) = self.video() {
            let count = || async { Ok(self.app.db.count::<Computer>("WHERE station_id = $1 AND is_enabled", &[&self.id]).await?) };
            v.expect(self.screen.computers.get(LIVES_KEPT, count).await > 0);
            station::limits::within(cores.as_ref(), || v.set(&want, watched));
            self.keep_up(&v);
        }
        let here = f.st.video.on_device() && self.page_here();
        let told = std::mem::replace(&mut self.screen.s.lock().unwrap().page_told, here);
        if here != told {
            let me = self.clone();
            tokio::spawn(async move { me.publish().await });
        }
    }

    /// Ends the video. The lives stay on air with a card when OpenRegia is about to start again.
    pub(crate) async fn stop_video(&self, back: bool) {
        if let Some(v) = self.video() {
            let _ = tokio::task::spawn_blocking(move || if back { v.leave() } else { v.close() }).await;
            if !back {
                self.app.quick.free(&self.folder());
            }
        }
    }

    // ------------------------------------------------------------ pictures a second

    /// How many pictures a second an output gets, 0 for the usual ones.
    fn pace(&self, p: &mut Paces, id: &str, choice: &str) -> u32 {
        match clean_frames(choice) {
            "50" => 50,
            "60" => QUICKEST,
            AUTOMATIC => *p.got.entry(id.into()).or_insert_with(|| {
                let easy = self.helper().is_some() || self.app.room();
                if easy { QUICKEST } else { 0 }
            }),
            _ => 0,
        }
    }

    /// The pace of the calls.
    pub(crate) async fn calls_pace(&self) -> i64 {
        let Some((_, frames)) = self.bots_video().await else { return 0 };
        self.pace(&mut self.screen.s.lock().unwrap().paces, CALLS, &frames) as i64
    }

    /// Brings the automatic videos back to 30 when more than a second of pictures was lost since the last look.
    fn keep_up(&self, v: &video::Engine) {
        let lost: HashMap<Quality, i64> = v.encoders().into_iter().filter(|x| x.quality.frames > 0).map(|x| (x.quality, x.late)).collect();
        let mut s = self.screen.s.lock().unwrap();
        let slow = lost.iter().any(|(q, n)| s.paces.lost.get(q).is_some_and(|was| n - was > film::FPS));
        s.paces.lost = lost;
        if slow {
            s.paces.got.values_mut().for_each(|n| *n = 0);
        }
    }

    // ------------------------------------------------------------ the public page

    /// Counts somebody whose device draws the video of the public page. With `whole` it cannot show a camera, which few browsers cannot:
    /// while one is on, they watch the video of this server.
    pub async fn watch(self: &Arc<Self>, whole: bool) -> Watching {
        self.screen.watchers.fetch_add(1, Ordering::Relaxed);
        if whole {
            self.screen.wholes.fetch_add(1, Ordering::Relaxed);
        }
        let w = Watching { e: self.clone(), whole };
        self.sync_video().await;
        w
    }

    /// Whether to follow the sound for them. It goes on for a while after the last one leaves: they may come back.
    fn watched(&self, st: &Station) -> bool {
        let s = &self.screen;
        let left = Time::now().millis() - s.watched_at.load(Ordering::Relaxed);
        st.video.on_device() && st.enable_public_page && (s.watchers.load(Ordering::Relaxed) > 0 || left < 30_000)
    }

    /// Whether the video of the public page is ready on this server. When it is drawn by the devices, that happens only while a camera is
    /// on, for those that cannot show it.
    pub(crate) fn page_here(&self) -> bool {
        let c = &self.st().video;
        c.from_server() || c.on_device() && self.video_states().get(PAGE).is_some_and(|s| s.status == Status::OnAir)
    }

    /// Where the video of the public page is, for somebody who is watching it.
    pub fn page_video(&self) -> Option<PathBuf> {
        if !self.page_here() {
            return None;
        }
        self.screen.watched_at.store(Time::now().millis(), Ordering::Relaxed);
        Some(self.video_folder())
    }

    // ------------------------------------------------------------ how it goes

    /// How each output is doing. The key is the number of the live, or "page".
    pub fn video_states(&self) -> HashMap<String, State> {
        let mut all = self.video().map(|v| v.states()).unwrap_or_default();
        all.extend(self.tv_states());
        all
    }

    /// Pictures of the video skipped because the processor could not keep up.
    pub fn video_late(&self) -> i64 {
        self.video().map_or(0, |v| v.late())
    }

    /// Whether the pictures are being made on this server right now.
    pub fn encoding(&self) -> bool {
        self.video().is_some_and(|v| !v.encoders().is_empty())
    }

    /// Whether somebody receives the video, or can, so whether a camera is of any use.
    pub fn filming(&self) -> bool {
        let st = self.st();
        st.video.page && st.enable_public_page || self.encoding()
    }

    /// The lives of the station: number, platform, and whether the platform is receiving.
    pub(crate) async fn lives_on_air(&self) -> Vec<(i64, String, bool)> {
        let now = self.video_states();
        let on = |l: &LiveVideo| now.get(&l.id.to_string()).is_some_and(|s| s.status == Status::OnAir);
        self.lives().await.into_iter().map(|l| (l.id, l.platform.clone(), on(&l))).collect()
    }

    pub(crate) async fn air_video(&self) -> crate::Result<Pictures> {
        let st = self.st();
        let watchers = self.screen.watchers.load(Ordering::Relaxed);
        let mut out = Pictures { device: st.enable_public_page && st.video.on_device(), watchers, ..Default::default() };
        let (v, tv) = (self.video(), self.tv_flows());
        if v.is_none() && tv.is_empty() {
            return Ok(out);
        }
        let lives: Vec<LiveVideo> = self.app.db.all("WHERE station_id = $1 ORDER BY id", &[&self.id]).await?;
        let (mut flows, makers) = v.map(|v| (v.flows(), v.encoders())).unwrap_or_default();
        flows.extend(tv);
        let mut add = |id: &str, name: &str| {
            let Some(f) = flows.get(id) else { return };
            let q = &f.quality;
            out.outputs.push(crate::transmission::Shown {
                state: f.state.clone(),
                name: name.into(),
                page: id == PAGE,
                calls: id == CALLS,
                w: q.size.w,
                h: q.size.h,
                fps: if q.frames > 0 { q.frames } else { film::FPS as u32 },
                codec: q.codec.name(),
                picture: q.video,
                sound: q.audio,
                kbps: f.sent.kbps,
                peak: f.sent.peak,
                times: f.times,
                by: makers.iter().find(|x| x.quality == *q).map(|x| x.by.clone()).unwrap_or_default(),
            });
        };
        for l in &lives {
            add(&l.id.to_string(), &l.name);
        }
        add(PAGE, "");
        add(CALLS, "");
        out.late = makers.iter().map(|x| x.late).sum();
        Ok(out)
    }

    /// Knocks at the door of the platforms without going live: only a live tells whether a key is right.
    pub(crate) async fn check_platforms(&self) -> Vec<Check> {
        let sql = "WHERE station_id = $1 ORDER BY id";
        let lives: Vec<LiveVideo> = self.app.db.all(sql, &[&self.id]).await.unwrap_or_default();
        let now = self.video_states();
        let each = lives.iter().filter_map(|l| Some((l, platform(&l.platform)?, now.get(&l.id.to_string()))));
        let mut out: Vec<Check> = futures_util::future::join_all(each.map(|(l, p, s)| check_platform(l, p, s))).await.into_iter().flatten().collect();
        if self.video_late() > 250 {
            // Ten seconds of video.
            let (what, how) = (note("the_video_loses_pictures", &[]), note("lower_the_quality_of_the_video_or_get_a_bigger_server", &[]));
            out.push(Check::new("warning", what, how, "audio/video", "live_video"));
        }
        out
    }

    /// Draws the video again when something in it appears or goes away by itself.
    async fn fresh_card(&self) {
        let new = (self.comment().await, self.goal_bar(Time::now()).await);
        let changed = {
            let mut s = self.screen.s.lock().unwrap();
            let changed = s.drawn != new;
            s.drawn = new;
            changed
        };
        if changed {
            self.refresh_video();
        }
    }
}

async fn check_platform(l: &LiveVideo, p: &Platform, s: Option<&State>) -> Option<Check> {
    let bad = |id: &str, why: String| Some(Check::new("error", note(id, &[("name", &l.name)]), why, "audio/video", "live_video"));
    match s.map(|s| (s.status, &s.error)) {
        Some((Status::OnAir, _)) => return Some(Check::ok(note("name_is_on_air", &[("name", &l.name)]))),
        Some((Status::Failed, e)) => return bad("name_isnt_on_air", explain_video(e).map(|e| e.pack()).unwrap_or_default()),
        _ => {}
    }
    let u = url::Url::parse(crate::either(p.address, &l.address)).ok()?;
    let port = u.port().unwrap_or(if u.scheme() == "rtmps" { 443 } else { 1935 });
    if let Err(e) = crate::checkup::knock(u.host_str()?.trim_matches(['[', ']']), port, 6).await {
        return bad("name_doesnt_answer", e.pack());
    }
    let detail = if p.new_key { "this_platform_wants_a_new_key_every_time" } else { "the_key_is_tried_when_you_go_live" };
    Some(Check { detail: note(detail, &[]), ..Check::ok(note("name_answers", &[("name", &l.name)])) })
}

impl App {
    /// Every few seconds.
    pub(crate) async fn fresh_cards(&self) {
        for e in self.running().into_iter().filter(|e| e.video().is_some()) {
            e.fresh_card().await;
        }
    }

    /// Whether the processor can take on more work: how busy it was in the last minutes, or since the computer was turned on if the
    /// program has just started.
    pub(crate) fn room(&self) -> bool {
        crate::machine::cores() > 1 && self.vitals.busy(Duration::from_secs(180)) < ROOMY
    }
}
