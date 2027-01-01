//! The TV of a station: its videos, one after the other, day and night. Each video is prepared once; being on air is only a matter of
//! handing out pieces that are already there, in step with the clock.

pub mod plan;
mod send;

use crate::engine::Engine;
use crate::{App, Kept, Noted, Result, other, said};
use data::{LiveSession, Media, StorageLocation, Time, TvAiring, TvChannel, TvList, TvOpen, TvPlan, TvVideo};
use files::{COPIES, Pieces};
use plan::{Film, Next, Shelf, joined};
pub use send::TV;
use serde::Serialize;
use std::collections::{HashMap, HashSet};
use std::fmt::Write;
use std::path::PathBuf;
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

/// Seconds: the plan is made so far ahead.
const AHEAD: f64 = 40.0;
/// Seconds: pieces are handed out so early. What comes before this has already been promised.
const LEAD: f64 = 10.0;
/// Pieces in a playlist.
const WINDOW: usize = 8;
/// Seconds: how long what went on air stays in memory.
const PAST: f64 = 120.0;
/// Bytes: below this the music needs the disk more.
const ROOM: u64 = 3 << 30;
/// Who has asked for nothing for so long is not watching any more.
const GONE: Duration = Duration::from_secs(25);
/// Days: after these, what went on air is forgotten.
const REMEMBERED: f64 = 400.0;

/// What a station keeps about its TV.
#[derive(Default)]
pub(crate) struct Tv {
    shelf: Kept<Option<Arc<Shelf>>>,
    films: Mutex<HashMap<i64, Arc<Film>>>,
    /// The last videos that went on air, and the next ones.
    air: Mutex<Option<Vec<Aired>>>,
    /// One change at a time.
    turn: tokio::sync::Mutex<()>,
    watching: Mutex<HashMap<u64, Instant>>,
    sent: send::Sent,
}

#[derive(Clone)]
struct Aired {
    a: TvAiring,
    film: Arc<Film>,
}

impl Aired {
    fn end(&self) -> Time {
        self.a.starts_at.plus(self.a.seconds)
    }
}

/// The preparation of the videos, one at a time for the whole server.
#[derive(Default)]
pub(crate) struct Preparing {
    turn: tokio::sync::Mutex<()>,
    jobs: Mutex<HashMap<i64, tokio::task::AbortHandle>>,
}

/// A video on air, as people see it: without the ads that interrupt it.
#[derive(Clone, Debug, Serialize)]
pub struct Shown {
    pub at: Time,
    pub seconds: f64,
    pub title: String,
    pub kind: String,
    pub video: i64,
    pub list: String,
}

#[derive(Debug, Default, Serialize)]
pub struct OnTv {
    pub on: bool,
    /// What is on air this very moment, ads and jingles included.
    pub now: Option<Shown>,
    /// The videos, from the one on air to the same time tomorrow.
    pub guide: Vec<Shown>,
    /// When it is off: when it starts again.
    pub opens: Option<Time>,
    pub watching: i64,
}

fn folder(app: &App, station: i64) -> PathBuf {
    app.path("tv").join(station.to_string())
}

pub fn file_of(app: &App, v: &TvVideo, name: &str) -> PathBuf {
    folder(app, v.station_id).join(&v.key).join(name)
}

async fn read_film(app: &App, v: &TvVideo) -> Result<Film> {
    let p: Pieces = serde_json::from_slice(&tokio::fs::read(file_of(app, v, "pieces.json")).await?)?;
    let n = p.seconds.len().min(p.hi.len()).min(p.lo.len());
    let sum = |l: &[u64]| {
        std::iter::once(0)
            .chain(l[..n].iter().scan(0, |s, x| {
                *s += x;
                Some(*s)
            }))
            .collect::<Vec<u64>>()
    };
    let starts = std::iter::once(0.0).chain(p.seconds[..n].iter().scan(0.0, |s, x| {
        *s += x;
        Some(*s)
    }));
    Ok(Film {
        id: v.id,
        key: v.key.clone(),
        title: v.title.clone(),
        kind: v.kind.clone(),
        look: format!("{}p{}", v.quality, v.frames),
        days: [v.start_date.clone(), v.end_date.clone()],
        starts: starts.collect(),
        at: [sum(&p.hi), sum(&p.lo)],
    })
}

