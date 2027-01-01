//! The listeners' room: a chat next to the player. What is on the page is kept in memory, so that a thousand people who come in together do
//! not ask the database anything, and the news leave in groups: one for everybody, however many messages it holds.

use crate::quiz::plain;
use crate::{App, Engine, Error, Result, either, hash_token, one_line, refuse, short, text, token};
use base::Time;
use data::{RoomConfig, RoomMessage, RoomPerson};
use regex::Regex;
use serde::Serialize;
use std::collections::HashMap;
use std::sync::{Arc, LazyLock};
use std::time::{Duration, Instant};
use tokio::sync::Mutex;

/// Messages on the page.
const SHOWN: usize = 100;
/// Between a group of news and the next.
const EVERY: Duration = Duration::from_millis(700);
/// Letters in a message.
const LONGEST: usize = 300;
/// Messages of the same person that wait for a yes, and of everybody.
const WAITING: i64 = 5;
const QUEUE: i64 = 500;
/// Seconds.
const SLOWEST: i64 = 600;

#[derive(Default)]
pub struct Room(Mutex<State>);

#[derive(Default)]
struct State {
    read: bool,
    /// Oldest first.
    lines: Vec<Line>,
    news: News,
    /// When each person wrote, for those who have to wait.
    last: HashMap<i64, Instant>,
    leaving: bool,
}

/// A message as everybody sees it.
#[derive(Clone, Debug, Serialize)]
pub struct Line {
    pub id: i64,
    pub nick: String,
    pub text: String,
    pub staff: bool,
    pub at: Time,
}

/// What people need to know before they write.
#[derive(Clone, Debug, Serialize)]
pub struct Rules {
    pub free: bool,
    pub links: bool,
    pub paused: bool,
    pub slow: i64,
    pub keep: i64,
    pub welcome: String,
}

/// What changed since the last time.
#[derive(Default, Serialize)]
struct News {
    #[serde(skip_serializing_if = "Vec::is_empty")]
    add: Vec<Line>,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    gone: Vec<i64>,
    /// Before the ones added.
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    empty: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    rules: Option<Rules>,
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    off: bool,
}

/// A message as who keeps order sees it.
#[derive(Debug, Serialize)]
pub struct DeskLine {
    #[serde(flatten)]
    pub line: Line,
    pub person: i64,
    /// It comes from the connection of somebody who was banned.
    pub again: bool,
}

#[derive(Debug, Serialize)]
pub struct DeskPerson {
    pub id: i64,
    pub nick: String,
    pub muted_until: Option<Time>,
    pub banned_until: Option<Time>,
}

#[derive(Debug, Serialize)]
pub struct Desk {
    /// Oldest first.
    pub waiting: Vec<DeskLine>,
    /// How many they are.
    pub count: i64,
    /// Newest first.
    pub lines: Vec<DeskLine>,
    /// Muted or banned.
    pub people: Vec<DeskPerson>,
}

impl From<&RoomConfig> for Rules {
    fn from(c: &RoomConfig) -> Rules {
        Rules { free: c.free, links: c.links, paused: c.paused, slow: c.slow, keep: c.keep, welcome: c.welcome.clone() }
    }
}

impl From<&RoomMessage> for Line {
    fn from(m: &RoomMessage) -> Line {
        Line { id: m.id, nick: m.nick.clone(), text: m.text.clone(), staff: m.person_id.is_none(), at: m.shown_at.unwrap_or(m.created_at) }
    }
}

impl State {
    fn add(&mut self, l: Line) {
        self.news.add.push(l.clone());
        self.lines.push(l);
        let old = self.lines.len().saturating_sub(SHOWN);
        self.lines.drain(..old);
    }

    fn drop(&mut self, ids: &[i64]) {
        self.lines.retain(|l| !ids.contains(&l.id));
        self.news.add.retain(|l| !ids.contains(&l.id));
        self.news.gone.extend(ids); // also those that were never shown: who wrote them stops waiting
    }
}

/// Tells somebody why they cannot write.
fn out(p: &RoomPerson, now: Time) -> Result<()> {
    if p.banned_until.is_some_and(|t| t > now) {
        refuse!("you_cannot_write_in_this_room_any_more");
    }
    if let Some(t) = p.muted_until.filter(|t| *t > now) {
        refuse!("you_can_write_again_in_n_minutes", "minutes" = (t.since(now) / 60.0) as i64 + 1);
    }
    Ok(())
}

