//! Shared programs: a show of this radio goes on air on another one too, or the other way around.
//!
//! The radio that gives it makes a link. The one that takes it reads there the times and the stream, and around those times it asks every
//! couple of seconds whether the show has really begun, because a host may be late and a track has to end. The stream has only the show,
//! from its first second to its last: nobody can hear what was there before, nor what comes after. It is heard some seconds later than
//! over there, and both know how many: the music of this radio comes back that much later. If the other radio disappears, it comes back
//! at once.

use crate::engine::Engine;
use crate::{App, Error, Noted, Result, VERSION, hash_token, one_line, refuse, said, short, token};
use base::schedule;
use data::{GivenShow, LiveSession, ScheduleItem, SharedTime, Show, SongHistory, TakenShow, Time};
use serde::{Deserialize, Serialize};
use std::collections::HashMap;
use std::sync::{Arc, Mutex};
use std::time::Duration;
use tokio::time::sleep;
use wire::{Order, Present, Question};

/// How much of the other radio is kept in reserve, in seconds. What people hear is that much late. The station does it.
const RESERVE: f64 = 8.0;
/// It starts asking before the show, and the show may end this much before its time.
const EARLY: f64 = 30.0;
/// Of the passage between two tracks, how much still belongs to the first one.
const FADE: f64 = 1.0;
/// How long a show may go on after its time.
const OVER: f64 = 900.0;
const ASK: f64 = 2.0;
/// Without an answer, the clock decides.
const LOST: f64 = 20.0;

/// What a radio tells about a show to the one that takes it.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct SharedView {
    pub openregia: String,
    pub station: String,
    pub page: String,
    pub name: String,
    pub text: String,
    pub stream: String,
    pub times: Vec<SharedTime>,
    pub on: bool,
    /// Seconds ago. It counts even when it is over.
    pub began: f64,
    pub ended: f64,
    /// How long ago the first second it received was on air here. 0: it is not connected.
    pub heard: f64,
}

/// When a show really began and ended. No moment: it did not.
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct Span {
    pub on: bool,
    pub began: Time,
    pub ended: Time,
}

impl Span {
    /// The part of the broadcast that the other radio may receive, in milliseconds. (0, 0): none, for now or any more.
    fn part(&self) -> (i64, i64) {
        if self.began.is_zero() || !self.on && self.ended.is_zero() {
            return (0, 0);
        }
        (self.began.plus(FADE).millis(), if self.on { 0 } else { self.ended.plus(FADE).millis() })
    }
}

/// The parts that the radios that take our shows may receive, as the station knows them.
#[derive(Default)]
pub(crate) struct Parts(Mutex<HashMap<String, (i64, i64)>>);

impl App {
    /// Makes the link for another radio.
    pub async fn give_show(&self, sh: &Show) -> Result<GivenShow> {
        let key = token(24);
        let hash = hash_token(&key);
        let mut g = GivenShow { station_id: sh.station_id, show_id: sh.id, key, hash, created_at: Time::now(), ..Default::default() };
        self.db.insert(&mut g).await?;
        Ok(g)
    }

    pub fn given_link(&self, g: &GivenShow) -> String {
        self.url(&format!("/api/shared/{}", g.key))
    }

    /// What a link is for, if it is still good.
    pub async fn given(&self, key: &str) -> Result<Option<(GivenShow, Show)>> {
        if key.is_empty() {
            return Ok(None);
        }
        let Some(g) = self.db.one::<GivenShow>("WHERE hash = $1", &[&hash_token(key)]).await? else { return Ok(None) };
        Ok(self.db.get::<Show>(g.show_id).await?.map(|s| (g, s)))
    }

    /// A show of ours that another radio takes: how it is counted, and whether it is on now.
    pub async fn given_part(&self, station: i64, key: &str) -> Option<(String, bool)> {
        let (g, sh) = self.given(key).await.noted("a show for another radio").flatten()?;
        if g.station_id != station || !sh.is_enabled {
            return None;
        }
        let on = self.engine(station).tell_part(&g, &sh).await.noted("when a show began").is_some_and(|p| p.0 > 0);
        Some((g.tag(), on))
    }

