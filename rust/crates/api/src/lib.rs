//! OpenRegia over HTTP: the API, the pages, and whoever comes to listen or to go live.

mod account;
mod alexa;
mod apps;
mod auditions;
mod auth;
mod board;
mod bots;
mod broadcast;
mod changes;
mod clean;
mod clips;
mod clocks;
mod computers;
mod consent;
mod crud;
mod ctx;
mod details;
mod djs;
mod doubles;
mod ear;
mod events;
mod extensions;
mod feeds;
mod find;
mod games;
mod gate;
mod guests;
mod hearts;
mod images;
mod integrations;
mod jingles;
mod keys;
mod library;
mod listen;
mod listeners;
mod livevideo;
mod media;
mod month;
mod nights;
mod outputs;
mod pads;
mod passkeys;
mod phone;
mod playlists;
mod podcasts;
mod practice;
mod program;
mod programming;
mod public;
mod remote;
mod reports;
mod room;
mod router;
mod rules;
mod rundowns;
mod send;
mod settings;
mod sftp;
mod shared;
mod shifts;
mod shop;
mod shows;
mod sign_ins;
mod singing;
mod spoken;
mod sponsor;
mod stage;
mod standby;
mod stations;
mod storages;
mod studio;
mod system;
mod themes;
mod tv;
mod upload;
mod users;
mod web;
mod ws;
mod xray;

pub use ctx::{Answer, Ctx};
pub use gate::{Door, doors, serve};
pub use sftp::sftp;

use base::{Message, i18n, note};
use bytes::Bytes;
use data::change::{self, Change};
use data::{Station, User};
use futures_util::FutureExt;
use futures_util::future::BoxFuture;
use http::header::{
    ACCESS_CONTROL_ALLOW_ORIGIN, AUTHORIZATION, CACHE_CONTROL, CONTENT_DISPOSITION, CONTENT_SECURITY_POLICY, CONTENT_TYPE, HOST, HeaderName, HeaderValue, ORIGIN,
    USER_AGENT,
};
use http::{HeaderMap, StatusCode};
use http_body_util::combinators::UnsyncBoxBody;
use http_body_util::{BodyExt, Full};
use radio::{App, Error, Limiter, can_global, can_station, is_super};
use router::Router;
use serde::Serialize;
use std::net::SocketAddr;
use std::panic::AssertUnwindSafe;
use std::sync::atomic::AtomicU64;
use std::sync::{Arc, Mutex};

type Broken = Box<dyn std::error::Error + Send + Sync>;
pub type Body = UnsyncBoxBody<Bytes, Broken>;
pub type Response = http::Response<Body>;
pub type Request = http::Request<Body>;

pub fn full(b: impl Into<Bytes>) -> Body {
    Full::new(b.into()).map_err(|e| match e {}).boxed_unsync()
}

pub fn empty() -> Body {
    full(Bytes::new())
}

/// Something that did not go well, and how it is told.
#[derive(Debug)]
pub struct Fault {
    pub code: u16,
    pub why: Error,
    /// For the page, which does something about it.
    pub tag: std::borrow::Cow<'static, str>,
}

pub fn fault(code: u16, id: &str) -> Fault {
    Fault { code, why: Error::Said(base::err(id, &[])), tag: "".into() }
}

pub fn bad(id: &str) -> Fault {
    fault(400, id)
}

/// What a command answers goes to who gave it, whatever it is.
impl Fault {
    pub fn told(e: Error) -> Fault {
        Fault { code: 400, why: e, tag: "".into() }
    }
}

pub fn bad_with(m: Message) -> Fault {
    Fault { code: 400, why: Error::Said(m), tag: "".into() }
}

pub fn denied() -> Fault {
    fault(403, "you_dont_have_permission_to_do")
}

pub fn missing() -> Fault {
    fault(404, "item_not_found")
}

/// Does something that is not part of the change somebody is making, and waits for it.
pub async fn apart<T: Send + 'static>(f: impl Future<Output = Result<T, Error>> + Send + 'static) -> Result<T, Error> {
    tokio::spawn(f).await.map_err(radio::other)?
}

