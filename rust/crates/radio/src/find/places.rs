//! The places where songs can be searched and taken from: YouTube Music, Jamendo, and the servers with the OpenSubsonic interface. From
//! Spotify only the names behind a link are read.

use super::songs::{List, Node, Song};
use super::{GONE, LARGE, LINK, SLOW, changed, fail};
use crate::outside::body;
use crate::{App, Error, Result, env, said};
use data::MusicSource;
use regex::Regex;
use reqwest::{Method, Response, StatusCode};
use serde_json::{Value, json};
use std::collections::HashMap;
use std::path::{Path, PathBuf};
use std::sync::{LazyLock, Mutex};
use std::time::{Duration, Instant};
use tokio::io::AsyncWriteExt;
use url::Url;

pub const YOUTUBE: &str = "youtube";
pub const JAMENDO: &str = "jamendo";
pub const SUBSONIC: &str = "subsonic";
/// Not a place: another OpenRegia, whose songs are taken from here.
pub const HELPING: &str = "helping";

const SHOWN: usize = 20;
/// The largest file that is taken.
pub const FILE_MAX: u64 = 300 << 20;
/// Nobody looks further than this.
const DEEPEST: usize = 1000;
const ANSWER: usize = 8 << 20;
/// For a song, from the first question to the last byte.
pub const PATIENCE: Duration = Duration::from_secs(600);

/// Some songs, and the word that asks for those that follow: empty after the last ones.
pub type Found = (Vec<Song>, String);

/// Of who counts the songs: how many were seen already.
fn from(page: &str) -> usize {
    page.parse().unwrap_or(0).min(DEEPEST)
}

fn after(page: &str, came: usize) -> String {
    let n = from(page) + SHOWN;
    if came >= SHOWN && n < DEEPEST { n.to_string() } else { String::new() }
}

/// The content of a good answer. The error never holds the address: it carries the name, or the key, of whoever asks.
async fn read(r: Response) -> Result<Vec<u8>> {
    match r.status() {
        StatusCode::OK => body(r, ANSWER).await,
        StatusCode::TOO_MANY_REQUESTS => Err(fail(SLOW)),
        s => Err(Error::Other(s.to_string())),
    }
}

impl App {
    async fn ask_place(&self, address: &str) -> Result<Value> {
        let r = self.far(Method::GET, address).await?.timeout(PATIENCE).send().await?;
        serde_json::from_slice(&read(r).await?).map_err(|_| changed())
    }

    /// Looks for songs in a source.
    pub(crate) async fn search_in(&self, m: &MusicSource, query: &str, page: &str) -> Result<Found> {
        let (n, start) = (SHOWN.to_string(), from(page).to_string());
        match &*m.kind {
            JAMENDO => {
                let l = self.jamendo(m, &[("search", query), ("limit", &n), ("offset", &start), ("imagesize", "600")]).await?;
                let next = after(page, l.len());
                Ok((l.iter().filter(|x| x["audiodownload_allowed"] == true).map(jamendo_song).collect(), next))
            }
            SUBSONIC => {
                let a = self.subsonic(m, "search3", &[("query", query), ("songCount", &n), ("songOffset", &start), ("albumCount", "0"), ("artistCount", "0")]).await?;
                let l: Vec<Song> = a.at(&["searchResult3", "song"]).list().iter().map(subsonic_song).collect();
                let next = after(page, l.len());
                Ok((l, next))
            }
            _ => self.youtube(query, page).await,
        }
    }

    /// Saves the file of a song in a folder, as it is.
    pub(crate) async fn fetch_from(&self, m: &MusicSource, id: &str, dir: &Path) -> Result<PathBuf> {
        match &*m.kind {
            JAMENDO => {
                let l = self.jamendo(m, &[("id", id)]).await?;
                let one = l.first().filter(|x| x["audiodownload_allowed"] == true).map(|x| x["audiodownload"].text());
                self.save_song(one.filter(|a| !a.is_empty()).ok_or_else(|| fail(GONE))?, dir).await
            }
            SUBSONIC => self.save_song(&subsonic_address(m, "download", &[("id", id)])?, dir).await,
            _ => self.finder.program.fetch(self, id, dir).await,
        }
    }