    /// Writes down who takes a show, and how many hear it there.
    pub async fn shared_seen(&self, g: &mut GivenShow, name: String, page: String, listeners: i64, on: bool) -> Result<()> {
        if g.seen_at.is_some_and(|t| t.ago() < 20.0) && g.on_air == on && g.partner == name {
            return Ok(());
        }
        (g.partner, g.page, g.listeners, g.on_air, g.seen_at) = (name, page, listeners, on, Some(Time::now()));
        Ok(self.db.update(g, &["partner", "page", "listeners", "on_air", "seen_at"]).await?)
    }

    /// Reads the times of the shows again, every ten minutes.
    pub(crate) async fn follow_shared(&self) -> Result<()> {
        for mut t in self.db.all::<TakenShow>("WHERE is_enabled ORDER BY id", &[]).await? {
            let e = self.engine(t.station_id);
            match e.ask_shared(&t, false).await.and_then(|v| v.ok_or_else(unshared)) {
                Ok(v) => learn(&mut t, v),
                Err(e) => (t.error, t.checked_at) = (e.pack(), Some(Time::now())),
            }
            self.db.update(&mut t, &["name", "text", "from", "page", "stream", "times", "error", "checked_at"]).await?;
            e.taken.forget();
        }
        Ok(())
    }
}

fn unshared() -> Error {
    said!("the_other_radio_no_longer_shares_it")
}

fn web(a: &str) -> bool {
    a.starts_with("http://") || a.starts_with("https://")
}

fn learn(t: &mut TakenShow, v: SharedView) {
    (t.name, t.text, t.from) = (short(&one_line(&v.name), 120), short(&v.text, 2000), short(&one_line(&v.station), 120));
    (t.page, t.stream, t.times) = (if web(&v.page) { v.page } else { String::new() }, v.stream, v.times);
    t.times.truncate(200);
    (t.error, t.checked_at) = (String::new(), Some(Time::now()));
}

// ------------------------------------------------ the radio that gives it

impl Engine {
    /// Describes a show to the radio that takes it.
    pub async fn shared_show(&self, g: &GivenShow, sh: &Show) -> Result<SharedView> {
        let (st, now, zone) = (self.st(), Time::now(), self.zone());
        let mut v = SharedView {
            openregia: VERSION.into(),
            station: st.name.clone(),
            page: self.app.url(&format!("/{}", st.short_name)),
            name: sh.name.clone(),
            text: sh.text.clone(),
            ..Default::default()
        };
        let rank = |m: &data::Mount| m.bitrate + [("opus", 60), ("aac", 40)].iter().find(|(f, _)| *f == m.format).map_or(0, |x| x.1);
        let mounts = self.mounts();
        // The first of the best ones.
        if let Some(m) = mounts.iter().rev().filter(|m| m.is_visible && m.format != "flac" && rank(m) > 0).max_by_key(|m| rank(m)) {
            v.stream = self.app.url(&format!("/listen/{}/{}?burst={RESERVE}&show={}", st.short_name, m.name, g.key));
        }
        let times = self.app.show_times(sh).await?;
        let l = schedule::between(&times, &now.plus(-12.0 * 3600.0).at(&zone), &now.days(8).at(&zone));
        v.times = l.into_iter().filter(|(_, o)| !o.point).map(|(_, o)| SharedTime { start: o.start, end: o.end }).collect();
        let s = self.show_span(sh, now).await?;
        v.on = s.on;
        if !s.began.is_zero() {
            v.began = now.since(s.began);
        }
        if !s.ended.is_zero() {
            v.ended = now.since(s.ended);
        }
        let tag = g.tag();
        if self.app.hub.clients(self.id).iter().any(|c| c.tag == tag)
            && let Some((l, _)) = self.ask::<Vec<Present>>(&Question::Present).await
        {
            let heard = l.iter().filter(|p| p.visitor.tag == tag && p.heard > 0).map(|p| now.since(Time::from_millis(p.heard)));
            v.heard = heard.min_by(f64::total_cmp).unwrap_or(0.0);
        }
        Ok(v)
    }

