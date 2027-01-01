//! What goes in comes out: the sound of every format is decoded again and compared.

use sound::encode::{Codec, Names, Opus, encoder, ogg};
use sound::{Frame, RATE, decode, power, to_db};
use std::path::Path;

fn tone(seconds: usize) -> Vec<[i16; 2]> {
    (0..seconds * RATE)
        .map(|i| {
            [
                (12000.0 * (std::f64::consts::TAU * 441.0 * i as f64 / RATE as f64).sin()) as i16,
                (9000.0 * (std::f64::consts::TAU * 1000.0 * i as f64 / RATE as f64).sin()) as i16,
            ]
        })
        .collect()
}

/// How far some sound is from the original, wherever the encoder put its beginning. dB: the lower, the closer.
fn distance(sound: &[Frame], original: &[[i16; 2]]) -> f64 {
    let want: Vec<Frame> = original.iter().map(|f| f.map(|v| v as f32 / 32768.0)).collect();
    let (from, long) = (RATE, RATE / 2);
    let best = (0..8000.min(sound.len() - from - long))
        .map(|shift| {
            let off: f64 = sound[from + shift..].iter().zip(&want[from..from + long / 8]).map(|(a, b)| ((a[0] - b[0]).powi(2) + (a[1] - b[1]).powi(2)) as f64).sum();
            (off, shift)
        })
        .min_by(|a, b| a.0.total_cmp(&b.0))
        .unwrap()
        .1;
    let off: Vec<Frame> = sound[from + best..from + best + long].iter().zip(&want[from..]).map(|(a, b)| [a[0] - b[0], a[1] - b[1]]).collect();
    to_db((power(&off) / power(&want[from..from + long])).sqrt())
}

fn decoded(name: &str, data: &[u8]) -> Vec<Frame> {
    let path = std::env::temp_dir().join(format!("sound-{}-{name}", std::process::id()));
    std::fs::write(&path, data).unwrap();
    let s = decode::all(path.to_str().unwrap(), 0.0, 1000.0);
    let _ = std::fs::remove_file(&path);
    s.unwrap()
}

fn encoded(codec: Codec, kbps: u32, pcm: &[[i16; 2]]) -> Vec<u8> {
    let (mut e, mut out) = (encoder(codec, kbps).unwrap(), vec![]);
    for b in pcm.chunks(441) {
        e.encode(b, &mut out).unwrap();
    }
    e.settle(&mut out);
    out.into_iter().flat_map(|p| p.data).collect()
}

#[test]
fn every_format_sounds_like_the_original() {
    let pcm = tone(6);
    for (codec, kbps, name, near) in [
        (Codec::Mp3, 192, "a.mp3", -30.0),
        (Codec::Mp3, 320, "b.mp3", -30.0),
        (Codec::Aac, 128, "a.aac", -25.0),
        (Codec::Ogg, 128, "a.ogg", -20.0),
        (Codec::Opus, 128, "a.opus", -20.0),
        (Codec::Flac, 0, "f.ogg", -85.0),
    ] {
        if codec == Codec::Aac && !Path::new("/opt/aac/aac").exists() {
            println!("the program of AAC is not here: not tried");
            continue;
        }
        let data = encoded(codec, kbps, &pcm);
        let rate = data.len() as f64 * 8.0 / 6000.0;
        assert!(kbps == 0 || (rate / kbps as f64) < 1.15 && (codec == Codec::Ogg || rate / kbps as f64 > 0.85), "{codec:?}: {rate:.0} kbps instead of {kbps}");
        let sound = decoded(name, &data);
        assert!(sound.len() > 5 * RATE, "{codec:?}: {} samples", sound.len());
        let far = distance(&sound, &pcm);
        println!("{codec:?} {kbps}: {rate:.0} kbps, {far:.1} dB from the original");
        assert!(far < near, "{codec:?} {kbps}: {far:.1} dB");
    }
}