    /// Tries the address, the name and the password.
    pub(crate) async fn greet(&self, m: &MusicSource) -> Result<()> {
        match &*m.kind {
            JAMENDO => self.jamendo(m, &[("limit", "1")]).await.map(drop),
            SUBSONIC => self.subsonic(m, "ping", &[]).await.map(drop),
            _ => {
                if !m.away {
                    self.finder.program.ensure(self).await?;
                }
                self.youtube("radio", "").await.map(drop)
            }
        }
    }

    async fn save_song(&self, address: &str, dir: &Path) -> Result<PathBuf> {
        let mut r = self.far(Method::GET, address).await?.timeout(PATIENCE).send().await?;
        if r.status() != StatusCode::OK {
            return Err(Error::Other(r.status().to_string()));
        }
        let head = |n: &str| r.headers().get(n).and_then(|v| v.to_str().ok()).unwrap_or_default().to_string();
        let end = ending(&head("content-type"), &head("content-disposition")).ok_or_else(|| fail(GONE))?;
        let to = dir.join(format!("song{end}"));
        let (mut f, mut n) = (tokio::fs::File::create(&to).await?, 0);
        while let Some(b) = r.chunk().await? {
            n += b.len() as u64;
            if n > FILE_MAX {
                return Err(fail(LARGE));
            }
            f.write_all(&b).await?;
        }
        f.flush().await?;
        Ok(to)
    }
}

/// The ending of a file from what the answer says of it. The library reads the file anyway: the name only helps.
fn ending(kind: &str, name: &str) -> Option<String> {
    let e = match kind.split(';').next().unwrap_or_default().trim().to_lowercase().as_str() {
        "audio/mpeg" => ".mp3",
        "audio/flac" | "audio/x-flac" => ".flac",
        "audio/ogg" => ".ogg",
        "audio/opus" => ".opus",
        "audio/mp4" | "audio/x-m4a" => ".m4a",
        "audio/aac" => ".aac",
        "audio/wav" | "audio/x-wav" => ".wav",
        "audio/webm" => ".webm",
        "audio/aiff" | "audio/x-aiff" => ".aiff",
        _ => {
            let name = name.split(';').find_map(|p| p.trim().strip_prefix("filename="))?.trim_matches('"').to_lowercase();
            let e = crate::ext(&name);
            return (2..=5).contains(&e.len()).then(|| e.to_string()).filter(|e| !e.contains(['/', '\\']));
        }
    };
    Some(e.into())
}

// ---------------------------------------------------------------- OpenSubsonic: Navidrome, Gonic, Airsonic, Nextcloud Music and the like

fn subsonic_address(m: &MusicSource, what: &str, q: &[(&str, &str)]) -> Result<String> {
    use md5::Digest;
    let salt = crate::token(9);
    let sum = hex::encode(md5::Md5::digest(format!("{}{salt}", m.password))); // the way that interface wants it: the password never travels
    let mine = [("u", m.user.as_str()), ("t", &sum), ("s", &salt), ("v", "1.16.1"), ("c", "OpenRegia"), ("f", "json")];
    let u = Url::parse_with_params(&format!("{}/rest/{what}.view", m.address.trim_end_matches('/')), q.iter().copied().chain(mine));
    u.map(String::from).map_err(|_| said!("invalid_address"))
}

fn subsonic_song(x: &Value) -> Song {
    let mut artists: Vec<String> = x["artists"].list().iter().map(|a| a["name"].text().into()).collect();
    if artists.is_empty() && !x["artist"].text().is_empty() {
        artists.push(x["artist"].text().into());
    }
    Song {
        id: x["id"].text().into(),
        title: x["title"].text().into(),
        artists,
        album: x["album"].text().into(),
        seconds: x["duration"].num(),
        kind: x["suffix"].text().to_uppercase(),
        kbps: x["bitRate"].num() as i64,
        ..Default::default()
    }
}