pub fn slow() -> Fault {
    fault(429, "too_many_attempts_try_again")
}

pub fn sign_in() -> Fault {
    Fault { tag: "login".into(), ..fault(401, "sign_in_to_continue") }
}

impl From<Error> for Fault {
    fn from(e: Error) -> Fault {
        match e {
            Error::Said(_) => Fault { code: 400, why: e, tag: "".into() },
            Error::Taken => fault(409, "an_item_with_the_same_name"),
            Error::Refused(_) => bad("invalid_data"),
            e if e.is_missing() => missing(),
            Error::Store(store::Fail::Said(m)) => bad_with(m),
            e => Fault { code: 500, why: e, tag: "".into() },
        }
    }
}

impl From<data::Error> for Fault {
    fn from(e: data::Error) -> Fault {
        Error::from(e).into()
    }
}

impl From<store::Fail> for Fault {
    fn from(e: store::Fail) -> Fault {
        Error::from(e).into()
    }
}

impl From<serde_json::Error> for Fault {
    fn from(e: serde_json::Error) -> Fault {
        Error::from(e).into()
    }
}

impl From<std::io::Error> for Fault {
    fn from(e: std::io::Error) -> Fault {
        if e.kind() == std::io::ErrorKind::NotFound { missing() } else { Error::Other(e.to_string()).into() }
    }
}

/// An endpoint, for the documentation.
#[derive(Clone, Serialize)]
pub struct Route {
    pub method: &'static str,
    pub path: String,
    pub access: String,
    pub summary: String,
    pub group: String,
}

type Handler = Arc<dyn Fn(Ctx) -> BoxFuture<'static, Answer> + Send + Sync>;

/// What an address leads to: who may use it, what it does, and who does it.
type Leads = (String, String, Handler);

/// Who answers to what.
#[derive(Default)]
pub struct Table {
    router: Router<Leads>,
    pub routes: Vec<Route>,
}

