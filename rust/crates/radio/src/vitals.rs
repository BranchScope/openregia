//! What the server is doing: a look every ten seconds, a row of the database every five minutes, seven days of history, and a warning
//! when things are about to be heard by who listens.

use crate::machine::{cores, disk, memory};
use crate::{App, Noted, Result};
use base::{i18n, note};
use data::{Time, Vital};
use serde::Serialize;
use std::collections::{HashMap, HashSet};
use std::fmt::Write;
use std::path::Path;
use std::sync::Mutex;
use std::time::{Duration, Instant};
use wire::{Question, State};

const EVERY: Duration = Duration::from_secs(10);
/// A row of the database, in seconds.
const ROW: i64 = 300;
const DAYS: i64 = 7;

/// How much of a core each part takes, in percent.
#[derive(Clone, Copy, Debug, Default, PartialEq, Serialize)]
pub struct Work {
    /// Mixing the programming.
    pub radio: f64,
    /// The encoders of the addresses that somebody listens to.
    pub sound: f64,
    /// The lives, the public page and the calls.
    pub video: f64,
    /// What can wait: volume of new tracks, transcripts, backups.
    pub jobs: f64,
    /// OpenRegia itself.
    pub program: f64,
    /// Everything else on the machine, database included.
    pub other: f64,
}

/// Something that is about to be heard, or already is.
#[derive(Clone, Debug, PartialEq, Serialize)]
pub struct Warning {
    pub id: &'static str,
    pub text: String,
    pub advice: String,
}

#[derive(Default)]
pub(crate) struct Vitals(Mutex<Seen>);

/// What one look saw.
#[derive(Clone, Debug, Default)]
struct Look {
    vital: Vital,
    /// How long somebody waited for the disk, in seconds: only to explain a hole.
    stuck: f64,
}

impl std::ops::Deref for Look {
    type Target = Vital;
    fn deref(&self) -> &Vital {
        &self.vital
    }
}

#[derive(Default)]
struct Seen {
    now: Vital,
    /// One a look, the last ten minutes.
    last: Vec<Look>,
    work: Work,
    at: Option<Instant>,
    machine: Machine,
    stuck: f64,
    /// Seconds of each thread or program of ours.
    parts: HashMap<i64, f64>,
    /// What each station has said, and what they add up to.
    stations: HashMap<i64, Trouble>,
    trouble: Trouble,
    told: HashSet<&'static str>,
    /// When each warning was not needed anymore.
    well: HashMap<&'static str, Instant>,
}

#[derive(Clone, Copy, Debug, Default, PartialEq)]
struct Trouble {
    holes: i64,
    /// Seconds.
    silent: f64,
    dropped: i64,
    /// Frames of the video.
    late: i64,
}

impl Trouble {
    /// What is new since the last time. Who counts less than before has started again, from zero.
    fn since(&self, was: &Trouble) -> Trouble {
        let n = |a: i64, b: i64| if a >= b { a - b } else { a };
        Trouble {
            holes: n(self.holes, was.holes),
            silent: if self.silent >= was.silent { self.silent - was.silent } else { self.silent },
            dropped: n(self.dropped, was.dropped),
            late: n(self.late, was.late),
        }
    }

    fn add(&mut self, x: &Trouble) {
        (self.holes, self.silent, self.dropped, self.late) = (self.holes + x.holes, self.silent + x.silent, self.dropped + x.dropped, self.late + x.late);
    }
}

/// How long the cores worked, how long they waited because the provider had lent them to somebody else, and how long they have been on,
/// in seconds.
#[derive(Clone, Copy, Debug, Default, PartialEq)]
struct Machine {
    busy: f64,
    stolen: f64,
    total: f64,
}

/// The system counts in hundredths of a second.
const TICKS: f64 = 100.0;

impl Machine {
    fn read(stat: &str) -> Machine {
        let n: Vec<f64> = stat.lines().next().unwrap_or_default().split_whitespace().skip(1).take(8).filter_map(|w| w.parse().ok()).collect();
        let of = |i: usize| n.get(i).copied().unwrap_or(0.0) / TICKS;
        let total: f64 = (0..8).map(of).sum();
        Machine { busy: total - of(3) - of(4) - of(7), stolen: of(7), total }
    }

