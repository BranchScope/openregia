//! The process of a station, as it runs in the real thing: this test plays the part of the control process and of the listeners.

use rustix::fd::OwnedFd;
use sound::encode::Codec;
use sound::{Frame, RATE, Track, decode, frames};
use std::collections::HashMap;
use std::io::{Read, Write};
use std::os::unix::net::UnixStream;
use std::path::{Path, PathBuf};
use std::process::{Child, Command};
use std::sync::mpsc::{Receiver, Sender, channel};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};
use wire::*;

/// This is not a test: it is the station, when the others start it.
#[test]
fn child() {
    if let Ok(folder) = std::env::var("STATION_FOLDER") {
        station::run(Path::new(&folder), 1024).unwrap();
    }
}

struct Process {
    child: Child,
    folder: PathBuf,
}

impl Process {
    fn start(name: &str) -> Process {
        let folder = std::env::temp_dir().join(format!("station-{name}-{}", std::process::id()));
        std::fs::create_dir_all(&folder).unwrap();
        let child = Command::new(std::env::current_exe().unwrap()).args(["child", "--exact", "--nocapture"]).env("STATION_FOLDER", &folder).spawn().unwrap();
        Process { child, folder }
    }

    fn file(&self, name: &str, args: &str) -> String {
        let p = self.folder.join(name).display().to_string();
        let ok = Command::new("sh").args(["-c", &format!("ffmpeg -nostdin -v error -y {args} '{p}'")]).status().unwrap().success();
        assert!(ok, "{args}");
        p
    }

    fn tone(&self, hz: u32, seconds: u32) -> String {
        self.file(&format!("{hz}.mp3"), &format!("-f lavfi -i sine={hz}:r=44100:d={seconds} -af volume=3 -ac 2 -b:a 192k"))
    }

    fn cpu(&self) -> f64 {
        let s = std::fs::read_to_string(format!("/proc/{}/stat", self.child.id())).unwrap();
        let f: Vec<&str> = s.rsplit_once(')').unwrap().1.split_whitespace().collect();
        (f[11].parse::<f64>().unwrap() + f[12].parse::<f64>().unwrap()) / 100.0
    }

    fn memory(&self) -> f64 {
        let s = std::fs::read_to_string(format!("/proc/{}/smaps_rollup", self.child.id())).unwrap();
        s.lines().find(|l| l.starts_with("Pss:")).unwrap().split_whitespace().nth(1).unwrap().parse::<f64>().unwrap() / 1024.0
    }
}

impl Drop for Process {
    fn drop(&mut self) {
        let _ = self.child.kill();
        let _ = self.child.wait();
        let _ = std::fs::remove_dir_all(&self.folder);
    }
}

/// The control process: it answers the questions about what comes next, and writes down everything else.
struct Control {
    out: Outbox,
    news: Receiver<News>,
    answers: Arc<Mutex<HashMap<u32, Sender<Letter>>>>,
    asked: u32,
    visitors: u64,
}

impl Control {
    fn new(p: &Process, tracks: Vec<Track>) -> Control {
        let at = p.folder.join(station::SOCKET);
        let until = Instant::now() + Duration::from_secs(5);
        let s = loop {
            match UnixStream::connect(&at) {
                Ok(s) => break s,
                Err(e) => assert!(Instant::now() < until, "{e}"),
            }
            std::thread::sleep(Duration::from_millis(10));
        };
        let (out, mut inbox) = link(s).unwrap();
        let (to, news) = channel();
        let answers: Arc<Mutex<HashMap<u32, Sender<Letter>>>> = Arc::default();
        let (o, a) = (out.clone(), answers.clone());
        std::thread::spawn(move || {
            let mut next = 0;
            while let Ok(Some(l)) = inbox.next() {
                if l.kind == Kind::Answer {
                    let _ = a.lock().unwrap().remove(&l.id).map(|t| t.send(l));
                    continue;
                }
                let n: News = l.read().unwrap();
                if let News::Want(turn) | News::Hello { want: Some(turn), .. } = &n
                    && !tracks.is_empty()
                {
                    o.note(&Order::Track { turn: *turn, track: Some(tracks[next % tracks.len()].clone()) });
                    next += 1;
                }
                let _ = to.send(n);
            }
        });
        Control { out, news, answers, asked: 0, visitors: 0 }
    }

