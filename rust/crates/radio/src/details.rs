//! The details that files do not have: year, genre, cover, codes. They come from MusicBrainz and its Cover Art Archive, for a track known by
//! its code or its name. AcoustID recognizes it by its sound, for who has a key. All that is found waits for somebody to agree.

use crate::doubles::{ALWAYS, HUNTABLE, ONCE, VERSIONS, words_of};
use crate::encyclopedia::{Credit, Found, Genre, Recording, Release, code_of, piece, quoted, same, why_not, writers};
use crate::{App, Error, Noted, Result, clip, credit, env, lower, one_line, refuse, song_id};
use data::{Media, MediaDetail, StorageLocation, Time};
use serde::{Deserialize, Serialize};
use std::cmp::Ordering;
use std::collections::{BTreeMap, BTreeSet, HashMap};
use std::path::{Path, PathBuf};
use std::sync::LazyLock;
use std::time::{Duration, Instant};
use store::Fail;

static COVER_ART: LazyLock<String> = LazyLock::new(|| env("COVER_ART_URL", "https://coverartarchive.org").trim_end_matches('/').into());
static ACOUSTID: LazyLock<String> = LazyLock::new(|| env("ACOUSTID_URL", "https://api.acoustid.org/v2").trim_end_matches('/').into());

/// Seconds: under this it is a jingle.
const LONG: f64 = 30.0;
/// Seconds between two lengths of the same recording.
const FAR: f64 = 12.0;

const LACKING: &str = "length >= 30 AND (year = '' OR genre = '' OR isrc = '' OR art_at = 0 AND NOT has_video)";
const UNKNOWN: &str = "NOT EXISTS (SELECT 1 FROM media_details d WHERE d.media_id = media.id)";
const LATER: &str = "the key of AcoustID";

/// How a search is going.
#[derive(Clone, Debug, Default, Serialize)]
pub struct Details {
    pub mode: String,
    pub done: i64,
    pub total: i64,
    /// Seconds. 0: nobody knows yet.
    pub left: f64,
    /// Tracks that lack something and nobody looked for.
    pub new: i64,
    /// Whether there is one of AcoustID.
    pub key: bool,
    pub error: String,
}

#[derive(Debug, Default)]
pub(crate) struct Seek {
    since: Option<Instant>,
    done: i64,
    error: String,
}

/// A track with what is proposed for it.
#[derive(Clone, Debug, Default, Serialize)]
pub struct Detailed {
    #[serde(flatten)]
    pub media: Media,
    pub details: MediaDetail,
}

/// A yes to a proposal. Without fields it is to all of it.
#[derive(Clone, Debug, Default, Deserialize)]
#[serde(default)]
pub struct Agreed {
    pub id: i64,
    pub fields: Vec<String>,
}

impl App {
    /// The cover that was found for a track.
    pub fn proposed_art(&self, unique: &str) -> PathBuf {
        self.path("art/proposed").join(format!("{unique}.jpg"))
    }

    pub async fn details_of(&self, storage: i64) -> Result<Details> {
        let l = self.db.get::<StorageLocation>(storage).await?.unwrap_or_default();
        let many = async |what: &str| self.db.value::<i64>(&format!("SELECT count(*) FROM media WHERE {what}"), &[&storage]).await;
        let mut s = Details { mode: l.details, key: !l.acoust_id.is_empty(), ..Default::default() };
        let going = self.seeking.look(storage, |k| (k.since.map_or(0.0, |t| t.elapsed().as_secs_f64()), k.done, k.error.clone()));
        s.new = many(&format!("{HUNTABLE} AND {LACKING} AND {UNKNOWN}")).await?;
        if s.mode.is_empty() {
            // Only the ones somebody chose.
            s.total = many("storage_id = $1 AND EXISTS (SELECT 1 FROM media_details d WHERE d.media_id = media.id AND d.state = 'waiting')").await?;
            s.done = going.as_ref().map_or(0, |k| k.1);
            s.total += s.done;
        } else {
            s.total = many(&format!("{HUNTABLE} AND (({LACKING}) OR NOT {UNKNOWN})")).await?;
            s.done = many(&format!("{HUNTABLE} AND EXISTS (SELECT 1 FROM media_details d WHERE d.media_id = media.id AND d.state <> 'waiting')")).await?;
        }
        if let Some((for_, done, error)) = going {
            s.error = error;
            if done > 0 {
                s.left = for_ / done as f64 * (s.total - s.done) as f64;
            }
        }
        Ok(s)
    }

    /// Turns the search on or off. It returns at once.
    pub async fn set_details(&self, storage: i64, mode: &str) -> Result<()> {
        self.db.run("UPDATE storage_locations SET details = $2 WHERE id = $1", &[&storage, &mode]).await?;
        let (me, on) = (self.arc(), !mode.is_empty());
        // Apart: it is not something to put back.
        let work = tokio::spawn(async move {
            if on {
                return me.seek_details(storage).await;
            }
            let sql = "DELETE FROM media_details WHERE state = 'waiting' AND media_id IN (SELECT id FROM media WHERE storage_id = $1)";
            me.db.run(sql, &[&storage]).await.noted("the tracks whose details were waited for");
        });
        if !on {
            let _ = work.await;
        }
        Ok(())
    }

