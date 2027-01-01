//! A station without a clock: hours of radio in a few seconds, and always the same result.

use sound::fade::Shape;
use sound::line::{Arrival, line};
use sound::mixer::{Crossfade, Place};
use sound::{Engine, Event, Frame, RATE, Settings, Track, frames, power, to_db};
use std::path::PathBuf;

/// A folder that goes away at the end of a test.
struct Folder(PathBuf);

impl Folder {
    fn new(name: &str) -> Folder {
        let p = std::env::temp_dir().join(format!("sound-{name}-{}", std::process::id()));
        std::fs::create_dir_all(&p).unwrap();
        Folder(p)
    }

    /// A tone as a WAV file: every track of a test has a frequency of its own.
    fn tone(&self, name: &str, hz: f64, level: f64, seconds: f64) -> String {
        let pcm: Vec<[i16; 2]> = (0..frames(seconds)).map(|i| [(level * 32767.0 * (std::f64::consts::TAU * hz * i as f64 / RATE as f64).sin()) as i16; 2]).collect();
        self.wav(name, &pcm)
    }

    fn wav(&self, name: &str, pcm: &[[i16; 2]]) -> String {
        let path = self.0.join(name);
        sound::ad::write_wav(&path, 0, pcm, 0).unwrap();
        path.to_string_lossy().into_owned()
    }
}

impl Drop for Folder {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(&self.0);
    }
}

/// How loud a frequency is in some sound, from 0 to 1.
fn level(sound: &[Frame], hz: f64) -> f64 {
    let (mut re, mut im) = (0.0, 0.0);
    for (i, f) in sound.iter().enumerate() {
        let (s, c) = (std::f64::consts::TAU * hz * i as f64 / RATE as f64).sin_cos();
        re += f[0] as f64 * c;
        im += f[0] as f64 * s;
    }
    2.0 * (re * re + im * im).sqrt() / sound.len() as f64
}

struct Radio {
    engine: Engine,
    queue: Vec<Track>,
    sound: Vec<Frame>,
    events: Vec<(f64, Event)>,
}

impl Radio {
    fn new(settings: Settings, queue: Vec<Track>) -> Radio {
        Radio { engine: Engine::new(settings, true), queue, sound: vec![], events: vec![] }
    }

    fn play(&mut self, seconds: f64) -> &mut Self {
        let end = self.sound.len() + frames(seconds);
        while self.sound.len() < end {
            let mut block = [[0.0; 2]; 441];
            let mut events = vec![];
            self.engine.render(&mut block, &mut events);
            for e in events {
                if let Event::Want(n) = e {
                    let next = if self.queue.is_empty() { None } else { Some(self.queue.remove(0)) };
                    self.engine.load(n, next);
                } else {
                    self.events.push((self.sound.len() as f64 / RATE as f64, e));
                }
            }
            self.sound.extend_from_slice(&block);
        }
        self
    }

    fn at(&self, from: f64, long: f64) -> &[Frame] {
        &self.sound[frames(from)..frames(from + long)]
    }

    /// When every track went on air, in seconds.
    fn began(&self) -> Vec<(i64, f64)> {
        let on = |e: &Event| match e {
            Event::OnAir { at, id: Some(id), .. } => Some((*id, (*at as f64 / RATE as f64 * 1000.0).round() / 1000.0)),
            _ => None,
        };
        self.events.iter().filter_map(|(_, e)| on(e)).collect()
    }
}

fn track(id: i64, file: String) -> Track {
    Track { id, file, title: format!("Track {id}"), ..Track::default() }
}

#[track_caller]
fn close(a: f64, b: f64, by: f64) {
    assert!((a - b).abs() <= by, "{a} instead of {b}");
}