/// A piece on air, or about to be.
struct Bit {
    /// The video on air it belongs to, and its place among the pieces that go on air and in the whole video.
    i: usize,
    n: usize,
    k: usize,
    at: Time,
    seconds: f64,
    /// One after the other, since the channel exists.
    number: i64,
}

/// What may be handed out until a moment.
fn pieces(air: &[Aired], until: Time) -> Vec<Bit> {
    let mut l = vec![];
    for (i, x) in air.iter().enumerate() {
        let from = x.film.starts.get(x.a.first as usize).copied().unwrap_or(0.0);
        for n in 0..x.a.pieces as usize {
            let k = x.a.first as usize + n;
            let Some([a, b]) = x.film.starts.get(k..k + 2).and_then(|s| <[f64; 2]>::try_from(s).ok()) else { break };
            let at = x.a.starts_at.plus(a - from);
            if at <= until {
                l.push(Bit { i, n, k, at, seconds: b - a, number: x.a.seq + n as i64 });
            }
        }
    }
    l
}

/// A playlist: what has just been on air, what is on air, and a little more. None: there is nothing to see.
fn playlist(air: &[Aired], now: Time, copy: &str) -> Option<String> {
    let mut l = pieces(air, now.plus(LEAD));
    l.drain(..l.len().saturating_sub(WINDOW));
    let (first, last) = (l.first()?, l.last()?);
    if last.at.plus(last.seconds + LEAD) < now {
        return None;
    }
    let head = &air[first.i].a;
    let mut s = format!(
        "#EXTM3U\n#EXT-X-VERSION:6\n#EXT-X-TARGETDURATION:{}\n#EXT-X-MEDIA-SEQUENCE:{}\n#EXT-X-DISCONTINUITY-SEQUENCE:{}\n#EXT-X-INDEPENDENT-SEGMENTS\n",
        files::PIECE,
        first.number,
        head.breaks
    );
    for (j, Bit { i, n, k, at, seconds, .. }) in l.iter().enumerate() {
        if *n == 0 && j > 0 {
            s.push_str("#EXT-X-DISCONTINUITY\n");
        }
        if *n == 0 || j == 0 {
            let _ = writeln!(s, "#EXT-X-PROGRAM-DATE-TIME:{}", at.utc().strftime("%Y-%m-%dT%H:%M:%S.%3fZ"));
        }
        let _ = writeln!(s, "#EXTINF:{seconds:.3},\n{}/{k}-{copy}.ts", air[*i].film.key);
    }
    Some(s)
}

impl Engine {
    /// The TV can be on even when the radio is not.
    fn tv_may(&self) -> bool {
        self.st().is_enabled && !self.st().limits.no_tv && !self.app.passive()
    }

    async fn tv_shelf(&self) -> Option<Arc<Shelf>> {
        self.tv
            .shelf
            .get(Duration::from_secs(300), || async {
                let db = &self.app.db;
                let Some(set) = db.one::<TvChannel>("WHERE station_id = $1 AND is_enabled", &[&self.id]).await? else { return Ok(None) };
                let mut s =
                    Shelf { set, zone: Some(self.zone()), lists: db.all::<TvList>("WHERE station_id = $1 ORDER BY id", &[&self.id]).await?, ..Default::default() };
                for v in db.all::<TvVideo>("WHERE station_id = $1 AND status = 'ready' ORDER BY id", &[&self.id]).await? {
                    let known = self.tv.films.lock().unwrap().get(&v.id).cloned();
                    let f = match known.filter(|f| (&f.key, &f.title, &f.kind, &f.days[0], &f.days[1]) == (&v.key, &v.title, &v.kind, &v.start_date, &v.end_date)) {
                        Some(f) => f,
                        None => match read_film(&self.app, &v).await {
                            Ok(f) => Arc::new(f),
                            Err(e) => {
                                tracing::warn!(station = self.id, video = v.id, err = %e, "a video of the TV cannot be read");
                                continue;
                            }
                        },
                    };
                    match &*v.kind {
                        "jingle" => s.jingles.push(f.clone()),
                        "ad" => s.ads.push(f.clone()),
                        _ => {}
                    }
                    s.films.insert(v.id, f);
                }
                if s.lists.is_empty() {
                    // Nobody has divided them: they all go on air, in the order they arrived.
                    let mut videos: Vec<i64> = s.films.values().filter(|f| f.kind == "program").map(|f| f.id).collect();
                    videos.sort();
                    s.lists.push(TvList { is_enabled: true, how: "in_order".into(), videos, ..Default::default() });
                }
                *self.tv.films.lock().unwrap() = s.films.clone();
                Ok(Some(Arc::new(s)))
            })
            .await
            .filter(|_| self.tv_may())
    }