    /// Keeps the key, or forgets it. What was not found without it is looked for again.
    pub async fn set_acoustid(&self, storage: i64, key: &str) -> Result<()> {
        // An empty fingerprint: they complain about the key first.
        if !key.is_empty()
            && let Err(e) = self.ask_acoustid(&[("client", key), ("duration", "100"), ("fingerprint", "AQAA")]).await
            && code_of(&e) != 400
        {
            return Err(e);
        }
        let Some(mut l) = self.db.get::<StorageLocation>(storage).await? else { return Err(Error::Missing) };
        l.acoust_id = key.into();
        self.db.update(&mut l, &["acoust_id"]).await?;
        if !key.is_empty() {
            let me = self.arc();
            tokio::spawn(async move {
                let sql = "DELETE FROM media_details WHERE state = 'none' AND media_id IN (SELECT id FROM media WHERE storage_id = $1)";
                me.db.run(sql, &[&storage]).await.noted(LATER);
                me.seek_details(storage).await;
            });
        }
        Ok(())
    }

    /// Looks for the details of some tracks, also of those that were looked for already.
    pub async fn ask_details(&self, storage: i64, ids: &[i64]) -> Result<u64> {
        let (me, ids) = (self.arc(), ids.to_vec());
        let asked = tokio::spawn(async move {
            let sql = "INSERT INTO media_details (media_id, state, how, sure, heard, recording, fields, cover, looked_at)
                SELECT id, 'waiting', '', false, '', '', '{}', false, now() FROM media WHERE storage_id = $1 AND id = ANY($2)
                ON CONFLICT (media_id) DO UPDATE SET state = 'waiting' WHERE media_details.state <> 'open'";
            let n = me.db.run(sql, &[&storage, &ids]).await?;
            if n > 0 {
                tokio::spawn(async move { me.seek_details(storage).await });
            }
            Result::Ok(n)
        });
        asked.await.map_err(crate::other)?
    }

    pub(crate) async fn resume_details(&self) -> Result<()> {
        let sql = "SELECT id FROM storage_locations WHERE details <> '' UNION SELECT DISTINCT m.storage_id FROM media_details d JOIN media m ON m.id = d.media_id WHERE d.state = 'waiting' ORDER BY 1";
        for id in self.db.list::<i64>(sql, &[]).await? {
            let me = self.arc();
            tokio::spawn(async move { me.seek_details(id).await }); // it mostly waits: one library does not hold up the others
        }
        Ok(())
    }

    async fn tell_media(&self, storage: i64) {
        for s in self.storage_stations(storage).await {
            self.bus.tell(s, "media", &(), false);
        }
    }

    async fn seek_details(&self, storage: i64) {
        let Some(turn) = self.seeking.begin(storage) else { return };
        turn.set(|k| k.since = Some(Instant::now()));
        match self.seek(storage, &turn).await {
            Ok(why) if why.is_empty() => drop(turn),
            r => {
                let why = r.unwrap_or_else(why_not);
                turn.set(|k| k.error = why);
                turn.stay(); // it goes on by itself later
            }
        }
        self.tell_media(storage).await;
    }

    /// Answers with what kept it from going on, if anything.
    async fn seek(&self, storage: i64, turn: &crate::going::Turn<'_, Seek>) -> Result<String> {
        let (mut wrong, mut told) = (0u64, Instant::now());
        // What cannot be asked now does not keep the others waiting.
        let (mut later, mut why) = (vec![0i64], String::new());
        let asked =
            "WHERE storage_id = $1 AND id <> ALL($2) AND EXISTS (SELECT 1 FROM media_details d WHERE d.media_id = media.id AND d.state = 'waiting') ORDER BY id LIMIT 1";
        let missing = format!("WHERE {HUNTABLE} AND {LACKING} AND id <> ALL($2) AND {UNKNOWN} ORDER BY id LIMIT 1");
        loop {
            let mode: String = self.db.value("SELECT details FROM storage_locations WHERE id = $1", &[&storage]).await?;
            let mut next = self.db.all::<Media>(asked, &[&storage, &later]).await?.pop();
            if next.is_none() && !mode.is_empty() {
                next = self.db.all::<Media>(&missing, &[&storage, &later]).await?.pop();
            }
            let Some(m) = next else {
                if why.is_empty() && mode == ONCE {
                    self.db.run("UPDATE storage_locations SET details = '' WHERE id = $1 AND details = $2", &[&storage, &ONCE]).await?;
                }
                return Ok(why);
            };
            let Err(e) = self.find_details(&m).await else {
                wrong = 0;
                turn.set(|k| k.done += 1);
                if told.elapsed() > Duration::from_secs(10) {
                    self.tell_media(storage).await;
                    told = Instant::now();
                }
                continue;
            };
            tracing::warn!(file = m.path, err = %e, "missing details");
            let (code, key) = (code_of(&e), matches!(&e, Error::Said(x) if x.id == "acoustid_refuses_the_key"));
            wrong += 1;
            if wrong >= 5 || key {
                return Err(e);
            }
            if code == 0 || code == 503 && wrong > 1 {
                later.push(m.id);
                why = why_not(e);
            }
            tokio::time::sleep(Duration::from_secs(wrong * wrong * 2)).await; // they are busy
        }
    }

