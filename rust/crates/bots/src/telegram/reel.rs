//! What a station sends for a call, in pieces, each with its moment. Nothing is encoded again: it leaves as it arrives.

use crate::api::Api;
use base::ts::{Blocks, H264, PRIVATE, near, parts};
use std::time::{Duration, Instant};
use tokio::sync::mpsc::Sender;
use tokio::time::{sleep, timeout};

/// Ticks in a second.
pub const CLOCK: i64 = 90_000;
/// Of a packet of sound.
const PACKET: i64 = CLOCK / 50;
/// How long a station may be away.
const PATIENCE: Duration = Duration::from_secs(30);
/// Parts of a video set aside: of a second each.
const RESERVE: i64 = 3;

#[derive(Debug, PartialEq)]
pub enum What {
    /// 20 ms in Opus.
    Sound(Vec<u8>),
    /// The parts of a picture in H.264.
    Picture(Vec<Vec<u8>>),
}

#[derive(Debug)]
pub struct Piece {
    /// Moments of different turns have nothing to do with each other.
    pub turn: u32,
    pub at: i64,
    pub what: What,
}

/// Follows the sound of a station. It comes back when the station has been away for a while, or nobody takes the pieces anymore.
pub async fn sound(api: &Api, url: &str, to: &Sender<Piece>) {
    let (mut good, mut turn) = (Instant::now(), 0);
    while good.elapsed() < PATIENCE && !to.is_closed() {
        if let Ok(Ok(mut r)) = timeout(Duration::from_secs(10), api.http.get(url).send()).await
            && r.status() == 200
        {
            (turn, good) = (turn + 1, Instant::now());
            let (mut ogg, mut at) = (Ogg::default(), 0);
            while let Ok(Ok(Some(b))) = timeout(Duration::from_secs(10), r.chunk()).await {
                for p in ogg.put(&b) {
                    if to.send(Piece { turn, at, what: What::Sound(p) }).await.is_err() {
                        return;
                    }
                    at += PACKET;
                }
                good = Instant::now();
            }
        }
        sleep(Duration::from_secs(1)).await;
    }
}

/// Takes the packets of Opus out of Ogg.
#[derive(Default)]
struct Ogg {
    rest: Vec<u8>,
    packet: Vec<u8>,
}

impl Ogg {
    fn put(&mut self, b: &[u8]) -> Vec<Vec<u8>> {
        let mut out = vec![];
        self.rest.extend_from_slice(b);
        while let Some(n) = self.page(&mut out) {
            self.rest.drain(..n);
        }
        out
    }

    /// Reads one page, and says how long it was.
    fn page(&mut self, out: &mut Vec<Vec<u8>>) -> Option<usize> {
        let p = &self.rest[..];
        if p.len() >= 4 && !p.starts_with(b"OggS") {
            return Some(p.windows(4).position(|w| w == b"OggS").unwrap_or(p.len() - 3));
        }
        let long = p.get(27..27 + *p.get(26)? as usize)?;
        let mut from = 27 + long.len();
        let end = from + long.iter().map(|n| *n as usize).sum::<usize>();
        p.get(..end)?;
        for n in long {
            self.packet.extend_from_slice(&p[from..from + *n as usize]);
            from += *n as usize;
            if *n < 255 {
                let one = std::mem::take(&mut self.packet);
                if !one.is_empty() && !one.starts_with(b"OpusHead") && !one.starts_with(b"OpusTags") {
                    out.push(one);
                }
            }
        }
        Some(end)
    }
}

/// Follows a video with its sound, from its list of parts.
pub async fn film(api: &Api, url: &str, to: &Sender<Piece>) {
    let home = url.rsplit_once('/').map_or(url, |u| u.0);
    let (mut good, mut turn, mut next, mut kind, mut last) = (Instant::now(), 0, None, String::new(), 0);
    while good.elapsed() < PATIENCE && !to.is_closed() {
        if let Some(l) = list(api, url).await
            && let Some(name) = l.parts.last()
        {
            // The names change when the video begins again, and who stays behind loses some parts.
            let end = l.first + l.parts.len() as i64;
            let like = name.rsplit_once('_').map_or("", |n| n.0);
            let n = next.filter(|n| kind == like && (l.first..=end).contains(n)).unwrap_or_else(|| {
                (turn, kind, last) = (turn + 1, like.into(), 0);
                (end - RESERVE).max(l.first)
            });
            next = Some(n);
            if let Some(name) = l.parts.get((n - l.first) as usize)
                && let Some(b) = read(api, &format!("{home}/{name}")).await
            {
                (good, next) = (Instant::now(), Some(n + 1));
                for (at, what) in pieces(&b, &mut last) {
                    if to.send(Piece { turn, at, what }).await.is_err() {
                        return;
                    }
                }
                continue;
            }
        }
        sleep(Duration::from_millis(250)).await;
    }
}