    /// When a show really began and ended: when its host connected, or when the first track of its playlist started.
    pub(crate) async fn show_span(&self, sh: &Show, now: Time) -> Result<Span> {
        let mut out = Span::default();
        if !self.running() {
            return Ok(out);
        }
        if let Some(l) = self.live().filter(|l| sh.streamers.contains(&l.streamer)) {
            return Ok(Span { on: true, began: l.started, ended: Time::ZERO });
        }
        let db = &self.app.db;
        if !sh.streamers.is_empty() {
            const LAST: &str = "WHERE station_id = $1 AND streamer_id = ANY ($2) AND ended_at > $3 ORDER BY ended_at DESC";
            if let Some(s) = db.one::<LiveSession>(LAST, &[&self.id, &sh.streamers, &now.plus(-3600.0)]).await? {
                (out.began, out.ended) = (s.started_at, s.ended_at.unwrap_or_default());
            }
        }
        if sh.playlists.is_empty() {
            return Ok(out);
        }
        const ITEMS: &str = "WHERE playlist_id IN (SELECT id FROM playlists WHERE station_id = $1 AND id = ANY ($2) AND is_enabled)";
        let items: Vec<ScheduleItem> = db.all(ITEMS, &[&self.id, &sh.playlists]).await?;
        let zone = self.zone();
        for (_, o) in schedule::between(&items, &now.plus(-OVER).at(&zone), &now.plus(1.0).at(&zone)) {
            if o.point {
                continue;
            }
            const PLAYED: &str = "WHERE station_id = $1 AND playlist_id = ANY ($2) AND started_at >= $3 AND started_at < $4 AND away IS NOT TRUE ORDER BY started_at";
            let Some(first) = db.one::<SongHistory>(PLAYED, &[&self.id, &sh.playlists, &o.start, &o.end]).await? else { continue };
            let Some(last) = db.one::<SongHistory>(&format!("{PLAYED} DESC"), &[&self.id, &sh.playlists, &o.start, &o.end]).await? else { continue };
            // The last track plays to its end.
            let Some(end) = last.ended_at else { return Ok(Span { on: true, began: first.started_at, ended: Time::ZERO }) };
            // What comes after is chosen in advance, by how long things should last: it may start a little before its time.
            const AFTER: &str = "WHERE station_id = $1 AND started_at >= $2 AND started_at >= $3 AND started_at < $4 AND visible AND campaign_id IS NULL AND announce_id IS NULL AND away IS NOT TRUE";
            let over = db.count::<SongHistory>(AFTER, &[&self.id, &end, &o.end.plus(-EARLY), &o.end]).await? > 0;
            if !over && now < o.end {
                return Ok(Span { on: true, began: first.started_at, ended: Time::ZERO });
            }
            (out.began, out.ended) = (first.started_at, if over { end } else { end.max(o.end) });
        }
        Ok(out)
    }

    /// Tells the station which part of the broadcast belongs to a show, if that has changed.
    async fn tell_part(&self, g: &GivenShow, sh: &Show) -> Result<(i64, i64)> {
        let p = if sh.is_enabled { self.show_span(sh, Time::now()).await?.part() } else { (0, 0) };
        let mut known = self.parts.0.lock().unwrap();
        if known.get(&g.key) != Some(&p) {
            known.insert(g.key.clone(), p);
            self.order(&Order::Part { key: g.key.clone(), from: p.0, to: p.1 });
        }
        Ok(p)
    }

    /// Every second, while other radios listen to our shows.
    async fn watch_given(&self) -> Result<()> {
        let mut ids: Vec<i64> = self.app.hub.clients(self.id).iter().filter_map(|c| c.tag.strip_prefix("shared-")?.parse().ok()).collect();
        ids.sort_unstable();
        ids.dedup();
        for id in ids {
            let Some(g) = self.app.db.get::<GivenShow>(id).await? else {
                // It is no longer shared: who was receiving it receives nothing more.
                self.forget_parts();
                continue;
            };
            if let Some(sh) = self.app.db.get::<Show>(g.show_id).await? {
                self.tell_part(&g, &sh).await?;
            }
        }
        Ok(())
    }

