use crate::{Fail, Format, Result, args, codec, file, format_of, input, probe, quietly, samples};
use base::err;
use std::f64::consts::FRAC_PI_2;
use std::path::Path;
use std::process::Stdio;
use tokio::io::{AsyncRead, AsyncReadExt, AsyncWrite, AsyncWriteExt, BufReader, BufWriter};

/// A piece to take out, from a second to another.
pub type Cut = [f64; 2];

/// Seconds in which the two sides of a cut fade into each other.
const MELT: f64 = 0.015;
/// How far an edge may move to find a quieter point.
const NUDGE: f64 = 0.12;
/// Measures of the sound per second, to find it.
pub const LOOKS: f64 = 100.0;

/// Puts the pieces in order and joins those that touch. What is not a piece of the recording disappears.
pub fn tidy(cuts: &[Cut], length: f64) -> Vec<Cut> {
    let mut l: Vec<Cut> =
        cuts.iter().filter(|c| c[0].is_finite() && c[1].is_finite()).map(|c| [c[0].max(0.0), c[1].min(length)]).filter(|c| c[1] - c[0] >= 0.02).collect();
    l.sort_by(|a, b| a[0].total_cmp(&b[0]));
    let mut out: Vec<Cut> = vec![];
    for c in l {
        match out.last_mut() {
            Some(last) if c[0] <= last[1] + 0.02 => last[1] = last[1].max(c[1]),
            _ => out.push(c),
        }
    }
    out
}

impl Format {
    /// The name of the format for `codec`.
    fn live(&self) -> &str {
        match &*self.codec {
            c @ ("aac" | "opus" | "flac") => c,
            "vorbis" => "ogg",
            _ => "mp3",
        }
    }

    /// How to write a copy in the same format: a little more than the original had, because a second encoding always loses something.
    pub fn encoder(&self) -> Vec<String> {
        codec(self.live(), (self.kbps * 5 / 4).clamp(128, 320)).0
    }

    /// The ending of what `encoder` writes.
    pub fn ending(&self) -> &'static str {
        codec(self.live(), 128).1
    }
}

/// Writes a copy of a recording without some pieces, in the format it has. Each edge moves a little, to the quietest point around it,
/// and the two sides fade into each other: nobody hears where the cut is.
pub async fn take_out(src: &Path, dst: &Path, cuts: &[Cut], progress: &(dyn Fn(f64) + Sync)) -> Result<()> {
    let f = format_of(src).await?;
    let loud = loud_at(src, &|p| progress(p * 0.2)).await?;
    let length = loud.len() as f64 / LOOKS;
    let moved: Vec<Cut> = tidy(cuts, length).iter().map(|c| [quietest(&loud, c[0]), quietest(&loud, c[1])]).collect();
    let cuts = tidy(&moved, length);
    if length - cuts.iter().map(|c| c[1] - c[0]).sum::<f64>() < 1.0 {
        return Err(err("nothing_would_be_left", &[]).into());
    }
    let (rate, ch) = (f.rate.clamp(8000, 48000), f.channels.clamp(1, 2));
    let shape = args!["-f s16le -ar", rate.to_string(), "-ac", ch.to_string()];
    let mut from = quietly("ffmpeg").args(args!["-v error", input(src), "-vn", shape.clone(), "pipe:1"]).stdout(Stdio::piped()).spawn()?;
    let mut to = quietly("ffmpeg").args(args!["-v error -y", shape, "-i pipe:0", f.encoder(), file(dst)]).stdin(Stdio::piped()).spawn()?;
    let no_pipe = || Fail::Other("no pipe".into());
    let r = BufReader::with_capacity(1 << 18, from.stdout.take().ok_or_else(no_pipe)?);
    let w = BufWriter::with_capacity(1 << 18, to.stdin.take().ok_or_else(no_pipe)?);
    splice(r, w, &cuts, rate as u64, ch as usize, &|sec| progress(0.2 + 0.8 * sec / length)).await?;
    let (a, b) = (from.wait().await?, to.wait().await?);
    if a.success() && b.success() { Ok(()) } else { Err(Fail::Other(format!("ffmpeg: {a}, {b}"))) }
}