impl Table {
    /// Adds an endpoint. Who may use it: "public", "user", "super", "global:action" or "station:action". When there is a {station} in the
    /// address, `c.st` is the one asked for.
    pub fn on<F, R>(&mut self, method: &'static str, path: &str, access: &str, summary: &str, h: F)
    where
        F: Fn(Ctx) -> R + Send + Sync + 'static,
        R: Future<Output = Answer> + Send + 'static,
    {
        let group = match path {
            p if p.starts_with("/api/public") => "public",
            p if p.starts_with("/api/stations/{station}") => "station",
            p if p.starts_with("/api/me") || p.starts_with("/api/auth") => "my_account",
            _ => "system",
        };
        // Without a text it is for the programs of OpenRegia and for the services that call it: the list is for people.
        if !summary.is_empty() {
            self.routes.push(Route { method, path: path.into(), access: access.into(), summary: note(summary, &[]), group: note(group, &[]) });
        }
        self.router.add(method, path, (access.into(), note(summary, &[]), Arc::new(move |c| h(c).boxed())));
    }
}

pub struct Server {
    pub app: Arc<App>,
    table: Table,
    /// The application, as built.
    page: String,
    /// The scripts a browser may run inside it.
    scripts: String,
    /// Which pages this program serves: whoever has others loads them again.
    build: String,
    pub limit: Limiter,
    /// The beginning of the public lists of tracks.
    pub(crate) lists: listeners::Lists,
    near: computers::Near,
    pub(crate) rooms: Arc<guests::Rooms>,
    pub(crate) remote: remote::Remote,
    /// How many times who may do what has changed.
    staff: AtomicU64,
}

const COOKIE: &str = "openregia_session";

/// A request that this program makes to itself, as somebody.
#[derive(Clone)]
pub struct As(pub User);

/// How somebody got here.
#[derive(Clone, Copy, Debug)]
pub struct Way {
    pub peer: SocketAddr,
    pub tls: bool,
}

/// Where the request was addressed to.
pub fn host(h: &http::request::Parts) -> &str {
    h.headers.get(HOST).and_then(|v| v.to_str().ok()).or_else(|| h.uri.authority().map(|a| a.as_str())).unwrap_or_default()
}

pub fn language(uri: &http::Uri, h: &HeaderMap) -> String {
    let head = |n: &str| h.get(n).and_then(|v| v.to_str().ok()).unwrap_or_default();
    i18n::choose(head("x-language"), &ctx::query(uri.query().unwrap_or_default(), "lang"), &ctx::cookie(h, i18n::COOKIE).unwrap_or_default(), head("accept-language"))
}

/// A few plain words, for whoever is not our own page.
pub fn plain(code: u16, text: &str) -> Response {
    let mut r = Response::new(full(format!("{text}\n")));
    *r.status_mut() = StatusCode::from_u16(code).unwrap_or(StatusCode::INTERNAL_SERVER_ERROR);
    r.headers_mut().insert(CONTENT_TYPE, HeaderValue::from_static("text/plain; charset=utf-8"));
    r.headers_mut().insert("x-content-type-options", HeaderValue::from_static("nosniff"));
    r
}

impl Server {
    pub fn new(app: Arc<App>) -> Arc<Server> {
        let page = std::fs::read_to_string(app.cfg.web.join("index.html")).unwrap_or_default();
        let mut t = Table::default();
        t.on("GET", "/api/routes", "user", "list_of_all_endpoints", |c| async move { c.json(&c.s.table.routes) });
        t.on("GET", "/api/openapi.json", "public", "openapi_description", |c| async move { web::openapi(&c) });
        for f in [
            auth::routes,
            account::routes,
            users::routes,
            settings::routes,
            changes::routes,
            public::routes,
            media::routes,
            doubles::routes,
            xray::routes,
            details::routes,
            auditions::routes,
            ear::routes,
            hearts::routes,
            room::routes,
            board::routes,
            nights::routes,
            spoken::routes,
            consent::routes,
            sponsor::routes,
            practice::routes,
            jingles::routes,
            programming::routes,
            singing::routes,
            playlists::routes,
            podcasts::routes,
            standby::routes,
            stations::routes,
            broadcast::routes,
            shifts::routes,
            djs::routes,
            outputs::routes,
            integrations::routes,
            shows::routes,
            reports::routes,
            month::routes,
            alexa::routes,
            listeners::routes,
            games::routes,
            program::routes,
            clocks::routes,
            pads::routes,
            keys::routes,
            storages::routes,
            system::routes,
            studio::routes,
            clean::routes,
            clips::routes,
            tv::routes,
            apps::routes,
            find::routes,
            feeds::routes,
            livevideo::routes,
            computers::routes,
            stage::routes,
            passkeys::routes,
            sign_ins::routes,
            extensions::routes,
            shop::routes,
            bots::routes,
            remote::routes,
            shared::routes,
            rundowns::routes,
            guests::routes,
        ] {
            f(&mut t);
        }
        Arc::new(Server {
            scripts: rules::own_scripts(&page),
            // The names of the files in it change with what they contain.
            build: format!("{}-{}", radio::VERSION, &radio::hash_token(&page)[..8]),
            rooms: guests::Rooms::new(app.clone()),
            app,
            table: t,
            page,
            limit: Limiter::default(),
            lists: Default::default(),
            near: Default::default(),
            remote: Default::default(),
            staff: Default::default(),
        })
    }

    /// What goes on by itself, next to the requests.
    pub fn start(self: &Arc<Self>) {
        self.app.set_inside(extensions::Door(Arc::downgrade(self)));
        tokio::spawn(self.clone().listen_telegram());
        tokio::spawn(self.clone().follow_on_air());
    }

