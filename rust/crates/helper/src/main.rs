//! openregia-video runs on the computer of whoever makes a radio, and makes its live videos there: the graphics card encodes them, and the
//! server is left with the sound. See `film::far`.

mod door;
mod encoder;
mod login;
mod net;

use base::flv::Codec;
use bytes::Bytes;
use door::{Door, ITSELF, under};
use film::far::{self, Card, HEADER, Hello, There, Welcome, Work};
use film::make::CODECS;
use futures_util::{SinkExt, StreamExt};
use serde::{Deserialize, Serialize};
use std::collections::BTreeMap;
use std::io::{IsTerminal, Read, Seek, SeekFrom};
use std::path::{Component, Path, PathBuf};
use std::sync::{Arc, LazyLock, Mutex};
use std::time::Duration;
use tokio::time::{Instant, interval, sleep, timeout};
use tokio_tungstenite::tungstenite::protocol::WebSocketConfig;
use tokio_tungstenite::tungstenite::{self, Message};
use url::Url;

/// The one of the server this program comes from: the two draw the same pictures.
pub const VERSION: &str = match option_env!("OPENREGIA_VERSION") {
    Some(v) => v,
    None => env!("CARGO_PKG_VERSION"),
};

const WHO: &str = "Which station? Download this program again from the page Live video of your station, or write: openregia-video ADDRESS KEY";
/// How often it makes sure that the server is there.
const BEAT: Duration = Duration::from_secs(8);
/// The longest message: a large picture.
const LONGEST: usize = 48 << 20;
/// Before asking again, when it is not a failure.
const LATER: Duration = Duration::from_secs(15);

/// They stay on this computer.
#[derive(Clone, Default, Serialize, Deserialize)]
#[serde(default)]
struct Settings {
    #[serde(flatten)]
    card: Card,
    /// The encoders, when somebody chose them, with a comma in between.
    with: String,
    /// Whether to start by itself was asked already.
    asked: bool,
}

/// The texts that the server sends in its own language.
static WORDS: LazyLock<Mutex<BTreeMap<String, String>>> = LazyLock::new(Default::default);

pub fn say(s: &str) {
    println!("{}  {s}", base::Time::now().at(&jiff::tz::TimeZone::system()).strftime("%H:%M:%S"));
}

fn tell(id: &str, names: &[(&str, &dyn std::fmt::Display)]) {
    let s = WORDS.lock().unwrap().get(id).cloned().unwrap_or_else(|| id.into());
    say(&names.iter().fold(s, |s, (k, v)| s.replace(&format!("{{{k}}}"), &v.to_string())));
}

/// Whether there is a person in front of the program.
fn somebody() -> bool {
    std::io::stdin().is_terminal()
}

/// Ends with a message. On Windows the window would close before anybody could read it.
fn stop(why: &str) -> ! {
    println!("{why}");
    if cfg!(windows) && somebody() {
        let _ = std::io::stdin().read_line(&mut String::new());
    }
    std::process::exit(1)
}

#[derive(Default)]
struct Args {
    with: Option<String>,
    login: Option<bool>,
    version: bool,
    home: Option<PathBuf>,
    rest: Vec<String>,
}

fn arguments(l: impl IntoIterator<Item = String>) -> Result<Args, String> {
    let usage = || {
        format!(
            "{ITSELF} [ADDRESS KEY]\n  -with CODEC      the encoder: {}, or auto.\n                   More of them, with a comma in between, for the newer codecs: libx265, libsvtav1...\n  -at-login yes    start by itself when you turn on the computer: yes or no\n  -home FOLDER     where to keep the settings\n  -version         say the version",
            CODECS.join(", ")
        )
    };
    let (mut a, mut l) = (Args::default(), l.into_iter());
    while let Some(x) = l.next() {
        let Some(name) = x.strip_prefix('-') else {
            a.rest.push(x);
            continue;
        };
        let name = name.trim_start_matches('-');
        let (name, value) = name.split_once('=').map_or((name, None), |(n, v)| (n, Some(v.to_string())));
        let mut value = || value.clone().or_else(|| l.next()).ok_or_else(usage);
        match name {
            "version" => a.version = true,
            "with" => a.with = Some(value()?.trim_start_matches("auto").into()),
            "at-login" => a.login = Some(value()? == "yes"),
            "home" => a.home = Some(value()?.into()),
            _ => return Err(usage()),
        }
    }
    Ok(a)
}

