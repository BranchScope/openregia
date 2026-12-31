//! The computers that make the live videos: see `film::far`. Here they come in, and here they get their program.

use crate::crud::{Resource, Then, find, register};
use crate::ws::{self, Ear, Mouth, Said};
use crate::{Answer, Ctx, Fault, Response, Table, bad, bad_with, full, missing, send, sign_in, slow};
use bytes::Bytes;
use data::{Computer, Station};
use film::far::{self, Far, Hello, Welcome};
use http::header::{CACHE_CONTROL, CONTENT_DISPOSITION, CONTENT_LENGTH, CONTENT_TYPE, HeaderValue};
use radio::{Noted, SYSTEMS, clip, computer_program, new_computer_key, one_line};
use serde_json::{Map, json};
use std::collections::HashMap;
use std::path::Path;
use std::sync::{Arc, Mutex};
use std::time::Duration;
use tokio::io::{AsyncReadExt, AsyncSeekExt};
use tokio::sync::watch;
use tokio::time::{Instant, interval, timeout};

const HOME: &str = "/api/computer";
/// Only one works at a time: the others are there in case it is off.
const MOST: i64 = 5;
/// How often each side makes sure that the other is there.
const BEAT: Duration = Duration::from_secs(8);
/// The longest message that a computer sends.
const LONGEST: usize = 16 << 20;

/// The computers that are connected, by station.
#[derive(Default)]
pub struct Near(Mutex<HashMap<i64, Arc<One>>>);

struct One {
    far: Arc<Far>,
    to: Mouth,
    /// Changes at every sign of life.
    alive: watch::Sender<()>,
}

pub fn routes(r: &mut Table) {
    register::<Computer>(r);
    let s = "/api/stations/{station}/computers/{id}";
    r.on("GET", &format!("{s}/program"), "station:webhooks", "the_program_for_a_computer", |c| async move {
        let m = find::<Computer>(&c).await?;
        program(&c.q("system"), Some((here(&c), m.key))).await
    });
    r.on("GET", &format!("{s}/key"), "station:webhooks", "the_key_of_a_computer", |c| async move {
        let m = find::<Computer>(&c).await?;
        key(&c, &m)
    });
    r.on("POST", &format!("{s}/key"), "station:webhooks", "a_new_key_for_a_computer", |c| async move {
        let mut m = find::<Computer>(&c).await?;
        new_computer_key(&mut m);
        c.app.db.update(&mut m, &["key", "key_hash"]).await?;
        c.audit("update", "computer", m.id, &m.name, Map::new()).await;
        c.engine().computers_changed(m.id, true).await;
        key(&c, &m)
    });
    r.on("GET", HOME, "public", "a_computer_that_makes_the_live_video_websocket", |c| async move {
        let m = knows(&c).await?;
        ws::open(c, LONGEST, |c, from, to| welcome(c, m, from, to))
    });
    r.on("GET", &format!("{HOME}/program/{{system}}"), "public", "the_program_for_a_computer", |c| async move {
        if !c.s.limit.allow(&format!("program|{}", c.net()), 30, Duration::from_secs(600)) {
            return Err(slow());
        }
        program(c.piece("system"), None).await
    });
    r.on("GET", &format!("{HOME}/font/{{n}}"), "public", "a_font_for_a_computer_that_makes_the_live_video", |c| async move {
        knows(&c).await?;
        let fonts = film::text::system_fonts();
        let f = c.piece("n").parse::<usize>().ok().and_then(|n| fonts.get(n)).ok_or_else(missing)?;
        send::file(&c.head.headers, &film::text::folder().join(f), "application/octet-stream").await
    });
    r.on("GET", &format!("{HOME}/clip/{{name}}"), "public", "the_video_of_a_track_for_a_computer", |c| async move {
        let m = knows(&c).await?;
        let f = c.app.engine(m.station_id).helper().filter(|f| f.hello.id == m.id).ok_or_else(missing)?;
        let p = f.clip(c.piece("name")).ok_or_else(missing)?;
        send::file(&c.head.headers, Path::new(&p), "application/octet-stream").await.map_err(|_| missing())
    });
}

impl Resource for Computer {
    const PATH: &'static str = "computers";
    const PERM: &'static str = "webhooks";
    const CLASS: &'static str = "computer";

    fn name(&self) -> String {
        self.name.clone()
    }

    async fn defaults(_: &Ctx, m: &mut Self) -> Result<(), Fault> {
        m.is_enabled = true;
        Ok(())
    }