    /// Every few seconds: decides what comes next.
    pub(crate) async fn tend_tv(self: &Arc<Self>) {
        self.plan_tv().await;
        self.send_tv().await;
    }

    async fn plan_tv(&self) {
        let _one = self.tv.turn.lock().await;
        let Some(s) = self.tv_shelf().await else {
            *self.tv.air.lock().unwrap() = None;
            return;
        };
        self.fill_tv(&s).await.noted("the TV");
    }

    /// What is in memory, or else what was on air the last time.
    async fn tv_air(&self, s: &Shelf) -> Result<Vec<Aired>> {
        if let Some(l) = self.tv.air.lock().unwrap().clone() {
            return Ok(l);
        }
        let mut l: Vec<TvAiring> = self.app.db.all("WHERE station_id = $1 ORDER BY seq DESC, id DESC LIMIT 12", &[&self.id]).await?;
        l.reverse();
        Ok(l.into_iter().map(|a| Aired { film: s.films.get(&a.video_id).cloned().unwrap_or_default(), a }).collect())
    }

    async fn fill_tv(&self, s: &Shelf) -> Result<()> {
        let now = Time::now();
        let mut air = self.tv_air(s).await?;
        let before = air.len();
        while air.last().is_none_or(|l| l.end() < now.plus(AHEAD)) {
            let last = air.last();
            let mut plan = last.map_or(TvPlan::default(), |l| l.a.plan.clone());
            let at = last.map_or(now, |l| l.end().max(now));
            let Some(n) = s.next(&mut plan, at) else { break };
            self.put_on_tv(&mut air, n, at, plan).await?;
        }
        let gone = air.iter().take(air.len().saturating_sub(1)).take_while(|x| x.end() < now.plus(-PAST)).count();
        air.drain(..gone);
        if air.len() != before
            && let Some(f) = air.first()
        {
            self.app.db.run("UPDATE tv_airings SET plan = NULL WHERE station_id = $1 AND seq < $2 AND plan IS NOT NULL", &[&self.id, &f.a.seq]).await?;
        }
        *self.tv.air.lock().unwrap() = Some(air);
        Ok(())
    }

    async fn put_on_tv(&self, air: &mut Vec<Aired>, n: Next, at: Time, plan: TvPlan) -> Result<()> {
        let (seconds, pieces) = (n.seconds(), n.pieces as i64);
        if let Some(l) = air.last_mut()
            && (l.a.video_id, l.a.first + l.a.pieces, l.end()) == (n.film.id, n.first as i64, at)
        {
            // The same video goes on: nobody has to notice.
            (l.a.pieces, l.a.seconds, l.a.plan) = (l.a.pieces + pieces, l.a.seconds + seconds, plan);
            return Ok(self.app.db.save(&mut l.a).await?);
        }
        let mut a = TvAiring {
            station_id: self.id,
            video_id: n.film.id,
            list_id: n.list,
            title: n.film.title.clone(),
            kind: n.film.kind.clone(),
            starts_at: at,
            seconds,
            first: n.first as i64,
            pieces,
            seq: air.last().map_or(0, |l| l.a.seq + l.a.pieces),
            breaks: air.last().map_or(0, |l| l.a.breaks + 1),
            plan,
            ..Default::default()
        };
        self.app.db.insert(&mut a).await?;
        air.push(Aired { a, film: n.film });
        Ok(())
    }

