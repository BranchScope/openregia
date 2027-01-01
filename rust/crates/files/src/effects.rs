//! Jingles: a voice, with a sound before or after it and music under it. The sounds are made here, so that nobody has to look for them, or to pay
//! for them. And the passages of the listening test.

use crate::{Fail, MINUTE, Result, analyze, args, file, input, probe, run};
use rand::rngs::StdRng;
use rand::{Rng, SeedableRng};
use std::f64::consts::PI;
use std::path::{Path, PathBuf};

const RATE: usize = 48000;

/// A sound that goes with the voice of a jingle.
pub struct Effect {
    pub name: &'static str,
    pub length: f64,
    /// The second of the sound that falls on the first word, or on the end of the last one.
    pub at: f64,
    /// It closes the jingle instead of opening it.
    pub after: bool,
}

pub const EFFECTS: [Effect; 4] = [
    Effect { name: "whoosh", length: 1.3, at: 0.85, after: false },
    Effect { name: "bells", length: 2.4, at: 0.95, after: false },
    Effect { name: "riser", length: 2.1, at: 1.9, after: false },
    Effect { name: "hit", length: 2.2, at: 0.02, after: true },
];

/// Brings the quiet words up, as on every radio.
const EVEN: &str = "highpass=f=70,acompressor=threshold=-22dB:ratio=3:attack=6:release=150";

/// How the voice of a jingle can sound, as filters of ffmpeg.
struct Tone {
    name: &'static str,
    voice: &'static str,
    even: bool,
    /// The room around it, with the seconds that it rings for.
    room: &'static str,
    tail: f64,
}

const TONED: [Tone; 5] = [
    Tone { name: "", voice: "", even: true, room: "", tail: 0.0 },
    Tone { name: "echo", voice: "", even: true, room: ",aecho=1:0.9:230|460|690:0.38|0.2|0.1", tail: 0.8 },
    Tone { name: "hall", voice: "", even: true, room: ",aecho=1:0.8:29|43|67|97|139|193|269|367:0.34|0.31|0.28|0.25|0.2|0.16|0.12|0.08", tail: 0.6 },
    Tone {
        name: "phone",
        voice: "highpass=f=420,highpass=f=420,lowpass=f=2900,lowpass=f=2900,acompressor=threshold=-26dB:ratio=6:attack=3:release=90",
        even: false,
        room: "",
        tail: 0.0,
    },
    Tone { name: "deep", voice: "bass=g=5:f=130", even: true, room: "", tail: 0.0 },
];

/// Their names. The first one leaves the voice as it is.
pub const TONES: [&str; 5] = ["", "echo", "hall", "phone", "deep"];

/// Makes one of the sounds: two channels at 48 kHz.
fn render(e: &Effect) -> [Vec<f64>; 2] {
    let (sr, n) = (RATE as f64, (e.length * RATE as f64) as usize);
    let (mut l, mut r) = (vec![0.0; n], vec![0.0; n]);
    let mut rng = StdRng::seed_from_u64(3);
    // Noise goes through a filter that moves: its pitch, its volume and its side are functions of the time.
    let mut noise = |l: &mut [f64], r: &mut [f64], how: &dyn Fn(f64) -> (f64, f64, f64)| {
        let (mut low, mut band) = (0.0, 0.0);
        for i in 0..n {
            let (hz, amp, pan) = how(i as f64 / sr);
            let f = 2.0 * (PI * hz.min(7000.0) / sr).sin();
            let high = (rng.random::<f64>() * 2.0 - 1.0) - low - 0.5 * band;
            band += f * high;
            low += f * band;
            l[i] += band * amp * (1.0 - pan).sqrt();
            r[i] += band * amp * pan.sqrt();
        }
    };
    match e.name {
        "whoosh" => {
            let near = |t: f64| (-((t - e.at) / 0.2).powi(2)).exp();
            noise(&mut l, &mut r, &|t| (350.0 + 4800.0 * near(t), 0.75 * (near(t) + 0.15 * (PI * t / e.length).sin()), 0.1 + 0.8 * t / e.length));
        }
        "riser" => {
            let up = |t: f64| (t / e.at).min(1.0);
            let gone = |t: f64| (1.0 - (t - e.at).max(0.0) / (e.length - e.at)).max(0.0);
            noise(&mut l, &mut r, &|t| (300.0 * 18f64.powf(up(t)), 0.5 * up(t) * up(t) * gone(t), 0.5));
            let mut phase = 0.0f64;
            for i in 0..n {
                let t = i as f64 / sr;
                phase += 2.0 * PI * 110.0 * 8f64.powf(up(t)) / sr;
                let v = 0.16 * (phase.sin() + 0.4 * (2.0 * phase).sin()) * up(t) * gone(t);
                l[i] += v;
                r[i] += v;
            }
        }
        "bells" => {
            for (k, hz) in [783.99, 1046.5, 1318.5].into_iter().enumerate() {
                let k = k as f64;
                let from = 0.3 * k;
                for i in (from * sr) as usize..n {
                    let t = i as f64 / sr - from;
                    // Of a struck bar.
                    let v: f64 =
                        [1.0, 2.76, 5.4].iter().enumerate().map(|(j, p)| (2.0 * PI * hz * p * t).sin() * (-t * (2.6 + 3.5 * j as f64)).exp() / (1 + 2 * j) as f64).sum();
                    let v = v * 0.3 * (t / 0.002).min(1.0) * ((e.length - from - t) / 0.1).min(1.0);
                    l[i] += v * (0.9 - 0.2 * k);
                    r[i] += v * (0.5 + 0.2 * k);
                }
            }
        }
        _ => {
            let end = |t: f64| ((e.length - t) / 0.2).min(1.0);
            noise(&mut l, &mut r, &|t| (300.0 + 5200.0 * (-t * 9.0).exp(), 0.8 * (t / 0.002).min(1.0) * (-t * 4.5).exp() * end(t), 0.5));
            for i in 0..n {
                let t = i as f64 / sr;
                let v = 0.95 * (2.0 * PI * (42.0 * t + 7.0 * (1.0 - (-t * 16.0).exp()))).sin() * (t / 0.003).min(1.0) * (-t * 2.6).exp() * end(t);
                l[i] += v;
                r[i] += v;
            }
        }
    }
    [l, r]
}

