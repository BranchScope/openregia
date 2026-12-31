//! Music from outside: somebody looks for songs in the sources that the administrator turned on, chooses them, and here they are taken one
//! at a time and put in the library. YouTube often refuses the servers people rent: then a computer at home, with an OpenRegia of its own,
//! can take the songs and send them here.

mod places;
mod songs;

pub use places::{FILE_MAX, HELPING, JAMENDO, SUBSONIC, YOUTUBE, link};
pub use songs::{List, Song};

use crate::media::free_name;
use crate::{App, Error, Noted, Result, clip, like, one_line, other, safe_name, said, token};
use data::{Fetch, Media, MusicSource, Playlist, Station, Time};
use places::PATIENCE;
use reqwest::{Method, StatusCode};
use serde::{Deserialize, Serialize};
use serde_json::Value;
use std::collections::HashMap;
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex, Weak};
use std::time::Duration;
use tokio::io::{AsyncRead, AsyncReadExt};
use tokio::sync::watch;
use tokio::time::{sleep, timeout};
use tokio_util::sync::CancellationToken;

/// How long whoever helps waits for something to do, before asking again.
const WORK_WAIT: u64 = 25;
/// To choose from, when the first one is not right.
const OTHERS: usize = 5;
/// Something may have been left behind.
const LOOK_AGAIN: Duration = Duration::from_secs(300);

// What can go wrong outside, in the words of people.
const REFUSED: &str = "youtube_does_not_serve_this_address"; // it takes this computer for a program that collects everything
const SLOW: &str = "it_asks_to_slow_down";
const GONE: &str = "this_song_cannot_be_taken_from_there";
const LARGE: &str = "this_file_is_too_large";
const LINK: &str = "this_is_not_a_link_to_songs";
/// The same, as they travel between two servers.
const REASONS: [(&str, &str); 3] = [("refused", REFUSED), ("gone", GONE), ("large", LARGE)];

fn fail(id: &str) -> Error {
    Error::Said(base::err(id, &[]))
}

/// Whoever is outside changed the way it answers.
fn changed() -> Error {
    fail("the_other_side_answers_in_a_new_way")
}

fn is(e: &Error, id: &str) -> bool {
    matches!(e, Error::Said(m) if m.id == id)
}

/// Says in the language of people what went wrong outside.
fn explain(e: Error) -> Error {
    match e {
        Error::Said(_) => e,
        e => said!("the_other_side_said", "error" = e.pack()),
    }
}

pub(crate) struct Finder {
    program: places::Program,
    youtube: places::YouTube,
    /// There is something new to do.
    bell: watch::Sender<u64>,
    seen: Mutex<HashMap<i64, Time>>,
    /// The songs that this computer is taking.
    doing: Mutex<HashMap<i64, CancellationToken>>,
}

impl Default for Finder {
    fn default() -> Finder {
        Finder { program: Default::default(), youtube: Default::default(), bell: watch::Sender::new(0), seen: Default::default(), doing: Default::default() }
    }
}

/// What a source has for a song that is wanted.
#[derive(Default, Serialize)]
pub struct Match {
    /// The best one first.
    pub found: Vec<Song>,
    pub sure: bool,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub error: String,
}

/// A song that somebody else has to take.
#[derive(Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct Errand {
    pub id: i64,
    pub r#ref: String,
}

impl App {
    /// When another computer last asked for something to take from a source.
    pub fn last_help(&self, source: i64) -> Option<Time> {
        self.finder.seen.lock().unwrap().get(&source).copied()
    }

    /// Wakes up whoever takes the songs: there is work, or the sources have changed.
    pub fn ring_finder(&self) {
        self.finder.bell.send_modify(|n| *n += 1);
    }

    /// Whether a source answers. For YouTube Music it also gets the program that takes the songs.
    pub async fn try_source(&self, m: &MusicSource) -> Result<()> {
        if m.kind == HELPING { self.ask_work(m, 0).await.map(drop) } else { self.greet(m).await }.map_err(explain)
    }