    /// Applies a change to the videos, to the lists or to the settings. The video on air goes on, as long as it is still there; with
    /// `skip` it gives its place to the next one.
    pub async fn sync_tv(self: &Arc<Self>, skip: bool) {
        {
            let _one = self.tv.turn.lock().await;
            let was = self.tv.air.lock().unwrap().clone();
            self.tv.shelf.forget();
            let s = self.tv_shelf().await;
            if let Some(mut air) = was {
                self.cut_tv(&mut air, s.as_deref(), skip).await.noted("the TV");
                *self.tv.air.lock().unwrap() = Some(air);
            }
        }
        self.tend_tv().await;
        self.app.bus.tell(self.id, "tv", &self.id, false);
    }

    /// Forgets what nobody has been promised yet.
    async fn cut_tv(&self, air: &mut Vec<Aired>, s: Option<&Shelf>, skip: bool) -> Result<()> {
        let (db, from) = (&self.app.db, Time::now().plus(LEAD));
        let Some(i) = air.iter().position(|x| x.end() > from) else { return Ok(()) };
        let late = air[i].a.starts_at > from;
        for x in air.drain(if late { i } else { i + 1 }..) {
            db.delete::<TvAiring>(x.a.id).await?;
        }
        if late {
            return Ok(());
        }
        let Aired { a, film } = &mut air[i];
        let here = s.is_none_or(|s| s.films.contains_key(&a.video_id));
        if here && !skip && a.kind != "program" {
            return Ok(()); // it is short
        }
        let (first, all) = (a.first as usize, (a.first + a.pieces) as usize);
        let (Some(begin), false) = (film.starts.get(first).copied(), all >= film.starts.len()) else { return Ok(()) };
        let end = film.starts.partition_point(|x| *x < begin + from.since(a.starts_at)).min(all);
        (a.pieces, a.seconds) = ((end - first) as i64, film.starts[end] - begin);
        if a.kind == "program" {
            if skip || !here || end == film.pieces() {
                a.plan.open.remove(&a.list_id);
            } else {
                a.plan.open.insert(a.list_id, TvOpen { video: a.video_id, piece: end as i64 });
            }
        }
        db.save(a).await?;
        Ok(())
    }

    // ------------------------------------------------------------ who watches

    /// A playlist of the TV, for one who watches from there.
    pub fn tv_playlist(&self, copy: &str, who: u64) -> Option<String> {
        let l = playlist(self.tv.air.lock().unwrap().as_deref()?, Time::now(), copy)?;
        self.tv.watching.lock().unwrap().insert(who, Instant::now());
        Some(l)
    }

    /// The two copies, for a player that chooses by itself.
    pub async fn tv_copies(&self) -> Option<String> {
        let set = &self.tv_shelf().await?.set;
        let ([hi, lo], big) = (files::heaviest(set.quality), set.quality == 1080);
        let (size, codec) = if big { ("1920x1080", "avc1.640028") } else { ("1280x720", "avc1.64001f") };
        let one = |bits: i64, size: &str, codec: &str, name: &str| {
            format!("#EXT-X-STREAM-INF:BANDWIDTH={bits},RESOLUTION={size},FRAME-RATE={},CODECS=\"{codec},mp4a.40.2\"\n{name}.m3u8\n", set.frames)
        };
        Some(format!("#EXTM3U\n#EXT-X-VERSION:6\n#EXT-X-INDEPENDENT-SEGMENTS\n{}{}", one(hi, size, codec, "hi"), one(lo, "640x360", "avc1.64001e", "lo")))
    }

    /// Where a piece is in its file.
    pub fn tv_piece(&self, key: &str, n: usize, small: bool) -> Option<(PathBuf, u64, u64)> {
        let copy = small as usize;
        let of = |f: &Film| (f.key == key).then(|| f.at[copy].get(n..n + 2).map(|p| (p[0], p[1] - p[0]))).flatten();
        let air = || self.tv.air.lock().unwrap().iter().flatten().find_map(|x| of(&x.film));
        let (at, size) = self.tv.films.lock().unwrap().values().find_map(|f| of(f)).or_else(air)?;
        Some((folder(&self.app, self.id).join(key).join(COPIES[copy]), at, size))
    }

    pub fn tv_is_on(&self) -> bool {
        self.tv.air.lock().unwrap().as_ref().is_some_and(|l| !l.is_empty())
    }

    pub fn tv_watching(&self) -> i64 {
        let mut w = self.tv.watching.lock().unwrap();
        w.retain(|_, t| t.elapsed() < GONE);
        w.len() as i64
    }

