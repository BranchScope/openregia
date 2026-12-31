//! On the public page each device can draw the video by itself, over the sound that it is already playing. Here is what it needs for that,
//! and the camera of the host.

use crate::events::{Hello, flow};
use crate::{Answer, Body, Ctx, Response, Table, full, missing};
use base::Time;
use bytes::{BufMut, Bytes, BytesMut};
use data::Station;
use film::{BANDS, Camera, layout};
use http::header::{CACHE_CONTROL, CONTENT_TYPE, HeaderValue};
use http_body::Frame;
use http_body_util::{BodyExt, StreamBody};
use serde_json::{Value, json};
use std::convert::Infallible;
use std::sync::Arc;
use std::time::Duration;
use tokio::time::{Instant, sleep, timeout};
use video::stage::{Beat, PER_SECOND, Song};
use wire::Question;

pub fn routes(r: &mut Table) {
    r.public("GET", "/stage", "what_devices_need_to_draw_the_video", false, stage);
    r.public("GET", "/look", "how_the_live_video_looks", false, |c| async move {
        c.json(&json!({"look": look(&c.st), "branding": crate::public::branding(&c.st), "on": c.engine().filming()}))
    });
    r.public("GET", "/camera", "the_camera_of_the_host", false, camera);
    r.public("GET", "/heard", "the_moment_a_player_started_from", false, |c| async move {
        let at = c.engine().ask::<i64>(&Question::Heard(c.q("tag"))).await.map(|a| a.0).filter(|at| *at > 0).ok_or_else(missing)?;
        c.json(&json!({"at": at}))
    });
}

/// What stays the same from one track to the next.
fn look(st: &Station) -> Value {
    let v = &st.video;
    let layouts: serde_json::Map<_, _> = layout::ARRANGEMENTS.iter().map(|n| (n.to_string(), json!(pieces(st, n)))).collect();
    json!({"layouts": layouts, "still": v.still, "hide_next": v.hide_next, "hide_address": v.hide_address, "name": st.name, "tagline": st.branding.tagline})
}

fn pieces(st: &Station, name: &str) -> Vec<data::Piece> {
    st.video.layouts.get(name).filter(|l| !l.is_empty()).cloned().unwrap_or_else(|| layout::usual(name))
}

/// How many bars a device draws: those of the arrangement with more room for them.
fn bars_of(st: &Station, shape: &str) -> usize {
    let all = [shape.to_string(), format!("{shape}_lyrics")];
    let bars = all.iter().flat_map(|n| pieces(st, n)).filter(|p| p.id == "bars");
    bars.map(|p| (p.w as i64 / 20).clamp(8, BANDS as i64) as usize).max().unwrap_or(0)
}

/// Pairs of measures as text: every character is the height of one bar, from 0 to 63, eight times a second. The device moves them from one
/// height to the next. Each one is the highest of those it stands for, so nothing that jumps gets lost.
///
/// Pages left open before an update keep listening: whoever changes how something is written gives it another name too. Those from before
/// 1.6.2 do not tell their shape, and would take these bars for something else: they get none.
fn written(list: &[Beat], bars: usize) -> String {
    const HEIGHTS: &[u8] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_";
    let mut out = String::with_capacity(list.len() / 2 * bars);
    for two in list.chunks_exact(2) {
        for i in 0..bars {
            let from = i * BANDS / bars;
            let to = ((i + 1) * BANDS / bars).max(from + 1);
            let v = two.iter().flat_map(|b| &b.bars[from..to]).max().unwrap();
            out.push(HEIGHTS[(v >> 2) as usize] as char);
        }
    }
    out
}

/// Whether the device has to be told about the track again.
fn other(song: &Song, last: &Song) -> bool {
    let same = Arc::ptr_eq(&song.lyrics, &last.lyrics) || song.lyrics == last.lyrics;
    let drift = song.position - last.position - song.at.since(last.at);
    song.started != last.started || !same || !song.lyrics.is_empty() && drift.abs() > 0.12
}