impl App {
    async fn subsonic(&self, m: &MusicSource, what: &str, q: &[(&str, &str)]) -> Result<Value> {
        let mut a = self.ask_place(&subsonic_address(m, what, q)?).await?;
        let a = a.get_mut("subsonic-response").ok_or_else(changed)?.take();
        if a["status"] != "ok" {
            return Err(Error::Other(a.at(&["error", "message"]).text().into()));
        }
        Ok(a)
    }

    /// Jamendo is a catalog of music that its authors let people download. Broadcasting it may take a license of its own.
    async fn jamendo(&self, m: &MusicSource, q: &[(&str, &str)]) -> Result<Vec<Value>> {
        let mine = [("client_id", m.password.as_str()), ("format", "json"), ("audiodlformat", "flac")];
        let u = Url::parse_with_params("https://api.jamendo.com/v3.0/tracks/", q.iter().copied().chain(mine)).map_err(crate::other)?;
        let mut a = self.ask_place(u.as_str()).await?;
        if a["headers"]["status"] != "success" {
            return Err(Error::Other(a.at(&["headers", "error_message"]).text().into()));
        }
        Ok(a["results"].as_array_mut().map(std::mem::take).unwrap_or_default())
    }
}

fn jamendo_song(x: &Value) -> Song {
    Song {
        id: x["id"].text().into(),
        title: x["name"].text().into(),
        artists: vec![x["artist_name"].text().into()],
        album: x["album_name"].text().into(),
        seconds: x["duration"].num(),
        cover: x["image"].text().into(),
        kind: "FLAC".into(),
        license: x["license_ccurl"].text().into(),
        ..Default::default()
    }
}

// ---------------------------------------------------------------- YouTube Music

/// Keeps a calm step with a place that shuts the door to whoever asks too much in a row. The first questions go right away, so a person who
/// searches never waits; a whole playlist goes at the speed of the refills.
#[derive(Default)]
struct Gate {
    /// Questions that can leave now. Under zero: how many are in line.
    free: f64,
    at: Option<Instant>,
    /// Nothing leaves before then.
    shut: Option<Instant>,
}

const FREE: f64 = 10.0;
const EVERY: f64 = 1.5;
const SHUT: Duration = Duration::from_secs(15 * 60);

impl Gate {
    /// How many seconds to wait. None: it is shut.
    fn line(&mut self) -> Option<f64> {
        let now = Instant::now();
        if self.shut.is_some_and(|t| now < t) {
            return None;
        }
        self.free = match self.at.replace(now) {
            Some(t) => (self.free + (now - t).as_secs_f64() / EVERY).min(FREE),
            None => FREE,
        } - 1.0;
        Some((-self.free * EVERY).max(0.0))
    }
}

/// What the page of YouTube Music was asked, and its last answers: looking twice for the same thing asks once.
#[derive(Default)]
pub(crate) struct YouTube {
    gate: Mutex<Gate>,
    known: Mutex<HashMap<String, (Found, Instant)>>,
}

const KEPT: usize = 500;
const KEPT_FOR: Duration = Duration::from_secs(6 * 3600);

impl App {
    /// Searches the songs of YouTube Music, the way its own page does: there is no official way to ask.
    async fn youtube(&self, query: &str, page: &str) -> Result<Found> {
        // The word for the next songs travels through the browser, so it is looked at again.
        if page.len() > 4000 || !page.chars().all(|c| c.is_ascii_alphanumeric() || "_%=-".contains(c)) {
            return Ok(Default::default());
        }
        let y = &self.finder.youtube;
        let key = if page.is_empty() { query.to_string() } else { format!("\0{page}") };
        if let Some((l, _)) = y.known.lock().unwrap().get(&key).filter(|k| k.1.elapsed() < KEPT_FOR) {
            return Ok(l.clone());
        }
        let wait = y.gate.lock().unwrap().line().ok_or_else(|| fail(SLOW))?;
        if wait > 0.0 {
            tokio::time::sleep(Duration::from_secs_f64(wait)).await;
            if y.gate.lock().unwrap().shut.is_some_and(|t| Instant::now() < t) {
                return Err(fail(SLOW));
            }
        }
        match self.ask_youtube(query, page).await {
            Ok(l) => {
                let mut known = y.known.lock().unwrap();
                if known.len() >= KEPT {
                    known.clear();
                }
                known.insert(key, (l.clone(), Instant::now()));
                Ok(l)
            }
            Err(e) => {
                if super::is(&e, SLOW) {
                    // Asking again right away would only make it worse.
                    y.gate.lock().unwrap().shut = Some(Instant::now() + SHUT);
                }
                Err(e)
            }
        }
    }