    /// Looks for one track, and writes down what there is to propose.
    pub async fn find_details(&self, m: &Media) -> Result<MediaDetail> {
        let (mut d, cover) = match self.recognize(m).await {
            Err(e) if matches!(code_of(&e), 400 | 404) => Default::default(), // nobody knows it, or its name cannot be asked for
            r => r?,
        };
        (d.media_id, d.looked_at) = (m.id, Time::now());
        if !cover.is_empty() {
            match self.fetch_cover(&cover, &self.proposed_art(&m.unique_id)).await {
                Ok(there) => d.cover = there,
                Err(e) if d.fields.is_empty() => return Err(e),
                Err(e) => tracing::warn!(file = m.path, err = %e, "no cover"), // the archive of the covers is another service: the rest is not lost
            }
        }
        d.state = if d.fields.is_empty() && !d.cover { "none" } else { "open" }.into();
        self.db.put(&mut d).await?;
        Ok(d)
    }
}

// ---------------------------------------------------------------- which recording it is

fn artist_of(l: &[Credit]) -> String {
    let mut s = String::new();
    for (i, x) in l.iter().enumerate() {
        s += &x.name;
        if i + 1 < l.len() {
            s += if x.join.is_empty() { ", " } else { &x.join };
        }
    }
    s
}

fn by(c: &Recording, m: &Media) -> bool {
    let all = artist_of(&c.artists);
    std::iter::once(&m.artist).chain(&m.artists).any(|x| !x.is_empty() && (same(x, &all) || c.artists.iter().any(|y| same(x, &y.name))))
}

/// Compares dates of which only a part may be known.
fn before(a: &str, b: &str) -> bool {
    !a.is_empty() && (b.is_empty() || a < b)
}

fn year(date: &str) -> i64 {
    clip(date, 4).parse().unwrap_or(0)
}

impl Release {
    /// How good a release is to say where a track comes from: the record it was made for, not a collection.
    fn worth(&self, album: &str) -> i64 {
        let kind = match &*self.group.kind {
            "Album" => 3,
            "EP" | "Single" => 2,
            _ => 0,
        };
        let mut n = kind - 3 * self.group.others.len() as i64;
        if self.of_many() && self.group.others.is_empty() {
            n -= 3;
        }
        if self.status == "Official" {
            n += 4;
        }
        if !album.is_empty() && same(&self.title, album) {
            n += 10;
        }
        n
    }

    /// Whether a release says when a track came out and where: a collection of old songs does not.
    fn proper(&self, m: &Media) -> bool {
        let live = version_of(m).contains("live");
        let odd = self.group.others.iter().any(|x| x != "Live" || !live);
        self.worth(&m.album) >= 1 && (!m.album.is_empty() && same(&self.title, &m.album) || self.group.kind != "Other" && !self.of_many() && !odd)
    }

    /// Whether a record holds songs of different artists.
    fn of_many(&self) -> bool {
        self.artists.iter().any(|x| x.name == "Various Artists")
    }

    /// When a record came out for the first time.
    fn out(&self) -> &str {
        if before(&self.group.first, &self.date) { &self.group.first } else { &self.date }
    }
}

/// The record that a track was made for. One that came out years after the first is a collection, even when nobody wrote it.
fn best_release<'a>(l: &'a [Release], album: &str) -> Option<&'a Release> {
    let mut first = "";
    for r in l {
        if before(r.out(), first) {
            first = r.out();
        }
    }
    let since = year(first);
    let worth = |r: &Release| r.worth(album) - if since > 0 && year(r.out()) > since + 2 { 4 } else { 0 };
    let mut best: Option<&Release> = None;
    for r in l {
        if best.is_none_or(|b| worth(r) > worth(b) || worth(r) == worth(b) && before(r.out(), b.out())) {
            best = Some(r);
        }
    }
    best
}

/// Which version of a song its name talks about: the same thing said in other ways is the same, and some words make no other recording.
fn version(words: impl IntoIterator<Item = String>) -> BTreeSet<String> {
    let plain = |w: String| match &*w {
        "dal vivo" => "live".into(),
        "rmx" => "remix".into(),
        "acustico" | "acustica" | "unplugged" => "acoustic".into(),
        "strumentale" => "instrumental".into(),
        "remaster" | "remastered" | "remasterizzato" | "explicit" | "clean" => String::new(),
        _ => w,
    };
    words.into_iter().map(plain).filter(|w| !w.is_empty()).collect()
}

fn version_of(m: &Media) -> BTreeSet<String> {
    version(words_of(m))
}

#[derive(Debug, Default)]
struct Choice<'a> {
    best: Option<&'a Recording>,
    /// When it came out for the first time.
    first: &'a str,
    sure: bool,
}