    pub fn tv_watches(&self, who: u64) -> bool {
        self.tv.watching.lock().unwrap().contains_key(&who)
    }

    /// What is on, and what comes until the same time tomorrow.
    pub async fn on_tv(&self) -> OnTv {
        let Some(s) = self.tv_shelf().await else { return OnTv::default() };
        let (now, air) = (Time::now(), self.tv.air.lock().unwrap().clone().unwrap_or_default());
        let names: HashMap<i64, &str> = s.lists.iter().map(|l| (l.id, &*l.name)).collect();
        let shown = |at: Time, seconds: f64, f: &Film, list: i64| Shown {
            at,
            seconds,
            title: f.title.clone(),
            kind: f.kind.clone(),
            video: f.id,
            list: names.get(&list).copied().unwrap_or_default().into(),
        };
        let on = air.iter().find(|x| x.a.starts_at <= now && now < x.end());
        let mut l: Vec<(Time, Next)> = vec![];
        for x in air.iter().filter(|x| x.end() > now && x.film.pieces() > 0) {
            l.push((x.a.starts_at, Next { film: x.film.clone(), list: x.a.list_id, first: x.a.first as usize, pieces: x.a.pieces as usize }));
        }
        let plan = air.last().map_or(TvPlan::default(), |x| x.a.plan.clone());
        l.extend(s.ahead(plan, air.last().map_or(now, |x| x.end().max(now)), now.plus(86400.0), 2000));
        let first = l.iter().find(|(_, n)| n.film.kind == "program").map(|(_, n)| n.film.starts[n.first]).unwrap_or(0.0);
        let mut guide: Vec<Shown> = joined(&l).iter().map(|(at, seconds, f, list)| shown(*at, *seconds, f, *list)).collect();
        if let Some(g) = guide.first_mut() {
            (g.at, g.seconds) = (g.at.plus(-first), g.seconds + first); // it had already begun
        }
        OnTv {
            on: on.is_some(),
            now: on.map(|x| shown(x.a.starts_at, x.a.seconds, &x.film, x.a.list_id)),
            opens: if on.is_none() { s.opens(now, now.plus(8.0 * 86400.0)) } else { None },
            guide,
            watching: self.tv_watching(),
        }
    }

    /// The TV of the public page: there is one, and people may see it.
    pub async fn public_tv(&self) -> bool {
        self.st().enable_public_page && self.tv_shelf().await.is_some_and(|s| s.set.on_page)
    }
}

// ---------------------------------------------------------------- getting the videos ready

impl App {
    /// Prepares a video, when its turn comes.
    pub fn prepare_tv(&self, v: &TvVideo) {
        let (me, id, station) = (self.arc(), v.id, v.station_id);
        let mut jobs = self.preparing.jobs.lock().unwrap();
        let job = tokio::spawn(async move {
            let _one = me.preparing.turn.lock().await;
            let Ok(Some(mut v)) = me.db.get::<TvVideo>(id).await else { return };
            (v.status, v.progress, v.error) = ("working".into(), 0.0, String::new());
            me.db.save(&mut v).await.noted("a video of the TV");
            me.bus.tell(station, "tv", &station, false);
            match me.make_tv(&mut v).await {
                Ok(()) => (v.status, v.progress) = ("ready".into(), 1.0),
                Err(e) => {
                    tracing::warn!(station, video = id, err = %e, "a video of the TV is not ready");
                    (v.status, v.error) = ("error".into(), e.pack());
                }
            }
            // The title and the kind may have changed in the meantime.
            let columns = ["status", "progress", "error", "length", "quality", "frames", "size"];
            me.db.update(&mut v, &columns).await.noted("a video of the TV");
            me.preparing.jobs.lock().unwrap().remove(&id);
            me.engine(station).sync_tv(false).await;
        });
        jobs.insert(id, job.abort_handle());
    }