    /// Answers to anything.
    pub async fn answer(self: &Arc<Self>, r: Request, way: Way) -> Response {
        let (head, body) = r.into_parts();
        let path = head.uri.path().to_string();
        if way.peer.port() != 0
            && let Some(a) = self.app.acme_answer(&path)
        {
            return plain_as_is(a);
        }
        let (ip, secure) = self.app.who_calls(way.peer, &head.headers, way.tls).await;
        let mut out = HeaderMap::new();
        for (k, v) in [
            ("x-content-type-options", "nosniff"),
            ("referrer-policy", "strict-origin-when-cross-origin"),
            ("permissions-policy", "geolocation=(), payment=(), usb=(), serial=(), browsing-topics=()"),
        ] {
            out.insert(k, HeaderValue::from_static(v));
        }
        let sound = path.starts_with("/listen/") || path.starts_with("/hls/");
        let embeddable = sound || path.starts_with("/assets/") || path.contains("/embed");
        let (more, elsewhere) = rules::only_https(&self.app, &head, secure);
        if let Some((k, v)) = more {
            out.insert(k, v);
        }
        let mut res = if let Some(r) = elsewhere {
            r
        } else if path.starts_with("/api/") || sound || path == "/healthz" {
            if !embeddable {
                // There are no pages in here: a file that claims to be one can neither run nor load anything.
                out.insert(
                    CONTENT_SECURITY_POLICY,
                    HeaderValue::from_static("default-src 'none'; style-src 'unsafe-inline'; img-src 'self' data:; media-src 'self'; frame-ancestors 'self'"),
                );
            }
            if path == "/healthz" {
                self.health().await
            } else if sound {
                self.sound(&head, &path, &ip, secure).await
            } else {
                self.api(head, body, path, ip, secure, way.peer).await
            }
        } else {
            out.insert(CONTENT_SECURITY_POLICY, HeaderValue::from_str(&rules::page_rules(&self.scripts, secure, embeddable)).unwrap());
            if head.method != "GET" && head.method != "HEAD" { plain(405, "method not allowed") } else { self.web(&head, &path, secure).await }
        };
        // What somebody has chosen for this answer stays.
        for (k, v) in out {
            if let Some(k) = k
                && !res.headers().contains_key(&k)
            {
                res.headers_mut().insert(k, v);
            }
        }
        res
    }

    async fn health(&self) -> Response {
        if self.app.db.run("SELECT 1", &[]).await.is_err() {
            return plain(503, "database not reachable");
        }
        let mut r = plain_as_is("ok".into());
        r.headers_mut().insert("x-openregia", HeaderValue::from_str(self.app.who()).unwrap());
        r
    }

    async fn api(self: &Arc<Self>, head: http::request::Parts, body: Body, path: String, ip: String, secure: bool, peer: SocketAddr) -> Response {
        let lang = language(&head.uri, &head.headers);
        if head.method == "OPTIONS" && path.starts_with("/api/public/") {
            let mut r = Response::new(empty());
            *r.status_mut() = StatusCode::NO_CONTENT;
            for (k, v) in [("origin", "*"), ("methods", "GET, POST"), ("headers", "Content-Type, X-OpenRegia"), ("max-age", "86400")] {
                let name = if k == "max-age" { "access-control-max-age".into() } else { format!("access-control-allow-{k}") };
                r.headers_mut().insert(HeaderName::try_from(name).unwrap(), HeaderValue::from_static(v));
            }
            return r;
        }
        let Some((who, pieces)) = self.table.router.find(head.method.as_str(), &path) else {
            return self.fail(fault(404, "there_is_no_such_api_endpoint"), &lang, &path);
        };
        let (access, what, h) = who.clone();
        let reads = head.method == "GET" || head.method == "HEAD";
        let c = Ctx {
            s: self.clone(),
            app: self.app.clone(),
            head,
            body: Mutex::new(Some(body)),
            read: Mutex::new(None),
            user: None,
            session: None,
            st: Default::default(),
            pieces,
            ip,
            secure,
            lang: lang.clone(),
            peer,
            out: Default::default(),
        };
        let (me, out) = (self.clone(), c.out.clone());
        let work = async move {
            let done = AssertUnwindSafe(me.serve(c, &access, &what, h)).catch_unwind().await;
            let f = match done {
                Ok(Ok(mut r)) => {
                    add_all(&mut r, &out);
                    return r;
                }
                Ok(Err(f)) => f,
                Err(_) => Fault { code: 500, why: Error::Other("panic".into()), tag: "".into() },
            };
            // What was said before the fault still holds, such as where an upload goes on from; not that it can be saved or kept.
            for k in [CONTENT_DISPOSITION, CONTENT_TYPE, CACHE_CONTROL] {
                out.lock().unwrap().remove(k);
            }
            let mut r = me.fail(f, &lang, &path);
            add_all(&mut r, &out);
            if path.starts_with("/api/public/") {
                r.headers_mut().insert(ACCESS_CONTROL_ALLOW_ORIGIN, HeaderValue::from_static("*")); // the pages of other sites read the reason too
            }
            r
        };
        if reads {
            return work.await;
        }
        // A change is made to the end, even if whoever asked for it has gone away.
        tokio::spawn(work).await.unwrap_or_else(|e| plain(500, &e.to_string()))
    }