#[test]
fn a_new_title_does_not_break_the_sound() {
    let pcm = tone(8);
    for (codec, name) in [(Codec::Ogg, "t.ogg"), (Codec::Opus, "t.opus"), (Codec::Flac, "u.ogg")] {
        let (mut e, mut out) = (encoder(codec, 128).unwrap(), vec![]);
        e.title(&Names { title: "First".into(), ..Names::default() }, &mut out).unwrap();
        assert!(out.is_empty());
        for (i, b) in pcm.chunks(441).enumerate() {
            if i == 400 {
                e.title(&Names { title: "Second".into(), artist: "Somebody".into(), ..Names::default() }, &mut out).unwrap();
            }
            e.encode(b, &mut out).unwrap();
        }
        assert_eq!(out.iter().filter(|p| p.head).count(), 2, "{codec:?}");
        for p in &out {
            let mut rest = &p.data[..];
            while !rest.is_empty() {
                rest = &rest[ogg::page(rest).expect("whole pages")..];
            }
        }
        let head = out.iter().rposition(|p| p.head).unwrap();
        assert!(out[head].data.windows(12).any(|w| w == b"TITLE=Second"));
        let all: Vec<u8> = out.iter().flat_map(|p| p.data.iter().copied()).collect();
        let sound = decoded(name, &all);
        assert!(sound.len() > 7 * RATE, "{codec:?}: only {} samples after a new title", sound.len());
        for (i, w) in sound[RATE..7 * RATE].windows(2).enumerate() {
            assert!((w[1][0] - w[0][0]).abs() < 0.06, "{codec:?}: a click of {:.3} at {:.4} s", (w[1][0] - w[0][0]).abs(), 1.0 + i as f64 / RATE as f64);
        }
    }
}

#[test]
fn a_packet_for_each_page_in_calls() {
    let (mut e, mut out) = (Opus::for_calls(sound::RATE).unwrap(), vec![]);
    for b in tone(2).chunks(441) {
        sound::encode::Encoder::encode(&mut e, b, &mut out).unwrap();
    }
    let pages: usize =
        out.iter().filter(|p| !p.head).map(|p| std::iter::successors(Some(&p.data[..]), |r| ogg::page(r).map(|n| &r[n..]).filter(|r| !r.is_empty())).count()).sum();
    assert!((95..=100).contains(&pages), "{pages} pages for two seconds");
}

#[test]
fn aac_leaves_nothing_behind() {
    for (codec, each) in [(Codec::Aac, 1024), (Codec::AacPlus, 2048)] {
        let mut e = encoder(codec, 64).unwrap();
        let mut frames = 0;
        for turn in 1..=5 {
            let mut out = vec![];
            for b in tone(1)[..32 * 1024].chunks(882) {
                e.encode(b, &mut out).unwrap();
            }
            e.settle(&mut out);
            let mut data: Vec<u8> = out.into_iter().flat_map(|p| p.data).collect();
            while !data.is_empty() {
                let long = (data[3] as usize & 3) << 11 | (data[4] as usize) << 3 | data[5] as usize >> 5;
                data.drain(..long);
                frames += 1;
            }
            assert_eq!(frames, turn * 32 * 1024 / each, "{codec:?}");
        }
    }
}

/// What one decoder makes of several streams in a row: some players never begin again with a new one.
fn by_one_decoder(pages: &[u8]) -> Vec<f32> {
    let mut it = opus::Decoder::new(48000, opus::Channels::Stereo).unwrap();
    let (mut sound, mut rest) = (vec![], pages);
    let (mut skip, mut began, mut from) = (0i64, 0i64, 0i64);
    while let Some(n) = ogg::page(rest) {
        let (p, body) = (&rest[..n], 27 + rest[26] as usize);
        let till = i64::from_le_bytes(p[6..14].try_into().unwrap());
        if p[body..].starts_with(b"OpusHead") {
            (skip, began, from) = (u16::from_le_bytes([p[body + 10], p[body + 11]]) as i64, sound.len() as i64, sound.len() as i64);
        } else if !p[body..].starts_with(b"OpusTags") {
            let mut at = body;
            let mut one = vec![];
            for l in &p[27..body] {
                one.extend_from_slice(&p[at..at + *l as usize]);
                at += *l as usize;
                if *l < 255 {
                    let mut out = [0f32; 2 * 5760];
                    let n = it.decode_float(&one, &mut out, false).unwrap();
                    sound.extend(out[..2 * n].chunks(2).map(|f| f[0]));
                    one.clear();
                }
            }
            if p[5] & 4 != 0 {
                sound.truncate((began + till) as usize); // the end of a stream says how long it is
            }
        }
        rest = &rest[n..];
        if skip > 0 && sound.len() as i64 >= from + skip {
            sound.drain(from as usize..(from + skip) as usize);
            (began, skip) = (began - skip, 0);
        }
    }
    sound
}