fn wav([l, r]: &[Vec<f64>; 2]) -> Vec<u8> {
    let long = (l.len() * 4) as u32;
    let mut b = b"RIFF".to_vec();
    b.extend((36 + long).to_le_bytes());
    b.extend(b"WAVEfmt ");
    b.extend(16u32.to_le_bytes());
    b.extend([1, 0, 2, 0]);
    b.extend((RATE as u32).to_le_bytes());
    b.extend((RATE as u32 * 4).to_le_bytes());
    b.extend([4, 0, 16, 0]);
    b.extend(b"data");
    b.extend(long.to_le_bytes());
    for (x, y) in l.iter().zip(r) {
        b.extend([x, y].into_iter().flat_map(|v| ((v.clamp(-1.0, 1.0) * 32767.0) as i16).to_le_bytes()));
    }
    b
}

/// What goes into a jingle.
#[derive(Clone, Debug, Default)]
pub struct Jingle {
    pub voice: PathBuf,
    /// Music under the voice.
    pub bed: Option<PathBuf>,
    pub bed_from: f64,
    /// To bring it to the volume of the voice.
    pub bed_gain: f64,
    pub tone: String,
    pub effect: String,
}

/// How much the music goes down under the voice, in dB.
const DUCK: f64 = 13.0;

impl Jingle {
    /// Puts it together, inside a folder that somebody will take away: a 48 kHz WAV. The volume of the voice is measured first, because a few
    /// words are too short for the filters that even it out while it plays.
    pub async fn make(&self, dir: &Path, dst: &Path) -> Result<()> {
        let tone = TONED.iter().find(|t| t.name == self.tone).ok_or_else(|| Fail::Other(format!("unknown tone {:?}", self.tone)))?;
        let (voice, sound) = (dir.join("voice.wav"), dir.join("sound.wav"));
        let start = "aresample=48000,aformat=sample_fmts=fltp:channel_layouts=mono,silenceremove=start_periods=1:start_threshold=-45dB:start_silence=0.03";
        let deep = if tone.name == "deep" { ",asetrate=44160,aresample=48000,atempo=1.07" } else { "" };
        let how: String = [if tone.even { EVEN } else { "" }, tone.voice].iter().filter(|s| !s.is_empty()).map(|s| format!(",{s}")).collect();
        run("ffmpeg", MINUTE, args!["-y -v error", input(&self.voice), "-af", format!("{start}{deep}{how}"), "-ar 48000 -c:a pcm_f32le", file(&voice)]).await?;
        let heard = analyze(&voice, probe(&voice).await?.duration).await?;
        let long = heard.cue_out.max(0.3); // until the last word
        let (mut before, mut after) = (0.05, 0.25 + tone.tail);
        if self.bed.is_some() {
            (before, after) = (1.0, f64::max(after, 1.9));
        }
        let effect = EFFECTS.iter().find(|e| e.name == self.effect);
        let mut at = 0.0; // where the effect begins
        if let Some(e) = effect {
            let b = tokio::task::spawn_blocking(move || wav(&render(e))).await.map_err(|e| Fail::Other(e.to_string()))?;
            tokio::fs::write(&sound, b).await?;
            if e.after {
                after = after.max(e.length - e.at);
                at = before + long - e.at;
            } else {
                before = before.max(e.at);
                at = before - e.at;
            }
        } else if !self.effect.is_empty() {
            return Err(Fail::Other(format!("unknown effect {:?}", self.effect)));
        }
        let whole = before + long + after;
        const STEREO: &str = "aformat=sample_fmts=fltp:channel_layouts=stereo";
        let ms = |s: f64| (s * 1000.0) as i64;
        let volume = (-16.0 - heard.loudness).clamp(-20.0, 24.0);
        let mut a = args!["-y -v error", input(&voice)];
        let mut g = format!("[0:a]volume={volume:.2}dB,{STEREO},adelay={}:all=1,apad=whole_dur={whole:.3}{}[voice];", ms(before), tone.room);
        let (mut parts, mut n) = ("[voice]".to_string(), 1);
        if effect.is_some() {
            a.extend(input(&sound));
            g += &format!("[{n}:a]{STEREO},volume=-3dB,adelay={}:all=1,apad=whole_dur={whole:.3}[sound];", ms(at));
            parts += "[sound]";
            n += 1;
        }
        if let Some(bed) = &self.bed {
            a.extend(args!["-stream_loop -1 -ss", format!("{:.2}", self.bed_from.max(0.0)), input(bed)]);
            let down = format!("(clip((t-{:.3})/0.3,0,1)-clip((t-{:.3})/0.5,0,1))", before - 0.3, before + long);
            g += &format!(
                "[{n}:a]aresample=48000,{STEREO},atrim=0:{whole:.3},asetpts=PTS-STARTPTS,asetnsamples=240,volume='pow(10,({:.2}-{DUCK}*{down})/20)':eval=frame,afade=t=in:d=0.05,afade=t=out:st={:.3}:d=1.5[bed];",
                self.bed_gain - 3.0,
                whole - 1.5
            );
            parts += "[bed]";
            n += 1;
        }
        g += &format!("{parts}amix=inputs={n}:duration=first:normalize=0,atrim=0:{whole:.3},alimiter=limit=0.84:level=false:attack=3:release=60[all]");
        a.extend(args!["-filter_complex", g, "-map [all] -ar 48000 -ac 2 -c:a pcm_s16le", file(dst)]);
        run("ffmpeg", 5 * MINUTE, a).await?;
        Ok(())
    }
}

