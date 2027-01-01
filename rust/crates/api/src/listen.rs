//! Whoever comes to listen: who they are, whether they may, and what they are told. The sound goes out from the process of the station.

use crate::{Response, Server, agent_of, ctx::query, empty, full, host, language, plain, send};
use base::area::Spot;
use base::i18n::t;
use data::{Mount, Station};
use http::header::*;
use http::request::Parts;
use http::{HeaderMap, StatusCode, Version};
use serde_json::json;
use std::borrow::Cow;
use std::os::fd::OwnedFd;
use std::sync::Arc;
use wire::{Found, Question, Visitor};

/// Seconds of recent sound set aside for whoever connects.
const MOST: f64 = 10.0;

/// What the sound of a listener takes with it: the first lines of the answer, and who they are.
pub struct Guest {
    pub station: i64,
    pub visitor: Visitor,
    pub headers: Vec<(&'static str, String)>,
}

pub enum Heard {
    Said(Response),
    Come(Box<Guest>),
}

impl Guest {
    /// The beginning of an answer without a length and without pieces, as every radio does.
    pub fn hello(&self, version: Version) -> Vec<u8> {
        let v = if version == Version::HTTP_10 { "1.0" } else { "1.1" };
        let mut s = format!("HTTP/{v} 200 OK\r\n");
        for (k, v) in &self.headers {
            s += &format!("{k}: {v}\r\n");
        }
        s += "Connection: close\r\n\r\n";
        s.into_bytes()
    }
}

fn apple(player: &str) -> bool {
    player.contains("AppleCoreMedia")
        || player.contains("iPhone")
        || player.contains("iPad")
        || player.contains("Macintosh") && player.contains("Safari/") && !player.contains("Chrome/")
}

/// Some players start only with a certain number of bytes, and those of Apple with some seconds.
fn reserve(chosen: f64, kbps: i64, ogg: bool, player: &str) -> f64 {
    let mut most = chosen;
    if !ogg {
        most = most.max((40 << 10) as f64 / (kbps.max(64) * 125) as f64);
    }
    if apple(player) {
        most = most.max(5.0);
    }
    most.min(chosen.max(MOST))
}

fn ogg(kind: &str) -> bool {
    kind.contains("ogg") || kind.contains("opus")
}

/// A header holds one line, and not every letter.
fn line(s: &str) -> String {
    radio::one_line(s)
}

fn address(station: &str, mount: &str) -> String {
    const PIECE: percent_encoding::AsciiSet = percent_encoding::NON_ALPHANUMERIC.remove(b'-').remove(b'_').remove(b'.').remove(b'~');
    format!("/listen/{station}/{}", percent_encoding::utf8_percent_encode(mount, &PIECE))
}

/// The key of the second server, when it is the one that asks.
fn radio_key(h: &HeaderMap) -> Option<String> {
    use base64::Engine;
    let b = base64::engine::general_purpose::STANDARD.decode(h.get(AUTHORIZATION)?.to_str().ok()?.strip_prefix("Basic ")?).ok()?;
    Some(String::from_utf8(b).ok()?.strip_prefix("standby:")?.to_string())
}

/// Another server has the same sound.
fn sent_there(to: &str, query: Option<&str>) -> Response {
    let to = query.map_or(to.to_string(), |q| format!("{to}?{q}"));
    let mut r = Response::new(empty());
    *r.status_mut() = StatusCode::FOUND;
    if let Ok(v) = HeaderValue::from_str(&to) {
        r.headers_mut().insert(LOCATION, v);
    }
    r.headers_mut().insert(CACHE_CONTROL, HeaderValue::from_static("no-store"));
    r.headers_mut().insert(ACCESS_CONTROL_ALLOW_ORIGIN, HeaderValue::from_static("*"));
    r
}

fn clear(s: &str) -> String {
    percent_encoding::percent_decode_str(s).decode_utf8_lossy().into_owned()
}

impl Server {
    pub(crate) async fn sound(&self, h: &Parts, path: &str, ip: &str, secure: bool) -> Response {
        if let Some(p) = path.strip_prefix("/hls/") {
            let Some((station, file)) = p.split_once('/') else { return send::not_found() };
            return self.hls(h, &clear(station), &clear(file), ip).await;
        }
        match self.listen(h, path.trim_start_matches("/listen/"), ip, secure).await {
            Heard::Said(r) => r,
            Heard::Come(g) => self.pump(*g),
        }
    }