impl Engine {
    async fn room(&self) -> Result<tokio::sync::MutexGuard<'_, State>> {
        let mut r = self.room.0.lock().await;
        if !r.read {
            let sql = format!("WHERE station_id = $1 AND shown_at IS NOT NULL ORDER BY shown_at DESC, id DESC LIMIT {SHOWN}");
            let l: Vec<RoomMessage> = self.app.db.all(&sql, &[&self.id]).await?;
            (r.read, r.lines) = (true, l.iter().rev().map(Line::from).collect());
        }
        Ok(r)
    }

    /// What the page shows. None: there is no room.
    pub async fn room_page(&self) -> Result<Option<(Rules, Vec<Line>)>> {
        let st = self.st();
        if !st.room.enabled {
            return Ok(None);
        }
        let mut l = self.room().await?.lines.clone();
        l.retain(|l| l.at.ago() < st.room.keep as f64 * 3600.0);
        Ok(Some(((&st.room).into(), l)))
    }

    /// Notes what changed and sends it a moment later, with what comes in the meantime.
    async fn tell_room(self: &Arc<Self>, change: impl FnOnce(&mut State)) -> Result<()> {
        let mut r = self.room().await?;
        change(&mut r);
        if !std::mem::replace(&mut r.leaving, true) {
            let me = self.clone();
            tokio::spawn(async move {
                tokio::time::sleep(EVERY).await;
                let n = {
                    let mut r = me.room.0.lock().await;
                    r.leaving = false;
                    r.last.retain(|_, at| at.elapsed().as_secs() < SLOWEST as u64);
                    std::mem::take(&mut r.news)
                };
                if !n.add.is_empty() || !n.gone.is_empty() || n.empty || n.rules.is_some() || n.off {
                    me.app.bus.tell(me.id, "room", &n, true);
                }
                me.app.bus.tell(me.id, "room-desk", &(), false);
            });
        }
        Ok(())
    }

    /// Tells the pages that are open about new settings.
    pub async fn room_changed(self: &Arc<Self>) -> Result<()> {
        let c = self.st().room.clone();
        self.tell_room(|r| (r.news.rules, r.news.off) = (Some((&c).into()), !c.enabled)).await
    }

    async fn room_person(&self, key: &str) -> Result<Option<RoomPerson>> {
        Ok(self.app.db.one("WHERE station_id = $1 AND key_hash = $2", &[&self.id, &hash_token(key)]).await?)
    }

    /// Gives a nickname to somebody. Who has no key gets one.
    pub async fn enter_room(&self, key: &str, nick: &str, net: &str) -> Result<String> {
        let nick = one_line(nick).split_whitespace().collect::<Vec<_>>().join(" ");
        self.good_nick(&nick).await?;
        let (key, mut p) = match if key.is_empty() { None } else { self.room_person(key).await? } {
            Some(p) => (key.to_string(), p),
            None => {
                let key = token(24);
                let p = RoomPerson { station_id: self.id, key_hash: hash_token(&key), ..Default::default() };
                (key, p)
            }
        };
        out(&p, Time::now())?;
        (p.plain, p.nick, p.net, p.seen_at) = (look(&nick), nick, net.into(), Time::now());
        let kept = if p.id == 0 { self.app.db.insert(&mut p).await } else { self.app.db.save(&mut p).await };
        match kept.map_err(Error::from) {
            Err(Error::Taken) => refuse!("somebody_has_this_nickname"),
            r => r.map(|_| key),
        }
    }

    /// Writes a message. It appears at once only in a room that is free. None: nobody has this key, and the page comes in again with the
    /// nickname it remembers.
    pub async fn say_in_room(self: &Arc<Self>, key: &str, text: &str, net: &str) -> Result<Option<RoomMessage>> {
        let (st, db, now) = (self.st(), &self.app.db, Time::now());
        let c = &st.room;
        if c.paused {
            refuse!("nobody_can_write_right_now");
        }
        let Some(p) = self.room_person(key).await? else { return Ok(None) };
        out(&p, now)?;
        let text = good_text(text, c)?;
        let mut m = RoomMessage { station_id: self.id, person_id: Some(p.id), nick: p.nick, text, created_at: now, ..Default::default() };
        // Whoever was banned and comes back with another nickname does not go on as before.
        if c.free && db.count::<RoomPerson>("WHERE station_id = $1 AND net = $2 AND banned_until > now()", &[&self.id, &net]).await? == 0 {
            m.shown_at = Some(now);
        }
        if m.shown_at.is_none() {
            let sql = "SELECT count(*), count(*) FILTER (WHERE person_id = $2) FROM room_messages WHERE station_id = $1 AND shown_at IS NULL";
            let r = db.rows(sql, &[&self.id, &p.id]).await?;
            if r[0].get::<_, i64>(0) >= QUEUE || r[0].get::<_, i64>(1) >= WAITING {
                refuse!("too_many_messages_are_waiting");
            }
        }
        {
            let mut r = self.room().await?;
            if r.last.get(&p.id).is_some_and(|t| t.elapsed() < Duration::from_secs(c.slow.max(0) as u64)) {
                refuse!("one_message_every_n_seconds", "seconds" = c.slow);
            }
            r.last.insert(p.id, Instant::now());
        }
        db.insert(&mut m).await?;
        db.run("UPDATE room_people SET seen_at = now(), net = $2 WHERE id = $1", &[&p.id, &net]).await?;
        self.tell_room(|r| {
            if m.shown_at.is_some() {
                r.add((&m).into());
            }
        })
        .await?;
        Ok(Some(m))
    }

    /// Writes as who keeps order: at once, also while nobody else can.
    pub async fn staff_says(self: &Arc<Self>, name: &str, text: &str) -> Result<()> {
        let (text, now) = (tidy(text), Time::now());
        if text.is_empty() {
            refuse!("write_a_message");
        }
        let mut m = RoomMessage { station_id: self.id, nick: name.into(), text, shown_at: Some(now), created_at: now, ..Default::default() };
        self.app.db.insert(&mut m).await?;
        self.tell_room(|r| r.add((&m).into())).await
    }

    /// Says yes or no to some messages. A no deletes them, also when they are already on the page.
    pub async fn pass_room(self: &Arc<Self>, ids: &[i64], yes: bool) -> Result<()> {
        if !yes {
            return self.drop_room("station_id = $1 AND id = ANY($2)", &[&self.id, &ids]).await;
        }
        let sql = "UPDATE room_messages SET shown_at = now() WHERE station_id = $1 AND id = ANY($2) AND shown_at IS NULL RETURNING id";
        let l: Vec<i64> = self.app.db.list(sql, &[&self.id, &ids]).await?;
        let l: Vec<RoomMessage> = self.app.db.all("WHERE id = ANY($1) ORDER BY id", &[&l]).await?;
        self.tell_room(|r| l.iter().for_each(|m| r.add(m.into()))).await
    }

    async fn drop_room(self: &Arc<Self>, which: &str, args: &[&(dyn data::ToSql + Sync)]) -> Result<()> {
        let l: Vec<i64> = self.app.db.list(&format!("DELETE FROM room_messages WHERE {which} RETURNING id"), args).await?;
        if l.is_empty() { Ok(()) } else { self.tell_room(|r| r.drop(&l)).await }
    }

    /// Deletes every message, also those that wait.
    pub async fn empty_room(self: &Arc<Self>) -> Result<()> {
        self.app.db.run("DELETE FROM room_messages WHERE station_id = $1", &[&self.id]).await?;
        self.tell_room(|r| {
            r.lines.clear();
            r.news.add.clear();
            r.news.gone.clear();
            r.news.empty = true;
        })
        .await
    }

    /// Mutes somebody, bans them, or lets them write again. Seconds. A ban takes away what they wrote.
    pub async fn keep_order(self: &Arc<Self>, id: i64, mute: f64, ban: f64) -> Result<()> {
        let until = |d: f64| (d > 0.0).then(|| Time::now().plus(d));
        let sql = "UPDATE room_people SET muted_until = $3, banned_until = $4 WHERE station_id = $1 AND id = $2";
        if self.app.db.run(sql, &[&self.id, &id, &until(mute), &until(ban)]).await? == 0 {
            return Err(Error::Missing);
        }
        self.tell_room(|_| {}).await?;
        if ban > 0.0 { self.drop_room("person_id = $1", &[&id]).await } else { Ok(()) }
    }

    /// Deletes what somebody wrote, and them too, or only one message. Of who was muted or banned the key stays, without the nickname, until
    /// the time is over.
    pub async fn leave_room(self: &Arc<Self>, key: &str, only: i64) -> Result<()> {
        let Some(p) = self.room_person(key).await? else { return Ok(()) };
        if only > 0 {
            return self.drop_room("person_id = $1 AND id = $2", &[&p.id, &only]).await;
        }
        self.drop_room("person_id = $1", &[&p.id]).await?;
        if out(&p, Time::now()).is_err() {
            self.app.db.run("UPDATE room_people SET nick = '', plain = '-' || id WHERE id = $1", &[&p.id]).await?;
        } else {
            self.app.db.delete::<RoomPerson>(p.id).await?;
        }
        Ok(())
    }

    pub async fn room_desk(&self) -> Result<Desk> {
        let db = &self.app.db;
        let lines = async |which: &str| -> Result<Vec<DeskLine>> {
            let sql = format!(
                "SELECT m.id, m.nick, m.text, m.person_id IS NULL, coalesce(m.shown_at, m.created_at), coalesce(m.person_id, 0),
                EXISTS (SELECT 1 FROM room_people p JOIN room_people b ON b.station_id = p.station_id AND b.net = p.net AND b.id <> p.id AND b.banned_until > now() WHERE p.id = m.person_id)
                FROM room_messages m WHERE m.station_id = $1 AND m.shown_at IS {which} LIMIT 100"
            );
            let show = |r: &data::Row| DeskLine {
                line: Line { id: r.get(0), nick: r.get(1), text: r.get(2), staff: r.get(3), at: r.get(4) },
                person: r.get(5),
                again: r.get(6),
            };
            Ok(db.rows(&sql, &[&self.id]).await?.iter().map(show).collect())
        };
        let people: Vec<RoomPerson> = db.all("WHERE station_id = $1 AND (muted_until > now() OR banned_until > now()) ORDER BY id DESC LIMIT 200", &[&self.id]).await?;
        Ok(Desk {
            count: db.count::<RoomMessage>("WHERE station_id = $1 AND shown_at IS NULL", &[&self.id]).await?,
            waiting: lines("NULL ORDER BY m.id").await?,
            lines: lines("NOT NULL ORDER BY m.shown_at DESC, m.id DESC").await?,
            people: people.into_iter().map(|p| DeskPerson { id: p.id, nick: p.nick, muted_until: p.muted_until, banned_until: p.banned_until }).collect(),
        })
    }

    async fn good_nick(&self, nick: &str) -> Result<()> {
        let st = self.st();
        let fine = |c: char| c.is_alphanumeric() || unicode_normalization::char::is_combining_mark(c) || " _-.'’".contains(c);
        if !(2..=24).contains(&nick.chars().count()) || look(nick).is_empty() || !nick.chars().all(fine) {
            refuse!("a_nickname_has_2_to_24_letters");
        }
        if refused(nick, &st.room.words) || has_link(nick) {
            refuse!("this_nickname_is_not_accepted");
        }
        let djs: Vec<String> = self.app.db.list("SELECT coalesce(display_name, '') FROM streamers WHERE station_id = $1", &[&self.id]).await?;
        if impostor(nick, &st.name, &djs) {
            refuse!("this_nickname_belongs_to_the_station");
        }
        Ok(())
    }
}

