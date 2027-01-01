//! The team's board. Everybody sees what is written there, and who has to act also gets a message: on Telegram if they connected it, or else
//! by email.

use crate::live::dj_name;
use crate::month_post::month_name;
use crate::shifts::Turn;
use crate::{App, Noted, Result, can_station, either};
use base::{Time, i18n};
use data::{BoardItem, DjChat, Streamer, TelegramChat, User};
use jiff::ZonedDateTime;
use jiff::civil::Date;
use serde::Serialize;
use std::collections::HashSet;

/// Things that are not done, in a station.
pub const OPEN: i64 = 500;
/// Of the day something is due: when who has to do it is reminded.
const HOUR: i8 = 9;

/// Somebody who can be asked to do something.
#[derive(Clone, Debug, Serialize)]
pub struct Person {
    /// Without an account.
    pub dj: bool,
    pub id: i64,
    pub name: String,
    /// How a message reaches them: telegram, email or nothing.
    pub by: &'static str,
}

/// What begins a message, in a language.
enum Head {
    /// Somebody asks.
    Asks,
    Morning,
}

/// The name of a person. Who has none is called like the first half of their address: the rest is nobody's business.
pub fn called(u: &User) -> &str {
    either(&u.name, u.email.split('@').next().unwrap_or_default())
}

/// The account that goes live from the browser with this DJ. 0: they are a DJ of their own.
fn of_account(d: &Streamer) -> i64 {
    d.username.strip_prefix("studio-").and_then(|n| n.parse().ok()).unwrap_or(0)
}

/// The one that begins after now: who is at work is handing over. Those of who writes do not count.
fn next_turn<'a>(l: &'a [Turn], now: Time, own: &[i64]) -> Option<&'a Turn> {
    l.iter().find(|t| t.start > now && !own.contains(&t.dj))
}

/// It is time to remind somebody: in the morning of that day, or later if the server was off.
fn due(x: &BoardItem, now: &ZonedDateTime) -> bool {
    let today = now.date().to_string();
    !x.day.is_empty() && x.done_at.is_none() && x.reminded < x.day && (x.day < today || x.day == today && now.hour() >= HOUR)
}

impl App {
    /// Those who work on a station, by name.
    pub async fn board_people(&self, station: i64) -> Result<Vec<Person>> {
        let (mut with, mut djs) = (HashSet::new(), HashSet::new());
        if self.has_telegram() {
            with.extend(self.db.list::<i64>("SELECT user_id FROM telegram_chats WHERE alerts", &[]).await?);
            djs.extend(self.db.list::<i64>("SELECT streamer_id FROM dj_chats WHERE station_id = $1", &[&station]).await?);
        }
        let (mail, mut out) = (self.settings().mail_ready(), vec![]);
        for u in self.users("ORDER BY id", &[]).await?.iter().filter(|u| can_station(u, station, "view")) {
            let by = if with.contains(&u.id) {
                "telegram"
            } else if mail {
                "email"
            } else {
                ""
            };
            out.push(Person { dj: false, id: u.id, name: called(u).into(), by });
        }
        for d in self.db.all::<Streamer>("WHERE station_id = $1 AND is_active ORDER BY id", &[&station]).await?.iter().filter(|d| of_account(d) == 0) {
            out.push(Person { dj: true, id: d.id, name: dj_name(d).into(), by: if djs.contains(&d.id) { "telegram" } else { "" } });
        }
        out.sort_by_key(|p| p.name.to_lowercase());
        Ok(out)
    }