    fn now() -> Machine {
        Machine::read(&std::fs::read_to_string("/proc/stat").unwrap_or_default())
    }
}

/// For how many seconds somebody has been waiting for the disk, since the machine is on. 0: this system does not say.
fn disk_waits(said: &str) -> f64 {
    said.split_once("total=").and_then(|(_, n)| n.lines().next()?.trim().parse::<f64>().ok()).unwrap_or(0.0) / 1e6
}

fn mix(a: &Vital, b: &Vital) -> Vital {
    let n = a.samples as f64;
    let mean = |x: f64, y: f64| (x * n + y) / (n + 1.0);
    Vital {
        moment: b.moment,
        samples: a.samples + 1,
        cpu: mean(a.cpu, b.cpu),
        cpu_max: a.cpu_max.max(b.cpu),
        stolen: mean(a.stolen, b.stolen),
        memory: mean(a.memory, b.memory),
        late: a.late + b.late,
        holes: a.holes + b.holes,
        silent: a.silent + b.silent,
        dropped: a.dropped + b.dropped,
    }
}

// ---------------------------------------------------------------- where the work comes from

#[derive(Clone, Copy, Debug, PartialEq)]
enum Part {
    Radio,
    Sound,
    Video,
    Jobs,
    Program,
}

struct Program {
    part: Part,
    seconds: f64,
}

/// What `/proc/…/stat` says: name, parent, seconds of work, niceness.
fn stat(p: &Path) -> Option<(String, i64, f64, i64)> {
    let s = std::fs::read_to_string(p.join("stat")).ok()?;
    let (name, rest) = s.split_once(" (")?.1.rsplit_once(") ")?; // the name may contain anything
    let f: Vec<&str> = rest.split_whitespace().collect();
    let n = |i: usize| f.get(i).and_then(|w| w.parse::<f64>().ok());
    Some((name.into(), n(1)? as i64, (n(11)? + n(12)?) / TICKS, n(16)? as i64))
}

/// The same, down to the nanosecond: what a quiet server does in a few seconds is less than the hundredth that `stat` counts in.
fn exactly(id: i64) -> Option<f64> {
    let mut t = libc::timespec { tv_sec: 0, tv_nsec: 0 };
    let clock = (!(id as i32) << 3) | 2; // of a process: CPUCLOCK_SCHED
    // SAFETY: it only writes in t.
    let ok = unsafe { libc::clock_gettime(clock, &mut t) } == 0;
    ok.then_some(t.tv_sec as f64 + t.tv_nsec as f64 / 1e9)
}

/// How long a program has worked, whatever it does.
pub(crate) fn seconds_of(id: u32) -> f64 {
    exactly(id as i64).or_else(|| Some(stat(&Path::new("/proc").join(id.to_string()))?.2)).unwrap_or(0.0)
}

/// The same for a thread.
fn thread_exactly(p: &Path) -> Option<f64> {
    let s = std::fs::read_to_string(p.join("schedstat")).ok()?;
    Some(s.split_whitespace().next()?.parse::<f64>().ok()? / 1e9)
}

/// What a thread of a station does.
fn thread_part(name: &str) -> Part {
    if matches!(name, "encoder" | "quality" | "calls" | "aac") { Part::Sound } else { Part::Radio }
}

fn program_part(args: &[&str], station_child: bool, nice: i64) -> Part {
    let name = args[0].rsplit('/').next().unwrap_or_default();
    match name {
        _ if nice >= 10 => Part::Jobs, // what can wait runs behind everything else
        "aac" | "openregia-aac" if station_child => Part::Sound,
        "ffmpeg" if station_child => Part::Radio, // it reads a track for the mixer
        "ffmpeg" | "aac" | "openregia-aac" => Part::Video,
        _ if args.get(1) == Some(&"video") => Part::Video,
        _ => Part::Program,
    }
}