    async fn serve(&self, mut c: Ctx, access: &str, what: &str, h: Handler) -> Answer {
        self.authorize(&mut c, access).await?;
        rules::check_words(&c).await?;
        let writes = !matches!(c.method(), "GET" | "HEAD") && access != "public";
        match c.user.clone().filter(|_| writes) {
            None => h(c).await,
            Some(u) => {
                let (change, station) = (Change::new(access), c.st.id);
                let mut r = change::within(change.clone(), h(c)).await;
                changes::mark(&self.app, &change, &mut r).await;
                self.app.closed(&change, Some(&u), what, station).await;
                r
            }
        }
    }

    fn fail(&self, f: Fault, lang: &str, path: &str) -> Response {
        let why = if f.code >= 500 && !matches!(f.why, Error::Said(_)) {
            tracing::error!(path, err = %f.why, "request failed");
            match f.why {
                Error::Network(_) => f.why.say(lang),
                _ => i18n::t(lang, "something_went_wrong_the_details", &[]),
            }
        } else {
            f.why.say(lang)
        };
        let mut b = serde_json::to_vec(&serde_json::json!({"code": f.tag, "error": why})).unwrap_or_default();
        b.push(b'\n');
        let mut r = Response::new(full(b));
        *r.status_mut() = StatusCode::from_u16(f.code).unwrap_or(StatusCode::INTERNAL_SERVER_ERROR);
        r.headers_mut().insert(CONTENT_TYPE, HeaderValue::from_static("application/json; charset=utf-8"));
        r.headers_mut().insert(CACHE_CONTROL, HeaderValue::from_static("no-store"));
        r
    }

    /// Finds out who makes the request.
    async fn identify(&self, c: &mut Ctx) -> Result<(), Fault> {
        if let Some(As(u)) = c.head.extensions.get::<As>().cloned() {
            c.user = Some(u);
            return Ok(());
        }
        let mut key = c.header("x-api-key").to_string();
        if key.is_empty() && !c.head.uri.path().contains("/whip") {
            // There it is the one of the DJ.
            key = c.header(AUTHORIZATION.as_str()).strip_prefix("Bearer ").unwrap_or_default().into();
        }
        if !key.is_empty() {
            let found = self.app.user_by_key(&key).await.map_err(|e| if matches!(e, Error::Said(_)) { Fault { code: 401, why: e, tag: "".into() } } else { e.into() })?;
            c.user = Some(found.ok_or_else(|| fault(401, "invalid_api_key"))?);
            return Ok(());
        }
        let Some(cookie) = c.cookie(COOKIE) else { return Ok(()) };
        let mut found = self.app.session(&cookie).await?;
        if found.is_none() && self.app.is_standby() {
            self.app.settled().await;
            found = self.app.session(&cookie).await?;
        }
        let Some(s) = found else { return Ok(()) };
        let (full, user) = (s.two_fa_ok, s.user_id);
        c.session = Some(s);
        if !full {
            return Ok(());
        }
        // With the cookie, changes need a header that another site cannot add.
        if !matches!(c.method(), "GET" | "HEAD") && c.header("x-openregia").is_empty() {
            return Err(fault(403, "request_refused_the_x_openregia_header"));
        }
        c.user = self.app.user_by_id(user).await?;
        Ok(())
    }

