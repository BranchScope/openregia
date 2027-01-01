//! How many people can the server take? Another copy of this program pretends to be a hundred listeners, then a thousand: they come in from
//! where the real ones do, and get the same sound at the same pace. Here we watch what it costs, and stop well before it can be heard. What
//! one of them costs tells how many would fit; the line towards the internet is not used, so it is worked out.
//!
//! Nobody else can pass for one of them: they carry a word that changes every time, and is only in the memory of the two programs.

use crate::apart::{Place, run};
use crate::audience::{Goal, HEADER, News, Orders, ask, dial, head, resident};
use crate::engine::Engine;
use crate::machine::{cores, memory, network, proc};
use crate::vitals::seconds_of;
use crate::{App, Error, Result, hash_token, other, refuse, said, same, token};
use data::Time;
use http::HeaderMap;
use serde::{Deserialize, Serialize};
use std::collections::VecDeque;
use std::sync::atomic::{AtomicU64, Ordering::Relaxed};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};
use tokio::io::{AsyncWriteExt, BufReader, DuplexStream, duplex};
use tokio::time::{sleep, timeout};
use wire::{Question, State};

const ROW: &str = "crowd";
const MOST: Duration = Duration::from_secs(300);
/// For each way to listen: twelve seconds each.
const TRIES: usize = 8;
/// Of the processor: beyond that, something begins to wait.
const FULL: f64 = 0.8;
/// Here the climb ends.
const STOP: f64 = 0.75;
/// And here it ends at once.
const ALARM: f64 = 0.88;
/// Times as many as were there: further than that, it would be guessing.
const FAR: i64 = 10;
/// Of the line towards the internet.
const LINE: f64 = 0.9;
/// What the network adds to the sound, to carry it.
const EXTRA: f64 = 1.06;

// What a listener takes, for when the server is too busy with something else to tell. The system carries the sound through the network on
// nobody's account. nginx works as much as this program does, and puts aside something for each connection: more when it is encrypted.
const SYSTEM: f64 = 1.4;
const NGINX: f64 = 2.0;
const BYTES: f64 = (32 << 10) as f64;
const BYTES_NGINX: f64 = (40 << 10) as f64;
const BYTES_SECURE: f64 = (100 << 10) as f64;

/// The heights it stops at, to measure. The automatic quality asks for more work: fewer are enough.
fn steps(way: &str) -> Vec<i64> {
    if way == "auto" { vec![100, 250, 500, 1000, 2000] } else { vec![100, 250, 500, 1000, 2000, 4000] }
}

#[derive(Default)]
pub(crate) struct Pretenders {
    writing: tokio::sync::Mutex<()>, // what is in the database
    key: Mutex<String>,              // empty: nobody is pretending
    seen: AtomicU64,
    work: Mutex<Option<CrowdWork>>,
}

/// How far it has gone.
#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct CrowdWork {
    /// looking, direct, auto, stopped
    pub step: String,
    pub people: i64,
    pub target: i64,
    /// Percent of the machine.
    pub cpu: i64,
    pub error: String,
}

/// What was measured.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct CrowdRun {
    pub at: Time,
    pub seconds: i64,
    pub station: String,
    /// nginx, carrier, here: where they came in.
    pub through: String,
    pub secure: bool,
    pub cores: i64,
    pub memory: u64,
    /// Memory, before they came.
    pub free: u64,
    /// People who were listening for real.
    pub there: i64,
    /// kbit/s that leave for something else.
    pub used: f64,
    /// Connections that can stay open together.
    pub places: i64,
    /// One connection that never ends.
    pub direct: Option<CrowdWay>,
    /// The automatic quality, in pieces. None: it is off.
    pub auto: Option<CrowdWay>,
    /// Of the station.
    pub qualities: Vec<CrowdQuality>,
}

#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct CrowdQuality {
    pub name: String,
    pub kbps: f64,
    pub auto: bool,
}

/// One of the two ways to listen.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct CrowdWay {
    /// That each of them got.
    pub kbps: f64,
    /// How many were there together, with the sound in order.
    pub top: i64,
    /// Why it did not climb further: cpu, memory, sound, places. Empty: it got to the end.
    pub stop: String,
    /// Cores at work, without them.
    pub idle: f64,
    /// Cores that each of them takes, memory, and what we read from the disk for each of them, in bytes a second.
    pub cpu: f64,
    pub bytes: f64,
    pub disk: f64,
    /// Milliseconds before the first sound, for nineteen out of twenty.
    pub first: i64,
    /// The server had other things to do: the processor is worked out from what this program took.
    pub doubt: bool,
    pub steps: Vec<CrowdStep>,
}