/// The settings. What is written on the command line comes first, then what came with the program.
fn load(home: &Path, rest: &[String]) -> Settings {
    let mut s: Settings = std::fs::read(home.join("settings.json")).ok().and_then(|b| serde_json::from_slice(&b).ok()).unwrap_or_default();
    if let [address, key] = rest {
        s.card = Card { address: address.trim_end_matches('/').into(), key: key.clone() };
    } else if let Some(c) = std::env::current_exe().ok().and_then(|p| carried(&p)) {
        s.card = c;
    }
    s
}

/// The card at the end of this very program.
fn carried(p: &Path) -> Option<Card> {
    let mut f = std::fs::File::open(p).ok()?;
    let size = f.metadata().ok()?.len();
    f.seek(SeekFrom::Start(size.saturating_sub(4096))).ok()?;
    let mut end = vec![];
    f.read_to_end(&mut end).ok()?;
    Card::unpack(&end)
}

fn save(home: &Path, s: &Settings) {
    let mut o = std::fs::OpenOptions::new();
    o.create(true).truncate(true).write(true);
    #[cfg(unix)]
    std::os::unix::fs::OpenOptionsExt::mode(&mut o, 0o600);
    if let Ok(mut f) = o.open(home.join("settings.json")) {
        let _ = serde_json::to_writer_pretty(&mut f, s);
    }
}

fn folder(p: &Path) -> std::io::Result<()> {
    let mut b = std::fs::DirBuilder::new();
    #[cfg(unix)]
    std::os::unix::fs::DirBuilderExt::mode(&mut b, 0o700);
    b.recursive(true).create(p)
}

#[tokio::main(worker_threads = 2)]
async fn main() {
    let args = arguments(std::env::args().skip(1)).unwrap_or_else(|e| stop(&e));
    if args.version {
        return println!("{VERSION}");
    }
    let home = args.home.unwrap_or_else(login::settings);
    folder(&home).unwrap_or_else(|e| stop(&e.to_string()));
    let mut s = load(&home, &args.rest);
    if let Some(w) = args.with {
        s.with = w;
    }
    let server = Url::parse(&s.card.address).ok().filter(|u| matches!(u.scheme(), "http" | "https") && u.has_host());
    let Some(server) = server.filter(|_| !s.card.key.is_empty()) else { stop(WHO) };
    save(&home, &s);
    login::clean_up();
    let Some(door) = Door::open(server.clone(), &s.card.key) else { stop("It is already running.") };
    if let Some(yes) = args.login {
        s.asked = true;
        login::at_login(&home, yes).unwrap_or_else(|e| stop(&e.to_string()));
        save(&home, &s);
    }
    encoder::find(&home).await.unwrap_or_else(|e| stop(&e));
    let _ = film::text::FOLDER.set(home.join("fonts"));
    let wanted = encoder::named(&s.with);
    let tried = tokio::task::spawn_blocking(move || {
        let first = encoder::choose(wanted.get(&Codec::H264).map_or("", |c| c))?;
        Some((first, encoder::newer_ones(&wanted)))
    });
    let Ok(Some(((codec, card), newer))) = tried.await else { stop(&format!("This encoder does not work here: {}", s.with)) };
    let all = [Codec::H264].into_iter().chain(Codec::NEWER.into_iter().filter(|c| newer.contains_key(c.id())));
    say(&format!("Encoder: {card} ({})", all.map(Codec::name).collect::<Vec<_>>().join(", ")));
    let system = if cfg!(windows) {
        "Windows"
    } else if cfg!(target_os = "macos") {
        "macOS"
    } else {
        "Linux"
    };
    let hello = Hello { protocol: far::PROTOCOL, version: VERSION.into(), system: system.into(), codec: codec.into(), card, newer, ..Default::default() };
    let mut p = Program { home, settings: Arc::new(Mutex::new(s)), server, door, hello, said: String::new(), served: false };
    tokio::select! {
        _ = p.run() => {}
        _ = closed() => {}
    }
    // The programs it started end before it does.
    drop(p);
    sleep(Duration::from_millis(200)).await;
    std::process::exit(0); // a line that somebody could still write must not hold it
}

/// Waits until somebody closes the program.
async fn closed() {
    #[cfg(unix)]
    {
        let mut end = tokio::signal::unix::signal(tokio::signal::unix::SignalKind::terminate()).expect("signals work");
        tokio::select! {
            _ = tokio::signal::ctrl_c() => {}
            _ = end.recv() => {}
        }
    }
    #[cfg(not(unix))]
    let _ = tokio::signal::ctrl_c().await;
}