    async fn ask_youtube(&self, query: &str, page: &str) -> Result<Found> {
        const SEARCH: &str = "https://music.youtube.com/youtubei/v1/search?prettyPrint=false";
        /// No videos, albums or playlists.
        const ONLY_SONGS: &str = "EgWKAQIIAWoQEAMQBBAJEAoQBRAREBAQFQ%3D%3D";
        let day = data::Time::now().days(-7).utc().strftime("%Y%m%d").to_string();
        let mut ask = json!({"context": {"client": {"hl": "en", "clientName": "WEB_REMIX", "clientVersion": format!("1.{day}.01.00")}}});
        let mut to = SEARCH.to_string();
        if page.is_empty() {
            (ask["query"], ask["params"]) = (query.into(), ONLY_SONGS.into());
        } else {
            let page: String = url::form_urlencoded::byte_serialize(page.as_bytes()).collect();
            to += &format!("&type=next&ctoken={page}&continuation={page}");
        }
        let r = self.http.near.post(to).json(&ask).send().await?;
        if r.status() == StatusCode::FORBIDDEN {
            return Err(fail(SLOW)); // there is nothing to be let into: it is how this one says "not so fast"
        }
        youtube_songs(&read(r).await?)
    }
}

fn youtube_songs(b: &[u8]) -> Result<Found> {
    let all: Value = serde_json::from_slice(b).map_err(|_| changed())?;
    if all["contents"].is_null() && all["continuationContents"].is_null() {
        return Err(changed());
    }
    let next = all.all("nextContinuationData").first().map_or("", |n| n["continuation"].text()).to_string();
    let songs = all.all("musicResponsiveListItemRenderer").into_iter().map(youtube_song);
    Ok((songs.filter(|s| !s.id.is_empty() && !s.title.is_empty()).collect(), next))
}

fn youtube_song(row: &Value) -> Song {
    static SIZE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"=w\d+-h\d+").unwrap());
    let mut s = Song { id: row.at(&["playlistItemData", "videoId"]).text().into(), ..Default::default() };
    for (i, column) in row["flexColumns"].list().iter().enumerate() {
        for run in column.at(&["musicResponsiveListItemFlexColumnRenderer", "text", "runs"]).list() {
            let text = run["text"].text();
            let kind = ["navigationEndpoint", "browseEndpoint", "browseEndpointContextSupportedConfigs", "browseEndpointContextMusicConfig", "pageType"];
            let kind = run.at(&kind).text();
            if i == 0 {
                s.title += text;
            } else if kind.ends_with("_ARTIST") {
                s.artists.push(text.into());
            } else if kind.ends_with("_ALBUM") {
                s.album = text.into();
            } else if i == 1 && s.seconds == 0.0 {
                s.seconds = clock(text);
                if s.seconds == 0.0 && s.artists.is_empty() && s.album.is_empty() && !text.trim_matches([' ', '•', '&', ',']).is_empty() {
                    s.artists.push(text.into()); // an artist without a page
                }
            }
        }
    }
    if let Some(p) = row.at(&["thumbnail", "musicThumbnailRenderer", "thumbnail", "thumbnails"]).list().last() {
        s.cover = SIZE.replace_all(p["url"].text(), "=w1000-h1000").into_owned();
    }
    s.explicit = row["badges"].list().iter().any(|b| b.at(&["musicInlineBadgeRenderer", "icon", "iconType"]) == "MUSIC_EXPLICIT_BADGE");
    s
}