    async fn authorize(&self, c: &mut Ctx, access: &str) -> Result<(), Fault> {
        let (kind, action) = access.split_once(':').unwrap_or((access, ""));
        match self.identify(c).await {
            // The database does not answer: who is asking is not known, and what everybody sees goes on.
            Err(f) if kind == "public" && f.code >= 500 => {}
            r => r?,
        }
        let reads = matches!(c.method(), "GET" | "HEAD");
        let path = c.head.uri.path();
        if !reads && self.app.passive() && !path.starts_with("/api/auth") && !path.starts_with("/api/standby") {
            return Err(Fault { tag: "standby".into(), ..fault(409, "this_is_the_standby_server_make") });
        }
        if kind == "public" {
            // Another site could sign people in with an account of its own, and see what they do with it.
            let account = path == "/api/setup" || path.starts_with("/api/auth/");
            if account && c.method() != "GET" && !c.header(ORIGIN.as_str()).is_empty() && c.header("x-openregia").is_empty() {
                return Err(fault(403, "request_refused_the_x_openregia_header"));
            }
        } else {
            let u = c.user.as_ref().ok_or_else(sign_in)?;
            if let Some(l) = &u.limits {
                if l.reads && !reads {
                    return Err(fault(403, "this_key_can_only_read"));
                }
                // The account stays with its owner: other keys, devices, the password.
                if kind == "user" && (!reads || path.starts_with("/api/me/")) {
                    return Err(denied());
                }
            }
            if kind == "global" && !can_global(u, action) || kind == "super" && !is_super(u) {
                return Err(denied());
            }
        }
        let name = c.piece("station").to_string();
        if name.is_empty() && kind != "station" {
            return Ok(());
        }
        // Covers and titles are asked for all the time, and the radio knows its stations by heart.
        let known = if kind == "public" && reads { self.station_by_name(&name) } else { None };
        let st = match known {
            Some(s) => s,
            None => Arc::new(self.station(&name).await?),
        };
        if kind == "station" && !c.user.as_ref().is_some_and(|u| can_station(u, st.id, action)) {
            return Err(denied());
        }
        c.st = st;
        Ok(())
    }

    /// Finds a station by its short address, without asking the database.
    pub fn station_by_name(&self, name: &str) -> Option<Arc<Station>> {
        self.app.engines().iter().map(|e| e.st()).find(|s| s.short_name == name)
    }

    /// Finds a station by UUID, by number or by short address.
    pub async fn station(&self, name: &str) -> Result<Station, Fault> {
        let db = &self.app.db;
        let hex = name.chars().filter(|c| *c != '-').collect::<String>();
        let found = if hex.len() == 32 && hex.chars().all(|c| c.is_ascii_hexdigit()) {
            db.one::<Station>("WHERE uuid = $1::text::uuid", &[&hex]).await?
        } else if let Ok(n) = name.parse::<i32>() {
            db.one::<Station>("WHERE id = $1", &[&(n as i64)]).await?
        } else {
            db.one::<Station>("WHERE short_name = $1", &[&name]).await?
        };
        found.ok_or_else(|| fault(404, "station_not_found"))
    }
}

/// Puts in an answer the headers that were asked for on the way.
fn add_all(r: &mut Response, out: &Mutex<http::HeaderMap>) {
    let mut last = None;
    for (k, v) in std::mem::take(&mut *out.lock().unwrap()) {
        // With several values, only the first one comes with its name.
        match k {
            Some(k) => {
                r.headers_mut().insert(&k, v);
                last = Some(k);
            }
            None => drop(last.as_ref().map(|k| r.headers_mut().append(k, v))),
        }
    }
}

/// An answer for a program: the text and nothing else.
pub fn plain_as_is(text: String) -> Response {
    let mut r = Response::new(full(text));
    r.headers_mut().insert(CONTENT_TYPE, HeaderValue::from_static("text/plain; charset=utf-8"));
    r
}

pub(crate) fn agent_of(h: &HeaderMap) -> &str {
    h.get(USER_AGENT).and_then(|v| v.to_str().ok()).unwrap_or_default()
}