    fn order(&self, o: Order) {
        assert!(self.out.note(&o));
    }

    fn wait<T>(&self, what: &str, mut f: impl FnMut(News) -> Option<T>) -> T {
        let until = Instant::now() + Duration::from_secs(15);
        loop {
            let n = self.news.recv_timeout(until.saturating_duration_since(Instant::now())).unwrap_or_else(|_| panic!("nothing came: {what}"));
            if let Some(v) = f(n) {
                return v;
            }
        }
    }

    fn ask(&mut self, q: Question) -> Letter {
        self.asked += 1;
        let (tx, rx) = channel();
        self.answers.lock().unwrap().insert(self.asked, tx);
        self.out.send(Kind::Question, self.asked, &q, vec![], vec![]);
        rx.recv_timeout(Duration::from_secs(10)).expect("no answer")
    }

    fn listen(&mut self, mut v: Visitor) -> UnixStream {
        let (mine, theirs) = socket_pair().unwrap();
        self.visitors += 1;
        v.id = self.visitors;
        self.out.send(Kind::Note, 0, &Order::Listen(v), b"HELLO\r\n\r\n".to_vec(), vec![OwnedFd::from(theirs)]);
        mine
    }
}

fn config(p: &Process) -> Config {
    let mount = |name: &str, codec, kbps, sleeps| Mount { name: name.into(), codec, kbps, sleeps, from: None, own: name.into(), tone: Default::default() };
    let mut c = Config { station: 1, name: "Test".into(), reserve: 2.0, live_reserve: 1.0, ..Default::default() };
    c.sound.seconds = 1.0;
    c.mounts = vec![
        mount("radio.mp3", Codec::Mp3, 128, false),
        mount("aac", Codec::Aac, 96, true),
        mount("opus", Codec::Opus, 96, true),
        mount("flac", Codec::Flac, 0, true),
        mount("ogg", Codec::Ogg, 128, true),
    ];
    c.hls = Some(Hls { seconds: 2.0, list: 5, low: true, sleeps: true, qualities: vec![("hi".into(), 128), ("lo".into(), 48)], tone: Default::default() });
    c.past = Some(Past { mount: "radio.mp3".into(), seconds: 60.0, folder: p.folder.join("past").display().to_string() });
    c
}

fn track(id: i64, file: String, title: &str) -> Track {
    Track { id, file, title: title.into(), artist: "Somebody".into(), ..Default::default() }
}

/// Listens for some seconds, and gives back what a player would hear.
fn hear(s: &mut UnixStream, seconds: f64, kind: &str) -> Vec<Frame> {
    let mut hello = [0; 9];
    s.read_exact(&mut hello).unwrap();
    assert_eq!(&hello, b"HELLO\r\n\r\n");
    hear_on(s, seconds, kind)
}

fn hear_on(s: &mut UnixStream, seconds: f64, kind: &str) -> Vec<Frame> {
    s.set_read_timeout(Some(Duration::from_secs(8))).unwrap();
    let mut d = decode::open_stream(s.try_clone().unwrap(), kind).unwrap();
    let mut out = vec![];
    while out.len() < frames(seconds) && d.more(&mut out).unwrap() {}
    assert!(out.len() >= frames(seconds), "{kind}: only {} s", out.len() as f64 / RATE as f64);
    out
}

/// The frequency that is heard most, from the times it goes through zero.
fn pitch(s: &[Frame]) -> f64 {
    let ups = s.windows(2).filter(|w| w[0][0] < 0.0 && w[1][0] >= 0.0).count();
    ups as f64 * RATE as f64 / s.len() as f64
}

/// Milliseconds without sound, at most, in one go.
fn hole(s: &[Frame]) -> f64 {
    let (mut most, mut now) = (0, 0);
    for f in s {
        now = if f[0].abs() < 1e-3 { now + 1 } else { 0 };
        most = most.max(now);
    }
    most as f64 * 1000.0 / RATE as f64
}