/// Reads "5:21" and "1:02:03". 0: it is something else.
fn clock(s: &str) -> f64 {
    let parts: Option<Vec<u32>> = s.trim().split(':').map(|p| p.parse().ok()).collect();
    match parts.as_deref() {
        Some(l @ ([_, _] | [_, _, _])) => l.iter().fold(0.0, |n, v| n * 60.0 + *v as f64),
        _ => 0.0,
    }
}

/// Takes the sound of a song of YouTube Music with yt-dlp, a free program that OpenRegia does not contain: it is downloaded from its own
/// page when somebody turns this source on, and kept up to date, since it stops working when it is old.
#[derive(Default)]
pub(crate) struct Program(tokio::sync::Mutex<()>);

const PROGRAM: &str = if cfg!(target_arch = "aarch64") { "yt-dlp_linux_aarch64" } else { "yt-dlp_linux" };
const PROGRAM_MAX: u64 = 120 << 20;
const GOOD_FOR: Duration = Duration::from_secs(3 * 86400);

impl Program {
    fn path(&self, a: &App) -> PathBuf {
        a.path("find").join("yt-dlp")
    }

    /// Downloads the program, or a newer one when a few days have gone by.
    async fn ensure(&self, a: &App) -> Result<()> {
        let _one = self.0.lock().await;
        let old = tokio::fs::metadata(self.path(a)).await.ok();
        if old.as_ref().and_then(|m| m.modified().ok()).is_some_and(|t| t.elapsed().unwrap_or_default() < GOOD_FOR) {
            return Ok(());
        }
        match self.update(a, old.is_some()).await {
            Err(e) if old.is_none() => Err(e),
            _ => Ok(()), // the old one may still do
        }
    }

    async fn update(&self, a: &App, have: bool) -> Result<()> {
        use sha2::Digest;
        use std::os::unix::fs::PermissionsExt;
        let at = env("FIND_PROGRAM_URL", "https://github.com/yt-dlp/yt-dlp/releases/latest/download/");
        let sums = read(a.http.near.get(format!("{at}SHA2-256SUMS")).send().await?).await?;
        let sums = String::from_utf8_lossy(&sums).into_owned();
        let want = sums.lines().find_map(|l| l.split_whitespace().collect::<Vec<_>>().try_into().ok().filter(|[_, n]: &[&str; 2]| *n == PROGRAM).map(|[s, _]| s));
        let want = want.ok_or_else(changed)?;
        let to = self.path(a);
        if have && hex::encode(sha2::Sha256::digest(tokio::fs::read(&to).await?)) == want {
            std::fs::File::options().write(true).open(&to)?.set_modified(std::time::SystemTime::now())?;
            return Ok(());
        }
        let new = to.with_extension("new");
        let limit = tokio::time::timeout(PATIENCE, a.download(&format!("{at}{PROGRAM}"), &new, crate::outside::Sum::Sha256(want), PROGRAM_MAX, &|_| {})).await;
        limit.map_err(crate::other)??;
        tokio::fs::set_permissions(&new, std::fs::Permissions::from_mode(0o755)).await?;
        Ok(tokio::fs::rename(&new, &to).await?)
    }

