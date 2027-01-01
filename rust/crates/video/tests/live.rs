//! The whole path with real programs: a sound plays, and the video ends up in a folder, in the calls and at a platform.

use base::Time;
use base::flv::{self, PICTURE, SOUND, Tag};
use bytes::Bytes;
use film::far::{Far, Hello, There, Work};
use film::matching::find;
use film::{Card, Look, Quality, Size};
use std::io::{BufReader, Read, Write};
use std::net::{TcpListener, TcpStream};
use std::os::unix::net::UnixStream;
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};
use std::sync::atomic::{AtomicBool, Ordering::Relaxed};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};
use video::{Clip, Engine, Output, Status, To};

fn sleep(ms: u64) {
    std::thread::sleep(Duration::from_millis(ms));
}

fn run(args: &[&str]) -> String {
    let o = Command::new(args[0]).args(&args[1..]).output().unwrap();
    let said = String::from_utf8_lossy(&o.stdout).into_owned() + &String::from_utf8_lossy(&o.stderr);
    assert!(o.status.success(), "{args:?}: {said}");
    said
}

/// These tests follow the clock, and encode for real: one at a time.
fn one() -> std::sync::MutexGuard<'static, ()> {
    static ONE: std::sync::Mutex<()> = std::sync::Mutex::new(());
    ONE.lock().unwrap_or_else(|e| e.into_inner())
}

fn wait(what: &str, seconds: u64, f: impl Fn() -> bool) {
    let at = Instant::now();
    while !f() {
        assert!(at.elapsed() < Duration::from_secs(seconds), "{what}: not in {seconds} s");
        sleep(20);
    }
    println!("{what}: after {:.1} s", at.elapsed().as_secs_f64());
}

/// A station that plays this sound, over and over, from now on.
fn station(pcm: Vec<u8>) -> video::Engine {
    let (pcm, from) = (Arc::new(pcm), Instant::now());
    Engine::new(Box::new(move || {
        let (mut to, there) = UnixStream::pair().ok()?;
        let pcm = pcm.clone();
        std::thread::spawn(move || {
            const BLOCK: usize = 4410 * 4;
            let blocks = pcm.len() / BLOCK;
            let mut n = from.elapsed().as_millis() as usize / 100;
            loop {
                std::thread::sleep((from + Duration::from_millis(100 * (n as u64 + 1))).saturating_duration_since(Instant::now()));
                if to.write_all(&pcm[n % blocks * BLOCK..][..BLOCK]).is_err() {
                    return;
                }
                n += 1;
            }
        });
        Some(there)
    }))
}

fn quality(w: i32, h: i32) -> Quality {
    Quality { size: Size::new(w, h), video: 700, audio: 96, seconds: true, ..Default::default() }
}

fn output(id: &str, quality: Quality, to: To) -> Output {
    Output { id: id.into(), quality, to, secret: String::new() }
}

fn card(title: &str) -> Card {
    Card { title: title.into(), started: Time::now(), length: 60.0, ..Default::default() }
}