#[test]
fn a_station_from_beginning_to_end() {
    let p = Process::start("whole");
    let (a, b) = (p.tone(500, 8), p.tone(1000, 8));
    let mut c = Control::new(&p, vec![track(1, a, "One"), track(2, b, "Two")]);
    c.wait("hello", |n| match n {
        News::Hello { on, since, .. } => {
            assert!(!on && since == 0);
            Some(())
        }
        _ => None,
    });
    c.order(Order::Config(Box::new(config(&p))));
    let start = Instant::now();
    c.order(Order::Air(true));
    let id = c.wait("the first track", |n| match n {
        News::OnAir { id, tags, .. } if id.is_some() => Some((id, tags.iter().find(|t| t.0 == "title").unwrap().1.clone())),
        _ => None,
    });
    println!("first track on air after {:?}", start.elapsed());
    assert_eq!(id, (Some(1), "One".to_string()));

    // Every address, and what is inside.
    std::thread::sleep(Duration::from_secs(3));
    let play = Instant::now();
    let mut s = c.listen(Visitor { mount: "radio.mp3".into(), burst: 2.0, ..Default::default() });
    let mut one = [0; 1024];
    s.read_exact(&mut one).unwrap();
    println!("sound {:?} after the listener came", play.elapsed());
    drop(s);
    let joined: Vec<_> = [("radio.mp3", "audio/mpeg"), ("aac", "audio/aac"), ("opus", "audio/ogg"), ("flac", "audio/ogg"), ("ogg", "audio/ogg")]
        .into_iter()
        .map(|(m, kind)| {
            let mut s = c.listen(Visitor { mount: m.into(), burst: 2.0, ..Default::default() });
            std::thread::spawn(move || (m, hear(&mut s, 12.0, kind)))
        })
        .collect();
    for j in joined {
        let (m, s) = j.join().unwrap();
        let s = &s[frames(0.2)..];
        let (first, last) = (pitch(&s[..frames(0.5)]), pitch(&s[s.len() - frames(0.5)..]));
        println!("{m}: {first:.0} Hz, then {last:.0} Hz, longest hole {:.1} ms", hole(s));
        assert!([500.0, 1000.0].iter().any(|h| (first - h).abs() < 15.0), "{m}: {first}");
        assert!(hole(s) < 5.0, "{m}: {}", hole(s));
    }

    // Titles inside the sound.
    let mut s = c.listen(Visitor { mount: "radio.mp3".into(), icy: true, ..Default::default() });
    let mut b = vec![0; 9 + 16000 + 256];
    s.read_exact(&mut b).unwrap();
    let block = String::from_utf8_lossy(&b[9 + 16000 + 1..]).into_owned();
    assert!(block.starts_with("StreamTitle='Somebody - "), "{block}");
    drop(s);

    // The automatic quality.
    let ask = |c: &mut Control, name: &str, piece, part| c.ask(Question::File { name: name.into(), piece, part, spot: Default::default() }).bytes;
    let l = String::from_utf8(ask(&mut c, "live.m3u8", None, None)).unwrap();
    assert!(l.contains("hi") && l.contains("lo") && l.contains("BANDWIDTH"), "{l}");
    let hi = l.lines().find(|x| x.contains("hi") && !x.starts_with('#')).unwrap().to_string();
    let from = Instant::now();
    let list = String::from_utf8(ask(&mut c, &hi, None, None)).unwrap();
    println!("automatic quality ready after {:?}", from.elapsed());
    std::thread::sleep(Duration::from_secs(4));
    let list = if list.contains(".m4s") { list } else { String::from_utf8(ask(&mut c, &hi, None, None)).unwrap() };
    assert!(list.contains("#EXT-X-PART"), "{list}");
    let init = list.lines().find_map(|x| x.strip_prefix("#EXT-X-MAP:URI=\"")).unwrap().trim_end_matches('"').to_string();
    let mut whole = ask(&mut c, &init, None, None);
    assert!(whole.len() > 100);
    for f in list.lines().filter(|x| x.ends_with(".m4s")) {
        whole.extend(ask(&mut c, f, None, None));
    }
    let f = p.folder.join("hls.mp4");
    std::fs::write(&f, whole).unwrap();
    let s = decode::all(&f.display().to_string(), 0.0, 60.0).unwrap();
    assert!(s.len() > frames(1.9), "{}", s.len());
    assert!(ask(&mut c, "nothing.m4s", None, None).is_empty());

    // The control process goes away and comes back: whoever listens does not notice.
    let mut s = c.listen(Visitor { mount: "radio.mp3".into(), ip: "1.2.3.4".into(), burst: 1.0, ..Default::default() });
    let first = hear(&mut s, 1.0, "audio/mpeg");
    assert!(!first.is_empty());
    c.out.close();
    drop(c);
    let two = p.folder.join("1000.mp3").display().to_string();
    let mut c = Control::new(&p, vec![track(3, two, "Three")]);
    let there = c.wait("hello again", |n| match n {
        News::Hello { on, present, mounts, now, .. } => {
            assert!(on && mounts.iter().any(|m| m.name == "radio.mp3" && m.online) && now.is_some());
            Some(present)
        }
        _ => None,
    });
    assert!(there.iter().any(|p| p.visitor.ip == "1.2.3.4" && p.bytes > 10000), "{there:?}");
    assert!(hole(&hear_on(&mut s, 3.0, "audio/mpeg")[frames(0.2)..]) < 5.0);
    let id = there.iter().find(|p| p.visitor.ip == "1.2.3.4").unwrap().visitor.id;
    c.order(Order::Recorded { id, record: 77 });
    c.order(Order::Send(vec![id]));
    c.wait("the listener leaves", |n| matches!(n, News::Gone { record: 77, bytes, .. } if bytes > 30000).then_some(()));

    // Going back in time.
    let state: State = c.ask(Question::Status).read().unwrap();
    println!("{state:?}");
    let now = base::Time::now().millis();
    assert!(state.past > 0 && now - state.past > 15000, "{} ms", now - state.past);
    assert_eq!((state.holes, state.dropped), (0, 0));
    let mut s = c.listen(Visitor { mount: "radio.mp3".into(), from: now - 12000, ..Default::default() });
    hear(&mut s, 2.0, "audio/mpeg");
    let l: Vec<Present> = c.ask(Question::Present).read().unwrap();
    let heard = l.iter().find(|p| p.visitor.from > 0).unwrap().heard;
    assert!((heard - (now - 12000)).abs() < 2500, "{} ms", heard - now);
    drop(s);

    // Off, and on again.
    c.order(Order::Air(false));
    c.wait("the address goes off", |n| matches!(n, News::Mount(m) if m.name == "radio.mp3" && !m.online).then_some(()));
    c.order(Order::Air(true));
    c.wait("it comes back", |n| matches!(n, News::OnAir { id: Some(3), .. }).then_some(()));
    c.order(Order::Bye);
    let until = Instant::now() + Duration::from_secs(5);
    let mut p = p;
    while p.child.try_wait().unwrap().is_none() {
        assert!(Instant::now() < until, "it does not end");
        std::thread::sleep(Duration::from_millis(20));
    }
}