    /// Who is at `station/address`? Everything is decided here, and nothing has been sent yet.
    pub(crate) async fn listen(&self, h: &Parts, path: &str, ip: &str, secure: bool) -> Heard {
        if h.method == "OPTIONS" {
            let mut r = Response::new(empty());
            *r.status_mut() = StatusCode::NO_CONTENT;
            r.headers_mut().insert(ACCESS_CONTROL_ALLOW_ORIGIN, HeaderValue::from_static("*"));
            r.headers_mut().insert(ACCESS_CONTROL_ALLOW_HEADERS, HeaderValue::from_static("Icy-MetaData, Range"));
            return Heard::Said(r);
        }
        let lang = language(&h.uri, &h.headers);
        let no = |code: u16, id: &str| Heard::Said(plain(code, &t(&lang, id, &[])));
        if h.method != "GET" && h.method != "HEAD" {
            return no(405, "method_not_supported");
        }
        let (station, mount) = path.split_once('/').unwrap_or((path, ""));
        let (station, mount) = (clear(station), clear(mount));
        let Some(st) = self.station_by_name(&station).filter(|s| s.is_enabled) else { return no(404, "station_not_found") };
        let name = mount.trim_end_matches(".m3u").trim_end_matches(".pls");
        let e = self.app.engine(st.id);
        let Some(m) = e.mount(name) else { return no(404, "stream_not_found") };
        if name != mount {
            return Heard::Said(self.playlist_file(h, &st, &m, &mount, secure).await);
        }
        let q = |n: &str| query(h.uri.query().unwrap_or_default(), n);
        let mut player = Cow::from(agent_of(&h.headers));
        if q("on") == "alexa" && !player.contains("Alexa") {
            player = format!("Alexa {player}").into(); // the skill says so, the device does not always
        }
        let Some(state) = self.app.hub.mount(st.id, &m.name) else { return no(503, "stream_not_active") };
        let ogg = ogg(&state.kind);
        let mut v =
            Visitor { mount: m.name.clone(), ip: ip.into(), agent: player.to_string(), tag: q("tag"), most: m.max_listener_hours as f64 * 3600.0, ..Default::default() };
        // The management area asks for the shortest possible delay.
        v.burst = match q("burst").parse::<f64>() {
            Ok(b) if b >= 0.0 => b.min(MOST),
            _ => reserve(st.broadcast.listen_buffer, m.bitrate, ogg, &player),
        };
        // The second server takes each address once, for everybody who listens there.
        v.pretend = self.app.pretends(&h.headers);
        let second = match radio_key(&h.headers) {
            Some(k) => self.app.standby_key(&k).await,
            None => false,
        };
        if second || v.tag == radio::SECOND {
            v.tag = if second { radio::SECOND.into() } else { String::new() };
        }
        let show = q("show");
        match q("from").parse::<i64>() {
            Ok(ms) if ms > 0 && st.back_minutes > 0 => v.from = ms,
            _ if second => (v.burst, v.most) = (0.0, 0.0),
            _ if show.is_empty() => v.intro = m.intro_path.clone(),
            _ => {}
        }
        if !show.is_empty() {
            // Another radio takes a show from here: that and nothing else.
            match self.app.given_part(st.id, &show).await {
                None => return no(404, "stream_not_found"),
                Some((_, false)) => {
                    let mut r = plain(503, &t(&lang, "stream_not_active", &[]));
                    r.headers_mut().insert(RETRY_AFTER, HeaderValue::from_static("2"));
                    return Heard::Said(r);
                }
                Some((tag, true)) => (v.part, v.tag) = (show, tag),
            }
        }
        if !second
            && !v.pretend
            && let Err(e) = self.app.may_listen(st.id, ip, &player)
        {
            return Heard::Said(plain(403, &e.say(&lang)));
        }
        if state.kind.is_empty() || !state.online && !state.asleep {
            let mut r = plain(503, &t(&lang, "the_station_isnt_broadcasting", &[]));
            r.headers_mut().insert(RETRY_AFTER, HeaderValue::from_static("5"));
            return Heard::Said(r);
        }
        if !second
            && !v.pretend
            && v.part.is_empty()
            && v.from == 0
            && let Some(there) = self.app.better_there(st.id, &m.name, ip, secure).await
        {
            return Heard::Said(sent_there(&format!("{there}{}", address(&st.short_name, &m.name)), h.uri.query()));
        }
        v.icy = h.headers.get("icy-metadata").is_some_and(|x| x == "1") && !ogg;
        let mut headers = vec![
            ("Content-Type", state.kind.clone()),
            ("Cache-Control", "no-cache, no-store".into()),
            ("Access-Control-Allow-Origin", "*".into()),
            ("Access-Control-Expose-Headers", "Icy-MetaInt, Icy-Name, Icy-Br".into()),
            ("X-Accel-Buffering", "no".into()),
            ("X-Content-Type-Options", "nosniff".into()),
            ("Accept-Ranges", "none".into()),
            ("icy-name", line(&st.name)),
            ("icy-genre", line(&st.genre)),
            ("icy-description", line(&st.description)),
            ("icy-url", line(&st.url)),
            ("icy-br", m.bitrate.to_string()),
        ];
        if v.icy {
            headers.push(("icy-metaint", wire::ICY_EVERY.to_string()));
        }
        let g = Guest { station: st.id, visitor: v, headers };
        if h.method == "HEAD" {
            return Heard::Said(with_headers(&g));
        }
        Heard::Come(Box::new(g))
    }