/// Picks the recording that is this one. There are often dozens with the same name: concerts, collections, other versions.
fn choose<'a>(m: &Media, list: &'a [Recording], heard: &[&str]) -> Choice<'a> {
    let (words, mut top, mut out) = (version_of(m), f64::NEG_INFINITY, Choice::default());
    for c in list {
        let known = heard.contains(&&*c.id);
        // Their score is low for every song with a guest: it is not looked at.
        if !known && (!same(&c.title, &m.title) || !by(c, m)) {
            continue;
        }
        let apart = (c.length / 1000.0 - m.length).abs();
        if c.length > 0.0 && apart > FAR {
            continue;
        }
        let named = VERSIONS.find_iter(&format!("{} {}", c.title, c.about)).map(|w| lower(w.as_str())).collect::<Vec<_>>();
        let (mut mine, mut score) = (words == version(named), 0.0);
        let r = best_release(&c.releases, &m.album);
        if let Some(r) = r {
            score = r.worth(&m.album) as f64;
            mine &= words.contains("live") || !r.group.others.iter().any(|x| x == "Live");
        }
        if !mine {
            score -= 20.0;
        }
        if known {
            score += 15.0;
        }
        if c.length > 0.0 {
            score += 3.0 - apart / 3.0;
        }
        if mine && before(&c.first, out.first) {
            out.first = &c.first;
        }
        if score > top || score == top && out.best.is_some_and(|b| before(&c.first, &b.first)) {
            (top, out.best) = (score, Some(c));
            out.sure = mine && c.length > 0.0 && apart <= 5.0 && r.is_some_and(|r| r.proper(m));
        }
    }
    out
}

/// Takes the genre that most people gave to a track, or else to its record or its artist. One that the library already uses wins over one
/// that is only a little more popular: the playlists with rules look for it.
fn genre_of(used: &HashMap<String, String>, lists: &[Vec<&Genre>]) -> String {
    for l in lists {
        let mut l = l.clone();
        l.sort_by_key(|g| std::cmp::Reverse(g.count));
        let Some(first) = l.first().filter(|g| g.count >= 1) else { continue };
        if let Some(u) = l.iter().filter(|g| g.count * 3 >= first.count).find_map(|g| used.get(&lower(&g.name))) {
            return u.clone();
        }
        let word = |(i, w): (usize, &str)| match w {
            "and" | "of" | "the" | "'n'" if i > 0 => w.to_string(),
            "r&b" | "idm" | "edm" | "ebm" | "dj" | "uk" | "us" | "mpb" | "aor" => w.to_uppercase(),
            _ => w.chars().take(1).flat_map(char::to_uppercase).chain(w.chars().skip(1)).collect(),
        };
        return first.name.split_whitespace().enumerate().map(word).collect::<Vec<_>>().join(" ");
    }
    String::new()
}

/// A title without what stands between brackets, when there is something else.
fn open_title(s: &str) -> &str {
    s.find(['(', '[']).filter(|i| *i > 1).map_or(s, |i| s[..i].trim())
}

impl App {
    async fn recordings(&self, query: &str) -> Result<Vec<Recording>> {
        Ok(self.ask_musicbrainz::<Found>("/recording", &[("query", query), ("limit", "100")]).await?.recordings)
    }

    /// Finds out which track this is and what it lacks. The cover is for the release group and the release, in this order.
    async fn recognize(&self, m: &Media) -> Result<(MediaDetail, Vec<String>)> {
        let mut d = MediaDetail::default();
        let (mut best, mut first) = (None::<Recording>, String::new());
        if !m.isrc.is_empty() {
            let list = self.recordings(&format!("isrc:{}", quoted(&m.isrc.replace(['-', ' '], "")))).await?;
            let ids: Vec<&str> = list.iter().filter(|c| same(&c.title, &m.title) || by(c, m)).map(|c| &*c.id).collect();
            let c = choose(m, &list, &ids);
            if c.best.is_some() {
                (best, first, d.sure, d.how) = (c.best.cloned(), c.first.into(), c.sure, "code".into());
            }
        }
        if best.is_none() {
            let sounds = self.recognize_sound(m).await?;
            let mut who = Media { title: m.title.clone(), artist: m.artist.clone(), artists: m.artists.clone(), path: m.path.clone(), ..Default::default() };
            (who.album, who.length) = (m.album.clone(), m.length);
            if let Some(s) = sounds.first() {
                d.how = "sound".into();
                (who.title, who.artist) = (s.title.clone(), artist_of(&s.artists));
                who.artists = s.artists.first().map(|a| a.name.clone()).into_iter().collect();
            }
            let heard: Vec<&str> = sounds.iter().map(|s| &*s.id).collect();
            if who.title.is_empty() || who.artist.is_empty() {
                return Ok((d, vec![]));
            }
            let query = format!("recording:{} AND artist:{}", quoted(open_title(&who.title)), quoted(who.artists.first().unwrap_or(&who.artist)));
            // A famous song has hundreds of recordings, and only the first hundred come: first those as long as this one, on a proper record.
            let mut narrow = format!(" AND status:official AND dur:[{:.0} TO {:.0}]", (m.length - FAR).max(0.0) * 1000.0, (m.length + FAR) * 1000.0);
            if !version_of(&who).contains("live") {
                narrow += " AND primarytype:(album OR single OR ep)";
            }
            for q in [format!("{query}{narrow}"), query] {
                let list = self.recordings(&q).await?;
                let c = choose(&who, &list, &heard);
                if c.best.is_some() {
                    (best, first, d.sure) = (c.best.cloned(), c.first.into(), c.sure);
                    break;
                }
            }
            if best.is_none() {
                best = sounds.first().cloned();
            }
            if d.how.is_empty() {
                d.how = "name".into();
            } else if !m.artist.is_empty() && (!same(&who.title, &m.title) || !best.as_ref().is_some_and(|b| by(b, m))) {
                d.sure = false; // it sounds like something else
            }
        }
        let Some(best) = best else { return Ok((MediaDetail { how: String::new(), ..d }, vec![])) };
        let inc = "artist-credits releases release-groups isrcs genres work-rels work-level-rels artist-rels";
        let full: Recording = self.ask_musicbrainz(&format!("/recording/{}", piece(&best.id)), &[("inc", inc)]).await?;
        self.propose(m, full, first, d).await
    }