#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct CrowdStep {
    pub people: i64,
    /// Cores at work in the machine, without who pretends and the jobs that give way to everything else.
    pub cpu: f64,
    /// The ones of this program.
    pub ours: f64,
    /// The ones of who pretends.
    pub own: f64,
    /// Bytes a second.
    pub disk: f64,
    pub late: i64,
}

/// How many people fit, at one quality.
#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct CrowdVerdict {
    #[serde(flatten)]
    pub quality: CrowdQuality,
    pub people: i64,
    /// What gives in first: cpu, network, memory, places, sound. tried: nothing, as far as we can tell.
    pub limit: &'static str,
    pub cpu: i64,
    pub memory: i64,
    /// 0: nobody has written how fast the line is.
    pub network: i64,
    pub places: i64,
}

/// What is kept: the last time, and the speed of the line, in Mbit/s.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct CrowdState {
    pub line: i64,
    pub run: Option<CrowdRun>,
}

impl CrowdState {
    /// Works out how many people fit at each quality. It is an estimate: beyond the top that was reached, it takes for granted that one more
    /// listener costs as much as the ones before.
    pub fn verdicts(&self) -> Vec<CrowdVerdict> {
        let Some(r) = &self.run else { return vec![] };
        let each = |q: &CrowdQuality| {
            let w = if q.auto { &r.auto } else { &r.direct };
            let w = w.as_ref().filter(|w| w.top > 0 && q.kbps > 0.0)?;
            let mut v = CrowdVerdict { quality: q.clone(), places: r.places, ..Default::default() };
            v.cpu = r.there + ((FULL * r.cores as f64 - w.idle).max(0.0) / w.cpu) as i64;
            v.memory = r.there + ((r.free as f64 - memory_left(r.memory) as f64).max(0.0) / w.bytes) as i64;
            let mut all = vec![(v.cpu, "cpu"), (v.memory, "memory"), (v.places, "places")];
            if self.line > 0 {
                v.network = ((self.line as f64 * 1000.0 * LINE - r.used).max(0.0) / (q.kbps * EXTRA)) as i64;
                all.push((v.network, "network"));
            }
            if w.stop == "sound" {
                all.push((w.top, "sound"));
            }
            all.push((w.top * FAR, "tried"));
            (v.people, v.limit) = all.into_iter().min_by_key(|x| x.0)?; // the first of them, when they are the same
            Some(v)
        };
        r.qualities.iter().filter_map(each).collect()
    }
}

/// What has to stay free for the rest.
fn memory_left(total: u64) -> u64 {
    (total / 10).max(300 << 20)
}

impl App {
    pub async fn crowd_state(&self) -> Result<CrowdState> {
        Ok(self.db.setting(ROW).await?.unwrap_or_default())
    }

    async fn change_crowd(&self, change: impl FnOnce(&mut CrowdState)) -> Result<()> {
        let _one = self.pretenders.writing.lock().await;
        let mut s = self.crowd_state().await?;
        change(&mut s);
        Ok(self.db.put_setting(ROW, &s).await?)
    }

    /// Writes how fast the server sends to the internet, in Mbit/s. 0: nobody knows.
    pub async fn set_line(&self, mbit: i64) -> Result<()> {
        self.change_crowd(|s| s.line = mbit).await
    }

    pub fn crowd_work(&self) -> Option<CrowdWork> {
        self.pretenders.work.lock().unwrap().clone()
    }

    fn crowding(&self, w: Option<CrowdWork>) {
        *self.pretenders.work.lock().unwrap() = w;
    }

    /// Whether who asks is one of the made-up listeners.
    pub fn pretends(&self, h: &HeaderMap) -> bool {
        let Some(said) = h.get(HEADER).and_then(|v| v.to_str().ok()) else { return false };
        let key = self.pretenders.key.lock().unwrap();
        let it = !key.is_empty() && same(said, &key);
        if it {
            self.pretenders.seen.fetch_add(1, Relaxed);
        }
        it
    }