impl App {
    /// Deletes the messages whose time is over, and who has not written for as long.
    pub(crate) async fn tend_rooms(&self) -> Result<()> {
        for e in self.engines() {
            let keep = e.st().room.keep;
            if keep == 0 {
                continue;
            }
            let old = Time::now().plus(keep as f64 * -3600.0);
            e.drop_room("station_id = $1 AND coalesce(shown_at, created_at) < $2", &[&e.id, &old]).await?;
            let sql = "DELETE FROM room_people WHERE station_id = $1 AND seen_at < $2 AND (muted_until IS NULL OR muted_until < now()) AND (banned_until IS NULL OR banned_until < now())";
            self.db.run(sql, &[&e.id, &old]).await?;
        }
        Ok(())
    }
}

/// Puts the settings in order before they are saved.
pub fn check(c: &mut RoomConfig) {
    (c.slow, c.keep) = (c.slow.clamp(0, SLOWEST), c.keep.clamp(1, 30 * 24));
    c.welcome = short(text::clean(&c.welcome).trim(), 300);
    let mut words: Vec<String> = vec![];
    for w in std::mem::take(&mut c.words) {
        let w = short(&one_line(&w), 60).to_lowercase();
        if !plain(&w).is_empty() && !words.contains(&w) && words.len() < 1000 {
            words.push(w);
        }
    }
    c.words = words;
}