#[test]
fn somebody_goes_live() {
    let p = Process::start("live");
    let c = Control::new(&p, vec![track(1, p.tone(500, 60), "Music")]);
    let show = std::fs::read(p.tone(2000, 12)).unwrap();
    c.order(Order::Config(Box::new(config(&p))));
    c.order(Order::Air(true));
    c.wait("music", |n| matches!(n, News::OnAir { id: Some(1), .. }).then_some(()));
    let mut c = c;
    let mut listener = c.listen(Visitor { mount: "radio.mp3".into(), burst: 0.5, ..Default::default() });
    let hearing = std::thread::spawn(move || hear(&mut listener, 19.0, "audio/mpeg"));
    std::thread::sleep(Duration::from_secs(2));
    let (mut mine, theirs) = socket_pair().unwrap();
    let kept = p.folder.join("show.mp3").display().to_string();
    let s = Show { id: 5, kind: "audio/mpeg".into(), patience: 10.0, record: kept.clone(), again: None, note: serde_json::json!({"who": "me"}) };
    let first = 8000;
    c.out.send(Kind::Note, 0, &Order::Live(s), show[..first].to_vec(), vec![OwnedFd::from(theirs)]);
    c.order(Order::LiveTitle(sound::encode::Names { title: "Show".into(), artist: "DJ".into(), ..Default::default() }));
    let send = show[first..].to_vec();
    std::thread::spawn(move || {
        for (i, b) in send.chunks(2400).enumerate() {
            if mine.write_all(b).is_err() {
                return;
            }
            // 192 kbps: 24,000 bytes a second, after a first second all at once.
            if i > 10 {
                std::thread::sleep(Duration::from_millis(100));
            }
        }
    });
    c.wait("the title of the show", |n| matches!(n, News::Mount(m) if m.name == "radio.mp3" && m.title == "DJ - Show").then_some(()));
    c.wait("the show ends", |n| match n {
        News::LiveOver { id, bytes, why, recorded } => {
            assert_eq!((id, why.as_str(), recorded, bytes as usize), (5, "disconnected", true, show.len()));
            Some(())
        }
        _ => None,
    });
    assert_eq!(std::fs::read(&kept).unwrap(), show);
    let s = hearing.join().unwrap();
    let at = |t: f64| pitch(&s[frames(t)..frames(t + 0.5)]);
    let live: f64 = (0..34).filter(|i| (at(*i as f64 / 2.0 + 0.5) - 2000.0).abs() < 60.0).count() as f64 / 2.0;
    println!("{live} s of the show were heard; at the beginning {:.0} Hz, at the end {:.0} Hz", at(0.3), at(18.4));
    assert!(live > 10.0 && (at(0.3) - 500.0).abs() < 15.0 && (at(18.4) - 500.0).abs() < 15.0);
}