    /// Begins to climb. See `crowd_work` for how it goes.
    pub fn start_crowd(&self, station: i64) -> Result<()> {
        let e = self.engine(station);
        if e.st().id == 0 || !e.running() || e.mounts().is_empty() {
            refuse!("the_station_isnt_broadcasting");
        }
        let place = self.work_apart("crowd", MOST)?;
        self.crowding(Some(CrowdWork { step: "looking".into(), ..Default::default() }));
        let me = self.arc();
        tokio::spawn(async move {
            *me.pretenders.key.lock().unwrap() = hash_token(&token(24));
            let mut r = me.run_crowd(&place, &e).await;
            me.pretenders.key.lock().unwrap().clear();
            if let Some(why) = place.halt.now() {
                r = Err(why.error());
            }
            let r = match r {
                Ok(r) => me.change_crowd(|s| s.run = Some(r)).await,
                Err(e) => Err(e),
            };
            drop(place);
            me.crowding(r.err().map(|e| {
                tracing::info!(why = %e, "the trial with pretend listeners was stopped");
                CrowdWork { step: "stopped".into(), error: e.pack(), ..Default::default() }
            }));
        });
        Ok(())
    }

    async fn run_crowd(&self, place: &Place, e: &Arc<Engine>) -> Result<CrowdRun> {
        let (began, at) = (Instant::now(), Time::now());
        let (st, mounts) = (e.st(), e.mounts());
        let mut o = Orders { key: self.pretenders.key.lock().unwrap().clone(), host: self.settings().https_domain.clone(), ..Default::default() };
        o.direct = format!("/listen/{}/{}", st.short_name, mounts[0].name);
        let there = self.engines().iter().map(|e| self.hub.count(e.id).total).sum();
        let mut r = CrowdRun { at, station: st.name.clone(), cores: cores(), places: 1 << 30, there, ..Default::default() };
        self.crowd_door(&mut o, &mut r).await?;
        let weigh = |m: &data::Mount| match m.bitrate {
            n if n > 0 && m.format != "flac" => n as f64,
            // Nobody chose it: it is measured.
            _ => self.hub.mount(st.id, &m.name).map(|s| s.made.kbps as f64).filter(|k| *k > 0.0).unwrap_or(900.0),
        };
        r.qualities = mounts.iter().map(|m| CrowdQuality { name: m.name.clone(), kbps: weigh(m), auto: false }).collect();
        if st.enable_hls {
            o.auto = format!("/hls/{}/", st.short_name);
        }
        let own = e.process().and_then(|p| p.number());
        for id in [Some(std::process::id()), own].into_iter().flatten() {
            if let Some(n) = open_files(id).filter(|n| *n < 1 << 30) {
                r.places = r.places.min(n * 9 / 10);
            }
        }
        if r.through == "nginx" {
            r.places = r.places.min(28000); // it opens a connection towards us for each person, from one address: the system has these many ports
        }
        let (goals, hears) = duplex(8 << 10);
        let news = Arc::new(Mutex::new(News::default()));
        let over = run(&place.halt, "crowd", hears, |b| {
            if let Ok(n) = serde_json::from_slice(b) {
                *news.lock().unwrap() = n;
            }
        });
        let c = Climber {
            app: self,
            run: r,
            goals,
            news: news.clone(),
            own: [Some(std::process::id()), own].into_iter().flatten().collect(),
            holes: 0,
            late: 0,
            idle: Default::default(),
            rest: Default::default(),
            seen: VecDeque::new(),
        };
        tokio::select! {
            r = c.whole(&o) => r.map(|r| CrowdRun { seconds: began.elapsed().as_secs() as i64, ..r }),
            e = over => Err(said!("the_pretend_listeners_stopped_error", "error" = e.err().map_or("?".into(), |e| e.pack()))),
        }
    }