    /// Writes to who has to act. For the next shift it is who goes on air next, when somebody has shifts, and never who wrote it: `by_dj`
    /// says which DJ without an account did.
    pub async fn tell_board(&self, x: &BoardItem, by_dj: i64) -> Result<()> {
        let (mut user, mut dj) = (x.user_id, x.streamer_id);
        if x.kind == "shift" && user.is_none() && dj.is_none() {
            let now = Time::now();
            let sql = "SELECT id FROM streamers WHERE station_id = $1 AND (id = $2 OR username = 'studio-' || $3::int8)";
            let own: Vec<i64> = self.db.list(sql, &[&x.station_id, &by_dj, &x.by_id]).await?;
            let turns = self.turns(x.station_id, 0, now, now.days(14)).await?;
            let Some(t) = next_turn(&turns, now, &own) else { return Ok(()) };
            dj = Some(t.dj);
        }
        if let Some(id) = dj {
            let Some(d) = self.db.get::<Streamer>(id).await? else { return Ok(()) };
            let u = of_account(&d);
            if u != 0 {
                (user, dj) = (Some(u), None);
            }
        }
        match (user, dj) {
            (Some(u), _) if u != x.by_id => self.board_to_user(x, u, Head::Asks).await,
            (_, Some(d)) => self.board_to_dj(x, d, Head::Asks).await,
            _ => Ok(()),
        }
    }

    fn board_head(&self, x: &BoardItem, lang: &str, head: &Head) -> String {
        let id = match head {
            Head::Morning => "you_have_something_to_do_today",
            Head::Asks if x.kind == "shift" => "name_hands_over_to_you",
            Head::Asks => "name_gives_you_something_to_do",
        };
        i18n::t(lang, id, &[("name", x.by_name.clone()), ("station", self.engine(x.station_id).st().name.clone())])
    }

    async fn board_to_user(&self, x: &BoardItem, id: i64, head: Head) -> Result<()> {
        let Some(u) = self.user_by_id(id).await? else { return Ok(()) };
        let about = self.board_about(x).await?;
        let page = format!("/station/{}/board", self.engine(x.station_id).st().uuid);
        let l: Vec<TelegramChat> = if self.has_telegram() { self.db.all("WHERE user_id = $1 AND alerts", &[&id]).await? } else { vec![] };
        if !l.is_empty() {
            let (me, x) = (self.arc(), x.clone());
            let who = l.into_iter().map(|c| (either(&u.locale, &c.locale).to_string(), c)).map(|(l, c)| (c, l)).collect();
            tokio::spawn(async move {
                me.tell_all(who, |lang| format!("📌 {}\n\n{}", me.board_head(&x, lang, &head), me.board_text(&x, &about, &page, lang))).await;
            });
        } else if self.settings().mail_ready() {
            let lang = either(&u.locale, &self.settings().locale).to_string();
            let (subject, text) = (self.board_head(x, &lang, &head), self.board_text(x, &about, &page, &lang));
            let me = self.arc();
            tokio::spawn(async move { me.send_mail(&[&u.email], &subject, &text).await.noted("a message of the board did not leave") });
        }
        Ok(())
    }

    async fn board_to_dj(&self, x: &BoardItem, id: i64, head: Head) -> Result<()> {
        let about = self.board_about(x).await?;
        let page = format!("/{}/dj", self.engine(x.station_id).st().short_name);
        for c in self.db.all::<DjChat>("WHERE streamer_id = $1", &[&id]).await? {
            let text = format!("📌 {}\n\n{}", self.board_head(x, &c.locale, &head), self.board_text(x, &about, &page, &c.locale));
            let me = self.arc();
            tokio::spawn(async move { me.tell_dj(&c, &text).await });
        }
        Ok(())
    }

    /// The track or the episode it is about.
    async fn board_about(&self, x: &BoardItem) -> Result<String> {
        let (sql, id, sign) = match (x.media_id, x.episode_id) {
            (Some(m), _) => ("SELECT concat_ws(' – ', nullif(artist, ''), coalesce(nullif(title, ''), path)) FROM media WHERE id = $1", m, "🎵"),
            (_, Some(e)) => ("SELECT coalesce(title, '') FROM episodes WHERE id = $1", e, "🎙"),
            _ => return Ok(String::new()),
        };
        Ok(self.db.list::<String>(sql, &[&id]).await?.pop().map(|s| format!("\n{sign} {s}")).unwrap_or_default())
    }