#[test]
fn tracks_overlap_as_asked() {
    let d = Folder::new("overlap");
    let mut r = Radio::new(
        Settings { seconds: 3.0, ..Settings::default() },
        vec![track(1, d.tone("a.wav", 440.0, 0.5, 10.0)), track(2, d.tone("b.wav", 1000.0, 0.5, 10.0)), track(3, d.tone("c.wav", 3000.0, 0.5, 10.0))],
    );
    r.play(20.0);
    let began = r.began();
    assert_eq!(began.iter().map(|b| b.0).collect::<Vec<_>>(), [1, 2, 3]);
    let start = began[0].1;
    close(began[1].1 - start, 7.0, 0.001);
    close(began[2].1 - start, 14.0, 0.001);
    // Three seconds together: in the first two one rises while the other goes down, as with Liquidsoap.
    let at = began[1].1;
    close(level(r.at(at - 0.2, 0.1), 440.0), 0.5, 0.01);
    close(level(r.at(at + 0.95, 0.1), 1000.0), 0.25, 0.01);
    close(level(r.at(at + 0.95, 0.1), 440.0), 0.25, 0.01);
    close(level(r.at(at + 1.45, 0.1), 440.0), 0.125, 0.01);
    close(level(r.at(at + 2.05, 0.1), 1000.0), 0.5, 0.01);
    close(level(r.at(at + 2.05, 0.1), 440.0), 0.0, 0.001);
}

#[test]
fn without_crossfade_not_a_sample_is_lost() {
    let d = Folder::new("gapless");
    // One long tone cut in two files: if a sample is missing, or too many, a click can be heard where they join.
    let whole: Vec<[i16; 2]> = (0..frames(6.0)).map(|i| [(16000.0 * (std::f64::consts::TAU * 441.0 * i as f64 / RATE as f64).sin()) as i16; 2]).collect();
    let (a, b) = whole.split_at(frames(2.7) + 13);
    let mut r = Radio::new(Settings { crossfade: Crossfade::None, ..Settings::default() }, vec![track(1, d.wav("a.wav", a)), track(2, d.wav("b.wav", b))]);
    r.play(8.0);
    let start = r.sound.iter().position(|f| f[0] != 0.0).unwrap() - 1;
    // The first track rises at the beginning; from there on it is the same as the original.
    for (i, (got, want)) in r.sound[start + frames(2.5)..].iter().zip(&whole[frames(2.5)..]).enumerate() {
        assert!((got[0] - want[0] as f32 / 32768.0).abs() < 2e-4, "sample {i}: {} instead of {}", got[0], want[0] as f32 / 32768.0);
    }
}

#[test]
fn jingles_do_not_fade_and_words_end_over_the_music() {
    let d = Folder::new("jingle");
    let jingle = Track { jingle: true, cross: Some(0.6), ..track(2, d.tone("j.wav", 1000.0, 0.5, 4.0)) };
    let voice = Track { jingle: true, talk: 2.0, cross: Some(2.0), ..track(4, d.tone("v.wav", 700.0, 0.5, 5.0)) };
    let mut r = Radio::new(
        Settings::default(),
        vec![track(1, d.tone("a.wav", 440.0, 0.5, 8.0)), jingle, track(3, d.tone("b.wav", 3000.0, 0.5, 8.0)), voice, track(5, d.tone("c.wav", 5000.0, 0.5, 8.0))],
    );
    r.play(24.0);
    let b = r.began();
    close(b[1].1 - b[0].1, 7.4, 0.001); // it covers little of the track before
    close(level(r.at(b[1].1 + 0.05, 0.1), 1000.0), 0.5, 0.01);
    close(b[2].1 - b[1].1, 3.4, 0.001);
    close(level(r.at(b[2].1 + 0.45, 0.1), 1000.0), 0.5, 0.01);
    close(level(r.at(b[4].1 + 1.0, 0.1), 700.0), 0.5, 0.02);
    assert!(level(r.at(b[4].1 + 0.9, 0.1), 5000.0) < 0.1, "music under a voice stays low");
    close(level(r.at(b[4].1 + 2.1, 0.1), 5000.0), 0.5, 0.01);
}