    /// Closes every part. Those that are still good are told again within a second.
    pub fn forget_parts(&self) {
        for (key, _) in self.parts.0.lock().unwrap().drain() {
            self.order(&Order::Part { key, from: 0, to: 0 });
        }
    }
}

// ------------------------------------------------ the radio that takes it

/// The show of another radio that is on now, or about to be.
#[derive(Default)]
pub struct Sharing {
    /// The one it is connected to.
    show: Option<TakenShow>,
    slot: SharedTime,
    asked: Time,
    /// The last answer, and when it came.
    said: Option<SharedView>,
    said_at: Time,
    /// The stream was asked for.
    called: bool,
    /// People hear it.
    open: bool,
    /// What is heard here was heard there that long ago, in seconds.
    late: f64,
    closing: bool,
    /// The other radio took it back.
    gone: bool,
    /// The shows that are over, by the start of their time.
    done: HashMap<i64, Time>,
}

impl Sharing {
    /// When to move to the other radio, and when to come back. No moment: not known yet.
    fn hours(&self, now: Time) -> (Time, Time) {
        let limit = self.slot.end.plus(OVER + self.late);
        let Some(said) = self.said.as_ref().filter(|_| now.since(self.said_at) <= LOST) else {
            // Nobody answers over there: the times that were agreed.
            if now.since(self.slot.start) < LOST && !self.open {
                return (Time::ZERO, limit);
            }
            return (self.slot.start.plus(self.late), self.slot.end.plus(self.late));
        };
        let ago = |s: f64| self.said_at.plus(self.late - s);
        let from = Some(said.began).filter(|b| *b > 0.0).map(ago).filter(|b| *b > self.slot.start.plus(-OVER)).unwrap_or_default();
        match () {
            () if said.on => (from, limit),
            () if !from.is_zero() && said.ended > 0.0 => (from, ago(said.ended)),
            () if self.open => (from, now),
            () => (Time::ZERO, limit),
        }
    }

    fn finish(&mut self, e: &Engine) {
        if let Some(t) = &self.show {
            self.done.insert(t.id, self.slot.start);
        }
        let done = std::mem::take(&mut self.done);
        *self = Sharing { done, ..Default::default() };
        e.order(&Order::Shared(None));
    }
}

impl Engine {
    /// Reads a link for the first time.
    pub async fn take_show(&self, link: &str) -> Result<TakenShow> {
        let mut t = TakenShow { station_id: self.id, link: link.trim().into(), is_enabled: true, created_at: Time::now(), ..Default::default() };
        if !url::Url::parse(&t.link).is_ok_and(|u| matches!(u.scheme(), "http" | "https") && u.path().contains("/api/shared/")) {
            refuse!("this_is_not_the_link_of_a_program");
        }
        let v = self.ask_shared(&t, false).await?.ok_or_else(unshared)?;
        learn(&mut t, v);
        self.app.db.insert(&mut t).await?;
        self.taken.forget();
        Ok(t)
    }

    /// None: the other radio no longer shares it.
    async fn ask_shared(&self, t: &TakenShow, on: bool) -> Result<Option<SharedView>> {
        let st = self.st();
        let page = self.app.url(&format!("/{}", st.short_name));
        let total = self.app.hub.count(self.id).total.to_string();
        let mut q = vec![("station", st.name.as_str()), ("page", &page), ("listeners", &total)];
        if on {
            q.push(("on", "1"));
        }
        let wrong = || said!("this_is_not_the_link_of_a_program");
        let u = url::Url::parse_with_params(&t.link, q).map_err(|_| wrong())?;
        let silent = || said!("the_other_radio_does_not_answer");
        let r = self.app.http.far.get(u).send().await.map_err(|_| silent())?;
        match r.status().as_u16() {
            200 => {}
            404 => return Ok(None),
            _ => return Err(silent()),
        }
        let b = crate::outside::body(r, 1 << 20).await.map_err(|_| silent())?;
        let v: SharedView = serde_json::from_slice(&b).map_err(|_| wrong())?;
        if v.openregia.is_empty() || v.name.is_empty() {
            return Err(wrong());
        }
        if !web(&v.stream) || v.stream.contains([' ', '"', '\r', '\n', '\t']) {
            refuse!("the_other_radio_has_no_stream");
        }
        self.app.check_address(&v.stream).await?;
        Ok(Some(v))
    }