    /// The places where a station can look for music.
    pub async fn music_sources(&self) -> Result<Vec<MusicSource>> {
        Ok(self.db.all("WHERE is_enabled AND kind <> $1 ORDER BY id", &[&HELPING]).await?)
    }

    pub async fn music_source(&self, id: i64) -> Result<MusicSource> {
        self.db.one("WHERE is_enabled AND kind <> $1 AND id = $2", &[&HELPING, &id]).await?.ok_or(Error::Missing)
    }

    /// Looks for songs. It gives some, and the word that asks for those that follow.
    pub async fn search_music(&self, m: &MusicSource, query: &str, page: &str) -> Result<(Vec<Song>, String)> {
        self.search_in(m, query, page).await.map_err(explain)
    }

    pub async fn match_music(&self, m: &MusicSource, want: &Song) -> Match {
        let who = want.artists.first().map(|a| format!(" {a}")).unwrap_or_default();
        let look = async {
            let mut l = self.search_in(m, &format!("{}{who}", want.title), "").await?.0;
            // Many servers want every word they are asked for, and "Remastered 2011" is not on every copy.
            let short = songs::plain(&want.title);
            if short != want.title && songs::best(want, &l).is_none_or(|b| b.1 < songs::ENOUGH) {
                for x in self.search_in(m, &format!("{short}{who}"), "").await?.0 {
                    if !l.iter().any(|y| y.id == x.id) {
                        l.push(x);
                    }
                }
            }
            Ok::<_, Error>(l)
        };
        match look.await {
            Err(e) => Match { error: explain(e).pack(), ..Default::default() },
            Ok(mut l) => {
                let best = songs::best(want, &l);
                if let Some((i, _)) = best {
                    l.swap(0, i);
                }
                l.truncate(OTHERS);
                Match { found: l, sure: best.is_some_and(|b| b.1 >= songs::ENOUGH), error: String::new() }
            }
        }
    }

    /// Which of these songs the library already has: the track, or 0.
    pub async fn owned(&self, storage: i64, list: &[Song]) -> Result<Vec<i64>> {
        let mut out = vec![];
        for s in list {
            let first = songs::plain(&s.title);
            let mut id = 0;
            if !first.is_empty() {
                let sql = "SELECT id, title, artist, artists, length::float8 FROM media WHERE storage_id = $1 AND title ILIKE $2 LIMIT 50";
                let rows = self.db.rows(sql, &[&storage, &format!("{}%", like(first))]).await?;
                let same = |r: &data::Row| {
                    let mut artists: Vec<String> = serde_json::from_value(r.get::<_, Option<Value>>(3).unwrap_or_default()).unwrap_or_default();
                    artists.push(r.get(2));
                    songs::alike(s, &Song { title: r.get(1), artists, seconds: r.get(4), ..Default::default() }) > 0.85
                };
                id = rows.iter().find(|r| same(r)).map_or(0, |r| r.get(0));
            }
            out.push(id);
        }
        Ok(out)
    }

    /// Puts some songs in line.
    pub async fn take_songs(&self, l: Vec<Fetch>) -> Result<()> {
        let tx = self.db.begin().await?;
        for mut f in l {
            (f.status, f.created_at) = ("waiting".into(), Time::now());
            tx.insert(&mut f).await?;
        }
        tx.commit().await?;
        self.ring_finder();
        Ok(())
    }

    /// Puts back in line what went wrong.
    pub async fn take_again(&self, station: i64) -> Result<()> {
        self.db.run("UPDATE fetches SET status = 'waiting', error = '' WHERE station_id = $1 AND status = 'error'", &[&station]).await?;
        self.ring_finder();
        Ok(())
    }