    pub async fn fetch(&self, a: &App, id: &str, dir: &Path) -> Result<PathBuf> {
        if id.len() != 11 || !id.chars().all(|c| c.is_ascii_alphanumeric() || matches!(c, '_' | '-')) {
            return Err(fail(GONE));
        }
        self.ensure(a).await?;
        // The sound as YouTube Music keeps it: Opus at about 130-160 kbit/s. Compressing it again would only make it worse.
        let mut c = tokio::process::Command::new(self.path(a));
        c.args(["--ignore-config", "--no-playlist", "--no-progress", "--no-mtime", "--no-cache-dir", "--js-runtimes"]);
        c.arg(format!("quickjs:{}", env("FIND_SCRIPTS", "/usr/bin/qjs"))); // what reads the scripts of the page
        c.args(["--max-filesize", "300M", "--socket-timeout", "20", "--retries", "2", "-f", "bestaudio[acodec=opus]/bestaudio", "-o"]);
        c.arg(dir.join("song.%(ext)s")).arg("--").arg(format!("https://music.youtube.com/watch?v={id}"));
        // Not our surroundings: the password of the database is none of its business.
        c.env_clear().env("TMPDIR", dir).env("HOME", dir);
        for k in ["PATH", "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy"] {
            if let Some(v) = std::env::var_os(k).filter(|v| !v.is_empty()) {
                c.env(k, v);
            }
        }
        let out = c.stdin(std::process::Stdio::null()).stdout(std::process::Stdio::null()).kill_on_drop(true).output().await?;
        if !out.status.success() {
            return Err(complaint(&String::from_utf8_lossy(&out.stderr), &out.status.to_string()));
        }
        let mut l = tokio::fs::read_dir(dir).await?;
        while let Some(f) = l.next_entry().await? {
            if f.file_name().to_string_lossy().starts_with("song.") {
                return Ok(f.path());
            }
        }
        Err(fail(GONE))
    }
}

/// Turns what the program wrote into something that can be told to people.
fn complaint(said: &str, status: &str) -> Error {
    let Some(last) = said.lines().filter_map(|l| l.strip_prefix("ERROR: ")).next_back() else { return Error::Other(status.into()) };
    let low = last.to_lowercase();
    let has = |l: &[&str]| l.iter().any(|x| low.contains(x));
    if has(&["not a bot", "http error 429", "http error 403"]) {
        fail(super::REFUSED)
    } else if has(&["not available", "unavailable", "private video", "removed"]) {
        fail(GONE)
    } else if has(&["larger than max-filesize"]) {
        fail(LARGE)
    } else {
        Error::Other(crate::clip(last, 200).into())
    }
}

// ---------------------------------------------------------------- Spotify

/// What a Spotify link leads to. Only these pages are ever opened.
pub fn link(s: &str) -> Option<(String, String)> {
    let s = s.trim();
    let s = s.strip_prefix("spotify:").map_or(s.to_string(), |r| format!("https://open.spotify.com/{}", r.replace(':', "/")));
    let u = Url::parse(&s).ok().filter(|u| u.host_str() == Some("open.spotify.com"))?;
    let parts: Vec<&str> = u.path().trim_matches('/').split('/').collect();
    let [.., kind, id] = parts[..] else { return None }; // open.spotify.com/intl-it/track/…
    let good = id.len() == 22 && id.chars().all(|c| c.is_ascii_alphanumeric()) && matches!(kind, "track" | "album" | "playlist");
    good.then(|| (kind.into(), id.into()))
}

/// Songs in the page of a playlist, at most.
const PLAYLIST_MOST: usize = 100;

impl App {
    /// Reads the names of the songs behind a link, from the page made to be shown on other sites. Nothing is taken from Spotify but the
    /// list.
    pub async fn songs_of(&self, address: &str) -> Result<List> {
        let read = async {
            let (kind, id) = link(address).ok_or_else(|| fail(LINK))?;
            let r = self.http.near.get(format!("https://open.spotify.com/embed/{kind}/{id}")).header("User-Agent", "Mozilla/5.0").send().await?;
            spotify_list(&String::from_utf8_lossy(&read(r).await?))
        };
        read.await.map_err(super::explain)
    }
}