    async fn read_taken(&self) -> Result<Arc<Vec<TakenShow>>> {
        let l = self.taken.get(Duration::from_secs(300), || async {
            Ok(Arc::new(self.app.db.all::<TakenShow>("WHERE station_id = $1 AND is_enabled ORDER BY id", &[&self.id]).await?))
        });
        Ok(l.await)
    }

    /// Makes the station read again the shows it takes.
    pub fn forget_taken(&self) {
        self.taken.forget();
    }

    /// The show of another radio that people are hearing now.
    pub fn shared_on(&self) -> Option<TakenShow> {
        let k = self.sharing.lock().unwrap();
        k.show.clone().filter(|_| k.open)
    }

    /// The same show, from the moment its sound was asked for: its first title comes together with it.
    pub(crate) fn shared_called(&self) -> Option<TakenShow> {
        let k = self.sharing.lock().unwrap();
        k.show.clone().filter(|_| k.called)
    }

    /// Starts over with the process that makes the sound.
    pub(crate) fn shared_reset(&self) {
        *self.sharing.lock().unwrap() = Sharing::default();
        self.parts.0.lock().unwrap().clear();
    }

    /// Every second. It takes no time: what does goes on by itself.
    pub(crate) async fn share(self: &Arc<Self>) {
        self.watch_given().await.noted("the shows for other radios");
        let list = self.read_taken().await.noted("the shows of other radios").unwrap_or_default();
        let now = Time::now();
        let playing = {
            let mut k = self.sharing.lock().unwrap();
            let Some(t) = &k.show else {
                let next = list.iter().find_map(|t| {
                    let fits = |s: &&SharedTime| now > s.start.plus(-EARLY) && now < s.end && k.done.get(&t.id) != Some(&s.start);
                    t.times.iter().find(fits).map(|s| (t.clone(), s.clone()))
                });
                if let Some((t, slot)) = next {
                    tracing::info!(station = self.id, show = t.name, from = t.from, "a program of another radio is about to start");
                    let done = std::mem::take(&mut k.done);
                    *k = Sharing { show: Some(t), slot, late: RESERVE, done, ..Default::default() };
                }
                return;
            };
            if now.since(k.asked) >= ASK {
                let (me, t, open) = (self.clone(), t.clone(), k.open);
                k.asked = now;
                tokio::spawn(async move { me.hear_shared(t, open).await });
            }
            k.called && !k.open
        };
        let playing = playing && self.shared_playing().await > 0.0;

        let mut k = self.sharing.lock().unwrap();
        let Some(t) = k.show.clone() else { return };
        // Somebody may have turned it off.
        let wanted = !k.gone && list.iter().any(|x| x.id == t.id);
        let (from, to) = k.hours(now);
        let over = !to.is_zero() && now > to;
        match () {
            () if k.closing => {}
            () if !k.open && (!wanted || over || now > k.slot.end) => k.finish(self),
            () if !k.called && !from.is_zero() && now >= from => {
                k.called = true;
                self.order(&Order::Shared(Some(t.stream)));
                self.order(&Order::SharedOnAir(true));
            }
            () if playing && !k.open => {
                k.open = true;
                let me = self.clone();
                tokio::spawn(async move {
                    me.app.db.run("UPDATE taken_shows SET aired_at = $1 WHERE id = $2", &[&now, &t.id]).await.noted("a show of another radio");
                    me.shared_title(t).await;
                });
            }
            // The music takes a moment to get ready.
            () if k.open && (!wanted || !to.is_zero() && now > to.plus(-3.0)) => {
                k.closing = true;
                let (me, at) = (self.clone(), if wanted { to } else { now });
                tokio::spawn(async move { me.leave_shared(at).await });
            }
            () => {}
        }
    }