async fn read(api: &Api, url: &str) -> Option<Vec<u8>> {
    let all = async { api.http.get(url).send().await?.error_for_status()?.bytes().await };
    Some(timeout(Duration::from_secs(10), all).await.ok()?.ok()?.to_vec())
}

struct List {
    first: i64,
    parts: Vec<String>,
}

async fn list(api: &Api, url: &str) -> Option<List> {
    let text = String::from_utf8(read(api, url).await?).ok()?;
    let first = text.lines().find_map(|l| l.strip_prefix("#EXT-X-MEDIA-SEQUENCE:")?.trim().parse().ok())?;
    Some(List { first, parts: text.lines().map(str::trim).filter(|l| !l.is_empty() && !l.starts_with('#')).map(Into::into).collect() })
}

/// The pieces of one part, in the order in which they go out.
fn pieces(b: &[u8], last: &mut i64) -> Vec<(i64, What)> {
    let mut all = Blocks::default();
    let mut out = vec![];
    let mut l = all.put(b);
    l.extend(all.end());
    for b in l {
        *last = near(*last, b.shown);
        match b.kind {
            H264 => {
                // Without the marks, the filling and the notes.
                let p: Vec<Vec<u8>> = parts(&b.body).filter(|p| matches!(p[0] & 0x1f, 1..=5 | 7 | 8)).map(<[u8]>::to_vec).collect();
                if !p.is_empty() {
                    out.push((*last, What::Picture(p)));
                }
            }
            PRIVATE => out.extend(packets(&b.body).zip(0..).map(|(p, i)| (*last + i * PACKET, What::Sound(p.to_vec())))),
            _ => {}
        }
    }
    out.sort_by_key(|p| p.0);
    out
}

/// The packets of Opus in a block: each has a heading that says how long it is.
fn packets(mut b: &[u8]) -> impl Iterator<Item = &[u8]> {
    std::iter::from_fn(move || {
        let (mut i, mut n) = (2, 0);
        if b.len() < 3 || b[0] != 0x7f || b[1] & 0xe0 != 0xe0 {
            return None;
        }
        loop {
            let x = *b.get(i)?;
            (i, n) = (i + 1, n + x as usize);
            if x < 255 {
                break;
            }
        }
        i += 2 * (b[1] >> 4 & 1) as usize + 2 * (b[1] >> 3 & 1) as usize; // what to leave out at the beginning and at the end
        if b[1] & 4 != 0 {
            i += 1 + *b.get(i)? as usize;
        }
        let one = b.get(i..i + n)?;
        b = &b[i + n..];
        Some(one)
    })
}

#[cfg(test)]
pub(super) mod tests {
    use super::*;
    use crate::fake;
    use std::process::Command;

    /// Made by ffmpeg, as those that a station makes for the calls.
    pub fn ffmpeg(args: &str) -> Vec<u8> {
        let o = Command::new("ffmpeg").args(["-v", "error"]).args(args.split(' ')).output().unwrap();
        assert!(o.status.success(), "{}", String::from_utf8_lossy(&o.stderr));
        o.stdout
    }

    pub const SOUND: &str = "-f lavfi -i sine=440:r=48000:d=2 -ac 2 -c:a libopus -b:a 510k -vbr off -page_duration 20000 -f ogg -";
    pub const FILM: &str = "-f lavfi -i testsrc=s=640x360:r=30:d=2 -f lavfi -i sine=440:r=48000:d=2 -ac 2 -pix_fmt yuv420p -c:v libx264 -bf 0 -g 30 -b:v 2M -c:a libopus -b:a 510k -vbr off -f mpegts -";

    pub fn film(b: &[u8]) -> Vec<(i64, What)> {
        pieces(b, &mut 0)
    }