fn spotify_list(page: &str) -> Result<List> {
    let inside = || page.split_once("<script id=\"__NEXT_DATA__\"")?.1.split_once('>')?.1.split_once("</script>").map(|x| x.0);
    let all: Value = serde_json::from_str(inside().ok_or_else(changed)?).map_err(|_| changed())?;
    let n = all.at(&["props", "pageProps", "state", "data", "entity"]);
    let cover = n.at(&["coverArt", "sources"]).list().last().map_or("", |x| x["url"].text());
    let mut l = List { kind: n["type"].text().into(), name: n["name"].text().into(), cover: cover.into(), ..Default::default() };
    for x in n["trackList"].list().iter().filter(|x| x["entityType"] == "track") {
        l.songs.push(Song {
            id: x["uri"].text().into(),
            title: x["title"].text().into(),
            artists: names(x["subtitle"].text()),
            album: if l.kind == "album" { l.name.clone() } else { String::new() },
            seconds: x["duration"].num() / 1000.0,
            explicit: x["isExplicit"] == true,
            ..Default::default()
        });
    }
    if l.kind == "track" && l.songs.len() < 2 {
        let mut artists: Vec<String> = n["artists"].list().iter().map(|a| a["name"].text().into()).collect();
        if artists.is_empty() {
            artists = names(n["subtitle"].text());
        }
        l.songs = vec![Song {
            id: n["uri"].text().into(),
            title: l.name.clone(),
            artists,
            seconds: n["duration"].num() / 1000.0,
            cover: l.cover.clone(),
            explicit: n["isExplicit"] == true,
            ..Default::default()
        }];
    }
    l.cut = l.kind == "playlist" && l.songs.len() >= PLAYLIST_MOST;
    if l.name.is_empty() || l.songs.is_empty() { Err(changed()) } else { Ok(l) }
}

