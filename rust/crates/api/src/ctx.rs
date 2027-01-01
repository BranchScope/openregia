//! A request: who makes it, about which station, and how it is answered.

use crate::{Body, Fault, Response, Server, bad};
use base::{Time, i18n};
use bytes::{Bytes, BytesMut};
use data::{Record, Session, Station, User};
use http::header::{CACHE_CONTROL, CONTENT_DISPOSITION, CONTENT_ENCODING, CONTENT_TYPE, HeaderName, HeaderValue, VARY};
use http::{HeaderMap, StatusCode};
use http_body_util::BodyExt;
use jiff::tz::TimeZone;
use radio::{App, Config, Error, clean, hash_token, net_of};
use serde::Serialize;
use serde::de::DeserializeOwned;
use serde_json::{Map, Value};
use std::io::Write;
use std::net::SocketAddr;
use std::path::PathBuf;
use std::sync::{Arc, Mutex};
use tokio::io::AsyncWriteExt;

pub type Answer = Result<Response, Fault>;

/// No JSON is longer than this.
pub const LONGEST: usize = 8 << 20;

/// A playlist of fifty thousand tracks is 15 MB of text, and 2.4 when it is packed. Short answers stay as they are: there are many more of
/// them, and nothing to gain.
const PACK_FROM: usize = 16 << 10;

fn packed(b: &[u8]) -> std::io::Result<Vec<u8>> {
    let pack = || {
        let mut z = flate2::write::GzEncoder::new(Vec::with_capacity(b.len() / 4), flate2::Compression::fast());
        z.write_all(b)?;
        z.finish()
    };
    // The longest ones would keep everybody else waiting.
    if b.len() > 1 << 20 && tokio::runtime::Handle::current().runtime_flavor() == tokio::runtime::RuntimeFlavor::MultiThread {
        tokio::task::block_in_place(pack)
    } else {
        pack()
    }
}

pub struct Ctx {
    pub s: Arc<Server>,
    pub app: Arc<App>,
    pub head: http::request::Parts,
    pub(crate) body: Mutex<Option<Body>>,
    pub(crate) read: Mutex<Option<Bytes>>, // when somebody has already read it
    pub user: Option<User>,
    pub session: Option<Session>,
    pub st: Arc<Station>,
    pub(crate) pieces: crate::router::Pieces,
    pub ip: String,
    pub secure: bool,
    pub lang: String,
    pub peer: SocketAddr,
    pub(crate) out: Arc<Mutex<HeaderMap>>,
}

impl Ctx {
    /// The same request, to look again at who makes it.
    pub(crate) fn again(&self) -> Ctx {
        Ctx {
            s: self.s.clone(),
            app: self.app.clone(),
            head: self.head.clone(),
            body: Mutex::new(None),
            read: Mutex::new(None),
            user: None,
            session: None,
            st: self.st.clone(),
            pieces: self.pieces.clone(),
            ip: self.ip.clone(),
            secure: self.secure,
            lang: self.lang.clone(),
            peer: self.peer,
            out: Default::default(),
        }
    }

    /// Who makes the request. Only where somebody has to be signed in.
    pub fn me(&self) -> &User {
        self.user.as_ref().expect("this address is not for everybody")
    }

    pub fn method(&self) -> &str {
        self.head.method.as_str()
    }

    pub fn header(&self, name: &str) -> &str {
        self.head.headers.get(name).and_then(|v| v.to_str().ok()).unwrap_or_default()
    }

    /// A piece of the address.
    pub fn piece(&self, name: &str) -> &str {
        self.pieces.iter().find(|(n, _)| n == name).map_or("", |(_, v)| v)
    }

    pub fn id(&self, name: &str) -> i64 {
        self.piece(name).parse::<u32>().map_or(0, |n| n as i64)
    }

    pub fn q(&self, name: &str) -> String {
        query(self.head.uri.query().unwrap_or_default(), name)
    }

    pub fn q_int(&self, name: &str, usual: i64, most: i64) -> i64 {
        self.q(name).parse::<i64>().ok().filter(|n| *n >= 0).map_or(usual, |n| n.min(most))
    }