/// A long link: it begins over little of the track before, and the next one stays low until its last words.
#[test]
fn many_words_over_the_music() {
    let d = Folder::new("words");
    let voice = Track { jingle: true, talk: 8.0, cross: Some(8.0), cover: Some(2.0), ..track(2, d.tone("v.wav", 700.0, 0.5, 11.0)) };
    let next = Track { cover: Some(8.0), ..track(3, d.tone("b.wav", 3000.0, 0.5, 20.0)) };
    let mut r = Radio::new(Settings::default(), vec![track(1, d.tone("a.wav", 440.0, 0.5, 10.0)), voice, next]);
    r.play(26.0);
    let b = r.began();
    close(b[1].1 - b[0].1, 8.0, 0.001);
    close(b[2].1 - b[1].1, 3.0, 0.001);
    for (at, want) in [(1.0, 0.1), (4.0, 0.1), (6.3, 0.1), (8.1, 0.5)] {
        close(level(r.at(b[2].1 + at, 0.1), 3000.0), want, 0.01);
        close(level(r.at(b[2].1 + at, 0.1), 700.0), if at < 8.0 { 0.5 } else { 0.0 }, 0.01);
    }
    let rises = level(r.at(b[2].1 + 7.5, 0.1), 3000.0);
    assert!(rises > 0.15 && rises < 0.45, "{rises} before the last word");
}

/// A joint that somebody wants longer than the crossfade: the next one has to know too.
#[test]
fn the_shorter_of_two_decides() {
    let d = Folder::new("shorter");
    for (cover, want) in [(None, 3.0), (Some(6.0), 6.0), (Some(1.0), 1.0)] {
        let long = Track { cross: Some(6.0), mix: 6.0, ..track(1, d.tone("a.wav", 440.0, 0.5, 20.0)) };
        let mut r = Radio::new(Settings::default(), vec![long, Track { cover, ..track(2, d.tone("b.wav", 3000.0, 0.5, 20.0)) }]);
        r.play(22.0);
        let b = r.began();
        close(b[1].1 - b[0].1, 20.0 - want, 0.001);
    }
}

#[test]
fn nothing_plays_over_an_ad_that_is_apart() {
    let d = Folder::new("apart");
    let ad = Track { apart: true, cross: Some(0.05), fade_in: Some(0.0), fade_out: Some(0.0), ..track(2, d.tone("ad.wav", 1000.0, 0.5, 4.0)) };
    let mut r = Radio::new(Settings::default(), vec![track(1, d.tone("a.wav", 440.0, 0.5, 8.0)), ad, track(3, d.tone("b.wav", 3000.0, 0.5, 8.0))]);
    r.play(14.0);
    let b = r.began();
    close(b[1].1 - b[0].1, 8.0, 0.001);
    close(b[2].1 - b[1].1, 3.95, 0.001);
    close(level(r.at(b[1].1 + 0.01, 0.1), 440.0), 0.0, 0.001);
    assert!(level(r.at(b[1].1 - 0.5, 0.1), 440.0) < 0.2, "the music fades before it");
    close(level(r.at(b[1].1 + 0.01, 0.1), 1000.0), 0.5, 0.01);
}

#[test]
fn cues_gain_and_fades_of_a_track() {
    let d = Folder::new("cues");
    let mut long: Vec<[i16; 2]> = vec![[0; 2]; frames(1.5)];
    long.extend((0..frames(20.0)).map(|i| [(8192.0 * (std::f64::consts::TAU * 440.0 * i as f64 / RATE as f64).sin()) as i16; 2]));
    let t = Track { from: 1.5, to: 11.5, gain: 6.0206, fade_in: Some(0.0), fade_out: Some(1.0), cross: Some(1.0), ..track(1, d.wav("a.wav", &long)) };
    let mut r = Radio::new(Settings::default(), vec![t, track(2, d.tone("b.wav", 1000.0, 0.5, 5.0))]);
    r.play(14.0);
    let b = r.began();
    close(level(r.at(b[0].1 + 3.0, 0.1), 440.0), 0.5, 0.01);
    close(b[1].1 - b[0].1, 9.0, 0.001);
    close(level(r.at(b[1].1 + 0.45, 0.1), 440.0), 0.25, 0.01);
}