/// How loud a file is, for the whole of it, LOOKS times a second: each measure goes from 0 to 32768.
pub async fn loud(src: &Path) -> Result<Vec<f64>> {
    loud_at(src, &|_| ()).await
}

/// How loud a file is, a hundred times a second.
async fn loud_at(src: &Path, progress: &(dyn Fn(f64) + Sync)) -> Result<Vec<f64>> {
    const RATE: u32 = 8000;
    let per = RATE as usize / LOOKS as usize;
    let total = probe(src).await.map_or(0.0, |i| i.duration);
    let (mut out, mut sum, mut n) = (vec![], 0.0, 0);
    let read = samples(src, RATE, 48 * 3600, |s| {
        for v in s {
            sum += (*v as f64).powi(2);
            n += 1;
            if n == per {
                out.push((sum / per as f64).sqrt());
                (sum, n) = (0.0, 0);
                if out.len() % 6000 == 0 && total > 0.0 {
                    progress((out.len() as f64 / LOOKS / total).min(1.0));
                }
            }
        }
    })
    .await;
    if out.is_empty() {
        read?;
        return Err(err("the_file_has_no_audio", &[]).into());
    }
    Ok(out)
}

/// Moves a point to where it is quieter, if there is such a place close by. Between two that are alike, the closer one.
fn quietest(loud: &[f64], at: f64) -> f64 {
    let (i, reach) = ((at * LOOKS) as usize, (NUDGE * LOOKS) as usize);
    if i == 0 || i + 1 >= loud.len() {
        return at;
    }
    let mut best = (at, f64::INFINITY);
    for j in i.saturating_sub(reach).max(1)..=(i + reach).min(loud.len() - 2) {
        let around = (loud[j - 1] + loud[j] + loud[j + 1]) / 3.0;
        let s = around + 20.0 + j.abs_diff(i) as f64 * around * 0.02;
        if s < best.1 {
            best = (j as f64 / LOOKS, s);
        }
    }
    best.0
}

/// Copies samples of 16 bits, without the pieces.
async fn splice(
    mut r: impl AsyncRead + Unpin,
    mut w: impl AsyncWrite + Unpin,
    cuts: &[Cut],
    rate: u64,
    ch: usize,
    progress: &(dyn Fn(f64) + Sync),
) -> std::io::Result<()> {
    let size = 2 * ch as u64; // of a frame
    let frames = |sec: f64| (sec * rate as f64).round() as u64;
    let mut pos = 0;
    let whole = [cuts, &[[f64::MAX, f64::MAX]]].concat();
    for c in whole {
        let (a, b) = (frames(c[0]), frames(c[1]));
        while pos < a {
            let n = (a - pos).min(rate * 10);
            let done = tokio::io::copy(&mut (&mut r).take(n * size), &mut w).await? / size;
            pos += done;
            progress(pos as f64 / rate as f64);
            if done < n {
                return w.shutdown().await; // it ends a little sooner than it said
            }
        }
        let n = frames(MELT).min(b.saturating_sub(a));
        let before = take(&mut r, n * size).await?;
        tokio::io::copy(&mut (&mut r).take((b - a - n) * size), &mut tokio::io::sink()).await?;
        let after = take(&mut r, n * size).await?;
        pos = b + after.len() as u64 / size;
        w.write_all(&fade(&before, &after, ch)).await?;
        if (after.len() as u64) < n * size {
            return w.shutdown().await;
        }
    }
    w.shutdown().await
}

async fn take(r: &mut (impl AsyncRead + Unpin), n: u64) -> std::io::Result<Vec<u8>> {
    let mut b = vec![];
    r.take(n).read_to_end(&mut b).await?;
    Ok(b)
}