#[test]
fn a_station_seen_everywhere() {
    let _one = one();
    let dir = tempfile::tempdir().unwrap();
    let at = |n: &str| dir.path().join(n);
    let path = |n: &str| at(n).to_str().unwrap().to_string();
    // A track with a video of its own: the picture is black, then white from second 20. The sound changes all the time.
    let clip = path("clip.mp4");
    run(&[
        "ffmpeg",
        "-v",
        "error",
        "-f",
        "lavfi",
        "-i",
        "color=black:s=640x360:r=25:d=20[a];color=white:s=640x360:r=25:d=40[b];[a][b]concat",
        "-f",
        "lavfi",
        "-i",
        "anoisesrc=d=60:c=pink:r=44100:a=0.6,tremolo=f=0.7:d=0.9,lowpass=2500",
        "-c:v",
        "libx264",
        "-preset",
        "ultrafast",
        "-c:a",
        "aac",
        &clip,
    ]);
    run(&["ffmpeg", "-v", "error", "-i", &clip, "-vn", "-af", "volume=0.5", "-f", "s16le", "-ac", "2", "-ar", "44100", &path("sound.raw")]);
    let e = station(std::fs::read(at("sound.raw")).unwrap());
    let started = Time::now();
    let look = Look { station: "Test".into(), ..Default::default() };
    let on = Clip { path: clip.clone(), started, length: 60.0, start: 0.0, sound: false };
    e.show(look, Card { started, ..card("Track") }, Some(on));
    let q = quality(640, 360);
    let (page, calls) = (at("hls"), at("calls"));
    let mut list = vec![
        output("page", q, To::Page(page.clone())),
        Output { secret: "secret".into(), ..output("nobody", q, To::Platform("rtmp://127.0.0.1:9/live/secret".into())) },
        output("platform", q, To::Platform(path("sent.flv"))),
        output("file", q, To::File(at("show.mkv"))),
    ];
    e.set(&list, true);
    sleep(7300);
    list.push(output("calls", q, To::Calls(calls.clone()))); // somebody calls while the encoder is already at work
    e.set(&list, true);
    sleep(20700);
    let st = e.states();
    assert!(["page", "calls", "file", "platform"].iter().all(|id| st[*id].status == Status::OnAir), "{st:?}");
    let s = &st["nobody"];
    assert!(s.status == Status::Failed && !s.error.is_empty() && !s.error.contains("secret"), "{s:?}");
    assert!(e.late() <= 30, "{} pictures skipped", e.late()); // the computers of GitHub stop now and then
    assert_eq!(e.encoders().len(), 1);
    let (beats, n) = e.beats(0);
    assert!(n > 380 && beats.len() == n as usize, "{n} beats");
    let song = e.song().unwrap();
    assert!((song.position - song.at.since(started)).abs() < 0.4, "{} {}", song.position, song.at.since(started));
    for l in std::fs::read_to_string(page.join("video.m3u8")).unwrap().lines() {
        if let Some(d) = l.strip_prefix("#EXTINF:") {
            let d: f64 = d.trim_end_matches(',').parse().unwrap();
            assert!((d - 1.0).abs() < 0.05, "a piece lasts {d} seconds, not one");
        }
    }
    // A platform that trusts the first thing it reads must already know the format of the sound.
    let sent = std::fs::read(at("sent.flv")).unwrap();
    let mut r = &sent[flv::OPENING.len()..];
    let first: Vec<Tag> = (0..20).map(|_| flv::read(&mut r).unwrap()).collect();
    let s = first.iter().find(|t| t.kind() == SOUND).unwrap().content(); // AAC-LC, 48 kHz, stereo
    assert!(s.len() >= 4 && s[1..4] == [0, 0x11, 0x90], "the sound does not begin with its format: {s:?}");
    assert!(first.iter().find(|t| t.kind() == PICTURE).unwrap().setup(), "the pictures do not begin with their format");
    for (from, codec) in [(&page, "aac"), (&calls, "opus")] {
        let mut list: Vec<PathBuf> = std::fs::read_dir(from).unwrap().map(|f| f.unwrap().path()).filter(|p| p.extension().is_some_and(|e| e == "ts")).collect();
        assert!(list.len() >= 5, "{} segments", list.len());
        let number = |p: &Path| p.file_stem().unwrap().to_str().unwrap().split_once('_').unwrap().1.parse::<u32>().unwrap();
        list.sort_by_key(|p| number(p));
        let all = from.with_extension("ts");
        std::fs::write(&all, list.iter().flat_map(|p| std::fs::read(p).unwrap()).collect::<Vec<u8>>()).unwrap();
        let told = run(&["ffprobe", "-v", "error", "-show_entries", "stream=codec_name,width,height,r_frame_rate,sample_rate", "-of", "csv=p=0", all.to_str().unwrap()]);
        assert!(told.contains(codec) && told.contains("640,360"), "{told}");
        in_time(dir.path(), &clip, all.to_str().unwrap());
    }
    e.close();
    let told = run(&["ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", &path("show.mkv")]);
    assert!(told.trim().parse::<f64>().unwrap() > 20.0, "{told}");
    assert!(!page.exists(), "the folder of the page stays");
    assert_eq!(e.song(), None);
}