// ---------------------------------------------------------------- what people write

/// The letters that are used to write a word so that it looks the same and is not.
fn untwin(s: &str) -> String {
    const LOOKS: &str = "0o1ili3e4a5s7t8b@a$s|i!i€eаaеeоoрpсcуyхxкkмmтtвbнhіiѕsјjαaοoρpνvκkτtιiεeυuχx";
    static TWINS: LazyLock<HashMap<char, char>> = LazyLock::new(|| {
        let l: Vec<char> = LOOKS.chars().collect();
        l.chunks_exact(2).map(|p| (p[0], p[1])).collect()
    });
    s.to_lowercase().chars().map(|c| *TWINS.get(&c).unwrap_or(&c)).collect()
}

/// A name as the eye reads it in a hurry.
fn look(s: &str) -> String {
    plain(&untwin(s)).concat()
}

/// They say that somebody is of the station.
const TITLES: [&str; 11] =
    ["admin", "administrator", "amministratore", "amministratrice", "moderator", "moderatore", "moderatrice", "mod", "staff", "openregia", "regia"];
const EXTRA: [&str; 10] = ["dj", "radio", "official", "ufficiale", "real", "the", "vero", "vera", "il", "la"];

/// A name without what somebody adds to pass for the real one: "the real DJ Anna", "Anna official".
fn bare(s: &str) -> String {
    plain(&untwin(s)).into_iter().filter(|w| !EXTRA.iter().chain(&TITLES).any(|x| look(x) == *w)).collect()
}