/// What stays from one connection to the next.
struct Program {
    home: PathBuf,
    settings: Arc<Mutex<Settings>>,
    server: Url,
    door: Door,
    hello: Hello,
    said: String,
    /// The last connection was a good one.
    served: bool,
}

/// How a connection ended.
enum End {
    /// Not a failure: come back after a while.
    Later(Duration),
    Lost(String),
}

impl<E: std::fmt::Display> From<E> for End {
    fn from(e: E) -> End {
        End::Lost(e.to_string())
    }
}

impl Program {
    async fn run(&mut self) {
        let mut wait = Duration::ZERO;
        loop {
            wait = match self.work().await {
                End::Later(d) => d,
                End::Lost(_) if self.served => Duration::from_secs(2),
                End::Lost(why) => {
                    if self.once("lost") {
                        say("The server does not answer. I try again by myself.");
                        println!("          {why}");
                    }
                    (2 * wait).clamp(Duration::from_secs(2), Duration::from_secs(10)) // not longer: a live in a newer codec waits for it
                }
            };
            sleep(wait).await;
        }
    }

    /// Whether this is something new to say.
    fn once(&mut self, what: &str) -> bool {
        let new = self.said != what;
        self.said = what.into();
        new
    }

    async fn work(&mut self) -> End {
        match self.serve().await {
            Ok(e) | Err(e) => e,
        }
    }

    /// Serves the station until the connection ends.
    async fn serve(&mut self) -> Result<End, End> {
        self.served = false;
        let mut at = under(&self.server, "");
        let _ = at.set_scheme(if at.scheme() == "https" { "wss" } else { "ws" });
        let mut ask = tungstenite::client::IntoClientRequest::into_client_request(at.as_str())?;
        let key = self.settings.lock().unwrap().card.key.clone();
        ask.headers_mut().insert(HEADER, key.parse()?);
        let how = WebSocketConfig::default().max_message_size(Some(LONGEST)).max_frame_size(Some(LONGEST));
        let line = net::line(&at).await?;
        let mut ws = match timeout(net::PATIENCE, tokio_tungstenite::client_async_with_config(ask, line, Some(how))).await? {
            Ok((ws, _)) => ws,
            Err(tungstenite::Error::Http(a)) if a.status() == http::StatusCode::UNAUTHORIZED => {
                if self.once("unknown") {
                    say("The server does not know this computer any more. Download this program again from the page Live video of your station.");
                }
                return Err(End::Later(Duration::from_secs(60)));
            }
            Err(e) => return Err(e.into()),
        };
        ws.send(Message::Binary(far::told(far::HELLO, &self.hello))).await?;
        let first = timeout(net::PATIENCE, ws.next()).await?.ok_or("no welcome")??;
        let w: Welcome = far::heard(far::WELCOME, &first.into_data()).ok_or("no welcome")?;
        WORDS.lock().unwrap().extend(w.texts);
        if w.update {
            if let Err(e) = login::update(&mut self.door).await
                && self.once("update")
            {
                say(&format!("This program could not be updated: {e}"));
            }
            return Ok(End::Later(Duration::from_secs(60)));
        }
        if !w.wait.is_empty() {
            return Ok(self.wait(if w.wait == "off" { "pc_off" } else { "pc_another_one" }, &w.station));
        }
        self.fonts(&w.fonts).await;
        (self.said, self.served) = (String::new(), true);
        tell("pc_ready", &[("station", &w.station)]);
        let ask = somebody() && !std::mem::replace(&mut self.settings.lock().unwrap().asked, true);
        if ask {
            let (home, s) = (self.home.clone(), self.settings.clone());
            std::thread::spawn(move || offer(&home, &s));
        } else {
            tell("pc_keep_open", &[]);
        }
        let why = self.make(ws).await;
        Ok(if why == "busy" { self.wait("pc_another_one", &w.station) } else { End::Lost(why) })
    }

    fn wait(&mut self, why: &str, station: &str) -> End {
        if self.once(why) {
            tell(why, &[("station", &station)]);
        }
        End::Later(LATER)
    }