    async fn check(c: &Ctx, old: Option<&Self>, m: &mut Self) -> Result<(), Fault> {
        m.name = clip(&one_line(&m.name), 40).into();
        if m.name.is_empty() {
            return Err(bad("give_it_a_name"));
        }
        if !(0..=10_000).contains(&m.upload) {
            return Err(bad("invalid_data"));
        }
        // Only the program tells these.
        let o = old.cloned().unwrap_or_default();
        (m.system, m.card, m.codec, m.seen_at) = (o.system, o.card, o.codec, o.seen_at);
        if old.is_some() {
            (m.key, m.key_hash, m.created_at) = (o.key, o.key_hash, o.created_at);
            return Ok(());
        }
        if c.app.db.count::<Computer>("WHERE station_id = $1", &[&c.st.id]).await? >= MOST {
            return Err(bad_with(base::err("no_more_than_n_computers", &[("n", &MOST)])));
        }
        new_computer_key(m);
        Ok(())
    }

    async fn leaving(c: &Ctx, m: &Self) -> Then {
        let (e, id) = (c.engine(), m.id);
        Some(Box::pin(async move { e.computers_changed(id, true).await }))
    }

    async fn after(c: &Ctx, _: Option<&Self>, m: Option<&Self>) {
        if let Some(m) = m {
            c.engine().computers_changed(m.id, false).await;
        }
    }

    async fn show(c: &Ctx, l: &mut [Self]) -> Result<(), Fault> {
        c.engine().show_computers(l);
        Ok(())
    }
}

fn key(c: &Ctx, m: &Computer) -> Answer {
    c.json(&json!({"address": c.app.url(""), "key": m.key, "systems": SYSTEMS}))
}

/// The address of the control panel, as the browser that asks sees it: the computer can surely reach that one.
fn here(c: &Ctx) -> String {
    let host = |s: &str| url::Url::parse(s).ok().filter(|u| matches!(u.scheme(), "http" | "https"));
    let (asked, seen) = (host(&c.q("at")), host(&format!("http://{}", crate::host(&c.head))));
    match (asked, seen) {
        (Some(a), Some(s)) if a.host() == s.host() => a[..url::Position::BeforePath].to_string(),
        _ => c.app.url(""),
    }
}

/// Finds out which computer is asking.
async fn knows(c: &Ctx) -> Result<Computer, Fault> {
    if let Some(m) = c.app.computer_by(c.header("x-openregia-computer")).await? {
        return Ok(m);
    }
    if !c.s.limit.allow(&format!("computer|{}", c.net()), 60, Duration::from_secs(600)) {
        return Err(slow());
    }
    Err(sign_in())
}

/// The connection with a computer that makes the videos.
async fn welcome(c: Ctx, mut m: Computer, mut from: Ear, to: Mouth) {
    let first = timeout(Duration::from_secs(15), from.next()).await;
    let Ok(Some(Said::Sound(b))) = first else { return };
    let Some(mut hello) = far::heard::<Hello>(far::HELLO, &b) else { return };
    let Ok(Some(st)) = c.app.db.get::<Station>(m.station_id).await else { return };
    let e = c.app.engine(m.station_id);
    let mut w = Welcome {
        station: st.name,
        texts: c.app.computer_texts(),
        fonts: film::text::system_fonts().into_iter().map(String::from).collect(),
        update: hello.version != radio::VERSION,
        wait: String::new(),
    };
    if !m.is_enabled {
        w.wait = "off".into();
    } else if !w.update && e.helper().is_some_and(|f| f.hello.id != m.id) {
        w.wait = "busy".into();
    }
    if !to.sound(far::told(far::WELCOME, &w)).await || w.update || !w.wait.is_empty() || c.app.passive() {
        return;
    }
    // Whoever is there already stays, if it still answers.
    if e.helper().is_some() && c.s.near.answers(m.station_id).await {
        to.close_saying("busy").await;
        return;
    }
    if c.app.computer_here(&mut m, &mut hello).await.noted("a computer").is_none() {
        return;
    }
    let name = m.name.clone();
    tracing::info!(station = m.station_id, computer = name, system = hello.system, codec = hello.codec, "a computer is ready to make the video");
    let (out, orders) = tokio::sync::mpsc::channel(2048);
    let one = Arc::new(One { far: Far::new(hello, out), to: to.clone(), alive: watch::Sender::new(()) });
    c.s.near.0.lock().unwrap().insert(m.station_id, one.clone());
    let v = e.video_works();
    v.serve(one.far.clone());
    let why = serve(&one, from, orders).await;
    let (v, f) = (v.clone(), one.far.clone());
    // It waits for the programs that were reading from it.
    drop(tokio::task::spawn_blocking(move || v.served(&f)).await);
    c.s.near.0.lock().unwrap().retain(|_, x| !Arc::ptr_eq(x, &one));
    c.app.computer_gone(m.id).await;
    tracing::info!(station = m.station_id, computer = name, why, "the computer is gone");
    to.close_saying("gone").await;
}