    /// Takes what a track lacks out of what is known of it.
    async fn propose(&self, m: &Media, full: Recording, mut first: String, mut d: MediaDetail) -> Result<(MediaDetail, Vec<String>)> {
        d.recording.clone_from(&full.id);
        d.heard = clip(&one_line(&format!("{} - {}", artist_of(&full.artists), full.title)), 300).into();
        let mut f = BTreeMap::new();
        let mut set = |k: &str, now: &str, v: &str| {
            let v = clip(&one_line(v), 250).to_string();
            if now.is_empty() && !v.is_empty() && !v.starts_with('[') {
                f.insert(k.to_string(), v);
            }
        };
        if m.artist.is_empty() && d.how != "name" {
            set("artist", "", &artist_of(&full.artists));
            if !same(&full.title, &m.title) {
                set("title", "", &full.title);
            }
        }
        let r = best_release(&full.releases, &m.album);
        let good = r.filter(|r| r.proper(m));
        if before(&full.first, &first) {
            first.clone_from(&full.first);
        }
        if first.len() >= 4 && good.is_some() {
            set("year", &m.year, clip(&first, 4));
        }
        if m.genre.is_empty() {
            let sql = "SELECT genre FROM media WHERE storage_id = $1 AND genre <> '' GROUP BY genre ORDER BY count(*)";
            let used = self.db.list::<String>(sql, &[&m.storage_id]).await?; // the most used spelling comes last
            let used = used.into_iter().map(|g| (lower(&g), g)).collect();
            let group = r.map(|r| r.group.genres.iter().collect()).unwrap_or_default();
            let artists = full.artists.iter().flat_map(|a| &a.artist.genres).collect();
            set("genre", "", &genre_of(&used, &[full.genres.iter().collect(), group, artists]));
        }
        set("composer", &m.composer, &writers(&full.relations).join(", "));
        set("isrc", &m.isrc, full.isrcs.first().map_or("", |s| s));
        let mut cover = vec![];
        match good {
            None => d.sure = false,
            // A record that came out nobody knows when: most often a collection.
            Some(r) if r.out().is_empty() && !same(&r.title, &m.album) => {}
            Some(r) => {
                set("album", &m.album, &r.title);
                if m.label.is_empty() {
                    let rel: Release = self.ask_musicbrainz(&format!("/release/{}", piece(&r.id)), &[("inc", "labels")]).await?;
                    set("label", "", rel.labels.first().and_then(|l| l.label.as_ref()).map_or("", |l| &l.name));
                }
                if m.art_at == 0 && !m.has_video {
                    cover = vec![format!("release-group/{}", piece(&r.group.id)), format!("release/{}", piece(&r.id))];
                }
            }
        }
        d.fields = f;
        Ok((d, cover))
    }

    /// Asks AcoustID, if the station has a key: the recordings that sound like this file, the most likely first.
    async fn recognize_sound(&self, m: &Media) -> Result<Vec<Recording>> {
        let key = self.db.get::<StorageLocation>(m.storage_id).await?.map(|l| l.acoust_id).unwrap_or_default();
        if key.is_empty() || m.length < LONG {
            return Ok(vec![]);
        }
        let print = self.print_for_acoustid(m).await?;
        if print.is_empty() {
            return Ok(vec![]);
        }
        let long = format!("{:.0}", m.length);
        let heard = self.ask_acoustid(&[("client", &key), ("duration", &long), ("fingerprint", &print), ("meta", "recordings sources")]).await?;
        let mut all: Vec<(f64, Recording)> = vec![];
        for r in heard.results.into_iter().filter(|r| r.score >= 0.85) {
            for x in r.recordings {
                if x.title.is_empty() || x.duration > 0.0 && (x.duration - m.length).abs() > FAR {
                    continue;
                }
                let c = Recording { id: x.id, title: x.title, length: x.duration * 1000.0, artists: x.artists, ..Default::default() };
                let agree = same(&c.title, &m.title) && by(&c, m); // what the file says and what it sounds like
                all.push((r.score + ((1 + x.sources) as f64).log10() + if agree { 100.0 } else { 0.0 }, c));
            }
        }
        all.sort_by(|x, y| y.0.partial_cmp(&x.0).unwrap_or(Ordering::Equal));
        let mut list: Vec<Recording> = vec![];
        for (_, c) in all {
            if list.first().is_none_or(|f| same(&c.title, &f.title)) {
                list.push(c);
            }
        }
        Ok(list)
    }

    async fn ask_acoustid(&self, form: &[(&str, &str)]) -> Result<Heard> {
        let form: Vec<(&str, &str)> = form.iter().copied().chain([("format", "json")]).collect();
        let r = self.patiently(|| self.http.near.post(format!("{}/lookup", *ACOUSTID)).form(&form)).await;
        match r {
            Err(Error::Said(m)) if m.args.iter().any(|a| a.1.contains("API key")) => refuse!("acoustid_refuses_the_key"),
            r => Ok(serde_json::from_slice(&r?)?),
        }
    }