/// How long each program next to this one has worked. The parts of a station are counted one by one.
fn programs() -> HashMap<i64, Program> {
    let mut all = vec![];
    for d in std::fs::read_dir("/proc").into_iter().flatten().flatten() {
        let Some(id) = d.file_name().to_str().and_then(|n| n.parse::<i64>().ok()) else { continue };
        let args = std::fs::read(d.path().join("cmdline")).unwrap_or_default();
        if let Some((_, parent, seconds, nice)) = stat(&d.path())
            && !args.is_empty()
        {
            all.push((id, parent, seconds, nice, String::from_utf8_lossy(&args).into_owned(), d.path()));
        }
    }
    let is_station = |args: &str| args.split('\0').nth(1) == Some("station");
    let stations: HashSet<i64> = all.iter().filter(|p| is_station(&p.4)).map(|p| p.0).collect();
    let mut out = HashMap::new();
    for (id, parent, seconds, nice, args, path) in all {
        if !stations.contains(&id) {
            let args: Vec<&str> = args.split('\0').collect();
            out.insert(id, Program { part: program_part(&args, stations.contains(&parent), nice), seconds: exactly(id).unwrap_or(seconds) });
            continue;
        }
        for t in std::fs::read_dir(path.join("task")).into_iter().flatten().flatten() {
            if let (Some(tid), Some((name, _, seconds, _))) = (t.file_name().to_str().and_then(|n| n.parse().ok()), stat(&t.path())) {
                out.insert(tid, Program { part: thread_part(&name), seconds: thread_exactly(&t.path()).unwrap_or(seconds) });
            }
        }
    }
    out
}

fn share(now: &HashMap<i64, Program>, before: &HashMap<i64, f64>, dt: f64, machine: f64) -> Work {
    let mut w = Work::default();
    for (id, p) in now {
        let was = before.get(id).filter(|b| **b <= p.seconds).unwrap_or(&0.0); // it may have just started
        let used = (p.seconds - was) / dt * 100.0;
        *match p.part {
            Part::Radio => &mut w.radio,
            Part::Sound => &mut w.sound,
            Part::Video => &mut w.video,
            Part::Jobs => &mut w.jobs,
            Part::Program => &mut w.program,
        } += used;
    }
    w.other = (machine - w.radio - w.sound - w.video - w.jobs - w.program).max(0.0);
    w
}

// ---------------------------------------------------------------- warnings

fn gb(n: u64) -> String {
    format!("{:.1}", n as f64 / 1e9)
}

/// Looks at the last five minutes, and at the last ten for the sound.
fn troubles(last: &[Look], video: f64, free: u64, total: u64) -> Vec<Warning> {
    let mut out = vec![];
    let say = |id, text, advice: &str| Warning { id, text, advice: note(advice, &[]) };
    let (bigger, five) = ("lower_the_quality_of_the_video_or_get_a_bigger_server", (ROW as u64 / EVERY.as_secs()) as usize);
    let recent = &last[last.len().saturating_sub(five)..];
    if recent.len() >= five - 2 {
        let mean = |of: fn(&Look) -> f64| recent.iter().map(of).sum::<f64>() / recent.len() as f64;
        let (used, full, stolen) = (mean(|x| x.cpu), mean(|x| x.memory), mean(|x| x.stolen));
        let late: i64 = recent.iter().map(|x| x.late).sum();
        let elsewhere = "write_to_the_provider_or_make_the_video_elsewhere"; // it takes half a core: it can go somewhere else
        if stolen > 10.0 {
            out.push(say(
                "stolen",
                note("the_provider_takes_percent_of_the_processor", &[("percent", &(stolen as i64))]),
                if video > 50.0 { elsewhere } else { "write_to_the_provider_or_change_server" },
            ));
        }
        if used + stolen > 90.0 {
            out.push(say("cpu", note("the_processor_has_been_at_percent", &[("percent", &(used as i64))]), bigger));
        }
        if full > 93.0 {
            out.push(say("memory", note("the_memory_is_almost_over", &[("percent", &(full as i64))]), bigger));
        }
        if late > 300 {
            out.push(say("late", note("the_video_lost_n_frames", &[("n", &late)]), bigger)); // ten seconds of video
        }
    }
    let (holes, why) = why_holes(last);
    if holes >= 3 {
        out.push(Warning { id: "holes", text: note("the_sound_stopped_n_times", &[("n", &holes)]), advice: why });
    }
    if total > 0 && (free < 1_000_000_000 || free < total / 50) {
        out.push(say("disk", note("n_gb_free_on_the_disk", &[("free", &gb(free)), ("total", &gb(total))]), "when_the_disk_is_full_everything_stops"));
    }
    out
}

