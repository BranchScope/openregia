//! Prepares a video for the TV of a station: a good copy and a small one, in pieces of four seconds that begin with a whole picture. They
//! are sent as they are, one after the other, as many times as needed.

use crate::{Fail, MINUTE, Result, args, err, ffprobe, file, input, quietly, run};
use serde::{Deserialize, Serialize};
use std::path::Path;
use std::process::Stdio;
use tokio::io::{AsyncBufReadExt, AsyncReadExt, BufReader};

/// Seconds in a piece.
pub const PIECE: f64 = 4.0;
/// The files of the two copies.
pub const COPIES: [&str; 2] = ["hi.ts", "lo.ts"];
/// How loud the TV is, in LUFS, and how far a video may be raised to get there, in dB.
const LOUD: f64 = -16.0;
const MOST: f64 = 12.0;

/// How long each piece lasts, and how many bytes it takes in each copy.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Pieces {
    pub seconds: Vec<f64>,
    pub hi: Vec<u64>,
    pub lo: Vec<u64>,
}

/// kbit/s of the sound in the good copy.
pub const SOUND: i64 = 160;

/// kbit/s of the picture at most, for the lines it has.
pub fn weight(lines: i64) -> i64 {
    if lines > 720 { 5000 } else { 3000 }
}

/// Bits a second of a copy at most, sound and wrapping included.
pub fn heaviest(lines: i64) -> [i64; 2] {
    [(weight(lines) + SOUND) * 1100, (700 + 96) * 1100]
}

/// Writes the two copies in a folder, and says how they are divided.
pub async fn two_copies(src: &Path, dir: &Path, lines: i64, frames: i64, threads: usize, progress: &(dyn Fn(f64) + Sync)) -> Result<Pieces> {
    let p = ffprobe(src, MINUTE, "-show_format -show_streams").await?;
    let moves = |s: &&crate::Stream| s.codec_type == "video" && s.disposition.get("attached_pic") != Some(&1) && !s.avg_frame_rate.starts_with("0/");
    if !p.streams.iter().any(|s| moves(&s)) {
        return Err(err("there_is_no_video_in_this_file", &[]).into());
    }
    let heard = p.streams.iter().any(|s| s.codec_type == "audio");
    let length: f64 = p.format.duration.parse().unwrap_or(0.0);
    let gain = if heard {
        let (_, said) = run("ffmpeg", 60 * MINUTE, args!["-hide_banner -nostats", input(src), "-map 0:a:0 -af ebur128=framelog=quiet -f null -"]).await?;
        crate::numbers(&crate::LOUDNESS, &String::from_utf8_lossy(&said)).pop().filter(|l| *l > -60.0).map_or(0.0, |l| (LOUD - l).clamp(-30.0, MOST))
    } else {
        0.0
    };
    progress(0.03);
    let (w, h) = (lines * 16 / 9, lines);
    let fit = |w: i64, h: i64| format!("scale={w}:{h}:force_original_aspect_ratio=decrease:force_divisible_by=2,pad={w}:{h}:(ow-iw)/2:(oh-ih)/2,setsar=1,format=yuv420p");
    let picture = format!("[0:V:0]yadif=deint=interlaced,fps={frames},{},split=2[hi][x];[x]scale=640:360[lo]", fit(w, h));
    let sound = if heard {
        format!("[0:a:0]aresample=48000:async=1:first_pts=0,aformat=channel_layouts=stereo,volume={gain:.2}dB,alimiter=limit=0.84:level=disabled,apad,asplit=2[a][b]")
    } else {
        "anullsrc=r=48000:cl=stereo,asplit=2[a][b]".to_string()
    };
    let every = frames.to_string(); // a whole picture every second: some platforms ask for it, and who changes channel waits less
    let copy = |v: &str, a: &str, kbps: i64, crf: &str, sound: i64, name: &str| {
        args![
            "-map",
            format!("[{v}]"),
            "-map",
            format!("[{a}]"),
            "-c:v libx264 -preset veryfast -profile:v high -sc_threshold 0 -crf",
            crf.to_string(),
            "-maxrate",
            format!("{kbps}k"),
            "-bufsize",
            format!("{kbps}k"),
            "-g",
            every.clone(),
            "-keyint_min",
            every.clone(),
            "-threads",
            threads.max(1).to_string(),
            "-c:a aac -ac 2 -b:a",
            format!("{sound}k"),
            "-shortest -map_metadata -1 -map_chapters -1 -f hls -hls_playlist_type vod -hls_flags single_file+independent_segments -hls_time",
            format!("{PIECE}"),
            "-hls_segment_filename",
            dir.join(name).display().to_string(),
            dir.join(name).with_extension("m3u8").display().to_string(),
        ]
    };
    let mut c = quietly("ffmpeg");
    c.args(args![
        "-hide_banner -v error -nostats -y -progress pipe:1 -stats_period 1",
        input(src),
        "-filter_complex",
        format!("{picture};{sound}"),
        copy("hi", "a", weight(lines), "21", SOUND, COPIES[0]),
        copy("lo", "b", 700, "24", 96, COPIES[1]),
    ]);
    let mut child = c.stdout(Stdio::piped()).stderr(Stdio::piped()).spawn()?;
    let (out, mut wrong) = (child.stdout.take().expect("piped"), child.stderr.take().expect("piped"));
    let follow = async {
        let mut l = BufReader::new(out).lines();
        while let Ok(Some(l)) = l.next_line().await {
            if let Some(us) = l.strip_prefix("out_time_us=").and_then(|x| x.trim().parse::<f64>().ok())
                && length > 0.0
            {
                progress((0.03 + 0.97 * us / 1e6 / length).min(0.99));
            }
        }
    };
    let mut said = String::new();
    let (_, _, end) = tokio::join!(follow, wrong.read_to_string(&mut said), child.wait());
    if !end?.success() {
        let last = said.trim().rsplit('\n').next().unwrap_or_default();
        return Err(Fail::Other(format!("ffmpeg: {}", &last[..last.floor_char_boundary(300)])));
    }
    let mut made = vec![];
    for name in COPIES {
        let list = dir.join(name).with_extension("m3u8");
        made.push(read_pieces(&tokio::fs::read_to_string(&list).await?));
        let _ = tokio::fs::remove_file(&list).await;
    }
    let (lo, hi) = (made.pop().unwrap_or_default(), made.pop().unwrap_or_default());
    // The two were cut at the same pictures: a player moves from one to the other between two pieces.
    let n = hi.len().min(lo.len());
    if n == 0 || hi.len() - n > 1 || lo.len() - n > 1 {
        return Err(err("there_is_no_video_in_this_file", &[]).into());
    }
    Ok(Pieces { seconds: hi[..n].iter().map(|p| p.0).collect(), hi: hi[..n].iter().map(|p| p.1).collect(), lo: lo[..n].iter().map(|p| p.1).collect() })
}