    /// Finds where the real listeners come in: our nginx, the carrier, or right here.
    async fn crowd_door(&self, o: &mut Orders, r: &mut CrowdRun) -> Result<()> {
        let c = &self.cfg;
        let here = |a: &str| format!("127.0.0.1:{}", crate::Config::port(a));
        let mut doors = vec![];
        if !c.proxy.is_empty() {
            doors.extend([("nginx", format!("{}:8443", c.proxy), true), ("nginx", format!("{}:8080", c.proxy), false)]);
        }
        doors.extend([("carrier", "carrier:8080".into(), false), ("here", here(&c.https), true), ("here", here(&c.http), false)]);
        if !c.crowd.is_empty() {
            doors = vec![("carrier", c.crowd.clone(), false)];
        }
        for (name, address, secure) in doors {
            if secure && o.host.is_empty() {
                continue;
            }
            let try_it = Orders { host: if o.host.is_empty() { address.clone() } else { o.host.clone() }, address, secure, ..o.clone() };
            let seen = self.pretenders.seen.load(Relaxed);
            let knock = async {
                let mut l = dial(&try_it).await?;
                ask(&mut l, &try_it, "HEAD", &o.direct).await?;
                head(&mut BufReader::new(l)).await
            };
            // It has to be really us, behind that name.
            if timeout(Duration::from_secs(4), knock).await.is_ok_and(|r| r.is_ok()) && self.pretenders.seen.load(Relaxed) > seen {
                (r.through, r.secure) = (name.into(), secure);
                *o = try_it;
                return Ok(());
            }
        }
        refuse!("the_station_isnt_broadcasting")
    }

    /// How many bytes left this machine, without the ones of who is listening: they are people too.
    fn sent_now(&self) -> f64 {
        let mut n = network(&proc("net/dev")).1 as f64; // what the programs in here say to each other does not leave
        for e in self.engines() {
            n -= e.mounts().iter().filter_map(|m| self.hub.mount(e.id, &m.name)).map(|m| m.sent.total as f64).sum::<f64>();
            n -= self.hub.hls_out(e.id).total as f64;
        }
        n
    }
}

/// How many files a program may have open.
fn open_files(id: u32) -> Option<i64> {
    let s = std::fs::read_to_string(format!("/proc/{id}/limits")).ok()?;
    s.lines().find_map(|l| l.strip_prefix("Max open files")?.split_whitespace().next()?.parse().ok())
}

// ---------------------------------------------------------------- the one who watches

/// How the machine is doing at one moment.
#[derive(Clone, Debug)]
struct Glance {
    at: Instant,
    busy: f64,
    kind: f64, // without the jobs that give way
    total: f64,
    own: f64, // this program
    free: u64,
    taken: u64, // memory: of the machine, and of this program
    disk: f64,
    news: News,
}

impl Default for Glance {
    fn default() -> Self {
        Glance { at: Instant::now(), busy: 0.0, kind: 0.0, total: 0.0, own: 0.0, free: 0, taken: 0, disk: 0.0, news: News::default() }
    }
}

impl Glance {
    /// What happened between two moments.
    fn step(&self, since: &Glance, cores: i64) -> CrowdStep {
        let took = self.at.duration_since(since.at).as_secs_f64().max(1e-3);
        let mut system = 0.0; // of who pretends, who gives way too: the rest of their time is not in "kind"
        let mut s = CrowdStep { people: self.news.here, ours: (self.own - since.own) / took, disk: (self.disk - since.disk) / took, ..Default::default() };
        if self.news.way == since.news.way && self.news.at > since.news.at {
            let took = self.news.at - since.news.at;
            s.own = (self.news.cpu - since.news.cpu) / took;
            s.late = self.news.late - since.news.late;
            system = (self.news.system - since.news.system) / took;
        }
        if self.total > since.total {
            s.cpu = ((self.kind - since.kind) / (self.total - since.total) * cores as f64 - system).max(0.0);
        }
        s
    }
}

/// How a climb ends.
enum End {
    /// What was measured is good.
    Enough(&'static str),
    /// The whole trial is over.
    Bad(Error),
}

impl From<Error> for End {
    fn from(e: Error) -> End {
        End::Bad(e)
    }
}

struct Climber<'a> {
    app: &'a App,
    run: CrowdRun,
    goals: DuplexStream,
    news: Arc<Mutex<News>>,
    own: Vec<u32>, // our programs that the sound goes through
    holes: i64,
    late: i64,
    idle: CrowdStep, // the last moment without anybody
    rest: Glance,
    seen: VecDeque<Glance>, // the last seconds
}