    #[test]
    fn packets_out_of_ogg() {
        let b = ffmpeg(SOUND);
        let (mut whole, mut bits) = (Ogg::default(), Ogg::default());
        let l = whole.put(&b);
        assert!((100..=102).contains(&l.len()) && l.iter().all(|p| (1270..=1275).contains(&p.len())), "{} {:?}", l.len(), l.iter().map(Vec::len).max());
        assert_eq!(b.chunks(777).flat_map(|b| bits.put(b)).collect::<Vec<_>>(), l);
        assert_eq!(Ogg::default().put(&b[5000..]), l[l.len() - Ogg::default().put(&b[5000..]).len()..], "from any point");
    }

    #[test]
    fn a_film_with_its_sound() {
        let l = pieces(&ffmpeg(FILM), &mut 0);
        let (sounds, pictures): (Vec<_>, Vec<_>) = l.iter().partition(|p| matches!(p.1, What::Sound(_)));
        assert!((100..=102).contains(&sounds.len()) && pictures.len() == 60, "{} {}", sounds.len(), pictures.len());
        assert!(sounds.windows(2).all(|p| (p[1].0 - p[0].0 - PACKET).abs() <= 2), "one after the other");
        assert!(pictures.windows(2).all(|p| (p[1].0 - p[0].0 - CLOCK / 30).abs() <= 2));
        assert!((sounds[0].0 - pictures[0].0).abs() < CLOCK / 20, "they begin together");
        let What::Picture(first) = &pictures[0].1 else { unreachable!() };
        assert_eq!(first.iter().map(|p| p[0] & 0x1f).take(3).collect::<Vec<_>>(), [7, 8, 5]);
    }

    /// Its list goes on a second at a time; then it begins again, with other names.
    #[tokio::test]
    async fn from_one_part_to_the_next() {
        let d = std::env::temp_dir().join(format!("reel-{}", std::process::id()));
        std::fs::create_dir_all(&d).unwrap();
        ffmpeg(
            &FILM
                .replace("d=2", "d=9")
                .replace("-f mpegts -", &format!("-f hls -hls_time 1 -hls_list_size 0 -hls_segment_filename {0}/a_%d.ts {0}/all.m3u8", d.display())),
        );
        let token = d.join("token");
        std::fs::write(&token, "x").unwrap();
        let begun = Instant::now();
        let (note, _asked) = tokio::sync::mpsc::unbounded_channel();
        let at = fake::web(note, vec![], move |what| {
            let name = what.rsplit_once('/').unwrap().1;
            if name != "video.m3u8" {
                return std::fs::read(d.join(name.replace("b_", "a_"))).unwrap();
            }
            let now = 4 + begun.elapsed().as_secs() as i64;
            let (kind, end) = if now < 8 { ("a", now) } else { ("b", now - 6) };
            let first = (end - 5).max(0);
            format!("#EXTM3U\n#EXT-X-MEDIA-SEQUENCE:{first}\n{}", (first..end).map(|n| format!("#EXTINF:1,\n{kind}_{n}.ts\n")).collect::<String>()).into()
        });
        let at = at.await;
        let api = Api::new(at.clone(), token).unwrap();
        let (to, mut from) = tokio::sync::mpsc::channel(64);
        let take = async {
            let mut all: Vec<Piece> = vec![];
            while all.last().is_none_or(|p| p.turn < 2) || begun.elapsed().as_secs() < 6 {
                all.push(timeout(Duration::from_secs(3), from.recv()).await.unwrap().unwrap());
            }
            all
        };
        let url = format!("{at}/video.m3u8");
        let all = tokio::select! { l = take => l, () = super::film(&api, &url, &to) => panic!("it ended") };
        let sounds = |turn: u32| all.iter().filter(|p| p.turn == turn && matches!(p.what, What::Sound(_))).map(|p| p.at).collect::<Vec<_>>();
        let (one, two) = (sounds(1), sounds(2));
        assert!((250..=360).contains(&one.len()) && two.len() > 20, "{} {}", one.len(), two.len());
        assert!(one.windows(2).chain(two.windows(2)).all(|p| (p[1] - p[0] - PACKET).abs() <= 2), "nothing is lost from one part to the next");
    }
}