/// Splits the artists of a song. They come with spaces that do not break the line.
fn names(s: &str) -> Vec<String> {
    s.replace('\u{a0}', " ").split(',').map(|x| x.trim().to_string()).filter(|x| !x.is_empty()).collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn songs_of_youtube() {
        let run = |text: &str, page: &str| json!({"text": text, "navigationEndpoint": {"browseEndpoint": {"browseEndpointContextSupportedConfigs": {"browseEndpointContextMusicConfig": {"pageType": page}}}}});
        let column = |runs: Value| json!({"musicResponsiveListItemFlexColumnRenderer": {"text": {"runs": runs}}});
        let answer = json!({"contents": {"tabs": [{"x": {"contents": [
            {"musicResponsiveListItemRenderer": {
                "playlistItemData": {"videoId": "aaaaaaaaaaa"},
                "thumbnail": {"musicThumbnailRenderer": {"thumbnail": {"thumbnails": [{"url": "https://pic/a=w60-h60-l90-rj"}, {"url": "https://pic/a=w120-h120-l90-rj"}]}}},
                "badges": [{"musicInlineBadgeRenderer": {"icon": {"iconType": "MUSIC_EXPLICIT_BADGE"}}}],
                "flexColumns": [
                    column(json!([{"text": "Blue Harbor"}])),
                    column(json!([run("Lina Rossi", "MUSIC_PAGE_TYPE_ARTIST"), {"text": " & "}, run("The Quays", "MUSIC_PAGE_TYPE_ARTIST"), {"text": " • "}, run("Night Boats", "MUSIC_PAGE_TYPE_ALBUM"), {"text": " • "}, {"text": "3:41"}])),
                    column(json!([{"text": "12M plays"}])),
                ],
            }},
            {"musicResponsiveListItemRenderer": {"playlistItemData": {"videoId": "bbbbbbbbbbb"}, "flexColumns": [
                column(json!([{"text": "Blue Harbor (Live)"}])),
                column(json!([{"text": "Somebody"}, {"text": " • "}, {"text": "1:02:03"}])),
            ]}},
            {"musicResponsiveListItemRenderer": {"flexColumns": []}},
        ]}}]}});
        let (l, next) = youtube_songs(answer.to_string().as_bytes()).unwrap();
        assert_eq!((l.len(), next.as_str()), (2, ""));
        let a = Song {
            id: "aaaaaaaaaaa".into(),
            title: "Blue Harbor".into(),
            artists: vec!["Lina Rossi".into(), "The Quays".into()],
            album: "Night Boats".into(),
            seconds: 221.0,
            cover: "https://pic/a=w1000-h1000-l90-rj".into(),
            explicit: true,
            ..Default::default()
        };
        assert_eq!(l[0], a);
        assert_eq!((l[1].artists.join(";").as_str(), l[1].seconds), ("Somebody", 3723.0));
        let more =
            json!({"continuationContents": {"musicShelfContinuation": {"contents": [], "continuations": [{"nextContinuationData": {"continuation": "Ab-_%3D"}}]}}});
        assert_eq!(youtube_songs(more.to_string().as_bytes()).unwrap(), (vec![], "Ab-_%3D".to_string()));
        assert!(youtube_songs(b"{\"error\":{}}").is_err(), "an answer of another shape is not an empty list");
    }

    #[test]
    fn links_of_spotify() {
        for (s, want) in [
            ("https://open.spotify.com/playlist/37i9dQZF1DXcBWIGoYBM5M?si=1", "playlist 37i9dQZF1DXcBWIGoYBM5M"),
            ("https://open.spotify.com/intl-it/track/3h5T5JypYU7huFiVYhv1dr", "track 3h5T5JypYU7huFiVYhv1dr"),
            ("spotify:album:3h5T5JypYU7huFiVYhv1dr", "album 3h5T5JypYU7huFiVYhv1dr"),
            ("https://open.spotify.com/user/somebody", ""),
            ("https://open.spotify.com.example.org/track/3h5T5JypYU7huFiVYhv1dr", ""),
            ("https://open.spotify.com/track/../../x", ""),
            ("http://127.0.0.1/track/3h5T5JypYU7huFiVYhv1dr", ""),
        ] {
            assert_eq!(link(s).map(|(k, i)| format!("{k} {i}")).unwrap_or_default(), want, "{s}");
        }
        let page = |entity: Value| {
            let all = json!({"props": {"pageProps": {"state": {"data": {"entity": entity}}}}});
            spotify_list(&format!("<html><script id=\"__NEXT_DATA__\" type=\"application/json\">{all}</script></html>"))
        };
        let l = page(json!({"type": "playlist", "name": "Evenings", "coverArt": {"sources": [{"url": "https://pic/1"}]}, "trackList": [
            {"uri": "spotify:track:1", "title": "Blue Harbor", "subtitle": "Lina Rossi,\u{a0}The Quays", "duration": 221400, "entityType": "track"},
            {"uri": "spotify:episode:2", "title": "A talk", "entityType": "episode"},
        ]}))
        .unwrap();
        assert_eq!((l.name.as_str(), l.songs.len(), l.songs[0].artists.join(";").as_str(), l.songs[0].seconds), ("Evenings", 1, "Lina Rossi;The Quays", 221.4));
        let l = page(json!({"type": "track", "name": "Blue Harbor", "artists": [{"name": "Lina Rossi"}], "duration": 221400})).unwrap();
        assert_eq!((l.songs.len(), l.songs[0].artists[0].as_str()), (1, "Lina Rossi"));
        assert!(spotify_list("<html>").is_err());
    }

    #[test]
    fn not_too_many_questions() {
        let mut g = Gate::default();
        assert!((0..10).all(|_| g.line() == Some(0.0)));
        let (one, two) = (g.line().unwrap(), g.line().unwrap());
        assert!((1.35..=1.5).contains(&one) && (2.85..=3.0).contains(&two), "the others go one at a time: {one} {two}");
        g.at = g.at.map(|t| t - Duration::from_secs(60));
        assert!(g.line() == Some(0.0) && g.free == FREE - 1.0, "after a rest they are free again, but no more than before");
        g.shut = Some(Instant::now() + SHUT);
        assert_eq!(g.line(), None);
    }

    #[test]
    fn endings() {
        let of = |k: &str, n: &str| ending(k, n).unwrap_or_default();
        assert_eq!((of("audio/flac; x=1", ""), of("", "attachment; filename=\"A song.Mp3\"")), (".flac".into(), ".mp3".into()));
        assert_eq!((of("text/html", ""), of("", "attachment; filename=\"a./../x\"")), (String::new(), String::new()));
    }

    #[test]
    fn what_the_program_says() {
        let of = |s: &str| complaint(s, "exit 1").pack();
        assert!(of("ERROR: [youtube] x: Sign in to confirm you're not a bot").contains(super::super::REFUSED));
        assert!(of("WARNING: x\nERROR: [youtube] x: Video unavailable").contains(GONE));
        assert_eq!((of("ERROR: something new"), of("")), ("something new".into(), "exit 1".into()));
    }
}