impl Climber<'_> {
    async fn whole(mut self, o: &Orders) -> Result<CrowdRun> {
        self.tell(o).await?;
        (self.holes, self.late) = self.trouble().await;
        self.run.memory = memory().get("MemTotal").copied().unwrap_or(0);
        let (before, sent) = (self.look(), self.app.sent_now());
        match self.wait(4).await {
            Ok(()) => {}
            Err(End::Enough(_)) => refuse!("the_server_is_too_busy_to_try"),
            Err(End::Bad(e)) => return Err(e),
        }
        self.rest = self.look();
        self.idle = self.rest.step(&before, self.run.cores);
        self.run.free = self.rest.free;
        self.run.used = ((self.app.sent_now() - sent) / before.at.elapsed().as_secs_f64() * 8.0 / 1000.0).max(0.0);
        let direct = self.climb("direct").await?;
        if !o.auto.is_empty() {
            let w = self.climb("auto").await?;
            if w.top > 0 {
                self.run.qualities.push(CrowdQuality { name: String::new(), kbps: w.kbps, auto: true });
            }
            self.run.auto = Some(w);
        }
        if direct.top == 0 {
            refuse!("the_server_is_too_busy_to_try");
        }
        self.run.direct = Some(direct);
        Ok(self.run)
    }

    async fn tell(&mut self, v: &impl Serialize) -> Result<()> {
        let mut b = serde_json::to_vec(v)?;
        b.push(b'\n');
        self.goals.write_all(&b).await.map_err(other)
    }

    fn said(&self) -> News {
        self.news.lock().unwrap().clone()
    }

    /// What the real listeners would have heard.
    async fn trouble(&self) -> (i64, i64) {
        let (mut holes, mut late) = (0, 0);
        for e in self.app.running() {
            if let Some((s, _)) = e.ask::<State>(&Question::Status).await {
                holes += s.holes + s.dropped;
            }
            late += e.video_late();
        }
        (holes, late)
    }

    fn look(&self) -> Glance {
        let stat = proc("stat");
        let n: Vec<f64> = stat.lines().next().unwrap_or_default().split_whitespace().filter_map(|w| w.parse().ok()).take(8).collect();
        let of = |i: usize| n.get(i).copied().unwrap_or(0.0); // user nice system idle iowait irq softirq steal
        let kind = of(0) + of(2) + of(5) + of(6) + of(7);
        let read = |id: &u32| proc(&format!("{id}/io")).lines().find_map(|l| l.strip_prefix("read_bytes: ")?.parse::<f64>().ok()).unwrap_or(0.0);
        Glance {
            at: Instant::now(),
            busy: kind + of(1),
            kind,
            total: n.iter().sum(),
            own: self.own.iter().map(|id| seconds_of(*id)).sum(),
            free: memory().get("MemAvailable").copied().unwrap_or(0),
            taken: self.own.iter().map(|id| resident(*id)).sum(),
            disk: self.own.iter().map(read).sum(),
            news: self.said(),
        }
    }

    /// Lets some time go by, with an eye on everything that must not happen.
    async fn wait(&mut self, seconds: u64) -> std::result::Result<(), End> {
        let end = Instant::now() + Duration::from_secs(seconds);
        while Instant::now() < end {
            self.beat().await?;
        }
        Ok(())
    }

    async fn beat(&mut self) -> std::result::Result<(), End> {
        sleep(Duration::from_millis(250)).await;
        let g = self.look();
        self.seen.push_back(g.clone());
        while self.seen.len() > 12 {
            self.seen.pop_front(); // three seconds
        }
        let s = &self.seen[0];
        let busy = if g.total > s.total { (g.busy - s.busy) / (g.total - s.total) } else { 0.0 };
        if let Some(w) = self.app.crowd_work().filter(|w| w.step != "looking") {
            self.app.crowding(Some(CrowdWork { people: g.news.here, cpu: (busy * 100.0).round() as i64, ..w }));
        }
        let (holes, late) = self.trouble().await;
        Err(End::Enough(match () {
            _ if holes > self.holes || late > self.late + 15 => "sound", // half a second of video
            _ if self.seen.len() == 12 && busy > ALARM => "cpu",
            _ if g.free < memory_left(self.run.memory) => "memory",
            _ => return Ok(()),
        }))
    }

    fn sums(&self) -> Sums<'_> {
        Sums { run: &self.run, idle: &self.idle, rest: &self.rest }
    }

    /// Goes up a step at a time, and measures each of them.
    async fn climb(&mut self, way: &str) -> Result<CrowdWay> {
        let (mut w, mut last) = (CrowdWay::default(), Glance::default());
        match self.up(way, &mut w, &mut last).await {
            Ok(()) => {}
            Err(End::Enough(why)) => w.stop = why.into(),
            Err(End::Bad(e)) => return Err(e),
        }
        self.tell(&Goal { way: way.into(), to: 0 }).await?;
        self.app.crowding(Some(CrowdWork { step: way.into(), ..Default::default() }));
        // They leave, and everything settles: then a look at how the server is without them.
        for _ in 0..2 {
            let from = self.look();
            (self.holes, self.late) = self.trouble().await;
            if let Err(End::Bad(e)) = self.wait(4).await {
                return Err(e);
            }
            let rest = self.look();
            if from.news.here == 0 && rest.news.here == 0 {
                let idle = rest.step(&from, self.run.cores);
                self.sums().sum(&mut w, &last, &rest, &idle);
                (self.rest, self.idle) = (rest, idle);
                return Ok(w);
            }
        }
        self.sums().sum(&mut w, &last, &self.rest, &self.idle);
        Ok(w)
    }

    async fn up(&mut self, way: &str, w: &mut CrowdWay, last: &mut Glance) -> std::result::Result<(), End> {
        let mut steps = VecDeque::from(steps(way));
        while let Some(n) = steps.pop_front() {
            self.app.crowding(Some(CrowdWork { step: way.into(), target: n, people: self.said().here, ..Default::default() }));
            self.tell(&Goal { way: way.into(), to: n }).await?;
            let began = Instant::now();
            loop {
                self.beat().await?;
                let x = self.said();
                if x.way == way && x.here >= n - n / 100 {
                    break;
                }
                if x.way == way && x.out > n / 50 || began.elapsed() > Duration::from_secs(20) {
                    return Err(End::Enough("places"));
                }
            }
            self.wait(3).await?; // the sound set aside for who comes in has gone out
            let from = self.look();
            self.wait(8).await?;
            let to = self.look();
            let s = to.step(&from, self.run.cores);
            if s.late > (n / 100).max(1) {
                return Err(End::Enough("sound"));
            }
            w.steps.push(s);
            (w.top, w.first) = (n, to.news.first);
            w.kbps = (to.news.bytes - from.news.bytes) as f64 * 8.0 / 1000.0 / (to.news.at - from.news.at) / n as f64;
            *last = to;
            if let Some(then) = steps.front() {
                let next = self.sums().reachable(&w.steps);
                if next < *then {
                    // Not that far in one go: as high as it goes without being felt.
                    if next < n * 13 / 10 || w.steps.len() == TRIES {
                        return Err(End::Enough("cpu"));
                    }
                    steps.push_front(next);
                }
            }
        }
        Ok(())
    }
}