#[test]
fn two_loud_tracks_do_not_overlap_when_smart() {
    let d = Folder::new("smart");
    let mut r = Radio::new(
        Settings { crossfade: Crossfade::Smart, ..Settings::default() },
        vec![track(1, d.tone("a.wav", 440.0, 0.9, 8.0)), track(2, d.tone("b.wav", 1000.0, 0.9, 8.0)), track(3, d.tone("c.wav", 3000.0, 0.2, 8.0))],
    );
    r.play(14.0);
    let b = r.began();
    close(b[1].1 - b[0].1, 8.0, 0.001);
}

#[test]
fn a_skip_goes_to_the_next_at_once() {
    let d = Folder::new("skip");
    let mut r = Radio::new(Settings::default(), vec![track(1, d.tone("a.wav", 440.0, 0.5, 60.0)), track(2, d.tone("b.wav", 1000.0, 0.5, 60.0))]);
    r.play(5.0);
    r.engine.skip();
    r.play(3.0);
    let b = r.began();
    close(b[1].1, 5.0, 0.011);
    close(level(r.at(5.1, 0.05), 1000.0), 0.5, 0.02);
    close(level(r.at(5.5, 0.1), 440.0), 0.0, 0.001);
}

#[test]
fn what_cannot_be_played_is_told_and_skipped() {
    let d = Folder::new("broken");
    std::fs::write(d.0.join("bad.mp3"), b"this is not a song").unwrap();
    let bad = d.0.join("bad.mp3").to_string_lossy().into_owned();
    let mut r = Radio::new(Settings::default(), vec![track(1, bad), track(2, "/nowhere/at/all.mp3".into()), track(3, d.tone("a.wav", 440.0, 0.5, 10.0))]);
    r.play(2.0);
    let failed: Vec<i64> = r.events.iter().filter_map(|(_, e)| if let Event::Failed { id, .. } = e { Some(*id) } else { None }).collect();
    assert_eq!(failed, [1, 2]);
    assert_eq!(r.began()[0].0, 3);
}

fn send(to: &std::sync::mpsc::SyncSender<Arrival>, hz: f64, seconds: f64) {
    to.send(Arrival::Sound((0..frames(seconds)).map(|i| [(0.5 * (std::f64::consts::TAU * hz * i as f64 / RATE as f64).sin()) as f32; 2]).collect())).unwrap();
}

#[test]
fn a_live_show_interrupts_and_the_track_goes_on() {
    let d = Folder::new("live");
    let mut r = Radio::new(Settings::default(), vec![track(1, d.tone("a.wav", 440.0, 0.5, 60.0))]);
    r.play(10.0);
    let (to, l) = line(0.5, 2.0);
    r.engine.set_live(Some(l));
    to.send(Arrival::Began).unwrap();
    to.send(Arrival::Tags(vec![("title".into(), "Morning".into())])).unwrap();
    for _ in 0..50 {
        send(&to, 1000.0, 0.1);
        r.play(0.1);
    }
    assert_eq!(r.engine.status().place, Place::Live);
    close(level(r.at(14.0, 0.1), 1000.0), 0.5, 0.01);
    close(level(r.at(14.0, 0.1), 440.0), 0.0, 0.001);
    r.play(2.0); // the line has a gap: silence, not a song in the middle of a sentence
    assert_eq!(r.engine.status().place, Place::Hold);
    assert!(power(r.at(16.0, 1.0)) < 1e-9);
    to.send(Arrival::Ended).unwrap();
    drop(to);
    r.play(5.0);
    assert_eq!(r.engine.status().place, Place::Tracks);
    close(level(r.at(20.0, 0.1), 440.0), 0.5, 0.01);
    let mine = |e: &Event| matches!(e, Event::OnAir { id: Some(1), .. });
    assert_eq!(r.events.iter().filter(|(_, e)| mine(e)).count(), 2, "it says again what it is playing: {:?}", r.events);
    let left = r.engine.status().remaining;
    r.play(30.0);
    assert!(left.is_none() || left > r.engine.status().remaining);
}