/// A nickname would pass for the station, for who works there or for one of these people.
fn impostor(nick: &str, station: &str, people: &[String]) -> bool {
    let (n, s) = (look(nick), look(station));
    if !s.is_empty() && (n == s || s.chars().count() > 4 && n.contains(&s)) || TITLES.iter().any(|t| look(t) == n) {
        return true;
    }
    let b = bare(nick);
    // Nothing but titles, or the name of somebody.
    b.is_empty()
        || people.iter().map(String::as_str).chain([station]).any(|p| {
            let x = bare(p);
            !x.is_empty() && x == b || look(p) == n
        })
}

fn good_text(s: &str, c: &RoomConfig) -> Result<String> {
    let s = tidy(s);
    if s.is_empty() {
        refuse!("write_a_message");
    }
    if !c.links && has_link(&s) {
        refuse!("links_are_not_accepted_here");
    }
    if refused(&s, &c.words) {
        refuse!("a_word_here_is_not_accepted");
    }
    Ok(s)
}

fn regex(s: &str) -> Regex {
    Regex::new(s).expect("a good expression")
}

/// A message on one line, without the signs that nobody sees and without towers of accents.
fn tidy(s: &str) -> String {
    // The sign that is left holds some emoji together, the other one gives them colors.
    static HIDDEN: LazyLock<Regex> = LazyLock::new(|| regex(r"[\p{Cf}--\x{200d}]"));
    static TOWER: LazyLock<Regex> = LazyLock::new(|| regex(r"([\p{Mn}--\x{fe0f}]{2})[\p{Mn}--\x{fe0f}]+"));
    let s = one_line(s);
    let s = TOWER.replace_all(&HIDDEN.replace_all(&s, ""), "$1").split_whitespace().collect::<Vec<_>>().join(" ");
    short(&s, LONGEST)
}

fn has_link(s: &str) -> bool {
    static LINKS: LazyLock<Regex> = LazyLock::new(|| {
        regex(
            r"(?i)://|\bwww\.|[\pL\d-]+\.(com|net|org|info|biz|xyz|app|dev|site|online|shop|store|club|link|live|top|gg|tv|ly|eu|uk|de|fr|es|ru|cn|br|pl|nl|ch|us|ca|io|co)\b|[\pL\d-]+\.\pL{2,}/|\S@\S+\.\pL{2,}",
        )
    });
    LINKS.is_match(s)
}