    /// The sound passes from here when the connection cannot be given away: HTTP/2, or one that has already been used.
    fn pump(&self, g: Guest) -> Response {
        let mut r = with_headers(&g);
        let pair = std::os::unix::net::UnixStream::pair().and_then(|(a, b)| {
            a.set_nonblocking(true)?;
            Ok((tokio::net::UnixStream::from_std(a)?, OwnedFd::from(b)))
        });
        if let Ok((ours, theirs)) = pair
            && self.app.welcome(g.station, g.visitor, vec![], theirs)
        {
            *r.body_mut() = send::flow(ours);
            return r;
        }
        plain(503, "not available")
    }

    async fn playlist_file(&self, h: &Parts, st: &Station, m: &Mount, name: &str, secure: bool) -> Response {
        let own = self.app.settings().base_url.clone();
        let own = if own.is_empty() { format!("{}://{}", if secure { "https" } else { "http" }, host(h)) } else { own };
        let end = address(&st.short_name, &m.name);
        // Players go to the second address when the first one does not answer.
        let all: Vec<String> =
            [own.trim_end_matches('/').to_string(), self.app.standby_address().await].into_iter().filter(|a| !a.is_empty()).map(|a| format!("{a}{end}")).collect();
        let title = line(&st.name);
        let (kind, text) = if name.ends_with(".pls") {
            let mut s = format!("[playlist]\nNumberOfEntries={}\n", all.len());
            for (i, a) in all.iter().enumerate() {
                let n = i + 1;
                s += &format!("File{n}={a}\nTitle{n}={title}\nLength{n}=-1\n");
            }
            ("audio/x-scpls", s + "Version=2\n")
        } else {
            ("audio/x-mpegurl", all.iter().fold(String::from("#EXTM3U\n"), |s, a| s + &format!("#EXTINF:-1,{title}\n{a}\n")))
        };
        let mut r = Response::new(full(text));
        r.headers_mut().insert(CONTENT_TYPE, HeaderValue::from_static(kind));
        let save = format!("attachment; filename=\"{}{}\"", st.short_name, radio::ext(name));
        r.headers_mut().insert(CONTENT_DISPOSITION, HeaderValue::from_str(&save).unwrap());
        r
    }