    /// What was written, with the day, what it is about and where to see it.
    fn board_text(&self, x: &BoardItem, about: &str, page: &str, lang: &str) -> String {
        let mut s = format!("{}{about}", x.text);
        if let Ok(d) = x.day.parse::<Date>() {
            s += &format!("\n📅 {}", i18n::t(lang, "by_day", &[("day", month_name(lang, &x.day[..7], d.day()))]));
        }
        let page = self.url(page);
        if !page.starts_with('/') {
            s += &format!("\n\n{page}"); // otherwise nobody said yet where this station is
        }
        s.trim().into()
    }

    /// Runs every ten minutes.
    pub(crate) async fn remind_board(&self) -> Result<()> {
        let sql = "WHERE done_at IS NULL AND day <> '' AND reminded < day AND day <= $1 AND (user_id IS NOT NULL OR streamer_id IS NOT NULL) ORDER BY id LIMIT 200";
        let last = Time::now().plus(14.0 * 3600.0).at(&jiff::tz::TimeZone::UTC).date().to_string();
        for x in self.db.all::<BoardItem>(sql, &[&last]).await? {
            if !due(&x, &Time::now().at(&self.engine(x.station_id).zone())) {
                continue;
            }
            self.db.run("UPDATE board_items SET reminded = day WHERE id = $1", &[&x.id]).await?;
            match (x.user_id, x.streamer_id) {
                (Some(u), _) => self.board_to_user(&x, u, Head::Morning).await?,
                (_, Some(d)) => self.board_to_dj(&x, d, Head::Morning).await?,
                _ => {}
            }
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use jiff::tz::TimeZone;

    fn at(s: &str) -> Time {
        Time::parse(s).unwrap()
    }

    #[test]
    fn when_somebody_is_reminded() {
        let zone = TimeZone::get("Europe/Rome").unwrap();
        let x = BoardItem { day: "2026-07-02".into(), ..Default::default() };
        for (now, want) in [
            ("2026-07-01T20:00:00Z", false),
            ("2026-07-02T06:59:00Z", false),
            ("2026-07-02T07:01:00Z", true),
            ("2026-07-03T00:00:00Z", true), // the server was off
        ] {
            assert_eq!(due(&x, &at(now).at(&zone)), want, "{now}");
        }
        let now = at("2026-07-02T10:00:00Z").at(&zone);
        for x in [
            BoardItem { reminded: "2026-07-02".into(), ..x.clone() },
            BoardItem { done_at: Some(at("2026-07-01T10:00:00Z")), ..x.clone() },
            BoardItem { day: String::new(), ..x.clone() },
        ] {
            assert!(!due(&x, &now));
        }
        assert!(due(&BoardItem { reminded: "2026-07-01".into(), ..x }, &now)); // it was moved to a later day
    }

    #[test]
    fn who_goes_on_air_next() {
        let now = at("2026-07-02T10:00:00Z");
        let turn = |dj, hours: f64| Turn { dj, start: now.plus(hours * 3600.0), end: now.plus(hours * 3600.0 + 3600.0), ..Default::default() };
        let l = [turn(1, -0.5), turn(2, 0.5), turn(3, 1.5)];
        let who = |own: &[i64]| next_turn(&l, now, own).map(|t| t.dj);
        assert_eq!((who(&[]), who(&[2]), who(&[2, 3])), (Some(2), Some(3), None));
    }

    #[test]
    fn what_people_are_called() {
        let u = |name: &str| User { name: name.into(), email: "anna@example.test".into(), ..Default::default() };
        assert_eq!((called(&u("")), called(&u("Anna B"))), ("anna", "Anna B"));
        let d = |s: &str| of_account(&Streamer { username: s.into(), ..Default::default() });
        assert_eq!((d("studio-12"), d("studio-x"), d("anna")), (12, 0, 0));
    }
}