async fn stage(c: Ctx) -> Answer {
    if !c.st.video.on_device() {
        return Err(missing());
    }
    let asked = c.q("shape");
    let shape = if asked == "tall" { "tall" } else { "wide" };
    let (e, whole) = (c.engine(), c.q("whole") == "1");
    let mut hello = Hello::default();
    hello.say("ping", &Time::now().millis());
    flow(&c, hello, move |out| async move {
        let _here = e.watch(whole).await;
        let v = e.video_works();
        let (mut known, mut bars, mut shown): (Option<Arc<Station>>, _, _) = (None, 0, Value::Null);
        let (mut comment, mut goal, mut poll) = (None, None, None);
        let (mut filming, mut seen, mut last) = (None, 0, Song::default());
        let every = Duration::from_millis(950);
        let mut ping = Instant::now();
        let (mut next_bars, mut next_poll) = (ping, ping);
        loop {
            let st = e.st();
            if !st.video.on_device() {
                return;
            }
            // Whoever arranges the video sees it change everywhere.
            if known.as_ref().is_none_or(|k| !Arc::ptr_eq(k, &st)) {
                (bars, known) = (bars_of(&st, shape), Some(st.clone()));
                let l = look(&st);
                if l != shown {
                    if !out.say("look", &l).await {
                        return;
                    }
                    shown = l;
                }
            }
            let x = e.comment().await;
            if x != comment {
                if !out.say("comment", &x).await {
                    return;
                }
                comment = x;
            }
            let x = e.goal_bar(Time::now()).await;
            if x != goal {
                if !out.say("goal", &x).await {
                    return;
                }
                goal = x;
            }
            let now = Instant::now();
            if now >= next_poll {
                next_poll = now + every;
                let x = e.poll_card();
                if x != poll {
                    if !out.say("poll", &x).await {
                        return;
                    }
                    poll = x;
                }
            }
            let x = e.camera().map(|c| c.id);
            if x != filming {
                filming = x;
                if x.is_some() && !out.say("camera", &json!({"id": x})).await {
                    return;
                }
            }
            // One message a second: every one wakes up the phone.
            if now >= next_bars && bars > 0 && !st.video.still && !asked.is_empty() {
                next_bars = now + every;
                let (mut list, mut total) = v.beats(seen);
                if seen == 0 {
                    list.drain(..list.len().saturating_sub(15 * PER_SECOND)); // nobody hears the radio later than this
                }
                if list.len() % 2 > 0 {
                    list.pop(); // it waits for the other half of the pair
                    total -= 1;
                }
                seen = total;
                if let Some(first) = list.first() {
                    if !out.say("bars", &json!({"at": first.at.millis(), "count": bars, "bars": written(&list, bars)})).await {
                        return;
                    }
                    ping = now;
                }
            }
            if let Some(song) = v.song().filter(|s| other(s, &last)) {
                let lyrics: Vec<_> = song.lyrics.iter().map(|l| (l.at, &l.text)).collect();
                let x = json!({"started": song.started.millis(), "at": song.at.millis(), "position": song.position, "lyrics": lyrics});
                if !out.say("song", &x).await {
                    return;
                }
                last = song;
            }
            if ping.elapsed() > Duration::from_secs(15) {
                ping = Instant::now();
                if !out.say("ping", &Time::now().millis()).await {
                    return;
                }
            }
            sleep(Duration::from_millis(250)).await;
        }
    })
}

/// Every piece begins with its length (four bytes) and what it is: 'S' the script, which says when the camera must be seen, 'C' what a
/// decoder must know, 'K' a complete picture, 'P' another one. The last three carry their moment, in seconds.
fn piece(to: &mut BytesMut, kind: u8, at: Option<f64>, b: &[u8]) {
    to.put_u32((1 + b.len() + if at.is_some() { 8 } else { 0 }) as u32);
    to.put_u8(kind);
    if let Some(at) = at {
        to.put_f64(at);
    }
    to.put_slice(b);
}

/// Sends the camera of the host, as it is filmed, to a device that draws the video by itself.
async fn camera(c: Ctx) -> Answer {
    let cam = c.engine().camera().filter(|x| x.id == c.q_int("id", 0, i64::MAX) && c.st.video.on_device()).ok_or_else(missing)?;
    let from = Some(c.q_int("from", 0, i64::MAX)).filter(|n| *n > 0).map(Time::from_millis);
    let (tx, mut rx) = tokio::sync::mpsc::channel::<Bytes>(4);
    tokio::spawn(async move { reel(&cam, from, &tx).await });
    let body = futures_util::stream::poll_fn(move |cx| rx.poll_recv(cx).map(|b| b.map(|b| Ok::<_, Infallible>(Frame::data(b)))));
    let mut r: Response = http::Response::new(full(""));
    let body: Body = StreamBody::new(body).map_err(|e| match e {}).boxed_unsync();
    *r.body_mut() = body;
    let h = r.headers_mut();
    h.insert(CONTENT_TYPE, HeaderValue::from_static("application/octet-stream"));
    h.insert(CACHE_CONTROL, HeaderValue::from_static("no-store"));
    h.insert("x-accel-buffering", HeaderValue::from_static("no"));
    Ok(r)
}

async fn reel(cam: &Arc<Camera>, from: Option<Time>, to: &tokio::sync::mpsc::Sender<Bytes>) {
    let mut more = cam.changes();
    let (mut n, mut known) = (cam.begin(from), None);
    loop {
        more.borrow_and_update();
        let (list, next) = cam.shots(n);
        n = next;
        let mut out = BytesMut::new();
        let s = cam.script();
        if known != Some(s.n) {
            known = Some(s.n);
            let b = json!({"zero": s.zero.map_or(0, |z| z.millis()), "turns": s.turns, "over": s.over});
            piece(&mut out, b'S', None, b.to_string().as_bytes());
        }
        for p in list {
            let kind = if p.setup {
                b'C'
            } else if p.key {
                b'K'
            } else {
                b'P'
            };
            piece(&mut out, kind, Some(p.at), &p.data);
        }
        if !out.is_empty() && !matches!(timeout(Duration::from_secs(15), to.send(out.freeze())).await, Ok(Ok(()))) {
            return;
        }
        if s.gone {
            return;
        }
        tokio::select! {
            r = more.changed() => if r.is_err() { return },
            _ = to.closed() => return,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn bars_as_text() {
        let beat = |v: u8, i: usize| {
            let mut bars = [v; BANDS];
            bars[i] = 255;
            Beat { at: Time::ZERO, bars }
        };
        // The highest of the pair, and of those it stands for.
        assert_eq!(written(&[beat(0, 0), beat(4, 63)], 8), "_BBBBBB_");
        assert_eq!(written(&[beat(0, 0), beat(0, 1), beat(0, 2)], 64).len(), 64, "half a pair waits");
    }

    #[test]
    fn pieces_of_the_camera() {
        let mut b = BytesMut::new();
        piece(&mut b, b'S', None, b"{}");
        piece(&mut b, b'K', Some(1.5), b"xyz");
        assert_eq!(&b[..], &[&[0, 0, 0, 3][..], b"S{}", &[0, 0, 0, 12], b"K", &1.5f64.to_be_bytes(), b"xyz"].concat()[..]);
    }
}