/// How many times the sound stopped, and what the server was going through in those moments.
fn why_holes(l: &[Look]) -> (i64, String) {
    let (mut holes, mut disk, mut busy, mut stuck) = (0, 0, 0, 0f64);
    for (i, x) in l.iter().enumerate().filter(|(_, x)| x.holes > 0) {
        holes += x.holes;
        let wait = x.stuck + if i > 0 { l[i - 1].stuck } else { 0.0 }; // the hole is counted when it ends
        if wait >= 1.0 {
            disk += x.holes;
            stuck = stuck.max(wait);
        } else if x.cpu + x.stolen > 85.0 || x.stolen > 10.0 {
            busy += x.holes;
        }
    }
    let why = match () {
        () if disk * 2 > holes => note("the_disk_of_the_server_did_not_answer", &[("seconds", &(stuck.round() as i64))]),
        () if busy * 2 > holes => note("the_processor_had_too_much_to_do", &[]),
        () => note("look_at_the_logs_of_the_station", &[]),
    };
    (holes, why)
}

impl Vitals {
    /// How much of the processor is taken by what cannot wait, in percent.
    pub(crate) fn cannot_wait(&self) -> f64 {
        let v = self.0.lock().unwrap();
        v.last.last().map_or(0.0, |l| l.cpu - v.work.jobs / crate::cores() as f64)
    }

    /// How busy the processor was lately, in percent, or since the computer was turned on.
    pub(crate) fn busy(&self, lately: Duration) -> f64 {
        let v = self.0.lock().unwrap();
        let n = (lately.as_secs() / EVERY.as_secs()) as usize;
        let last = &v.last[v.last.len().saturating_sub(n)..];
        if last.is_empty() {
            let m = Machine::now();
            return if m.total > 0.0 { m.busy / m.total * 100.0 } else { 100.0 };
        }
        last.iter().map(|x| x.cpu).sum::<f64>() / last.len() as f64
    }
}