/// Writes a jingle as a track of the library, with its name inside.
pub async fn save_jingle(src: &Path, dst: &Path, title: &str, artist: &str) -> Result<()> {
    let names = args!["-map_metadata -1 -metadata", format!("title={title}"), "-metadata", format!("artist={artist}")];
    run("ffmpeg", MINUTE, args!["-y -v error", input(src), names, "-id3v2_version 3 -ar 44100 -c:a libmp3lame -b:a 256k", file(dst)]).await?;
    Ok(())
}

/// Cuts some seconds out of a track, for people who have not got the track: no name inside, and a fade at both ends.
pub async fn passage(src: &Path, dst: &Path, from: f64, long: f64, gain: f64) -> Result<()> {
    let how = format!("volume={gain:.2}dB,alimiter=limit=0.89:level=false,afade=t=in:d=0.4,afade=t=out:st={:.2}:d=0.6", long - 0.6);
    let a = args![
        "-y -v error -ss",
        format!("{from:.2}"),
        "-t",
        format!("{long:.2}"),
        input(src),
        "-vn -map_metadata -1 -map_chapters -1 -af",
        how,
        "-ar 44100 -ac 2 -c:a libmp3lame -b:a 128k",
        file(dst),
    ];
    run("ffmpeg", MINUTE, a).await?;
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::tests::made;

    #[tokio::test(flavor = "multi_thread")]
    async fn jingles_of_every_kind() {
        let d = tempfile::tempdir().unwrap();
        let (voice, bed) = (d.path().join("v.wav"), d.path().join("bed.mp3"));
        // Somebody who talks for a second and a half, very quietly.
        run("ffmpeg", MINUTE, args!["-v error -f lavfi -i sine=700:d=1.5 -af volume=-20dB,apad=pad_dur=0.5", file(&voice)]).await.unwrap();
        made(&bed, args!["-c:a libmp3lame"]).await;
        for tone in TONES {
            assert!(TONED.iter().any(|t| t.name == tone));
        }
        for (tone, effect, bed, least, most) in [
            ("", "", None, 1.6, 2.1),
            ("echo", "whoosh", None, 3.2, 3.7),
            ("hall", "hit", None, 3.6, 4.0),
            ("phone", "bells", Some(&bed), 4.2, 4.8),
            ("deep", "riser", Some(&bed), 5.0, 5.7),
        ] {
            let j = Jingle { voice: voice.clone(), bed: bed.cloned(), tone: tone.into(), effect: effect.into(), ..Default::default() };
            let (raw, out) = (d.path().join("j.wav"), d.path().join("j.mp3"));
            j.make(d.path(), &raw).await.unwrap();
            save_jingle(&raw, &out, "Station jingle", "Radio").await.unwrap();
            let i = probe(&out).await.unwrap();
            assert!((least..most).contains(&i.duration) && i.tags["title"] == "Station jingle", "{tone} {effect}: {i:?}");
            let a = analyze(&out, i.duration).await.unwrap();
            assert!((-26.0..-9.0).contains(&a.loudness) && a.true_peak < 0.0, "{tone} {effect}: {a:?}");
        }
        let cut = d.path().join("p.mp3");
        passage(&bed, &cut, 3.0, 10.0, 0.0).await.unwrap();
        let i = probe(&cut).await.unwrap();
        assert!((9.9..10.2).contains(&i.duration) && !i.tags.contains_key("title"), "{i:?}");
    }
}