#[test]
fn a_live_show_can_throw_away_what_it_interrupts() {
    let d = Folder::new("noresume");
    let mut r = Radio::new(Settings::default(), vec![track(1, d.tone("a.wav", 440.0, 0.5, 60.0)), track(2, d.tone("b.wav", 3000.0, 0.5, 60.0))]);
    r.engine.set_resume(false);
    r.play(10.0);
    let (to, l) = line(0.5, 2.0);
    r.engine.set_live(Some(l));
    for _ in 0..60 {
        send(&to, 1000.0, 0.1);
        r.play(0.1);
    }
    drop(to);
    r.play(4.0);
    close(level(r.at(19.5, 0.1), 3000.0), 0.5, 0.01);
    assert_eq!(r.began().iter().map(|b| b.0).collect::<Vec<_>>(), [1, 2]);
}

#[test]
fn an_empty_station_plays_what_it_has() {
    let d = Folder::new("empty");
    let list = d.0.join("list.m3u");
    std::fs::write(&list, format!("#EXTM3U\n{}\n", d.tone("e.wav", 2000.0, 0.5, 3.0))).unwrap();
    let s = Settings { emergency: list.to_string_lossy().into_owned(), courtesy: d.tone("c.wav", 700.0, 0.5, 2.0), silence: 4.0, ..Settings::default() };
    let mut r = Radio::new(s, vec![]);
    r.play(20.0);
    close(level(r.at(5.0, 0.1), 700.0), 0.5, 0.01);
    close(level(r.at(14.5, 0.1), 2000.0), 0.5, 0.01);
    r.engine.apply(Settings { silence: 4.0, ..Settings::default() });
    r.queue.push(track(1, d.tone("a.wav", 440.0, 0.5, 3.0)));
    r.play(20.0);
    assert!(r.events.iter().any(|(_, e)| *e == Event::Silence(true)), "nothing at all: the alarm rings");
}

#[test]
fn a_day_of_radio_is_quick_and_never_silent() {
    let d = Folder::new("day");
    let files: Vec<String> = (0..5).map(|i| d.tone(&format!("{i}.wav"), 300.0 + 100.0 * i as f64, 0.5, 180.0 + i as f64)).collect();
    let mut r = Radio::new(Settings::default(), (0..12).map(|i| track(i, files[i as usize % 5].clone())).collect());
    r.play(1.0);
    r.sound.clear();
    let start = std::time::Instant::now();
    r.play(1800.0);
    let took = start.elapsed();
    for (i, s) in r.sound.chunks(4410).enumerate() {
        assert!(to_db(power(s).sqrt()) > -20.0, "a hole at {} s", i as f64 / 10.0);
    }
    println!("half an hour in {took:?}");
    assert_eq!(r.began().len(), 11);
    let _ = Shape::Linear;
}

#[test]
fn another_engine_goes_on_from_the_very_next_sample() {
    let d = Folder::new("goes-on");
    let climb: Vec<[i16; 2]> = (0..frames(40.0)).map(|i| [(12000.0 * (0.03 * i as f64 + 3e-8 * (i * i) as f64).sin()) as i16; 2]).collect();
    let file = d.wav("climb.wav", &climb);
    for processing in [sound::dynamics::Processing::None, sound::dynamics::Processing::Radio] {
        let s = Settings { processing, seconds: 2.0, ..Settings::default() };
        let t = Track { from: 3.0, ..track(1, file.clone()) };
        let mut r = Radio::new(s.clone(), vec![t.clone()]);
        r.play(22.0);
        let (id, at) = r.engine.alone().unwrap();
        assert_eq!(id, 1);
        r.sound.clear();
        r.play(4.0);
        // The same seconds, by an engine that heard the ones before.
        let mut next = Radio::new(s, vec![]);
        next.engine.start_with(Track { from: at - 15.0, ..t });
        next.play(15.0);
        next.sound.clear();
        next.play(4.0);
        let far = r.sound.iter().zip(&next.sound).map(|(a, b)| (a[0] - b[0]).abs()).fold(0.0, f32::max);
        assert!(far < 0.01, "{far}");
    }
}