    pub fn cookie(&self, name: &str) -> Option<String> {
        cookie(&self.head.headers, name)
    }

    /// What attempts are counted by.
    pub fn net(&self) -> String {
        net_of(&self.ip)
    }

    /// Recognizes the same visitor without keeping their address.
    pub fn ip_hash(&self) -> String {
        hash_token(&format!("{}{}", self.net(), self.app.settings().secret))[..32].into()
    }

    pub fn engine(&self) -> Arc<radio::Engine> {
        self.app.engine(self.st.id)
    }

    /// The time zone of the station.
    pub fn zone(&self) -> TimeZone {
        self.engine().zone()
    }

    pub fn t(&self, id: &str, args: &[(&str, String)]) -> String {
        i18n::t(&self.lang, id, args)
    }

    /// Reads ?from=YYYY-MM-DD&to=YYYY-MM-DD in the time zone of the station. "to" is included: "today" means the whole day, from midnight to
    /// the next midnight.
    pub fn range(&self, days: i64) -> (Time, Time) {
        let zone = self.zone();
        let today = Time::now().at(&zone).date();
        let day = |s: &str| s.parse::<jiff::civil::Date>().ok().filter(|_| s.len() == 10);
        let start = |d: jiff::civil::Date| base::schedule::moment(d, 0, &zone);
        let add = |d: jiff::civil::Date, n: i64| d.checked_add(jiff::Span::new().days(n)).unwrap_or(d);
        let (f, t) = (self.q("from"), self.q("to"));
        // An exact instant is good too.
        let from = day(&f).map(start).or_else(|| Time::parse(&f)).unwrap_or_else(|| start(add(today, 1 - days)));
        let to = match day(&t) {
            None if Time::parse(&t).is_some() => Time::parse(&t).unwrap(),
            d => start(add(d.unwrap_or(today), 1)),
        };
        (from, to)
    }

    // ------------------------------------------------------------ what was sent

    /// All of it, up to a limit.
    pub async fn bytes(&self, most: usize) -> Result<Bytes, Fault> {
        if let Some(b) = self.read.lock().unwrap().clone() {
            return Ok(b);
        }
        let Some(mut body) = self.take_body() else { return Ok(Bytes::new()) };
        let mut all = BytesMut::new();
        while let Some(f) = body.frame().await {
            let f = f.map_err(|_| bad("upload_interrupted_or_file_too_large"))?;
            if let Some(b) = f.data_ref() {
                if all.len() + b.len() > most {
                    return Err(bad("invalid_data"));
                }
                all.extend_from_slice(b);
            }
        }
        Ok(all.freeze())
    }

    /// The content of the request, to be read as it comes.
    pub fn take_body(&self) -> Option<Body> {
        self.body.lock().unwrap().take()
    }

    /// Reads a JSON.
    pub async fn json_in<T: DeserializeOwned + Default>(&self) -> Result<T, Fault> {
        let v: Value = serde_json::from_slice(&self.bytes(LONGEST).await?).map_err(|_| bad("invalid_data"))?;
        data::loose(v).map_err(|_| bad("invalid_data"))
    }

    /// How a search of the whole library is asked for: once, always, or not any more.
    pub async fn mode_in(&self) -> Result<String, Fault> {
        #[derive(Default, serde::Deserialize)]
        #[serde(default)]
        struct In {
            mode: String,
        }
        let i: In = self.json_in().await?;
        if radio::is_search(&i.mode) { Ok(i.mode) } else { Err(bad("invalid_data")) }
    }

    /// The change that somebody asks for, without what only the server writes, and without control characters.
    pub async fn change(&self) -> Result<Map<String, Value>, Fault> {
        change_of(&self.bytes(LONGEST).await?)
    }