/// Melts what comes before into what comes after.
fn fade(before: &[u8], after: &[u8], ch: usize) -> Vec<u8> {
    let at = |b: &[u8], i: usize| b.get(i..i + 2).map_or(0.0, |x| i16::from_le_bytes([x[0], x[1]]) as f64);
    let n = before.len() / 2;
    (0..n)
        .flat_map(|i| {
            let k = ((i / ch) as f64 + 0.5) / (n / ch).max(1) as f64 * FRAC_PI_2;
            ((at(before, i * 2) * k.cos() + at(after, i * 2) * k.sin()) as i16).to_le_bytes()
        })
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::{MINUTE, run};

    #[test]
    fn pieces_in_order() {
        let got = tidy(&[[5.0, 7.0], [-1.0, 2.0], [1.5, 3.0], [9.0, 99.0], [4.0, 4.0], [f64::NAN, 3.0], [7.01, 8.0]], 10.0);
        assert_eq!(got, [[0.0, 3.0], [5.0, 8.0], [9.0, 10.0]]);
    }

    /// The samples count from the beginning: what is left must be the right ones.
    #[tokio::test]
    async fn the_right_samples_are_left() {
        const RATE: usize = 1000;
        let source: Vec<u8> = (0..10 * RATE as i16).flat_map(|i| [i.to_le_bytes(), (-i).to_le_bytes()].concat()).collect();
        let mut out = std::io::Cursor::new(vec![]);
        splice(&source[..], &mut out, &[[0.0, 1.0], [3.0, 4.5], [9.0, 10.0]], RATE as u64, 2, &|_| {}).await.unwrap();
        let s: Vec<i16> = out.into_inner().chunks_exact(2).map(|b| i16::from_le_bytes([b[0], b[1]])).collect();
        assert!((6500..=6515).contains(&(s.len() / 2)), "{}", s.len() / 2);
        let at = |sec: f64| s[(sec * RATE as f64) as usize * 2];
        assert_eq!((at(0.5), at(1.9), at(2.1), at(6.4)), (1500, 2900, 4600, 8900));
        assert_eq!(s[1000], -s[1001], "the two channels got mixed");
    }

    /// A tone, a silence, another tone. A cut that ends a little early or late finds the silence by itself.
    #[tokio::test]
    async fn a_cut_nobody_hears() {
        let dir = tempfile::tempdir().unwrap();
        let tone = "aevalsrc='if(lt(mod(t,2),1.8),0.5*sin(2*PI*t*if(lt(t,2),300,if(lt(t,4),900,2400))),0)':s=48000:d=6";
        for ext in ["mp3", "aac", "ogg", "opus"] {
            let (src, dst) = (dir.path().join(format!("a.{ext}")), dir.path().join(format!("b.{ext}")));
            run("ffmpeg", MINUTE, args!["-v error -f lavfi -i", tone.to_string(), "-ac 2", file(&src)]).await.unwrap();
            take_out(&src, &dst, &[[1.8, 3.77]], &|_| {}).await.unwrap();
            let i = probe(&dst).await.unwrap();
            assert!(i.duration > 3.7 && i.duration < 4.25, "{ext}: {i:?}");
            for (hz, loud) in [(300, true), (900, false), (2400, true)] {
                let band = format!("bandpass=f={hz}:width_type=h:w=20");
                let (_, said) = run("ffmpeg", MINUTE, args!["-hide_banner -i", file(&dst), "-af", format!("{band},{band},volumedetect"), "-f null -"]).await.unwrap();
                let said = String::from_utf8_lossy(&said).into_owned();
                let v: f64 = said.split("mean_volume: ").nth(1).unwrap().split(' ').next().unwrap().parse().unwrap();
                assert_eq!(v > -40.0, loud, "{ext}, {hz} Hz: {v}");
            }
        }
        let (src, dst) = (dir.path().join("a.mp3"), dir.path().join("c.mp3"));
        assert!(take_out(&src, &dst, &[[0.0, 6.0]], &|_| {}).await.is_err(), "a recording without anything left");
    }
}