/// Looks at the brightness of each picture, and at the sound: what they show and what they say must go together.
fn in_time(dir: &Path, clip: &str, all: &str) {
    // Where the picture turns white must be where second 20 of the sound is heard.
    let white = run(&["ffmpeg", "-hide_banner", "-nostats", "-i", all, "-map", "0:v", "-vf", "crop=600:200:20:20,blackdetect=d=0.3:pix_th=0.2", "-f", "null", "-"]);
    let seen: f64 = white.split("black_end:").nth(1).expect("the video of the track never showed up").split_whitespace().next().unwrap().parse().unwrap();
    let raw = |from: &[&str], name: &str| -> Vec<f32> {
        let to = dir.join(name);
        run(&[&["ffmpeg", "-y", "-v", "error"], from, &["-vn", "-f", "f32le", "-ac", "1", "-ar", "4000", to.to_str().unwrap()]].concat());
        std::fs::read(to).unwrap().chunks_exact(4).map(|b| f32::from_le_bytes([b[0], b[1], b[2], b[3]])).collect()
    };
    let start = |what: &str| -> f64 {
        let told = run(&["ffprobe", "-v", "error", "-select_streams", what, "-show_entries", "stream=start_time", "-of", "csv=p=0", all]);
        told.split_whitespace().next().unwrap().trim_end_matches(',').parse().unwrap()
    };
    let (at, score) = find(&raw(&["-ss", "18", "-t", "4", "-i", clip], "p.raw"), &raw(&["-i", all], "s.raw"));
    let heard = at as f64 / 4000.0 + 2.0 + start("a") - start("v");
    println!("picture at {seen:.3}, sound at {heard:.3}, score {score:.2}");
    assert!((seen - heard).abs() <= 0.09, "picture and sound are {:.0} ms apart", (seen - heard) * 1000.0);
}

/// A platform that refuses the video (an expired key, a live that is over) must not keep the encoder at work. As soon as it accepts
/// again, the video leaves by itself.
#[test]
fn rests_while_nobody_wants_it() {
    let _one = one();
    let addr = TcpListener::bind("127.0.0.1:0").unwrap().local_addr().unwrap();
    let e = Engine::new(Box::new(|| None));
    let url = format!("rtmp://{addr}/live/key");
    e.set(&[output("a", Quality { video: 300, audio: 64, seconds: false, ..quality(320, 180) }, To::Platform(url.clone()))], false);
    let working = || !e.encoders().is_empty();
    wait("it starts", 5, working);
    wait("nobody answers", 15, || e.states()["a"].status == Status::Failed);
    wait("it rests between one try and the next", 25, || !working());
    let mut host = Command::new("ffmpeg").args(["-v", "quiet", "-listen", "1", "-i", &url, "-c", "copy", "-f", "null", "-"]).stdin(Stdio::null()).spawn().unwrap();
    wait("on air when the platform is back", 60, || e.states()["a"].status == Status::OnAir);
    assert!(e.late() <= 30, "{} pictures late", e.late());
    e.close();
    let _ = host.kill();
    let _ = host.wait();
}

struct Visit {
    came: Instant,
    left: Option<Instant>,
    said: Vec<u8>,
}

/// A platform keeps waiting for a stream that vanished: the next one on the same key would find its place taken. So whoever leaves
/// must say so, and only then the next one may come in.
/// A platform that is ffmpeg. In between, someone writes down when each visitor comes, what it says and when it leaves.
fn platform() -> (String, Arc<Mutex<Vec<Visit>>>) {
    let door = TcpListener::bind("127.0.0.1:0").unwrap();
    let url = format!("rtmp://{}/live/key", door.local_addr().unwrap());
    let visits: Arc<Mutex<Vec<Visit>>> = Arc::default();
    let book = visits.clone();
    std::thread::spawn(move || {
        for c in door.incoming() {
            let (mut c, book) = (c.unwrap(), book.clone());
            let i = {
                let mut b = book.lock().unwrap();
                b.push(Visit { came: Instant::now(), left: None, said: vec![] });
                b.len() - 1
            };
            std::thread::spawn(move || {
                let addr = TcpListener::bind("127.0.0.1:0").unwrap().local_addr().unwrap();
                let url = format!("rtmp://{addr}/live/key");
                let mut host =
                    Command::new("ffmpeg").args(["-v", "quiet", "-listen", "1", "-i", &url, "-c", "copy", "-f", "null", "-"]).stdin(Stdio::null()).spawn().unwrap();
                let mut far = (0..100).find_map(|_| TcpStream::connect(addr).inspect_err(|_| sleep(50)).ok()).unwrap();
                let (mut back, mut to) = (far.try_clone().unwrap(), c.try_clone().unwrap());
                std::thread::spawn(move || std::io::copy(&mut back, &mut to));
                let mut b = [0; 8192];
                while let Ok(n @ 1..) = c.read(&mut b) {
                    book.lock().unwrap()[i].said.extend_from_slice(&b[..n]);
                    if far.write_all(&b[..n]).is_err() {
                        break;
                    }
                }
                book.lock().unwrap()[i].left = Some(Instant::now());
                let _ = host.kill();
                let _ = host.wait();
            });
        }
    });
    (url, visits)
}