    /// Saves what was sent to a file. Whoever asks for it removes it.
    pub async fn save_body(&self, most: u64) -> Result<PathBuf, Fault> {
        let to = self.app.tmp(".up");
        let done = async {
            let mut f = tokio::fs::File::create(&to).await?;
            let mut n = 0;
            let mut body = self.take_body().unwrap_or_else(crate::empty);
            while let Some(p) = body.frame().await {
                let p = p.map_err(std::io::Error::other)?;
                if let Some(b) = p.data_ref() {
                    n += b.len() as u64;
                    if n > most {
                        return Err(std::io::Error::other("too long"));
                    }
                    f.write_all(b).await?;
                }
            }
            f.flush().await?;
            if n == 0 { Err(std::io::Error::other("nothing")) } else { Ok(()) }
        };
        if done.await.is_err() {
            let _ = tokio::fs::remove_file(&to).await;
            return Err(bad("upload_interrupted_or_file_too_large"));
        }
        Ok(to)
    }

    // ------------------------------------------------------------ answers

    /// Adds a header to the answer.
    pub fn set(&self, name: HeaderName, value: &str) {
        if let Ok(v) = HeaderValue::from_str(value) {
            self.out.lock().unwrap().insert(name, v);
        }
    }

    pub fn add(&self, name: HeaderName, value: &str) {
        if let Ok(v) = HeaderValue::from_str(value) {
            self.out.lock().unwrap().append(name, v);
        }
    }

    pub fn json(&self, v: &(impl Serialize + ?Sized)) -> Answer {
        let mut b = i18n::json(&self.lang, serde_json::to_vec(v)?);
        b.push(b'\n');
        let long = b.len() >= PACK_FROM;
        let pack = long && crate::web::accepts(&self.head.headers, "gzip");
        let mut r = Response::new(crate::full(if pack { packed(&b)? } else { b }));
        if long {
            r.headers_mut().insert(VARY, HeaderValue::from_static("Accept-Encoding"));
        }
        if pack {
            r.headers_mut().insert(CONTENT_ENCODING, HeaderValue::from_static("gzip"));
        }
        r.headers_mut().insert(CONTENT_TYPE, HeaderValue::from_static("application/json; charset=utf-8"));
        r.headers_mut().insert(CACHE_CONTROL, HeaderValue::from_static("no-store"));
        Ok(r)
    }

    pub fn created(&self, v: &(impl Serialize + ?Sized)) -> Answer {
        let mut r = self.json(v)?;
        *r.status_mut() = StatusCode::CREATED;
        Ok(r)
    }

    pub fn ok(&self) -> Answer {
        self.json(&serde_json::json!({"ok": true}))
    }

    pub fn text(&self, kind: &str, b: impl Into<Bytes>) -> Answer {
        let mut r = Response::new(crate::full(b));
        r.headers_mut().insert(CONTENT_TYPE, HeaderValue::from_str(kind).unwrap_or(HeaderValue::from_static("text/plain")));
        Ok(r)
    }

    pub fn go(&self, to: &str, code: StatusCode) -> Answer {
        let mut r = Response::new(crate::empty());
        *r.status_mut() = code;
        r.headers_mut().insert(http::header::LOCATION, HeaderValue::from_str(to).map_err(|_| bad("invalid_address"))?);
        Ok(r)
    }

    /// A file that Excel opens correctly in the language of whoever reads it: UTF-8 with BOM, and semicolons where the comma is the decimal
    /// separator. Cells that would start like a formula are made harmless. The names of the columns are translated.
    pub fn csv(&self, name: &str, head: &[&str], rows: Vec<Vec<Cell>>) -> Answer {
        let comma = i18n::decimal_comma(&self.lang);
        let by = if comma { ';' } else { ',' };
        let mut out = String::from("\u{feff}");
        let mut line = |cells: Vec<String>| {
            for (i, c) in cells.iter().enumerate() {
                if i > 0 {
                    out.push(by);
                }
                let plain = c != "\\." && !c.starts_with([' ', '\t']) && !c.contains([by, '"', '\r', '\n']);
                if plain { out.push_str(c) } else { out += &format!("\"{}\"", c.replace('"', "\"\"")) }
            }
            out.push('\n');
        };
        // A spreadsheet must not take the words of somebody for a formula.
        let safe = |s: String| if s.starts_with(['=', '+', '-', '@', '\t', '\r']) { format!("'{s}") } else { s };
        line(head.iter().map(|h| safe(self.t(h, &[]))).collect());
        for r in rows {
            let show = |c: Cell| match c {
                Cell::Text(s) => safe(i18n::show(&self.lang, &s)),
                Cell::Number(n) => n.to_string(),
                Cell::Decimal(d) if comma => format!("{d:.2}").replace('.', ","),
                Cell::Decimal(d) => format!("{d:.2}"),
            };
            line(r.into_iter().map(show).collect());
        }
        self.set(CONTENT_DISPOSITION, &format!("attachment; filename=\"{name}\""));
        self.text("text/csv; charset=utf-8", out)
    }