/// How much it takes. Alone: cargo test --release -p station --test process -- --ignored --nocapture
#[test]
#[ignore = "it measures, and wants a quiet computer"]
fn how_much_it_takes() {
    let p = Process::start("cost");
    let mut c = Control::new(&p, vec![track(1, p.tone(500, 60), "One"), track(2, p.tone(1000, 60), "Two")]);
    let mut k = config(&p);
    k.mounts.truncate(1);
    k.hls = None;
    k.past = None;
    c.order(Order::Config(Box::new(k)));
    c.order(Order::Air(true));
    std::thread::sleep(Duration::from_secs(5));
    let mut listeners = vec![];
    for n in [0, 1, 500, 2000] {
        while listeners.len() < n {
            listeners.push(c.listen(Visitor { mount: "radio.mp3".into(), burst: 2.0, ..Default::default() }));
        }
        let mut readers = listeners.iter().map(|l| l.try_clone().unwrap()).collect::<Vec<_>>();
        let stop = Arc::new(std::sync::atomic::AtomicBool::new(false));
        let s2 = stop.clone();
        let reading = std::thread::spawn(move || {
            let mut b = vec![0; 1 << 16];
            readers.iter_mut().for_each(|r| r.set_nonblocking(true).unwrap());
            while !s2.load(std::sync::atomic::Ordering::Relaxed) {
                for r in &mut readers {
                    while r.read(&mut b).is_ok_and(|n| n > 0) {}
                }
                std::thread::sleep(Duration::from_millis(500));
            }
        });
        std::thread::sleep(Duration::from_secs(4));
        let (from, t) = (p.cpu(), Instant::now());
        std::thread::sleep(Duration::from_secs(20));
        println!("{n} listeners: {:.2}% of a core, {:.1} MB", (p.cpu() - from) / t.elapsed().as_secs_f64() * 100.0, p.memory());
        stop.store(true, std::sync::atomic::Ordering::Relaxed);
        reading.join().unwrap();
    }
}