#[test]
fn says_goodbye() {
    let _one = one();
    let e = Engine::new(Box::new(|| None));
    let (url, visits) = platform();
    let q = quality(320, 180);
    let list = [output("platform", q, To::Platform(url))];
    e.set(&list, false);
    sleep(9000);
    e.set(&[], false);
    e.set(&list, false);
    sleep(6000);
    e.close();
    sleep(200);
    let v = visits.lock().unwrap();
    assert_eq!(v.len(), 2, "visits");
    for v in v.iter() {
        assert!(v.said.windows(12).any(|w| w == b"deleteStream"), "somebody left without a word, after {} bytes", v.said.len());
    }
    assert!(v[1].came >= v[0].left.unwrap(), "the second came in while the first was still there");
}

/// The times of a live fit in 24 days and 20 hours. Before they start again from zero the encoder does, and so does the connection with the
/// platform: it says goodbye, and the live goes on.
#[test]
fn goes_on_for_months() {
    let _one = one();
    let e = Engine::lasting(Box::new(|| None), Duration::from_secs(8));
    let (url, visits) = platform();
    e.set(&[output("platform", quality(320, 180), To::Platform(url))], false);
    sleep(26000);
    e.close();
    sleep(300);
    let v = visits.lock().unwrap();
    assert!(v.len() >= 2, "{} connections", v.len());
    for (i, x) in v.iter().enumerate() {
        assert!(x.said.windows(12).any(|w| w == b"deleteStream"), "connection {i} ended without a word");
        if i > 0 {
            let apart = x.came.checked_duration_since(v[i - 1].left.unwrap()).expect("one after the other");
            assert!(apart < Duration::from_secs(8), "connection {i} came {apart:?} after the one before");
        }
    }
}

/// A connection inside this program. `deaf` makes everything that travels on it disappear, as a cable that was pulled out.
struct Cable {
    far: Arc<Far>,
    deaf: Arc<AtomicBool>,
    made: Arc<std::sync::atomic::AtomicI64>,
}

fn connect(e: &Arc<Engine>, rt: &tokio::runtime::Runtime) -> Cable {
    let (to_far, mut from_server) = tokio::sync::mpsc::channel::<Bytes>(2048);
    let (to_server, mut from_far) = tokio::sync::mpsc::channel::<Bytes>(1024);
    let hello = Hello { name: "Studio".into(), codec: "libx264".into(), ..Default::default() };
    let far = Far::new(hello.clone(), to_far);
    let mut there = There::new(
        &hello,
        to_server,
        |s| s.into(),
        |w| match w {
            Work::Begins(q) => println!("the computer begins {:?}", q.size),
            Work::Ends(q) => println!("the computer ends {:?}", q.size),
            Work::Failed(why) => println!("the computer failed: {why}"),
        },
    );
    let (deaf, made) = (Arc::new(AtomicBool::new(false)), there.made.clone());
    let (mut over, d) = (far.over(), deaf.clone());
    rt.spawn(async move {
        loop {
            tokio::select! {
                b = from_server.recv() => match b {
                    Some(b) if !d.load(Relaxed) => there.received(&b).unwrap(),
                    Some(_) => {}
                    None => return,
                },
                _ = over.wait_for(|o| *o) => return,
            }
        }
    });
    let (it, e2, mut over, d) = (far.clone(), e.clone(), far.over(), deaf.clone());
    rt.spawn(async move {
        loop {
            tokio::select! {
                b = from_far.recv() => match b {
                    Some(b) if !d.load(Relaxed) => it.received(&b).unwrap(),
                    Some(_) => {}
                    None => break,
                },
                _ = over.wait_for(|o| *o) => break,
            }
        }
        e2.served(&it);
    });
    e.serve(far.clone());
    Cable { far, deaf, made }
}