/// What the numbers say.
struct Sums<'a> {
    run: &'a CrowdRun,
    idle: &'a CrowdStep,
    rest: &'a Glance,
}

impl Sums<'_> {
    /// How many there can be before the processor is as busy as we want it, counting who pretends too. Where something else is going on the
    /// machine says little: then it is three times what we can tell from this program.
    fn reachable(&self, l: &[CrowdStep]) -> i64 {
        let all = |s: &CrowdStep| s.cpu + s.own;
        let last = &l[l.len() - 1];
        let left = STOP * self.run.cores as f64 - all(last);
        let each = slope(l, self.idle, all).1;
        let most = 3.0 * self.least(l);
        last.people + (left / if each <= 0.0 || each > most { most } else { each }) as i64
    }

    /// The processor that each of them takes, as far as we can tell from this program alone.
    fn least(&self, l: &[CrowdStep]) -> f64 {
        let each = slope(l, self.idle, |s| s.ours).1;
        (each * if self.run.through == "nginx" { NGINX } else { 1.0 } * SYSTEM).max(1e-6)
    }

    /// What one of them costs. The machine has the whole of it, nginx and the network too, but also whatever else happened meanwhile. So it is
    /// believed only when what they took stands out from how much the rest moved by itself, and is not too much to be true: otherwise it is
    /// worked out from what this program alone took.
    fn sum(&self, w: &mut CrowdWay, last: &Glance, rest: &Glance, idle: &CrowdStep) {
        if w.top == 0 {
            return;
        }
        let top = w.top as f64;
        let aside = match (&*self.run.through, self.run.secure) {
            ("nginx", true) => BYTES_SECURE,
            ("nginx", false) => BYTES_NGINX,
            _ => 0.0,
        };
        let least = self.least(&w.steps);
        let (base, each) = slope(&w.steps, self.idle, |s| s.cpu);
        let moved = w.steps.iter().map(|s| (s.cpu - base - each * s.people as f64).abs()).fold((idle.cpu - self.idle.cpu).abs(), f64::max);
        w.doubt = each * top < 3.0 * moved || each > 3.0 * least;
        w.cpu = if w.doubt { least } else { each.max(least) };
        w.idle = w.steps.iter().map(|s| (s.cpu - w.cpu * s.people as f64).max(0.0)).sum::<f64>() / w.steps.len() as f64;
        // The tracks are read too, now and then: what listeners cause is there at every step.
        w.disk = w.steps.iter().map(|s| s.disk / s.people.max(1) as f64).fold(f64::MAX, f64::min);

        let n = |x: u64| x as f64;
        w.bytes = ((n(last.taken) - n(self.rest.taken)) / top).max(BYTES) + aside;
        let took = n(self.rest.free) - n(last.free) - n(last.news.memory);
        let moved = (n(rest.free + rest.taken) - n(self.rest.free + self.rest.taken)).abs();
        if took > 3.0 * moved {
            w.bytes = w.bytes.max(took / top);
        }
    }
}