/// The worst moment of a pure sound: a sample is always twice the cosine of the step times the one before, less the one before that.
fn out_of_tune(sound: &[f32], hz: f64) -> f64 {
    let c = 2.0 * (std::f64::consts::TAU * hz / 48000.0).cos();
    sound.windows(3).map(|w| (w[2] as f64 - c * w[1] as f64 + w[0] as f64).abs()).fold(0.0, f64::max)
}

#[test]
fn an_opus_stream_follows_another_without_a_click() {
    const HZ: f64 = 523.0;
    let pcm: Vec<[i16; 2]> = (0..6 * RATE).map(|i| [(9000.0 * (std::f64::consts::TAU * HZ * i as f64 / RATE as f64).sin()) as i16; 2]).collect();
    let all = |out: Vec<sound::encode::Piece>| -> Vec<u8> { out.into_iter().flat_map(|p| p.data).collect() };
    // A new title every second.
    let (mut e, mut out) = (encoder(Codec::Opus, 64).unwrap(), vec![]);
    for (i, b) in pcm.chunks(441).enumerate() {
        if i % 100 == 0 {
            e.title(&Names { title: format!("Title {i}"), ..Names::default() }, &mut out).unwrap();
        }
        e.encode(b, &mut out).unwrap();
    }
    let sound = by_one_decoder(&all(out));
    assert!((sound.len() as f64 / 48000.0 - 6.0).abs() < 0.13, "{} s", sound.len() as f64 / 48000.0);
    let titles = out_of_tune(&sound[24000..sound.len() - 4800], HZ) / (9000.0 / 32768.0);
    // Another encoder takes over in the middle of a page's sound, with and without what was heard before.
    let take_over = |lead: usize| {
        let (mut e, mut out) = (encoder(Codec::Opus, 64).unwrap(), vec![]);
        pcm.chunks(441).take(200).for_each(|b| e.encode(b, &mut out).unwrap());
        let mut first = all(out);
        let mut till = (0, 0);
        let mut at = 0;
        while let Some(n) = ogg::page(&first[at..]) {
            at += n;
            till = (i64::from_le_bytes(first[at - n + 6..at - n + 14].try_into().unwrap()), at);
        }
        first.truncate(till.1);
        let heard = (till.0 - 480 - 312) as usize * RATE / 48000;
        let (mut e, mut out) = (encoder(Codec::Opus, 64).unwrap(), vec![]);
        e.before(&pcm[heard - lead..heard]);
        pcm[heard..].chunks(441).for_each(|b| e.encode(b, &mut out).unwrap());
        first.extend(all(out));
        let sound = by_one_decoder(&first);
        assert!((sound.len() as f64 / 48000.0 - 6.0).abs() < 0.13, "{} s", sound.len() as f64 / 48000.0);
        out_of_tune(&sound[24000..sound.len() - 4800], HZ) / (9000.0 / 32768.0)
    };
    let (without, with) = (take_over(0), take_over(RATE / 10));
    println!("out of tune by {titles:.3} at a title; by {with:.3}, and by {without:.3} without what was before");
    assert!(titles < 0.1 && with < 0.1 && with < without, "{titles} {with} {without}");
}