    /// Asks the other radio how it is going.
    async fn hear_shared(&self, t: TakenShow, open: bool) {
        let v = self.ask_shared(&t, open).await;
        let playing = if open { self.shared_playing().await } else { 0.0 };
        let mut k = self.sharing.lock().unwrap();
        if k.show.as_ref().is_none_or(|s| s.id != t.id) {
            return;
        }
        match v {
            Ok(Some(v)) => {
                // The same second, there and here. Otherwise the line has just come back.
                let late = v.heard - playing;
                if v.heard > 0.0 && playing > 0.0 && late > 0.5 && late < 4.0 * RESERVE {
                    k.late = late;
                }
                (k.said, k.said_at) = (Some(v), Time::now());
            }
            Ok(None) => k.gone = true,
            Err(_) => {}
        }
    }

    /// For how many seconds the sound of the other radio has been coming, since it last connected.
    async fn shared_playing(&self) -> f64 {
        self.sound().await.map_or(0.0, |s| s.shared_playing)
    }

    /// Comes back to the music of this radio, with a track chosen now.
    async fn leave_shared(&self, at: Time) {
        {
            let mut d = self.deck.lock().await;
            self.clear_auto(&d, true).await;
            self.fill(&mut d).await;
        }
        self.order(&Order::Refresh);
        self.wait_prepared().await;
        sleep(base::time::seconds(at.since(Time::now()))).await;
        self.order(&Order::SharedOnAir(false));
        sleep(Duration::from_secs(4)).await; // the end of the transition
        self.sharing.lock().unwrap().finish(self);
    }

    /// Writes what the other radio is playing, when it does not say it: a show without titles gets its own name.
    async fn shared_title(self: &Arc<Self>, t: TakenShow) {
        sleep(Duration::from_millis(1500)).await;
        let silent = self.deck.lock().await.now.as_ref().is_none_or(|n| n.item != 0) && !self.is_live();
        if silent && self.shared_on().is_some_and(|s| s.id == t.id) {
            self.feedback(None, vec![("title".into(), t.name), ("artist".into(), t.from)].into_iter().collect()).await;
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn sharing(now: Time) -> Sharing {
        let slot = SharedTime { start: now.plus(-60.0), end: now.plus(600.0) };
        Sharing { show: Some(TakenShow::default()), slot, late: 8.0, said_at: now, ..Default::default() }
    }

    #[test]
    fn it_moves_when_the_show_really_begins() {
        let now = Time::now();
        let mut k = sharing(now);
        k.said = Some(SharedView::default());
        assert_eq!(k.hours(now), (Time::ZERO, k.slot.end.plus(OVER + 8.0)), "the host is late");
        k.said = Some(SharedView { on: true, began: 3.0, ..Default::default() });
        assert_eq!(k.hours(now).0, now.plus(5.0), "heard here eight seconds later than there");
        k.said = Some(SharedView { on: true, began: 4000.0, ..Default::default() });
        assert_eq!(k.hours(now).0, Time::ZERO, "that was another time");
        k.said = Some(SharedView { began: 500.0, ended: 2.0, ..Default::default() });
        assert_eq!(k.hours(now), (now.plus(-492.0), now.plus(6.0)));
        k.open = true;
        k.said = Some(SharedView::default());
        assert_eq!(k.hours(now), (Time::ZERO, now), "it stopped, and does not say when");
    }

    #[test]
    fn without_an_answer_the_clock_decides() {
        let now = Time::now();
        let mut k = sharing(now);
        assert_eq!(k.hours(now), (k.slot.start.plus(8.0), k.slot.end.plus(8.0)));
        k.slot.start = now.plus(-5.0);
        assert_eq!(k.hours(now).0, Time::ZERO, "it may still answer");
    }

    #[test]
    fn only_the_show_is_given() {
        let t = Time::from_unix(1_000_000);
        assert_eq!(Span::default().part(), (0, 0));
        assert_eq!(Span { on: true, began: t, ended: Time::ZERO }.part(), (1_000_001_000, 0));
        assert_eq!(Span { on: false, began: t, ended: t.plus(60.0) }.part(), (1_000_001_000, 1_000_061_000));
        assert_eq!(Span { on: false, began: t, ended: Time::ZERO }.part(), (0, 0));
    }
}