impl App {
    /// Runs as long as the program does.
    pub(crate) async fn watch_vitals(self: std::sync::Arc<Self>) {
        let mut each = tokio::time::interval(EVERY);
        each.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Delay);
        loop {
            each.tick().await;
            self.look().await;
        }
    }

    /// Measures what changed since the last time.
    async fn look(&self) {
        let running = self.running();
        let ask = running.iter().map(|e| async move {
            let s = e.ask::<State>(&Question::Status).await?.0;
            Some((e.id, Trouble { holes: s.holes, silent: s.silent as f64 / 1000.0, dropped: s.dropped, late: e.video_late() }))
        });
        let said: HashMap<i64, Trouble> = futures_util::future::join_all(ask).await.into_iter().flatten().collect();
        let pressure = || disk_waits(&std::fs::read_to_string("/proc/pressure/io").unwrap_or_default());
        let Ok((parts, machine, m, stuck)) = tokio::task::spawn_blocking(move || (programs(), Machine::now(), memory(), pressure())).await else { return };
        let of = |k: &str| m.get(k).copied().unwrap_or(0) as f64;
        let now = Time::now();
        let mut s = Vital { moment: Time::from_unix(now.unix() / ROW * ROW), samples: 1, ..Default::default() };
        if of("MemTotal") > 0.0 {
            s.memory = 100.0 * (1.0 - of("MemAvailable") / of("MemTotal"));
        }
        let over = {
            let mut v = self.vitals.0.lock().unwrap();
            let mut new = Trouble::default();
            for (id, t) in &said {
                // A station seen for the first time may have been playing for days.
                let was = v.stations.get(id).copied().unwrap_or(if v.at.is_none() { *t } else { Trouble::default() });
                new.add(&t.since(&was));
            }
            v.stations.extend(said);
            v.trouble.add(&new);
            let dt = v.at.map_or(0.0, |t| t.elapsed().as_secs_f64());
            let mut over = None;
            let all = machine.total - v.machine.total;
            if dt > 1.0 && all > 0.0 {
                s.cpu = (machine.busy - v.machine.busy) / all * 100.0;
                (s.cpu_max, s.stolen) = (s.cpu, (machine.stolen - v.machine.stolen) / all * 100.0);
                (s.holes, s.silent, s.dropped, s.late) = (new.holes, new.silent, new.dropped, new.late);
                v.work = share(&parts, &v.parts, dt, s.cpu * cores() as f64);
                let look = Look { vital: s.clone(), stuck: (stuck - v.stuck).max(0.0) };
                v.last.push(look);
                let old = v.last.len().saturating_sub((2 * ROW as u64 / EVERY.as_secs()) as usize);
                v.last.drain(..old);
                if v.now.samples > 0 && v.now.moment != s.moment {
                    over = Some(std::mem::take(&mut v.now));
                }
                v.now = mix(&v.now, &s);
            }
            (v.at, v.machine, v.stuck) = (Some(Instant::now()), machine, stuck);
            v.parts = parts.into_iter().map(|(id, p)| (id, p.seconds)).collect();
            over
        };
        if let Some(v) = over {
            self.save_vital(&v).await.noted("how the server was");
        }
        self.warn_vitals().await;
    }

    /// Adds to the row of those five minutes: the server may have been restarted halfway.
    async fn save_vital(&self, v: &Vital) -> Result<()> {
        if v.samples == 0 || self.passive() {
            return Ok(());
        }
        let mean = |c: &str| format!("{c} = (vitals.{c} * vitals.samples + excluded.{c} * excluded.samples) / (vitals.samples + excluded.samples)");
        let sum = |c: &str| format!("{c} = vitals.{c} + excluded.{c}");
        let sql = format!(
            "INSERT INTO vitals (moment, samples, cpu, cpu_max, stolen, memory, late, holes, silent, dropped)
            VALUES ($1, $2, $3::float8, $4::float8, $5::float8, $6::float8, $7, $8, $9::float8, $10)
            ON CONFLICT (moment) DO UPDATE SET {}, {}, {}, cpu_max = GREATEST(vitals.cpu_max, excluded.cpu_max), {}, {}, {}, {}, {}",
            mean("cpu"),
            mean("stolen"),
            mean("memory"),
            sum("late"),
            sum("holes"),
            sum("silent"),
            sum("dropped"),
            sum("samples")
        );
        self.db.run(&sql, &[&v.moment, &v.samples, &v.cpu, &v.cpu_max, &v.stolen, &v.memory, &v.late, &v.holes, &v.silent, &v.dropped]).await?;
        self.db.run("DELETE FROM vitals WHERE moment < $1", &[&v.moment.days(-DAYS)]).await?;
        Ok(())
    }

    /// Saves what there is before the end.
    pub(crate) async fn keep_vital(&self) {
        let v = std::mem::take(&mut self.vitals.0.lock().unwrap().now);
        self.save_vital(&v).await.noted("how the server was");
    }

    /// The history: every five minutes for a day, every hour for more.
    pub async fn vitals(&self, days: i64) -> Result<Vec<Vital>> {
        let days = days.clamp(1, DAYS);
        let step = if days > 1 { "date_trunc('hour', moment)" } else { "moment" };
        let sql = format!(
            "SELECT {step}, (sum(cpu * samples) / sum(samples))::float8, max(cpu_max)::float8, (sum(stolen * samples) / sum(samples))::float8,
            (sum(memory * samples) / sum(samples))::float8, sum(late)::bigint, sum(holes)::bigint, sum(silent)::float8, sum(dropped)::bigint
            FROM vitals WHERE moment >= $1 GROUP BY 1 ORDER BY 1"
        );
        let row = |r: &data::Row| Vital {
            moment: r.get(0),
            cpu: r.get(1),
            cpu_max: r.get(2),
            stolen: r.get(3),
            memory: r.get(4),
            late: r.get(5),
            holes: r.get(6),
            silent: r.get(7),
            dropped: r.get(8),
            ..Default::default()
        };
        let mut out: Vec<Vital> = self.db.rows(&sql, &[&Time::now().days(-days)]).await?.iter().map(row).collect();
        let n = self.vitals.0.lock().unwrap().now.clone();
        if n.samples == 0 {
            return Ok(out);
        }
        let hour = n.moment.unix() / 3600 * 3600;
        match out.last_mut().filter(|x| x.moment == n.moment || days > 1 && x.moment.unix() == hour) {
            // These five minutes are not over.
            Some(x) => {
                x.cpu_max = x.cpu_max.max(n.cpu_max);
                (x.late, x.holes, x.silent, x.dropped) = (x.late + n.late, x.holes + n.holes, x.silent + n.silent, x.dropped + n.dropped);
            }
            None => out.push(n),
        }
        Ok(out)
    }

    /// Which part of OpenRegia is using the processor.
    pub fn work(&self) -> Work {
        self.vitals.0.lock().unwrap().work
    }

    /// The ones to show now.
    pub fn warnings(&self) -> Vec<Warning> {
        let (free, total, _) = disk(&self.cfg.data).unwrap_or_default();
        let mut out = {
            let v = self.vitals.0.lock().unwrap();
            troubles(&v.last, v.work.video, free, total)
        };
        let n = self.leaving.stuck();
        if n > 0 {
            out.push(Warning {
                id: "waiting",
                text: note("the_storage_of_the_recordings_does_not_answer", &[("n", &n)]),
                advice: note("the_files_are_safe_and_leave_by_themselves", &[]),
            });
        }
        out.extend(self.backup_trouble());
        out.extend(self.cert_trouble());
        out
    }

    /// Writes to who looks after the server: once, and again only if it comes back after a quarter of an hour of calm.
    async fn warn_vitals(&self) {
        let list = self.warnings();
        let new: Vec<Warning> = {
            let mut v = self.vitals.0.lock().unwrap();
            for id in v.told.clone() {
                if list.iter().any(|w| w.id == id) {
                    v.well.remove(id);
                } else if v.well.entry(id).or_insert_with(Instant::now).elapsed() > Duration::from_secs(900) {
                    v.told.remove(id);
                    v.well.remove(id);
                }
            }
            list.into_iter().filter(|w| v.told.insert(w.id)).collect()
        };
        for w in new {
            tracing::warn!(what = w.id, text = i18n::show("en", &w.text), "the server is in trouble");
            if !self.passive() {
                self.tell(0, "logs", move |lang| format!("🌡️ {}\n{}", i18n::show(lang, &w.text), i18n::show(lang, &w.advice))).await;
            }
        }
    }

    // ------------------------------------------------------------ for Prometheus

    /// The state of the server, the way Prometheus reads it.
    pub async fn metrics(&self) -> String {
        let mut b = String::new();
        let head = |b: &mut String, name: &str, kind: &str, help: &str| {
            let _ = writeln!(b, "# HELP openregia_{name} {help}\n# TYPE openregia_{name} {kind}");
        };
        let one = |b: &mut String, name: &str, kind: &str, help: &str, v: f64| {
            head(b, name, kind, help);
            let _ = writeln!(b, "openregia_{name} {v}");
        };
        head(&mut b, "info", "gauge", "The version that is running.");
        let _ = writeln!(b, "openregia_info{{version={}}} 1", label(crate::VERSION));
        one(&mut b, "uptime_seconds", "gauge", "Time since OpenRegia started.", self.started.ago());
        let m = Machine::now();
        one(&mut b, "machine_cpu_busy_seconds_total", "counter", "Time the cores of the machine spent working, added together.", m.busy);
        one(&mut b, "machine_cpu_stolen_seconds_total", "counter", "Time the cores waited because the provider had given them to other customers.", m.stolen);
        one(&mut b, "machine_cpu_seconds_total", "counter", "Time the cores of the machine have been on, added together.", m.total);
        one(&mut b, "machine_cores", "gauge", "Cores of the machine.", cores() as f64);
        let mem = memory();
        if let (Some(all), Some(free)) = (mem.get("MemTotal"), mem.get("MemAvailable")) {
            one(&mut b, "machine_memory_used_bytes", "gauge", "Memory in use on the machine.", all.saturating_sub(*free) as f64);
            one(&mut b, "machine_memory_bytes", "gauge", "Memory of the machine.", *all as f64);
        }
        if let Some((free, total, _)) = disk(&self.cfg.data) {
            one(&mut b, "disk_free_bytes", "gauge", "Free space where OpenRegia keeps its files.", free as f64);
            one(&mut b, "disk_bytes", "gauge", "Space where OpenRegia keeps its files.", total as f64);
        }
        let (w, t) = {
            let v = self.vitals.0.lock().unwrap();
            (v.work, v.trouble)
        };
        head(&mut b, "work_cores", "gauge", "Cores used by each part, in the last ten seconds.");
        for (part, v) in [("radio", w.radio), ("sound", w.sound), ("video", w.video), ("jobs", w.jobs), ("openregia", w.program), ("other", w.other)] {
            let _ = writeln!(b, "openregia_work_cores{{part=\"{part}\"}} {:.4}", v / 100.0);
        }
        one(&mut b, "sound_holes_total", "counter", "Times the sound of a station stopped for a second or more.", t.holes as f64);
        one(&mut b, "sound_holes_seconds_total", "counter", "How long it stopped, added together.", t.silent);
        one(&mut b, "listeners_dropped_total", "counter", "Listeners disconnected because their connection could not keep up.", t.dropped as f64);
        let mut all = self.engines();
        all.sort_by_key(|e| e.id);
        let mut each = |name: &str, kind: &str, help: &str, v: &dyn Fn(&crate::Engine) -> f64| {
            head(&mut b, name, kind, help);
            for e in &all {
                let _ = writeln!(b, "openregia_{name}{{station={}}} {}", label(&e.st().short_name), v(e));
            }
        };
        let yes = |b: bool| if b { 1.0 } else { 0.0 };
        each("station_on_air", "gauge", "1 when the station is broadcasting.", &|e| yes(e.running()));
        each("station_live", "gauge", "1 during a live show.", &|e| yes(e.live().is_some()));
        each("station_listeners", "gauge", "People listening.", &|e| self.hub.count(e.id).total as f64);
        each("station_restarts", "gauge", "Times the audio engine started again by itself.", &|e| e.status().restarts as f64);
        each("video_frames_late_total", "counter", "Frames of the video skipped because the processor could not keep up.", &|e| e.video_late() as f64);
        head(&mut b, "live_video_on_air", "gauge", "1 when a platform is receiving the live video.");
        for e in &all {
            for (id, platform, on) in e.lives_on_air().await {
                let _ = writeln!(b, "openregia_live_video_on_air{{station={},platform={},live=\"{id}\"}} {}", label(&e.st().short_name), label(&platform), yes(on));
            }
        }
        b
    }
}