/// A word is another one, maybe with some letters held longer: "baaad" is "bad", but "as" is not "ass". `open`: it can go on after that.
fn stretched(said: &str, word: &str, open: bool) -> bool {
    let runs = |s: &str| -> Vec<(char, usize)> {
        let mut l: Vec<(char, usize)> = vec![];
        for c in s.chars() {
            match l.last_mut() {
                Some((x, n)) if *x == c => *n += 1,
                _ => l.push((c, 1)),
            }
        }
        l
    };
    let (s, w) = (runs(said), runs(word));
    (s.len() == w.len() || open && s.len() > w.len()) && w.iter().zip(&s).all(|(w, s)| w.0 == s.0 && w.1 <= s.1)
}

/// A text holds one of these words. "word*" is also what begins that way. Letters apart, repeated or changed for a sign that looks like them
/// do not help.
fn refused(text: &str, words: &[String]) -> bool {
    static SHOUTS: LazyLock<Regex> = LazyLock::new(|| regex(r"[!|]+(\s|$)")); // at the end of a word these are not letters
    if words.is_empty() {
        return false;
    }
    let lower = untwin(&SHOUTS.replace_all(&text.to_lowercase(), " "));
    // "w.o.r.d"
    let tight: String = lower.chars().filter(|c| c.is_whitespace() || c.is_alphanumeric() || unicode_normalization::char::is_combining_mark(*c)).collect();
    let said = [plain(&lower), plain(&tight)];
    // "w o r d"
    let apart: String = said[0].iter().map(|w| if w.chars().count() > 1 { " " } else { w.as_str() }).collect();
    words.iter().any(|w| {
        let (stem, open) = w.strip_suffix('*').map_or((w.as_str(), false), |s| (s, true));
        let want = plain(&untwin(stem));
        let all = want.concat();
        if want.is_empty() {
            return false;
        }
        let last = want.len() - 1;
        all.chars().count() > 2 && apart.contains(&all)
            || said.iter().any(|l| l.windows(want.len()).any(|p| p.iter().zip(&want).enumerate().all(|(i, (s, w))| stretched(s, w, open && i == last))))
    })
}

/// Who is written next to a message of the station.
pub fn staff_name(mine: &str, station: &str) -> String {
    either(&one_line(mine), station).into()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn words_that_are_not_accepted() {
        let words = ["ass", "stupid*", "go away", "idiota"].map(String::from);
        for s in ["what an ass", "ASSSS", "stupidly good", "you are s t u p i d", "st.up.id", "stup1d", "Go   awaaay!", "che idióta"] {
            assert!(refused(s, &words), "{s}");
        }
        for s in ["as soon as you can", "a $$ b", "go and then come away", "idiotas", "passion for the grass", "a b c d e", "questa canzone è bellissima"] {
            assert!(!refused(s, &words), "{s}");
        }
        assert!(!refused("anything", &[]));
    }

    #[test]
    fn links() {
        for s in ["https://example.com/x", "www.example.org", "look at example.com", "example.it/page", "write to me@example.it"] {
            assert!(has_link(s), "{s}");
        }
        for s in ["nice song.it makes me dance", "3.5 out of 5", "ciao...come stai?", "@anna that one", "and/or", "12:30"] {
            assert!(!has_link(s), "{s}");
        }
    }

    #[test]
    fn who_passes_for_somebody_else() {
        let djs = ["Anna", "DJ Kevin Rossi", ""].map(String::from);
        let one = |n: &str| impostor(n, "Radio Example", &djs);
        // "Аnnа" has two Cyrillic letters.
        for n in [
            "Anna",
            "a n n a",
            "ANN4",
            "Dj Anna",
            "the real Anna",
            "Аnnа",
            "Kevin Rossi",
            "kevin.rossi",
            "Radio Example",
            "Radio Example official",
            "RadioExamp1e",
            "example",
            "Admin",
            "the staff",
            "M0derator",
        ] {
            assert!(one(n), "{n}");
        }
        for n in ["Giovanna", "Hannah", "Anna B", "Kevin", "Marco", "Exam", "Radiohead"] {
            assert!(!one(n), "{n}");
        }
    }

    #[test]
    fn a_tidy_text() {
        for (s, want) in [
            ("  hello \n there ", "hello there"),
            ("a\u{202e}b\u{200b}c", "abc"),
            ("e\u{301}\u{301}\u{301}\u{301}", "e\u{301}\u{301}"),
            ("👨\u{200d}👩\u{200d}👧 ❤\u{fe0f}", "👨\u{200d}👩\u{200d}👧 ❤\u{fe0f}"),
        ] {
            assert_eq!(tidy(s), want);
        }
    }
}