/// Carries the messages until one of the two goes away.
async fn serve(one: &One, mut from: Ear, mut orders: tokio::sync::mpsc::Receiver<Bytes>) -> String {
    let mut over = one.far.over();
    let sends = async {
        while let Some(b) = orders.recv().await {
            let n = b.len();
            if !one.to.sound(b).await {
                return "it takes nothing any more".to_string();
            }
            one.far.sent.add(n);
        }
        String::new()
    };
    let hears = async {
        while let Some(m) = from.sign().await {
            one.alive.send_replace(());
            if let Some(Said::Sound(b)) = m
                && let Err(e) = one.far.received(&b)
            {
                return e;
            }
        }
        "the connection was closed".to_string()
    };
    let beats = async {
        let (mut tick, mut alive) = (interval(BEAT), one.alive.subscribe());
        let mut last = Instant::now();
        loop {
            tokio::select! {
                _ = alive.changed() => last = Instant::now(),
                _ = tick.tick() => {
                    if last.elapsed() > 3 * BEAT || !one.to.ping().await {
                        return "it does not answer".to_string();
                    }
                }
            }
        }
    };
    tokio::select! {
        why = sends => why,
        why = hears => why,
        why = beats => why,
        _ = over.wait_for(|over| *over) => "it was sent away".into(),
    }
}

impl Near {
    /// Whether the computer of a station is still there.
    async fn answers(&self, station: i64) -> bool {
        let Some(one) = self.0.lock().unwrap().get(&station).cloned() else { return false };
        let mut alive = one.alive.subscribe();
        one.to.ping().await && timeout(Duration::from_secs(3), alive.changed()).await.is_ok_and(|r| r.is_ok())
    }
}

/// What the program needs to find its station, ready to be put at its end: systems ignore what comes after a program.
fn card(address: &str, key: &str) -> Vec<u8> {
    let b = json!({"address": address, "key": key}).to_string().into_bytes();
    let n = (b.len() as u32).to_be_bytes();
    [&b[..], &n, b"\0OpenRegia card\0"].concat()
}

/// Hands out the program. For Windows, where it starts with a double click, it carries the address and the key.
async fn program(system: &str, to: Option<(String, String)>) -> Answer {
    let p = computer_program(system).ok_or_else(|| bad("there_is_no_program_for_this_system"))?;
    let mut f = tokio::fs::File::open(p).await?;
    f.seek(std::io::SeekFrom::End(-4)).await?; // gzip ends with the size of what is inside
    let size = f.read_u32_le().await?;
    f.rewind().await?;
    let windows = system.starts_with("windows");
    let more = to.filter(|_| windows).map(|(address, key)| card(&address, &key)).unwrap_or_default();
    let total = size as u64 + more.len() as u64;
    let open = async_compression::tokio::bufread::GzipDecoder::new(tokio::io::BufReader::new(f));
    let mut r = Response::new(full(""));
    *r.body_mut() = send::flow(open.chain(std::io::Cursor::new(more)));
    let h = r.headers_mut();
    h.insert(CONTENT_TYPE, HeaderValue::from_static("application/octet-stream"));
    h.insert(
        CONTENT_DISPOSITION,
        HeaderValue::from_static(if windows { "attachment; filename=\"openregia-video.exe\"" } else { "attachment; filename=\"openregia-video\"" }),
    );
    h.insert(CONTENT_LENGTH, total.into());
    h.insert(CACHE_CONTROL, HeaderValue::from_static("no-store"));
    Ok(r)
}

#[cfg(test)]
mod tests {
    #[test]
    fn a_card() {
        let b = super::card("https://radio.example", "abc");
        let end = b.strip_suffix(b"\0OpenRegia card\0").unwrap();
        let (json, n) = end.split_at(end.len() - 4);
        assert_eq!(u32::from_be_bytes(n.try_into().unwrap()) as usize, json.len());
        assert_eq!(json, br#"{"address":"https://radio.example","key":"abc"}"#);
    }
}