    async fn make_tv(&self, v: &mut TvVideo) -> Result<()> {
        let e = self.engine(v.station_id);
        let st = e.st();
        if crate::machine::disk(&self.cfg.data).is_some_and(|(free, ..)| free < ROOM) {
            return Err(said!("the_disk_is_full"));
        }
        let set = self.db.one::<TvChannel>("WHERE station_id = $1", &[&v.station_id]).await?.unwrap_or_default();
        (v.quality, v.frames) = (if set.quality == 1080 { 1080 } else { 720 }, if set.frames == 25 { 25 } else { 30 });
        let gone = || said!("the_video_is_no_longer_there");
        let uploaded = file_of(self, v, "source");
        let src = match v.source.split_once(':') {
            Some(("media", id)) => {
                let m = self.db.get::<Media>(id.parse().unwrap_or(0)).await?.ok_or_else(gone)?;
                self.driver(m.storage_id).await?.local(&m.path).await?
            }
            Some(("show", id)) => {
                let l = self.db.get::<LiveSession>(id.parse().unwrap_or(0)).await?.filter(|l| !l.video_path.is_empty()).ok_or_else(gone)?;
                self.driver(st.recordings_storage_id).await?.local(&l.video_path).await?
            }
            _ => uploaded.clone(),
        };
        let dir = file_of(self, v, "");
        tokio::fs::create_dir_all(&dir).await?;
        let threads = std::thread::available_parallelism().map_or(2, |n| n.get());
        let threads = if st.limits.cores > 0 { threads.min(st.limits.cores as usize) } else { threads.div_ceil(2) };
        let now = tokio::sync::watch::Sender::new(0.0);
        let (mut seen, id) = (now.subscribe(), v.id);
        let tell = async {
            while seen.changed().await.is_ok() {
                let p = *seen.borrow_and_update();
                self.db.run(&format!("UPDATE tv_videos SET progress = {p:.3} WHERE id = $1"), &[&id]).await.noted("a video of the TV");
                self.bus.tell(st.id, "tv", &st.id, false);
                tokio::time::sleep(Duration::from_secs(1)).await;
            }
            std::future::pending::<()>().await
        };
        let progress = |p| {
            let _ = now.send(p);
        };
        let p = tokio::select! {
            p = files::two_copies(&src, &dir, v.quality, v.frames, threads, &progress) => p?,
            _ = tell => return Err(other("stopped")),
        };
        v.length = p.seconds.iter().sum();
        v.size = (p.hi.iter().sum::<u64>() + p.lo.iter().sum::<u64>()) as i64;
        if !self.fits(&st, v.size).await {
            for c in COPIES {
                let _ = tokio::fs::remove_file(dir.join(c)).await;
            }
            return Err(said!("no_space_left_the_station_has"));
        }
        files::still(&dir.join(COPIES[0]), &dir.join("still.jpg"), v.length * 0.2).await.noted("the picture of a video");
        tokio::fs::write(dir.join("pieces.json"), serde_json::to_vec(&p)?).await?;
        let _ = tokio::fs::remove_file(uploaded).await;
        Ok(())
    }

    /// Starts again what was interrupted when the server went off, and takes away the files of nobody.
    pub(crate) async fn resume_tv(&self) -> Result<()> {
        for v in self.db.all::<TvVideo>("WHERE status IN ('waiting', 'working') ORDER BY id", &[]).await? {
            self.prepare_tv(&v);
        }
        let keys: HashSet<String> = self.db.list::<String>("SELECT key FROM tv_videos", &[]).await?.into_iter().collect();
        let mut stations = tokio::fs::read_dir(self.path("tv")).await.map(Some).unwrap_or(None);
        while let Some(d) = &mut stations
            && let Some(st) = d.next_entry().await?
        {
            let Ok(mut l) = tokio::fs::read_dir(st.path()).await else { continue };
            while let Some(f) = l.next_entry().await? {
                if !keys.contains(&*f.file_name().to_string_lossy()) {
                    let _ = tokio::fs::remove_dir_all(f.path()).await;
                }
            }
        }
        Ok(())
    }

    /// Once a day.
    pub(crate) async fn forget_airings(&self) -> Result<()> {
        self.db.run("DELETE FROM tv_airings WHERE starts_at < $1", &[&Time::now().plus(-REMEMBERED * 86400.0)]).await?;
        Ok(())
    }