/// A value between quotes, as Prometheus wants it.
fn label(s: &str) -> String {
    format!("\"{}\"", s.replace('\\', "\\\\").replace('"', "\\\"").replace('\n', "\\n"))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_machine() {
        let m = Machine::read("cpu  100 0 50 800 40 0 10 200 0 0\n");
        assert_eq!(m, Machine { busy: 1.6, stolen: 2.0, total: 12.0 });
        assert!(Machine::now().total > 0.0);
        assert!(programs().values().any(|p| p.part == Part::Program));
    }

    #[test]
    fn who_does_what() {
        assert_eq!(program_part(&["/usr/bin/ffmpeg", "-i"], true, 0), Part::Radio);
        assert_eq!(program_part(&["ffmpeg", "-i"], false, 0), Part::Video);
        assert_eq!(program_part(&["nice", "-n"], false, 19), Part::Jobs);
        assert_eq!(program_part(&["openregia", "control"], false, 0), Part::Program);
        assert_eq!((thread_part("encoder"), thread_part("engine")), (Part::Sound, Part::Radio));
        let now = HashMap::from([
            (1, Program { part: Part::Radio, seconds: 5.0 }),
            (2, Program { part: Part::Jobs, seconds: 1.0 }),
            (3, Program { part: Part::Sound, seconds: 2.0 }),
        ]);
        let w = share(&now, &HashMap::from([(1, 4.0), (2, 3.0)]), 10.0, 60.0);
        assert_eq!(w, Work { radio: 10.0, jobs: 10.0, sound: 20.0, other: 20.0, ..Default::default() });
    }

    #[test]
    fn counters_that_begin_again() {
        let t = |holes, dropped| Trouble { holes, dropped, ..Default::default() };
        assert_eq!(t(5, 9).since(&t(3, 9)), t(2, 0));
        assert_eq!(t(1, 2).since(&t(3, 9)), t(1, 2));
    }

    #[test]
    fn when_to_worry() {
        let calm = Vital { cpu: 20.0, memory: 40.0, ..Default::default() };
        let of = |v: &Vital, n: usize| troubles(&vec![Look { vital: v.clone(), stuck: 0.0 }; n], 10.0, 50 << 30, 100 << 30).iter().map(|w| w.id).collect::<Vec<_>>();
        assert!(of(&calm, 60).is_empty());
        let hot = Vital { cpu: 85.0, stolen: 12.0, memory: 95.0, late: 20, holes: 1, ..Default::default() };
        assert_eq!(of(&hot, 60), ["stolen", "cpu", "memory", "late", "holes"]);
        assert_eq!(of(&hot, 5), ["holes"]); // it is too early to say
        assert_eq!(troubles(&[], 0.0, 900_000_000, 40 << 30)[0].id, "disk");
        assert_eq!(troubles(&[], 0.0, 0, 0), []);
    }

    #[test]
    fn why_it_stopped() {
        let of = |holes, stuck, cpu, stolen| Look { vital: Vital { holes, cpu, stolen, ..Default::default() }, stuck };
        let (calm, hole, slow) = (of(0, 0.0, 40.0, 3.0), of(1, 0.0, 40.0, 3.0), of(1, 7.3, 40.0, 3.0));
        let (full, taken) = (of(1, 0.0, 92.0, 3.0), of(1, 0.0, 40.0, 22.0));
        let before = of(0, 4.0, 40.0, 3.0); // the disk stopped at the end of a look, the sound came back in the next one
        for (name, l, n, says) in [
            ("nothing", vec![&calm, &calm], 0, ""),
            ("the disk", vec![&calm, &slow, &calm, &slow, &calm, &hole], 3, "the_disk_of"),
            ("the disk, a moment before", vec![&before, &hole, &calm, &before, &hole], 2, "the_disk_of"),
            ("the processor", vec![&full, &calm, &taken, &calm, &hole], 3, "the_processor_had"),
            ("something else", vec![&hole, &calm, &hole, &slow, &hole], 4, "look_at_the_logs"),
            ("a disk that works hard hurts nobody", vec![&of(0, 9.0, 40.0, 3.0), &calm, &hole, &hole, &hole], 3, "look_at_the_logs"),
        ] {
            let (got, why) = why_holes(&l.into_iter().cloned().collect::<Vec<_>>());
            assert!(got == n && why.contains(says), "{name}: {got}, {why}");
        }
        assert_eq!(disk_waits("some avg10=0.00 avg60=0.00 avg300=0.12 total=2500000\nfull avg10=0.00 total=7"), 2.5);
        assert_eq!(disk_waits(""), 0.0);
    }

    #[test]
    fn labels() {
        assert_eq!(label("a \"b\"\\\n"), "\"a \\\"b\\\"\\\\\\n\"");
    }
}