    /// Makes the videos, until the connection ends. It tells why.
    async fn make(&self, ws: tokio_tungstenite::WebSocketStream<Box<dyn net::Line>>) -> String {
        let (out, mut ready) = tokio::sync::mpsc::channel::<Bytes>(2048);
        let mut there = There::new(&self.hello, out, self.door.film(), |w| match w {
            Work::Begins(q) => tell("pc_makes", &[("width", &q.size.w), ("height", &q.size.h), ("codec", &q.codec.name()), ("fps", &q.fps()), ("kbps", &q.video)]),
            Work::Ends(q) => tell("pc_stops", &[("width", &q.size.w), ("height", &q.size.h)]),
            Work::Failed(why) => {
                tell("pc_failed", &[]);
                println!("          {why}");
            }
        });
        let (mut to, mut from) = ws.split();
        let (alive, mut signs) = tokio::sync::watch::channel(Instant::now());
        let sends = async {
            let mut beat = interval(BEAT);
            loop {
                let m = tokio::select! {
                    Some(b) = ready.recv() => Message::Binary(b),
                    _ = beat.tick() => {
                        if signs.borrow_and_update().elapsed() > 3 * BEAT {
                            return "it does not answer".to_string();
                        }
                        Message::Ping(Bytes::new())
                    }
                };
                match timeout(Duration::from_secs(15), to.send(m)).await {
                    Ok(Ok(())) => {}
                    Ok(Err(e)) => return e.to_string(),
                    Err(e) => return e.to_string(),
                }
            }
        };
        let hears = async {
            while let Some(m) = from.next().await {
                alive.send_replace(Instant::now());
                match m {
                    Ok(Message::Binary(b)) => {
                        if let Err(e) = there.received(&b) {
                            return e;
                        }
                    }
                    Ok(Message::Close(Some(c))) => return c.reason.to_string(),
                    Ok(_) => {}
                    Err(e) => return e.to_string(),
                }
            }
            "the connection was closed".to_string()
        };
        tokio::select! {
            why = sends => why,
            why = hears => why,
        }
    }

    /// Gets the fonts for the alphabets that the program does not have inside.
    async fn fonts(&self, list: &[String]) {
        for (i, name) in list.iter().enumerate() {
            let local = Path::new(name).components().all(|c| matches!(c, Component::Normal(_)));
            let to = film::text::folder().join(name);
            if !local || to.exists() {
                continue;
            }
            let _ = to.parent().map(std::fs::create_dir_all);
            if let Err(e) = self.door.get(&format!("/font/{i}"), &to).await {
                println!("          {name}: {e}");
            }
        }
    }
}

/// Offers to start by itself from now on.
fn offer(home: &Path, s: &Mutex<Settings>) {
    tell("pc_at_login", &[]);
    let mut answer = String::new();
    let _ = std::io::stdin().read_line(&mut answer);
    let yes = answer.trim() == "1";
    match login::at_login(home, yes) {
        Err(e) => println!("          {e}"),
        Ok(()) => tell(if yes { "pc_at_login_yes" } else { "pc_at_login_no" }, &[]),
    }
    save(home, &s.lock().unwrap());
    tell("pc_keep_open", &[]);
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn what_people_write() {
        let of = |s: &str| arguments(s.split_whitespace().map(String::from));
        let a = of("-home h -with libx264 https://radio.example/ abc").unwrap();
        assert_eq!((a.home, a.with.as_deref(), a.rest.len()), (Some("h".into()), Some("libx264"), 2));
        let a = of("--with=auto -at-login no").unwrap();
        assert_eq!((a.with.as_deref(), a.login), (Some(""), Some(false)));
        assert!(of("-version").unwrap().version && of("-what").is_err() && of("-with").is_err());
    }

    #[test]
    fn a_program_with_its_card() {
        let d = tempfile::tempdir().unwrap();
        let (home, p) = (d.path(), d.path().join("video"));
        std::fs::write(&p, vec![7; 9000]).unwrap();
        assert_eq!(carried(&p), None);
        let card = Card { address: "https://radio.example".into(), key: "abc".into() };
        std::fs::write(&p, [vec![7; 9000], card.pack()].concat()).unwrap();
        assert_eq!(carried(&p), Some(card.clone()));
        save(home, &Settings { card: card.clone(), with: "libx264".into(), asked: true });
        let s = load(home, &[]);
        assert_eq!((s.card, s.with.as_str(), s.asked), (card, "libx264", true));
        let s = load(home, &["http://other/".into(), "k".into()]);
        assert_eq!((s.card.address.as_str(), s.card.key.as_str(), s.asked), ("http://other", "k", true));
    }
}