    /// Writes down who did what.
    pub async fn audit(&self, op: &str, class: &str, id: impl ToString, target: &str, changes: Map<String, Value>) {
        self.app.audit(self.user.as_ref(), op, class, &id.to_string(), target, self.st.id, changes).await;
        if let Some(c) = data::change::now() {
            *c.about.lock().unwrap() = target.into();
        }
    }

    /// Puts a cover, a photo or a logo in the activity, where it can be taken back.
    pub async fn new_picture(&self, class: &str, id: i64, name: &str, there: bool) {
        self.audit("update", class, id, name, Map::from_iter([("cover".to_string(), there.into())])).await;
    }

    /// How the log calls a live show: who was on, and when.
    pub fn show_name(&self, l: &data::LiveSession) -> String {
        format!("{}, {}", l.who(), l.started_at.at(&self.zone()).strftime("%Y-%m-%d %H:%M"))
    }

    /// Finds something of this station, by the number in the address.
    pub async fn own<T: Record>(&self) -> Result<T, Fault> {
        self.own_as("id").await
    }

    pub async fn own_as<T: Record>(&self, piece: &str) -> Result<T, Fault> {
        Ok(self.app.db.one::<T>("WHERE station_id = $1 AND id = $2", &[&self.st.id, &self.id(piece)]).await?.ok_or(Error::Missing)?)
    }

    pub fn cfg(&self) -> &Config {
        &self.app.cfg
    }
}

/// What a CSV is made of.
pub enum Cell {
    Text(String),
    Number(i64),
    Decimal(f64),
}

impl From<&str> for Cell {
    fn from(s: &str) -> Cell {
        Cell::Text(s.into())
    }
}

impl From<String> for Cell {
    fn from(s: String) -> Cell {
        Cell::Text(s)
    }
}

impl From<i64> for Cell {
    fn from(n: i64) -> Cell {
        Cell::Number(n)
    }
}

impl From<f64> for Cell {
    fn from(d: f64) -> Cell {
        Cell::Decimal(d)
    }
}

pub fn query(all: &str, name: &str) -> String {
    url::form_urlencoded::parse(all.as_bytes()).find(|(k, _)| k == name).map(|(_, v)| v.into_owned()).unwrap_or_default()
}

pub fn cookie(h: &HeaderMap, name: &str) -> Option<String> {
    let all = h.get_all(http::header::COOKIE).iter().filter_map(|v| v.to_str().ok()).flat_map(|v| v.split(';'));
    all.filter_map(|c| c.trim().split_once('=')).find(|(n, _)| *n == name).map(|(_, v)| v.trim_matches('"').to_string())
}

/// What only the server writes: who somebody is, whose something is, and where files are on the disk.
const PROTECTED: [&str; 11] =
    ["id", "uuid", "station_id", "created_at", "storage_id", "unique_id", "guid", "intro_path", "fallback_path", "recording_path", "media_path"];

fn tidy(v: &mut Value, first: bool) {
    match v {
        Value::String(s) => {
            if s.contains(|c: char| c.is_control()) {
                *s = clean(s);
            }
        }
        Value::Array(l) => l.iter_mut().for_each(|v| tidy(v, false)),
        Value::Object(m) => {
            if first {
                m.retain(|k, _| !PROTECTED.contains(&&**k));
            }
            m.values_mut().for_each(|v| tidy(v, first));
        }
        _ => {}
    }
}