/// How much of something there is without any listener, and how much each of them takes: the line that passes closest to the steps. The
/// encoders start with the first listener, so the moment without anybody is only good when there is a single step.
fn slope(l: &[CrowdStep], nobody: &CrowdStep, of: impl Fn(&CrowdStep) -> f64) -> (f64, f64) {
    let all = l.iter().chain((l.len() == 1).then_some(nobody));
    let (mut n, mut x, mut y, mut xx, mut xy) = (0.0, 0.0, 0.0, 0.0, 0.0);
    for s in all {
        let p = s.people as f64;
        (n, x, y, xx, xy) = (n + 1.0, x + p, y + of(s), xx + p * p, xy + p * of(s));
    }
    let d: f64 = n * xx - x * x;
    if n > 1.0 && d > 0.0 {
        let each = (n * xy - x * y) / d;
        return ((y - each * x) / n, each);
    }
    (0.0, 0.0)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn near(a: f64, b: f64) -> bool {
        (a - b).abs() < 1e-9
    }

    fn step(people: i64, cpu: f64, own: f64, ours: f64) -> CrowdStep {
        CrowdStep { people, cpu, own, ours, ..Default::default() }
    }

    #[test]
    fn the_line_that_passes_closest() {
        // Two cores already at work with the first of them: its encoder started. Then a thousandth of a core each.
        let (idle, each) = slope(&[step(100, 2.1, 0.0, 0.0), step(500, 2.5, 0.0, 0.0), step(1000, 3.0, 0.0, 0.0)], &step(0, 0.5, 0.0, 0.0), |s| s.cpu);
        assert!(near(idle, 2.0) && near(each, 0.001), "{idle} {each}");
        let (idle, each) = slope(&[step(100, 0.7, 0.0, 0.0)], &step(0, 0.5, 0.0, 0.0), |s| s.cpu);
        assert!(near(idle, 0.5) && near(each, 0.002), "{idle} {each}");
        assert_eq!(slope(&[], &step(0, 0.0, 0.0, 0.0), |s| s.cpu).1, 0.0);
    }

    #[test]
    fn how_high_and_at_what_cost() {
        let (mut run, none) = (CrowdRun { cores: 4, ..Default::default() }, Glance::default()); // three cores at most
        let c = Sums { run: &run, idle: &step(0, 0.0, 0.0, 0.0), rest: &none };
        for (what, steps, want) in [
            ("one core more every four hundred people", vec![step(100, 1.0, 0.0, 0.1), step(500, 1.9, 0.1, 0.5)], 900),
            ("nothing to see yet", vec![step(100, 0.2, 0.0, 0.1), step(200, 0.1, 0.0, 0.2)], 890),
            ("a passing job", vec![step(100, 0.1, 0.0, 0.1), step(200, 1.5, 0.0, 0.2)], 557),
            ("too much to do already", vec![step(100, 3.3, 0.0, 0.1)], 29),
        ] {
            let n = c.reachable(&steps);
            assert!((n - want).abs() <= 1, "{what}: {n}");
        }
        // What the machine says counts only when it stands out from the rest.
        let steps = |each: f64, more: f64| -> Vec<CrowdStep> {
            [100, 250, 500, 1000].iter().enumerate().map(|(i, n)| step(*n, 1.0 + each * *n as f64 + more * (i % 2) as f64, 0.0, 0.0002 * *n as f64)).collect()
        };
        let glance = |free, taken| Glance { free, taken, ..Default::default() };
        run.through = "carrier".into();
        let (idle, before) = (step(0, 1.0, 0.0, 0.0), glance(4 << 30, 100 << 20));
        let c = Sums { run: &run, idle: &idle, rest: &before };
        let (last, rest) = (glance((4 << 30) - (100 << 20), 120 << 20), glance((4 << 30) - (20 << 20), 120 << 20));
        let mut w = CrowdWay { top: 1000, steps: steps(0.0006, 0.0), ..Default::default() };
        c.sum(&mut w, &last, &rest, &step(0, 1.0, 0.0, 0.0));
        assert!(!w.doubt && near(w.cpu, 0.0006) && near(w.idle, 1.0) && w.bytes == (100 << 20) as f64 / 1000.0, "quiet: {w:?}");
        for (what, each, more, after) in [("moving", 0.0006, 1.0, 1.0), ("busier and busier", 0.0008, 0.0, 1.7), ("too much to be true", 0.003, 0.0, 1.0)] {
            w = CrowdWay { top: 1000, steps: steps(each, more), ..Default::default() };
            c.sum(&mut w, &last, &rest, &step(0, after, 0.0, 0.0));
            assert!(w.doubt && near(w.cpu, 0.00028), "{what}: {w:?}");
        }
        run.through = "nginx".into();
        let c = Sums { run: &run, idle: &idle, rest: &before };
        w = CrowdWay { top: 1000, steps: steps(0.0, 0.0), ..Default::default() };
        c.sum(&mut w, &rest, &rest, &step(0, 1.0, 0.0, 0.0));
        assert!(near(w.cpu, 0.00056) && w.bytes == (72 << 10) as f64, "nothing seen behind nginx: {w:?}");
    }

    #[test]
    fn how_many_fit() {
        let way = |top, cpu| Some(CrowdWay { top, idle: 0.2, cpu, bytes: (50 << 10) as f64, ..Default::default() });
        let q = |name: &str, kbps, auto| CrowdQuality { name: name.into(), kbps, auto };
        let run = CrowdRun {
            cores: 4,
            memory: 8 << 30,
            free: 6 << 30,
            places: 58000,
            used: 1000.0,
            direct: way(1000, 0.001),
            auto: way(500, 0.002),
            qualities: vec![q("radio.mp3", 128.0, false), q("radio.flac", 900.0, false), q("", 192.0, true)],
            ..Default::default()
        };
        let mut s = CrowdState { line: 0, run: Some(run) };
        let l = s.verdicts();
        assert!(l.len() == 3 && l[0].people == 3000 && l[0].limit == "cpu" && l[0].network == 0 && l[2].people == 1500, "without the line: {l:?}");
        s.line = 200; // 200000 × 0.9 − 1000 = 179000 kbit/s
        let l = s.verdicts();
        assert!(l[0].people == 1319 && l[0].limit == "network" && l[1].people == 187 && l[2].people == 879, "with the line: {l:?}");
        s.run.as_mut().unwrap().direct.as_mut().unwrap().stop = "sound".into();
        let l = s.verdicts();
        assert!(l[0].people == 1000 && l[0].limit == "sound" && l[1].limit == "network", "the sound was late: {l:?}");
        s.run.as_mut().unwrap().free = 850 << 20;
        let l = s.verdicts();
        assert!(l[0].limit == "memory" && l[0].people == 630, "without memory: {l:?}");
        let r = s.run.as_mut().unwrap();
        (r.free, s.line) = (6 << 30, 0);
        let d = r.direct.as_mut().unwrap();
        (d.top, d.stop) = (100, String::new());
        let l = s.verdicts();
        assert!(l[0].limit == "tried" && l[0].people == 1000, "only a few were there: {l:?}");
        assert!(CrowdState::default().verdicts().is_empty());
    }
}