    /// Takes a video away. Whoever is watching it sees it a few seconds longer.
    pub async fn delete_tv_video(&self, v: &TvVideo) -> Result<()> {
        if let Some(j) = self.preparing.jobs.lock().unwrap().remove(&v.id) {
            j.abort();
        }
        self.db.delete::<TvVideo>(v.id).await?;
        for mut l in self.db.all::<TvList>("WHERE station_id = $1", &[&v.station_id]).await? {
            if l.videos.contains(&v.id) {
                l.videos.retain(|x| *x != v.id);
                self.db.save(&mut l).await?;
            }
        }
        self.engine(v.station_id).sync_tv(false).await;
        let dir = file_of(self, v, "");
        tokio::spawn(async move {
            tokio::time::sleep(Duration::from_secs(60)).await;
            let _ = tokio::fs::remove_dir_all(dir).await;
        });
        Ok(())
    }

    /// Where the videos of every TV are, as a storage.
    pub(crate) fn tv_place(&self) -> StorageLocation {
        StorageLocation { adapter: "local".into(), path: self.path("tv").to_string_lossy().into_owned(), ..Default::default() }
    }

    pub fn tv_drive(&self) -> store::Result<store::Drive> {
        self.store.build(&self.tv_place())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn playlists() {
        let film = |id: i64, key: &str, n: usize| {
            let starts: Vec<f64> = (0..=n).map(|i| i as f64 * 4.0).collect();
            Arc::new(Film { id, key: key.into(), starts, ..Default::default() })
        };
        let day = Time::from_unix(1_800_000_000);
        let on = |film: &Arc<Film>, at: f64, first: i64, pieces: i64, seq: i64, breaks: i64| {
            let a = TvAiring { starts_at: day.plus(at), seconds: pieces as f64 * 4.0, first, pieces, seq, breaks, ..Default::default() };
            Aired { a, film: film.clone() }
        };
        let (long, ad) = (film(1, "film", 900), film(2, "ad", 2));
        // A film, an ad in the middle of it, and the rest.
        let air = [on(&long, 0.0, 0, 20, 100, 7), on(&ad, 80.0, 0, 2, 120, 8), on(&long, 88.0, 20, 30, 122, 9)];
        let at = |s: f64| playlist(&air, day.plus(s), "hi");
        let l = at(0.0).unwrap();
        assert!(l.contains("MEDIA-SEQUENCE:100\n#EXT-X-DISCONTINUITY-SEQUENCE:7\n") && l.contains("\nfilm/0-hi.ts\n") && l.ends_with("film/2-hi.ts\n"), "{l}");
        let l = at(82.0).unwrap();
        assert!(l.contains("MEDIA-SEQUENCE:116\n#EXT-X-DISCONTINUITY-SEQUENCE:7\n"), "{l}");
        let names: Vec<&str> = l.lines().filter(|l| !l.starts_with("#EXT-X-PROGRAM") && !l.starts_with("#EXTINF") && !l.starts_with("#EXT-X-I")).skip(5).collect();
        let want = [
            "film/16-hi.ts",
            "film/17-hi.ts",
            "film/18-hi.ts",
            "film/19-hi.ts",
            "#EXT-X-DISCONTINUITY",
            "ad/0-hi.ts",
            "ad/1-hi.ts",
            "#EXT-X-DISCONTINUITY",
            "film/20-hi.ts",
            "film/21-hi.ts",
        ];
        assert_eq!(names, want, "{l}");
        // Every piece says when it goes on air, and the numbers never go back.
        assert!(l.contains("#EXT-X-PROGRAM-DATE-TIME:2027-01-15T08:01:20.000Z\n#EXTINF:4.000,\nad/0-hi.ts"), "{l}");
        let number = |s: f64, what: &str| at(s).unwrap().lines().find_map(|l| l.strip_prefix(what)?.parse::<i64>().ok()).unwrap();
        for s in 0..200 {
            let (a, b) = (s as f64, s as f64 + 1.0);
            assert!((0..=1).contains(&(number(b, "#EXT-X-MEDIA-SEQUENCE:") - number(a, "#EXT-X-MEDIA-SEQUENCE:"))));
            assert!((0..=1).contains(&(number(b, "#EXT-X-DISCONTINUITY-SEQUENCE:") - number(a, "#EXT-X-DISCONTINUITY-SEQUENCE:"))));
        }
        assert!(at(230.0).is_none() && playlist(&[], day, "hi").is_none(), "it is off");
    }
}