/// A computer makes the video, goes away, comes back, and goes silent: who receives it gets every picture and every piece of sound,
/// one after the other, and can read them all.
fn far(q: Quality) {
    // A beep at the beginning of every second.
    let pcm = (0..44100)
        .flat_map(|i| {
            let v = if i < 8820 { (12000.0 * (std::f64::consts::TAU * 880.0 * i as f64 / 44100.0).sin()) as i16 } else { 0 };
            [v.to_le_bytes(), v.to_le_bytes()].concat()
        })
        .collect();
    let e = Arc::new(station(pcm));
    let rt = tokio::runtime::Runtime::new().unwrap();
    let red = Arc::new(image::RgbaImage::from_pixel(200, 200, image::Rgba([220, 30, 40, 255])));
    let show = |title: &str, accent| {
        let look = Look { station: "Test".into(), accent, bars: true, ..Default::default() };
        e.show(look, Card { artist: "Somebody".into(), cover: Some(red.clone()), ..card(title) }, None);
    };
    show("Far away", [0, 160, 140]);
    let dir = tempfile::tempdir().unwrap();
    let to = |n: &str| output(n, q, To::Platform(dir.path().join(n).to_str().unwrap().to_string() + ".flv"));
    e.set(&[to("a")], false);
    sleep(2000);
    let by = || e.encoders().first().is_some_and(|x| x.by == "Studio");
    assert!(!by() && e.encoders().len() == 1, "by itself, for now");
    let c = connect(&e, &rt);
    wait("the computer makes it", 14, by);
    e.set(&[to("a"), to("b")], false); // this one sees everything that follows
    sleep(4000);
    show("Another one", [200, 60, 40]);
    sleep(2000);
    c.far.leave();
    wait("it goes away", 3, || !by());
    sleep(3000);
    assert!(c.made.load(Relaxed) >= 100, "the computer made {} pictures", c.made.load(Relaxed));
    let c = connect(&e, &rt);
    wait("it is back", 12, by);
    sleep(3000);
    c.deaf.store(true, Relaxed);
    wait("it goes silent", 3, || !by());
    sleep(3000);
    let st = e.states();
    assert_eq!(st["b"].status, Status::OnAir, "{st:?}");
    e.close();
    let flows = std::fs::File::open(dir.path().join("b.flv")).unwrap();
    let mut r = BufReader::new(flows);
    r.read_exact(&mut [0; flv::OPENING.len()]).unwrap();
    let step = 1000.0 / q.fps() as f64;
    let (mut picture, mut sound, mut count) = (None, None, 0);
    while let Ok(p) = flv::read(&mut r) {
        if p.setup() || !matches!(p.kind(), PICTURE | SOUND) || p.content().len() < 6 {
            continue;
        }
        let (last, most) = if p.kind() == PICTURE {
            count += 1;
            (&mut picture, step + 1.01)
        } else {
            (&mut sound, 1024000.0 / q.rate() as f64 + 1.01)
        };
        if let Some(was) = last.replace(p.at()) {
            assert!(p.at() > was && (p.at() - was) as f64 <= most, "kind {} goes from {was} to {} ms", p.kind(), p.at());
        }
    }
    let apart = picture.unwrap() - sound.unwrap();
    assert!(apart.abs() <= 60, "sound and pictures end {apart} ms apart");
    let file = dir.path().join("b.flv");
    let o =
        Command::new("ffmpeg").args(["-v", "error", "-i"]).arg(&file).args(["-map", "0:v", "-map", "0:a", "-f", "null", "-progress", "pipe:1", "-"]).output().unwrap();
    let (out, said) = (String::from_utf8_lossy(&o.stdout), String::from_utf8_lossy(&o.stderr));
    assert!(said.is_empty(), "it cannot be read: {said}");
    assert!(out.contains("drop_frames=0") && out.contains(&format!("frame={count}\n")), "{count} pictures arrived, and not all of them can be seen: {out}");
    println!("{count} pictures, {:.1} s, all of them", count as f64 / q.fps() as f64);
}

#[test]
fn far_away() {
    let _one = one();
    far(Quality { video: 1200, audio: 128, ..quality(640, 360) });
}

#[test]
fn far_away_with_more_pictures() {
    let _one = one();
    far(Quality { video: 1500, audio: 128, seconds: false, frames: 60, rate: 44100, steady: true, ..quality(640, 360) });
}