pub fn change_of(b: &[u8]) -> Result<Map<String, Value>, Fault> {
    let mut v: Value = serde_json::from_slice(b).map_err(|_| bad("invalid_data"))?;
    tidy(&mut v, true);
    match v {
        Value::Object(m) => Ok(m),
        Value::Null => Ok(Map::new()),
        _ => Err(bad("invalid_data")),
    }
}

/// Puts a change over a row.
pub fn patch<T: Record>(v: &mut T, mut change: Map<String, Value>) -> Result<(), Fault> {
    v.merge(&mut change).map_err(wrong_field)
}

fn wrong_field(e: String) -> Fault {
    let name = e.split(':').next().unwrap_or_default().to_string();
    crate::bad_with(base::err("the_field_name_isnt_valid", &[("name", &name)]))
}

/// The same for what is not a row of the database.
pub fn patch_value<T: Serialize + DeserializeOwned + Default>(v: &mut T, change: Map<String, Value>) -> Result<(), Fault> {
    let before = serde_json::to_value(&*v)?;
    if data::merge(v, Value::Object(change.clone())).is_ok() {
        return Ok(());
    }
    // Which one is wrong?
    for (k, x) in change {
        let mut one: T = data::loose(before.clone())?;
        if data::merge(&mut one, Value::Object(Map::from_iter([(k.clone(), x)]))).is_err() {
            return Err(wrong_field(k));
        }
    }
    Err(bad("invalid_data"))
}

pub fn to_map(v: &impl Serialize) -> Map<String, Value> {
    match serde_json::to_value(v) {
        Ok(Value::Object(m)) => m,
        _ => Map::new(),
    }
}

/// What changed, for the activity log. Secrets are only said to have changed.
pub fn diff(before: &Map<String, Value>, after: &Map<String, Value>) -> Map<String, Value> {
    let mut out = Map::new();
    for (k, n) in after {
        let o = before.get(k).unwrap_or(&Value::Null);
        if o == n {
            continue;
        }
        let low = k.to_lowercase();
        if low == "config" || ["pass", "secret", "token", "key", "hash"].iter().any(|s| low.contains(s)) {
            out.insert(k.clone(), "changed".into());
            continue;
        }
        if let (Value::Object(a), Value::Object(b)) = (o, n) {
            out.extend(diff(a, b).into_iter().map(|(x, v)| (format!("{k}.{x}"), v)));
            continue;
        }
        out.insert(k.clone(), serde_json::json!([o, n]));
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    #[test]
    fn a_change_leaves_alone_what_it_does_not_name() {
        let mut s = Station { id: 7, name: "One".into(), api_secret: "kept".into(), description: "text".into(), ..Default::default() };
        s.broadcast.crossfade_seconds = 3.0;
        s.broadcast.queue_length = 4;
        let c =
            change_of(br#"{"id": 9, "uuid": "x", "name": "Tw\u0007o", "broadcast": {"crossfade_seconds": 5.5}, "nothing": 1, "fallback_path": "/etc/passwd"}"#).unwrap();
        patch(&mut s, c).unwrap();
        assert_eq!((s.id, &*s.name, &*s.api_secret, &*s.description), (7, "Two", "kept", "text"));
        assert_eq!((s.broadcast.crossfade_seconds, s.broadcast.queue_length, &*s.fallback_path), (5.5, 4, ""));
        let e = patch(&mut s, change_of(br#"{"name": 5}"#).unwrap()).unwrap_err();
        assert_eq!((e.code, e.why.say("en").contains("name")), (400, true));
        assert!(change_of(b"[1]").is_err() && change_of(b"{").is_err());
    }

    #[test]
    fn what_changed() {
        let o = |v: Value| v.as_object().unwrap().clone();
        let d = diff(
            &o(json!({"a": 1, "b": {"c": 1, "d": 2}, "api_key": "x", "same": [1]})),
            &o(json!({"a": 2, "b": {"c": 1, "d": 3}, "api_key": "y", "same": [1], "new": true})),
        );
        assert_eq!(Value::Object(d), json!({"a": [1, 2], "b.d": [2, 3], "api_key": "changed", "new": [null, true]}));
    }
}