    /// The first song in line, of the sources that this computer takes or of those that another one does.
    async fn next_fetch(&self, away: bool, only: i64) -> Result<Option<Fetch>> {
        let sql =
            "WHERE status = 'waiting' AND source_id IN (SELECT id FROM music_sources WHERE is_enabled AND away = $1 AND ($2::bigint = 0 OR id = $2)) ORDER BY id LIMIT 1";
        let Some(f) = self.db.one::<Fetch>(sql, &[&away, &only]).await? else { return Ok(None) };
        let mine = self.db.run("UPDATE fetches SET status = 'taking', taken_at = now() WHERE id = $1 AND status = 'waiting'", &[&f.id]).await?;
        Ok((mine > 0).then_some(f)) // or somebody took it back in the meantime
    }

    /// Closes a song that the library has already: a second copy would be of no use, but the playlist gets it.
    async fn has_already(&self, f: &Fetch) -> Result<bool> {
        let Some(st) = self.db.get::<Station>(f.station_id).await? else { return Ok(false) };
        // The same song of the same place, or else one that is like it.
        let sql = "SELECT coalesce((SELECT m.id FROM fetches f JOIN media m ON m.id = f.media_id \
            WHERE f.source_id = $1 AND f.ref = $2 AND f.status = 'ready' AND m.storage_id = $3 ORDER BY f.id DESC LIMIT 1), 0)::bigint";
        let mut id = self.db.value::<i64>(sql, &[&f.source_id, &f.r#ref, &st.media_storage_id]).await?;
        if id == 0 {
            let s = Song { title: f.title.clone(), artists: f.artists.clone(), seconds: f.seconds, ..Default::default() };
            id = self.owned(st.media_storage_id, &[s]).await?[0];
        }
        if id == 0 {
            return Ok(false);
        }
        self.into_playlist(f, id).await?;
        self.db.run("UPDATE fetches SET status = 'ready', error = '', media_id = $2 WHERE id = $1", &[&f.id, &id]).await?;
        self.tell_find(f.station_id);
        Ok(true)
    }

    fn tell_find(&self, station: i64) {
        self.bus.tell(station, "find", &(), false);
    }

    async fn into_playlist(&self, f: &Fetch, media: i64) -> Result<()> {
        let Some(p) = f.playlist_id else { return Ok(()) };
        if let Some(p) = self.db.one::<Playlist>("WHERE station_id = $1 AND source = 'songs' AND id = $2", &[&f.station_id, &p]).await? {
            self.add_to_playlist(p.id, &[media], false).await?;
            self.engine(f.station_id).mark_dirty().await;
        }
        Ok(())
    }

    /// Takes songs off the list: one, all, or only those that are over. The one that is arriving stops too.
    pub async fn drop_fetches(&self, station: i64, only: i64, over: bool) -> Result<()> {
        let sql = "DELETE FROM fetches WHERE station_id = $1 AND ($2::bigint = 0 OR id = $2) AND (NOT $3 OR status IN ('ready', 'error')) RETURNING id";
        let gone = self.db.list::<i64>(sql, &[&station, &only, &over]).await?;
        let doing = self.finder.doing.lock().unwrap();
        gone.iter().filter_map(|id| doing.get(id)).for_each(|t| t.cancel());
        drop(doing);
        self.tell_find(station);
        Ok(())
    }

    async fn take(&self, f: Fetch) -> Result<()> {
        let stop = CancellationToken::new();
        self.finder.doing.lock().unwrap().insert(f.id, stop.clone());
        let work = async {
            if self.has_already(&f).await? {
                return Ok(());
            }
            let Ok(m) = self.music_source(f.source_id).await else { return self.fetched(&f, Err(fail("this_source_is_off"))).await };
            let dir = Folder::new(self)?;
            let got = timeout(PATIENCE, self.fetch_from(&m, &f.r#ref, &dir.0)).await.unwrap_or_else(|e| Err(other(e)));
            self.fetched(&f, got).await?;
            if m.kind == YOUTUBE {
                calmly().await;
            }
            Ok(())
        };
        let done = tokio::select! {
            r = work => r,
            _ = stop.cancelled() => Ok(()),
        };
        self.finder.doing.lock().unwrap().remove(&f.id);
        done
    }

    /// Closes a song: it goes in the library, or the reason why it cannot is written down.
    async fn fetched(&self, f: &Fetch, got: Result<PathBuf>) -> Result<()> {
        if self.db.count::<Fetch>("WHERE id = $1", &[&f.id]).await? == 0 {
            return Ok(()); // somebody changed their mind while it was arriving
        }
        let kept = match got {
            Ok(p) => self.keep_fetch(f, p).await,
            Err(e) => Err(explain(e)),
        };
        match kept {
            Ok(m) => drop(self.db.run("UPDATE fetches SET status = 'ready', error = '', media_id = $2 WHERE id = $1", &[&f.id, &m.id]).await?),
            Err(e) => {
                tracing::warn!(id = f.id, err = %e, "a song was not taken");
                self.db.run("UPDATE fetches SET status = 'error', error = $2 WHERE id = $1", &[&f.id, &e.pack()]).await?;
                if is(&e, REFUSED) {
                    // The others would hear the same answer.
                    self.db.run("UPDATE fetches SET status = 'error', error = $2 WHERE source_id = $1 AND status = 'waiting'", &[&f.source_id, &e.pack()]).await?;
                }
            }
        }
        self.tell_find(f.station_id);
        Ok(())
    }

    /// Puts the file of a song in the library, with its name, its cover and its playlist.
    async fn keep_fetch(&self, f: &Fetch, mut file: PathBuf) -> Result<Media> {
        let st = self.db.get::<Station>(f.station_id).await?.ok_or(Error::Missing)?;
        let end = |p: &Path| p.extension().map(|e| e.to_string_lossy().to_lowercase()).unwrap_or_default();
        if end(&file) == "webm" {
            // The same sound, in the file that players and the library like more.
            let to = file.with_extension("opus");
            if files::rewrap(&file, &to).await.is_ok() {
                file = to;
            }
        }
        let info = files::probe(&file).await.map_err(|_| said!("the_file_isnt_valid_audio_or_its_damaged"))?;
        if f.mp3 && end(&file) != "mp3" {
            let to = file.with_file_name("loud.mp3");
            files::convert(&file, &to, "mp3", 320).await?;
            file = to;
        }
        if f.mp3 || info.tags.get("title").is_none_or(|t| t.is_empty()) {
            let tags = [("title", f.title.clone()), ("artist", f.artists.join(", ")), ("artists", f.artists.join("; ")), ("album", f.album.clone())];
            let to = file.with_file_name(format!("named.{}", end(&file)));
            if files::write_tags(&file, &to, &tags.map(|(k, v)| (k.into(), v)), None).await.is_ok() {
                file = to;
            }
        }
        let d = self.driver(st.media_storage_id).await?;
        let name = f.artists.first().map(|a| format!("{a} - {}", f.title)).unwrap_or(f.title.clone());
        let to = free_name(&d, &store::clean(&format!("{}/{}.{}", f.folder, safe_name(clip(&name, 150)), end(&file)))).await;
        let mut m = self.store_upload(st.media_storage_id, &to, &file).await?;
        if m.art_at == 0 && !f.cover.is_empty() {
            self.cover_from(&mut m, &f.cover).await;
        }
        self.into_playlist(f, m.id).await?;
        Ok(m)
    }

    /// Takes the cover of a track from an address. Without it, the track is fine all the same.
    async fn cover_from(&self, m: &mut Media, address: &str) {
        let get = async {
            let r = self.far(Method::GET, address).await?.timeout(Duration::from_secs(30)).send().await?.error_for_status()?;
            self.save_image(&crate::outside::body(r, 20 << 20).await?, &self.media_art(&m.unique_id), 1200).await
        };
        if get.await.is_err() {
            return;
        }
        m.art_at = Time::now().unix();
        self.db.update(m, &["art_at"]).await.noted("the cover of a song");
        if let Err(e) = self.save_tags(m, true).await {
            tracing::debug!(track = m.id, err = %e, "the cover stays out of the file");
        }
    }

    // ------------------------------------------------------------ a computer that helps

    /// The source that a code belongs to.
    pub async fn helped(&self, code: &str) -> Result<Option<MusicSource>> {
        let l: Vec<MusicSource> = self.db.all("WHERE is_enabled AND away AND kind = $1", &[&YOUTUBE]).await?;
        let same = |m: &MusicSource| aws_lc_rs::constant_time::verify_slices_are_equal(m.password.as_bytes(), code.as_bytes()).is_ok();
        Ok(l.into_iter().find(|m| !code.is_empty() && same(m)))
    }

    /// Gives whoever helps the next song, or nothing after a while without any.
    pub async fn work_for(&self, m: &MusicSource, wait: Duration) -> Result<Option<Errand>> {
        let look = async {
            loop {
                self.finder.seen.lock().unwrap().insert(m.id, Time::now());
                let mut bell = self.finder.bell.subscribe();
                while let Some(f) = self.next_fetch(true, m.id).await? {
                    if !self.has_already(&f).await? {
                        return Ok(Some(Errand { id: f.id, r#ref: f.r#ref }));
                    }
                }
                let _ = bell.changed().await;
            }
        };
        if wait.is_zero() {
            self.finder.seen.lock().unwrap().insert(m.id, Time::now());
            return Ok(None);
        }
        timeout(wait, look).await.unwrap_or(Ok(None))
    }

    /// Receives a song from whoever helps, or why there is none.
    pub async fn work_done(&self, m: &MusicSource, id: i64, reason: &str, ext: &str, body: impl AsyncRead + Send) -> Result<()> {
        let f = self.db.one::<Fetch>("WHERE source_id = $1 AND status = 'taking' AND id = $2", &[&m.id, &id]).await?.ok_or(Error::Missing)?;
        if !reason.is_empty() {
            let known = REASONS.iter().find(|r| r.0 == reason).map(|r| fail(r.1));
            return self.fetched(&f, Err(known.unwrap_or_else(|| Error::Other(clip(&one_line(reason), 200).into())))).await;
        }
        // Only the end of the name: it could say to go elsewhere.
        let name = format!("x{ext}");
        let ext = crate::ext(&name).to_lowercase();
        if !files::is_audio(&format!("x{ext}")) {
            return Err(said!("the_file_isnt_valid_audio_or_its_damaged"));
        }
        let dir = Folder::new(self)?;
        let to = dir.0.join(format!("song{ext}"));
        let mut file = tokio::fs::File::create(&to).await?;
        let n = tokio::io::copy(&mut std::pin::pin!(body).take(FILE_MAX + 1), &mut file).await?;
        tokio::io::AsyncWriteExt::flush(&mut file).await?;
        self.fetched(&f, if n > FILE_MAX { Err(fail(LARGE)) } else { Ok(to) }).await
    }

    /// Asks another OpenRegia for a song to take. None: there is none now.
    async fn ask_work(&self, m: &MusicSource, wait: u64) -> Result<Option<Errand>> {
        let r = self.work_call(m, Method::GET, &format!("?wait={wait}"), vec![]).await?;
        let r = timeout(Duration::from_secs(wait + 20), r.send()).await.map_err(|_| Error::Network(crate::Network::Late))??;
        let r = good(r)?;
        if r.status() == StatusCode::NO_CONTENT {
            return Ok(None);
        }
        Ok(Some(serde_json::from_slice(&crate::outside::body(r, 64 << 10).await?)?))
    }

    async fn work_call(&self, m: &MusicSource, method: Method, rest: &str, body: Vec<u8>) -> Result<reqwest::RequestBuilder> {
        let to = format!("{}/api/find/work{rest}", m.address.trim_end_matches('/'));
        Ok(self.far(method, &to).await?.header("X-Code", &m.password).timeout(PATIENCE).body(body))
    }

    async fn help(&self, m: &MusicSource, w: &Errand) -> Result<()> {
        let dir = Folder::new(self)?;
        let got = async {
            let p = timeout(PATIENCE, self.finder.program.fetch(self, &w.r#ref, &dir.0)).await.map_err(other)??;
            let end = p.extension().map(|e| format!(".{}", e.to_string_lossy())).unwrap_or_default();
            Ok::<_, Error>((end, tokio::fs::read(&p).await?))
        };
        let (q, body) = match got.await {
            Ok((end, b)) => (("ext", end), b),
            Err(e) => {
                let known = REASONS.iter().find(|r| is(&e, r.1)).map(|r| r.0.to_string());
                (("error", known.unwrap_or_else(|| e.to_string())), vec![])
            }
        };
        let q: String = url::form_urlencoded::Serializer::new(String::new()).append_pair(q.0, &q.1).finish();
        // The network may be having a bad moment.
        for _ in 0..3 {
            let send = async { good(self.work_call(m, Method::POST, &format!("/{}?{q}", w.id), body.clone()).await?.send().await?) };
            match send.await {
                Ok(_) => return Ok(()),
                Err(e) => tracing::warn!(err = %e, "a song was not sent"),
            }
            sleep(Duration::from_secs(5)).await;
        }
        Ok(())
    }
}

fn good(r: reqwest::Response) -> Result<reqwest::Response> {
    match r.status() {
        s if s.is_success() => Ok(r),
        StatusCode::UNAUTHORIZED => Err(fail("that_server_does_not_know_this_code")),
        s => Err(Error::Other(s.to_string())),
    }
}

/// One song after the other, without haste.
async fn calmly() {
    sleep(Duration::from_millis(rand::random_range(4000..8000))).await;
}

struct Folder(PathBuf);

impl Folder {
    fn new(a: &App) -> Result<Folder> {
        let p = a.tmp(&format!("find-{}", token(8)));
        std::fs::create_dir_all(&p)?;
        Ok(Folder(p))
    }
}

impl Drop for Folder {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(&self.0);
    }
}

/// Takes the songs in line, as long as the program runs.
pub(crate) async fn run(me: Weak<App>) {
    if let Some(a) = me.upgrade() {
        a.db.run("UPDATE fetches SET status = 'waiting' WHERE status = 'taking'", &[]).await.noted("the songs in line"); // it stopped halfway
        let help = me.clone();
        tokio::spawn(async move { while step(&help, |a| async move { a.help_others().await }).await {} });
    }
    while step(&me, |a| async move {
        let mut bell = a.finder.bell.subscribe();
        if !a.passive()
            && let Some(f) = a.next_fetch(false, 0).await?
        {
            return a.take(f).await;
        }
        if timeout(LOOK_AGAIN, bell.changed()).await.is_err() && !a.passive() {
            let since = Time::now().plus(-2.0 * PATIENCE.as_secs_f64());
            a.db.run("UPDATE fetches SET status = 'waiting' WHERE status = 'taking' AND taken_at < $1", &[&since]).await?;
        }
        Ok(())
    })
    .await
    {}
}

async fn step<F: Future<Output = Result<()>> + Send + 'static>(me: &Weak<App>, f: impl FnOnce(Arc<App>) -> F) -> bool {
    let Some(a) = me.upgrade() else { return false };
    let done = tokio::spawn(f(a)).await.map_err(other).and_then(|r| r); // whatever breaks, the next one is tried
    if let Err(e) = done {
        tracing::error!(err = %e, "music from outside");
        sleep(Duration::from_secs(30)).await;
    }
    true
}

impl App {
    /// Takes a song for another OpenRegia, when this computer was asked to.
    async fn help_others(&self) -> Result<()> {
        let mut bell = self.finder.bell.subscribe();
        let m = match self.passive() {
            true => None,
            false => self.db.one::<MusicSource>("WHERE is_enabled AND kind = $1 ORDER BY id LIMIT 1", &[&HELPING]).await?,
        };
        let Some(m) = m else {
            let _ = timeout(LOOK_AGAIN, bell.changed()).await;
            return Ok(());
        };
        match self.ask_work(&m, WORK_WAIT).await {
            Err(_) => sleep(Duration::from_secs(60)).await,
            Ok(Some(w)) if w.id != 0 => {
                self.help(&m, &w).await?;
                calmly().await;
            }
            Ok(_) => {}
        }
        Ok(())
    }
}
