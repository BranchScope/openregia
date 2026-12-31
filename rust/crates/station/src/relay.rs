//! Sends the station to another server, Icecast or Shoutcast.

use crate::Station;
use crate::mount::{Mount, thread};
use crate::web::{bad, basic, connect, head};
use std::io::{BufReader, Read, Result, Write};
use std::net::TcpStream;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::{Duration, Instant};
use url::form_urlencoded::byte_serialize;
use wire::News;

const SILENCE: Duration = Duration::from_secs(20);

pub struct Relay {
    pub want: wire::Relay,
    stop: Arc<AtomicBool>,
}

impl Drop for Relay {
    fn drop(&mut self) {
        self.stop.store(true, Ordering::Relaxed);
    }
}

pub fn start(st: &Arc<Station>, want: wire::Relay, name: String, genre: String) -> Relay {
    let stop = Arc::new(AtomicBool::new(false));
    let (st, w, s) = (st.clone(), want.clone(), stop.clone());
    thread("relay", 256, move || {
        crate::limits::background(2);
        let mount = st.encoded(w.codec, w.kbps);
        mount.users.fetch_add(1, Ordering::Relaxed);
        let mut wait = 3;
        while !s.load(Ordering::Relaxed) {
            if !st.master.on() {
                std::thread::sleep(Duration::from_millis(300));
                continue;
            }
            let began = Instant::now();
            let result = talk(&st, &w, &name, &genre, &mount, &s);
            if s.load(Ordering::Relaxed) {
                break;
            }
            let why = result.err().map_or("the server closed the connection".into(), |e| e.to_string());
            st.tell.note(News::Relay { id: w.id, on: false, why });
            wait = if began.elapsed() > Duration::from_secs(60) { 3 } else { (wait * 2).min(30) };
            for _ in 0..wait * 5 {
                if s.load(Ordering::Relaxed) {
                    break;
                }
                std::thread::sleep(Duration::from_millis(200));
            }
        }
        mount.users.fetch_sub(1, Ordering::Relaxed);
        st.unused();
    });
    Relay { want, stop }
}

fn clean(s: &str) -> String {
    s.chars().map(|c| if c.is_control() { ' ' } else { c }).collect()
}

fn talk(st: &Station, w: &wire::Relay, name: &str, genre: &str, mount: &Arc<Mount>, stop: &AtomicBool) -> Result<()> {
    let mut to = if w.kind == "icecast" { icecast(w, name, genre)? } else { shoutcast(w, name, genre)? };
    st.tell.note(News::Relay { id: w.id, on: true, why: String::new() });
    let start = mount.wake(0.0);
    if let Some(h) = &start.head {
        to.write_all(&h.data)?;
    }
    let (mut next, mut said, mut quiet) = (start.next, None, Instant::now());
    while !stop.load(Ordering::Relaxed) {
        let (first, new) = mount.wait(next, Duration::from_secs(1));
        next = first + new.len() as u64;
        if !new.is_empty() {
            quiet = Instant::now();
        } else if quiet.elapsed() > SILENCE {
            return Err(bad("the station has no sound"));
        }
        for c in new {
            to.write_all(&c.data)?;
            if said.as_ref() != Some(&c.shown.text) {
                said = Some(c.shown.text.clone());
                if !w.codec.is_ogg() && !c.shown.text.is_empty() {
                    let (w, title) = (w.clone(), c.shown.text.clone());
                    thread("title", 128, move || {
                        if let Err(e) = say(&w, &title) {
                            tracing::debug!(relay = w.id, err = %e, "the title did not reach the other server");
                        }
                    });
                }
            }
        }
    }
    Ok(())
}

fn path(w: &wire::Relay) -> String {
    format!("/{}", w.mount.trim_start_matches('/'))
}

fn user(w: &wire::Relay) -> &str {
    if w.user.is_empty() { "source" } else { &w.user }
}

fn icecast(w: &wire::Relay, name: &str, genre: &str) -> Result<TcpStream> {
    let mut s = connect(&w.host, w.port, SILENCE)?;
    let ask = format!(
        "SOURCE {} HTTP/1.0\r\nHost: {}:{}\r\nAuthorization: Basic {}\r\nUser-Agent: OpenRegia\r\nContent-Type: {}\r\nIce-Name: {}\r\nIce-Genre: {}\r\nIce-Public: {}\r\nIce-Audio-Info: samplerate=44100;channels=2;bitrate={}\r\n\r\n",
        path(w),
        w.host,
        w.port,
        basic(user(w), &w.password),
        w.codec.content_type(),
        clean(name),
        clean(genre),
        w.public as u8,
        w.kbps
    );
    s.write_all(ask.as_bytes())?;
    let (status, _) = head(&mut BufReader::with_capacity(1, &s))?;
    match status {
        200 => Ok(s),
        401 => Err(bad("wrong user or password")),
        403 => Err(bad("the address is taken, or the server is full")),
        n => Err(bad(format!("it answered {n}"))),
    }
}

/// The password with everything that Shoutcast puts in it: the user, and the number of the stream.
fn shout_password(w: &wire::Relay) -> String {
    let mut p = if w.user.is_empty() { w.password.clone() } else { format!("{}:{}", w.user, w.password) };
    if w.kind == "shoutcast2" && !w.mount.is_empty() {
        p += &format!(":#{}", w.mount.trim_start_matches('#'));
    }
    p
}

fn shoutcast(w: &wire::Relay, name: &str, genre: &str) -> Result<TcpStream> {
    let mut s = connect(&w.host, w.port + 1, SILENCE)?; // sources knock at the next door
    s.write_all(format!("{}\r\n", clean(&shout_password(w))).as_bytes())?;
    let mut answer = vec![];
    let mut b = [0u8];
    while !answer.ends_with(b"\n") && answer.len() < 200 && s.read(&mut b)? > 0 {
        answer.push(b[0]);
    }
    if !answer.starts_with(b"OK") {
        return Err(bad(format!("it answered {:?}", String::from_utf8_lossy(&answer).trim())));
    }
    s.write_all(
        format!(
            "content-type:{}\r\nicy-name:{}\r\nicy-genre:{}\r\nicy-pub:{}\r\nicy-br:{}\r\n\r\n",
            w.codec.content_type(),
            clean(name),
            clean(genre),
            w.public as u8,
            w.kbps
        )
        .as_bytes(),
    )?;
    Ok(s)
}

/// Tells the other server what is playing.
fn say(w: &wire::Relay, title: &str) -> Result<()> {
    let song: String = byte_serialize(title.as_bytes()).collect();
    let mut s = connect(&w.host, w.port, Duration::from_secs(8))?;
    let ask = if w.kind == "icecast" {
        let mount: String = byte_serialize(path(w).as_bytes()).collect();
        format!(
            "GET /admin/metadata?mode=updinfo&mount={mount}&song={song}&charset=UTF-8 HTTP/1.0\r\nHost: {}:{}\r\nAuthorization: Basic {}\r\nUser-Agent: OpenRegia\r\n\r\n",
            w.host,
            w.port,
            basic(user(w), &w.password)
        )
    } else {
        let pass: String = byte_serialize(shout_password(w).as_bytes()).collect();
        format!("GET /admin.cgi?mode=updinfo&pass={pass}&song={song} HTTP/1.0\r\nHost: {}:{}\r\nUser-Agent: OpenRegia (Mozilla compatible)\r\n\r\n", w.host, w.port)
    };
    s.write_all(ask.as_bytes())?;
    let (status, _) = head(&mut BufReader::new(&s))?;
    if status == 200 { Ok(()) } else { Err(bad(format!("it answered {status}"))) }
}