/// The length and the bytes of each piece, from the playlist that ffmpeg wrote.
fn read_pieces(s: &str) -> Vec<(f64, u64)> {
    let (mut out, mut sec) = (vec![], 0.0);
    for l in s.lines() {
        if let Some(x) = l.strip_prefix("#EXTINF:") {
            sec = x.trim_end_matches(',').parse().unwrap_or(0.0);
        } else if let Some(x) = l.strip_prefix("#EXT-X-BYTERANGE:") {
            let n = x.split('@').next().and_then(|n| n.parse().ok()).unwrap_or(0);
            out.push((sec, n));
        }
    }
    out
}

/// A picture of the video, for the lists.
pub async fn still(src: &Path, dst: &Path, at: f64) -> Result<()> {
    let a = args!["-v error -y -ss", format!("{at:.1}"), input(src), "-frames:v 1 -vf scale=640:360 -q:v 4 -f mjpeg", file(dst)];
    run("ffmpeg", MINUTE, a).await.map(|_| ())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn pieces() {
        let s = "#EXTM3U\n#EXT-X-VERSION:6\n#EXTINF:4.000000,\n#EXT-X-BYTERANGE:1000@0\nhi.ts\n#EXTINF:2.500000,\n#EXT-X-BYTERANGE:500@1000\nhi.ts\n#EXT-X-ENDLIST\n";
        assert_eq!(read_pieces(s), [(4.0, 1000), (2.5, 500)]);
    }

    #[tokio::test]
    async fn prepares() {
        let d = tempfile::tempdir().unwrap();
        let (a, b) = (d.path().join("a.mkv"), d.path().join("b.mp4"));
        // An old film with little sound, and a tall one without any.
        let make = |to: &Path, how: &str| std::process::Command::new("ffmpeg").args(how.split(' ')).arg(to).status().unwrap().success();
        assert!(make(&a, "-v error -f lavfi -i testsrc2=s=640x480:r=25:d=10 -f lavfi -i sine=440:d=10 -filter:a volume=-20dB -c:v libx264 -preset ultrafast -c:a flac"));
        assert!(make(&b, "-v error -f lavfi -i testsrc2=s=360x640:r=50:d=5 -c:v libx264 -preset ultrafast"));
        for (src, n, long) in [(&a, 3, 10.0), (&b, 2, 5.0)] {
            let to = tempfile::tempdir().unwrap();
            let seen = std::sync::Mutex::new(0.0);
            let p = two_copies(src, to.path(), 720, 30, 2, &|x| *seen.lock().unwrap() = x).await.unwrap();
            assert_eq!((p.seconds.len(), p.hi.len(), p.lo.len()), (n, n, n), "{p:?}");
            assert!((p.seconds.iter().sum::<f64>() - long).abs() < 0.1 && (p.seconds[0] - 4.0).abs() < 1e-3, "{p:?}");
            for (name, l) in COPIES.iter().zip([&p.hi, &p.lo]) {
                let b = std::fs::read(to.path().join(name)).unwrap();
                assert_eq!(b.len() as u64, l.iter().sum::<u64>());
                // Each piece can be read alone: first of all it says what it holds.
                let mut at = 0;
                for n in l {
                    let first: Vec<u16> = b[at as usize..][..188 * 3].chunks(188).map(|p| (p[1] as u16 & 31) << 8 | p[2] as u16).collect();
                    assert!(n % 188 == 0 && b[at as usize] == 0x47 && first.contains(&0), "{first:?}");
                    at += n;
                }
            }
            let i = ffprobe(&to.path().join("hi.ts"), MINUTE, "-show_streams").await.unwrap();
            assert_eq!(i.streams.iter().map(|s| &*s.codec_name).collect::<Vec<_>>(), ["h264", "aac"]);
            if heard(src) {
                let l = crate::analyze(&to.path().join("hi.ts"), 10.0).await.unwrap().loudness;
                assert!((l - LOUD).abs() < 1.5 || l < LOUD, "{l}");
            }
            still(&to.path().join("hi.ts"), &to.path().join("still.jpg"), 1.0).await.unwrap();
        }
        let c = d.path().join("c.wav");
        assert!(make(&c, "-v error -f lavfi -i sine=440:d=3"));
        assert!(two_copies(&c, d.path(), 720, 30, 2, &|_| {}).await.is_err(), "only sound");
    }

    fn heard(p: &Path) -> bool {
        p.extension().is_some_and(|e| e == "mkv")
    }
}