    async fn print_for_acoustid(&self, m: &Media) -> Result<String> {
        let _one = self.jobs.measuring.lock().await; // at a time in the whole server, like everything that decodes
        let d = self.driver(m.storage_id).await?;
        let p = match d.local(&m.path).await {
            Ok(p) => p,
            Err(_) if matches!(d.stat(&m.path).await, Err(Fail::Missing)) => return Ok(String::new()),
            Err(e) => return Err(e.into()),
        };
        Ok(files::twin::recognizable(&p).await.inspect_err(|e| tracing::info!(file = m.path, why = %e, "no fingerprint")).unwrap_or_default())
    }

    /// Takes the first cover there is.
    async fn fetch_cover(&self, from: &[String], to: &Path) -> Result<bool> {
        for x in from {
            let ask = || self.http.far.get(format!("{}/{x}/front-500", *COVER_ART)).timeout(Duration::from_secs(30));
            let b = match self.patiently(ask).await {
                Err(e) if matches!(code_of(&e), 400 | 404) => continue,
                r => r?,
            };
            let _ = tokio::fs::remove_file(to).await;
            match self.save_image(&b, to, 1200).await {
                Ok(()) => return Ok(true),
                Err(e) => tracing::info!(release = x, err = %e, "cover not readable"),
            }
        }
        Ok(false)
    }
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Heard {
    results: Vec<Match>,
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Match {
    score: f64,
    recordings: Vec<Sounding>,
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Sounding {
    id: String,
    title: String,
    duration: f64,
    sources: i64,
    artists: Vec<Credit>,
}

// ---------------------------------------------------------------- what people say about it

impl App {
    /// Lists the proposals in a state, the sure ones first.
    pub async fn detailed(&self, storage: i64, state: &str, offset: i64, limit: i64) -> Result<(Vec<Detailed>, i64)> {
        let from = "FROM media_details d JOIN media m ON m.id = d.media_id WHERE m.storage_id = $1 AND d.state = $2";
        let total = self.db.value(&format!("SELECT count(*) {from}"), &[&storage, &state]).await?;
        let sql = format!("SELECT m.id {from} ORDER BY d.sure DESC, lower(m.artist), lower(m.title), m.id OFFSET $3 LIMIT $4");
        let ids: Vec<i64> = self.db.list(&sql, &[&storage, &state, &offset, &limit]).await?;
        let mut ms: HashMap<i64, Media> = self.db.all::<Media>("WHERE id = ANY($1)", &[&ids]).await?.into_iter().map(|m| (m.id, m)).collect();
        let ds = self.db.all::<MediaDetail>("WHERE media_id = ANY($1)", &[&ids]).await?;
        let mut ds: HashMap<i64, MediaDetail> = ds.into_iter().map(|d| (d.media_id, d)).collect();
        let list = ids.iter().filter_map(|id| {
            let media = Media { lyrics: String::new(), ..ms.remove(id)? };
            Some(Detailed { media, details: ds.remove(id)? })
        });
        Ok((list.collect(), total))
    }

    /// How many tracks are in each state, and how many of the open ones are sure.
    pub async fn detail_counts(&self, storage: i64) -> Result<BTreeMap<String, i64>> {
        let sql = "SELECT d.state, count(*), count(*) FILTER (WHERE d.sure) FROM media_details d JOIN media m ON m.id = d.media_id WHERE m.storage_id = $1 GROUP BY 1";
        let mut out = BTreeMap::new();
        for r in self.db.rows(sql, &[&storage]).await? {
            let state: String = r.get(0);
            if state == "open" {
                out.insert("sure".into(), r.get(2));
            }
            out.insert(state, r.get(1));
        }
        Ok(out)
    }

    /// Writes what was proposed where there is nothing yet. With `sure`, all those that leave no doubt. With `tags`, in the files too.
    pub async fn accept_details(&self, storage: i64, yes: Vec<Agreed>, sure: bool, tags: bool) -> Result<usize> {
        let sql = "SELECT d.media_id FROM media_details d JOIN media m ON m.id = d.media_id WHERE m.storage_id = $1 AND d.state = 'open' AND d.sure ORDER BY 1";
        let yes = match sure {
            true => self.db.list::<i64>(sql, &[&storage]).await?.into_iter().map(|id| Agreed { id, fields: vec![] }).collect(),
            false => yes,
        };
        let mut changed = vec![];
        for part in yes.chunks(500) {
            let tx = self.db.begin().await?;
            for y in part {
                let Some(mut m) = tx.one::<Media>("WHERE storage_id = $1 AND id = $2", &[&storage, &y.id]).await? else { continue };
                let Some(mut d) = tx.one::<MediaDetail>("WHERE media_id = $1 AND state = 'open'", &[&y.id]).await? else { continue };
                fill(&mut m, &d, &y.fields);
                let wants = y.fields.is_empty() || y.fields.iter().any(|f| f == "cover");
                let art = d.cover && m.art_at == 0 && wants && self.take_proposed(&m.unique_id).await;
                if art {
                    m.art_at = Time::now().unix();
                }
                tx.update(&mut m, &["title", "artist", "artists", "song_id", "album", "genre", "year", "label", "composer", "isrc", "art_at"]).await?;
                d.state = "accepted".into();
                tx.update(&mut d, &["state"]).await?;
                changed.push((m.id, art));
            }
            tx.commit().await?;
        }
        if changed.is_empty() {
            refuse!("these_tracks_changed_reload");
        }
        self.storage_changed(storage).await;
        let n = changed.len();
        if tags {
            // The files are written afterwards, with what is true by then: also after an Undo.
            let me = self.arc();
            tokio::spawn(async move {
                for (id, art) in changed {
                    if let Ok(Some(mut m)) = me.db.get::<Media>(id).await {
                        me.save_tags(&mut m, art).await.noted("the details of a track in its file");
                    }
                }
            });
        }
        Ok(n)
    }

    /// The same file twice takes no more room.
    async fn take_proposed(&self, unique: &str) -> bool {
        let (from, to) = (self.proposed_art(unique), self.media_art(unique));
        self.discard_local(&to).await;
        tokio::fs::hard_link(&from, &to).await.is_ok() || tokio::fs::copy(&from, &to).await.is_ok()
    }

    /// Puts some proposals aside, or takes them back.
    pub async fn refuse_details(&self, storage: i64, ids: &[i64], no: bool) -> Result<u64> {
        let (from, to) = if no { ("open", "refused") } else { ("refused", "open") };
        let sql = "UPDATE media_details SET state = $4 WHERE state = $3 AND media_id = ANY($2) AND media_id IN (SELECT id FROM media WHERE storage_id = $1)";
        Ok(self.db.run(sql, &[&storage, &ids, &from, &to]).await?)
    }
}

/// Puts what was proposed in the empty places.
fn fill(m: &mut Media, d: &MediaDetail, only: &[String]) {
    let what = |k: &str| d.fields.get(k).filter(|v| !v.is_empty() && (only.is_empty() || only.iter().any(|f| f == k)));
    if let (true, Some(a)) = (m.artist.is_empty(), what("artist")) {
        let old = m.clone();
        m.artist.clone_from(a);
        if let Some(t) = what("title") {
            m.title.clone_from(t);
        }
        credit(&old, m);
        m.song_id = song_id(&m.artist, &m.title);
    }
    for (k, place) in
        [("album", &mut m.album), ("genre", &mut m.genre), ("year", &mut m.year), ("label", &mut m.label), ("composer", &mut m.composer), ("isrc", &mut m.isrc)]
    {
        if let (true, Some(v)) = (place.is_empty(), what(k)) {
            place.clone_from(v);
        }
    }
}

/// The details a track does not have.
pub fn lacks(m: &Media) -> Vec<&'static str> {
    let all = [("artist", &m.artist), ("year", &m.year), ("genre", &m.genre), ("album", &m.album), ("isrc", &m.isrc), ("label", &m.label), ("composer", &m.composer)];
    let mut out: Vec<&str> = all.into_iter().filter(|x| x.1.is_empty()).map(|x| x.0).collect();
    if m.art_at == 0 && !m.has_video {
        out.push("cover");
    }
    out
}

/// Whether somebody may ask for a search like that.
pub fn is_search(mode: &str) -> bool {
    matches!(mode, "" | ONCE | ALWAYS)
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    /// A search for a name gives concerts, collections and other songs along with the recording one is after.
    #[test]
    fn the_recording_that_is_this_one() {
        let of = |kind: &str, others: &[&str]| json!({"primary-type": kind, "secondary-types": others});
        let rec = |id: &str, title: &str, ms: i64, first: &str, album: &str, group: serde_json::Value| {
            json!({"id": id, "score": 100, "title": title, "length": ms, "first-release-date": first, "artist-credit": [{"name": "The Made Up"}],
                "releases": [{"id": id, "title": album, "status": "Official", "date": null, "release-group": group}]})
        };
        let mut l = [
            rec("concert", "Blue Window", 214000, "1990-05-01", "Somewhere", of("Album", &["Live"])),
            rec("long", "Blue Window", 402000, "1989", "Blue Window", of("Single", &[])),
            rec("best of", "Blue Window", 213000, "1999-11", "Best of", of("Album", &["Compilation"])),
            rec("album", "Blue Window", 212000, "1994-03-02", "Houses", of("Album", &[])),
            rec("someone", "Blue Window", 212000, "1971", "Another", of("Album", &[])),
            rec("guests", "Blue Window (remix)", 212000, "1993", "Blue Window", of("Single", &[])),
            rec("essentials", "Lucky Day", 369000, "2018", "Essentials", of("Album", &["Compilation"])),
            rec("with a guest", "Lucky Day", 369000, "2013-05-17", "Memories", of("Album", &[])),
            rec("old", "Old Hit", 200000, "2010", "Top 1000", of("Other", &["Compilation"])),
        ];
        l[0]["disambiguation"] = json!("live, 1990-05-01: Somewhere");
        l[4]["artist-credit"] = json!([{"name": "Another One"}]);
        l[5]["artist-credit"] = json!([{"name": "The Made Up", "joinphrase": " feat. "}, {"name": "A Guest"}]);
        l[7]["score"] = json!(57);
        l[7]["artist-credit"] = json!([{"name": "The Made Up", "joinphrase": " feat. "}, {"name": "A Singer", "joinphrase": " & "}, {"name": "A Guest"}]);
        let list: Vec<Recording> = serde_json::from_value(json!(l)).unwrap();
        for (title, artist, album, length, want) in [
            ("Blue Window", "The Made Up", "", 211.0, ("album", "1994-03-02", true)),
            ("Blue Window", "The Made Up", "", 221.0, ("album", "1994-03-02", false)),
            ("Blue Window", "The Made Up", "Best of", 213.0, ("best of", "1994-03-02", true)),
            ("Blue Window (Live)", "The Made Up", "", 214.0, ("concert", "1990-05-01", true)),
            ("Blue Window (dal vivo)", "The Made Up", "", 214.0, ("concert", "1990-05-01", true)),
            ("Blue Window - Remastered 2009", "The Made Up", "", 212.0, ("album", "1994-03-02", true)),
            ("Lucky Day (feat. A Singer)", "The Made Up", "", 369.0, ("with a guest", "2013-05-17", true)),
            ("Blue Window (Remix)", "The Made Up feat. A Guest", "", 212.0, ("guests", "1993", true)),
            ("Blue Window", "The Made Up", "", 300.0, ("", "", false)),
            ("Old Hit", "The Made Up", "", 200.0, ("old", "2010", false)), // only in a collection: who knows when it came out
            ("Blue Window", "Nobody", "", 212.0, ("", "", false)),
            ("Red Door", "The Made Up", "", 212.0, ("", "", false)),
        ] {
            let m = Media { title: title.into(), artist: artist.into(), album: album.into(), length, artists: crate::split_artists(artist), ..Default::default() };
            let c = choose(&m, &list, &[]);
            assert_eq!((c.best.map_or("", |b| &b.id), c.first, c.sure), want, "{title}, {artist}, {length} s");
        }
    }

    #[test]
    fn the_genre_people_gave() {
        let used = HashMap::from([("pop".to_string(), "POP".to_string()), ("rock".into(), "Rock".into())]);
        let g = |l: &[(&str, i64)]| l.iter().map(|(n, c)| Genre { name: (*n).into(), count: *c }).collect::<Vec<_>>();
        for (lists, want) in [
            (vec![g(&[("art rock", 9), ("rock", 5), ("pop", 1)])], "Rock"),
            (vec![g(&[("art rock", 9), ("pop", 1)])], "Art Rock"),
            (vec![g(&[("trip hop", 0)]), g(&[("contemporary r&b", 3)])], "Contemporary R&B"),
            (vec![vec![], g(&[("drum and bass", 2)])], "Drum and Bass"),
            (vec![], ""),
        ] {
            let lists: Vec<Vec<&Genre>> = lists.iter().map(|l| l.iter().collect()).collect();
            assert_eq!(genre_of(&used, &lists), want);
        }
    }

    #[test]
    fn only_the_empty_places_are_filled() {
        let f = [("year", "1994"), ("genre", "Rock"), ("isrc", "XX"), ("artist", "Somebody"), ("title", "A song")];
        let d = MediaDetail { fields: f.map(|(k, v)| (k.into(), v.into())).into(), ..Default::default() };
        let mut m = Media { title: "Track 01".into(), genre: "Mine".into(), ..Default::default() };
        fill(&mut m, &d, &["year", "artist", "title", "genre"].map(String::from));
        assert_eq!((&*m.year, &*m.genre, &*m.isrc, &*m.title, &*m.artist), ("1994", "Mine", "", "A song", "Somebody"));
        assert!(m.artists == ["Somebody"] && m.song_id == song_id("Somebody", "A song"));
        let mut m = Media { title: "Mine".into(), artist: "Me".into(), ..Default::default() };
        fill(&mut m, &d, &[]);
        assert_eq!((&*m.title, &*m.artist, &*m.isrc), ("Mine", "Me", "XX"));
    }

    #[test]
    fn the_record_it_was_made_for() {
        let r = |title: &str, kind: &str, date: &str, who: &str, others: &[&str]| Release {
            title: title.into(),
            status: "Official".into(),
            date: date.into(),
            artists: vec![Credit { name: who.into(), ..Default::default() }],
            group: crate::encyclopedia::Group { kind: kind.into(), others: others.iter().map(|s| s.to_string()).collect(), ..Default::default() },
            ..Default::default()
        };
        for (want, proper, l) in [
            (
                "The album",
                true,
                vec![
                    r("The song", "Single", "1976-12", "Eagles", &[]),
                    r("The album", "Album", "1976-12-08", "Eagles", &[]),
                    r("All of them", "Album", "1982", "Eagles", &["Compilation"]),
                ],
            ),
            ("The song", true, vec![r("35 early songs", "Album", "2011", "Modugno", &[]), r("The song", "Single", "1958", "Modugno", &[])]), // a collection that nobody called so
            ("The party", false, vec![r("The party", "Album", "2017", "Various Artists", &[])]),
            ("The song", true, vec![r("The party", "Album", "2017", "Various Artists", &[]), r("The song", "Single", "2017", "Fonsi", &[])]),
        ] {
            let got = best_release(&l, "").unwrap();
            assert_eq!((&*got.title, got.proper(&Media::default())), (want, proper));
        }
    }
}