    async fn hls(&self, h: &Parts, station: &str, file: &str, ip: &str) -> Response {
        if let Some(file) = file.strip_prefix("tv/") {
            let Some(st) = self.station_by_name(station) else { return send::not_found() };
            return self.tv(&h.headers, &self.app.engine(st.id), file, ip).await;
        }
        let kind = match file.rsplit('.').next().unwrap_or_default() {
            "m3u8" => "application/vnd.apple.mpegurl",
            "aac" => "audio/aac",
            "ts" => "video/mp2t",
            "mp4" => "video/mp4",
            "m4s" => "video/iso.segment",
            _ => "",
        };
        let good = !kind.is_empty() && !file.starts_with('.') && file.bytes().all(|b| b.is_ascii_alphanumeric() || b"_.-".contains(&b));
        let Some(st) = self.station_by_name(station).filter(|_| good) else { return send::not_found() };
        let e = self.app.engine(st.id);
        let mut own = false;
        let mut r = if file.starts_with("video") {
            let Some(folder) = e.page_video() else { return send::not_found() };
            send::file(&h.headers, &folder.join(file), kind).await.unwrap_or_else(|_| send::not_found())
        } else {
            if !st.enable_hls {
                return send::not_found();
            }
            let n = |n: &str| query(h.uri.query().unwrap_or_default(), n).parse::<i64>().ok();
            let spot = if st.local_ads { self.app.geo.look(ip).spot() } else { Spot::default() };
            let q = Question::File { name: file.into(), piece: n("_HLS_msn"), part: n("_HLS_part").and_then(|p| p.try_into().ok()), spot };
            match e.ask::<Found>(&q).await {
                Some((f, b)) if f.there => {
                    own = f.own;
                    send::content(&h.headers, b, kind, None)
                }
                _ => return send::not_found(),
            }
        };
        if r.status().as_u16() >= 400 {
            return r;
        }
        r.headers_mut().insert(ACCESS_CONTROL_ALLOW_ORIGIN, HeaderValue::from_static("*"));
        if file.ends_with(".m3u8") {
            r.headers_mut().insert(CACHE_CONTROL, HeaderValue::from_static("no-cache"));
            return r;
        }
        r.headers_mut().insert(CACHE_CONTROL, HeaderValue::from_static(if own { "private, max-age=60" } else { "public, max-age=60" }));
        let name = file.rsplit_once('_').map_or(file, |(n, _)| n);
        let size = r.headers().get(CONTENT_LENGTH).and_then(|v| v.to_str().ok()?.parse().ok()).unwrap_or(0);
        if !self.app.pretends(&h.headers)
            && let Err(e) = self.app.touch_hls(st.id, name, ip, agent_of(&h.headers), size)
        {
            return plain(403, &e.say(&language(&h.uri, &h.headers)));
        }
        r
    }

    /// The titles and the listeners as Icecast tells them.
    pub(crate) fn icecast_status(&self) -> Response {
        let mut out = vec![];
        for e in self.app.engines() {
            let st = e.st();
            if !st.enable_public_page {
                continue;
            }
            let per = self.app.hub.per_mount(st.id);
            for m in e.mounts().iter().filter(|m| m.is_visible) {
                let title = self.app.hub.mount(st.id, &m.name).map(|s| s.title).unwrap_or_default();
                let n = per.get(&m.name).map_or(0, |c| c.total);
                let at = self.app.url(&format!("/listen/{}/{}", st.short_name, m.name));
                out.push(json!({"listeners": n, "listenurl": at, "server_name": st.name, "title": title, "bitrate": m.bitrate}));
            }
        }
        let mut r = Response::new(full(format!("{}\n", json!({"icestats": {"server_id": "OpenRegia", "source": out}}))));
        r.headers_mut().insert(CONTENT_TYPE, HeaderValue::from_static("application/json"));
        r.headers_mut().insert(ACCESS_CONTROL_ALLOW_ORIGIN, HeaderValue::from_static("*"));
        r
    }

    /// A station whose page is open to everybody.
    pub fn public_station(&self, id: i64) -> Option<Arc<Station>> {
        self.app.engines().iter().map(|e| e.st()).find(|s| s.id == id && s.is_enabled && s.enable_public_page)
    }

    /// The main station, if one was chosen and its page is open.
    pub fn main_station(&self) -> Option<Arc<Station>> {
        self.public_station(self.app.settings().main_station_id)
    }
}

fn with_headers(g: &Guest) -> Response {
    let mut r = Response::new(empty());
    let h: &mut HeaderMap = r.headers_mut();
    for (k, v) in &g.headers {
        if let Ok(v) = HeaderValue::from_bytes(v.as_bytes()) {
            h.insert(HeaderName::try_from(*k).unwrap(), v);
        }
    }
    r
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn how_much_to_send_at_once() {
        for (kbps, chosen, player, least, most) in [
            (320, 2.0, "Mozilla/5.0 (Windows NT 10.0) Chrome/143.0 Safari/537.36", 2.0, 2.0),
            (128, 2.0, "Mozilla/5.0 (Windows NT 10.0) Chrome/143.0 Safari/537.36", 2.5, 2.6),
            (64, 2.0, "VLC/3.0", 5.0, 5.2),
            (320, 2.0, "Mozilla/5.0 (iPhone; CPU iPhone OS 27_2 like Mac OS X) AppleWebKit/605.1.15 Safari/604.1", 5.0, 5.0),
            (320, 2.0, "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 Chrome/143.0 Safari/537.36", 2.0, 2.0),
            (320, 8.0, "AppleCoreMedia/1.0.0", 8.0, 8.0),
        ] {
            let n = reserve(chosen, kbps, false, player);
            assert!(n >= least && n <= most, "{kbps} kbps, {player}: {n:.2} s");
        }
        assert_eq!(reserve(2.0, 32, true, "VLC/3.0"), 2.0);
    }
}
