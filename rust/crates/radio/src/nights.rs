//! Events: nights, concerts and special shows on the public page. One that goes on air is also in the schedule, and among the times of the DJ
//! who is live.

use crate::push::PushMessage;
use crate::shifts::{ics, ics_line};
use crate::{App, Noted, Result, either, hash_token, one_line, refuse, short, text, token};
use base::{Time, i18n, note};
use data::{Event, PushSub, ScheduleItem, Station, Tx};
use jiff::tz::TimeZone;
use std::collections::HashMap;
use std::path::PathBuf;
use std::sync::atomic::{AtomicI64, Ordering::SeqCst};

/// Days after the end: then who will be there is forgotten, and only how many they were stays.
const FORGET: i64 = 7;

/// What a browser asked to be told about.
#[derive(Clone, Copy, Debug, PartialEq)]
pub enum Follows {
    Show,
    Event,
}

impl Follows {
    pub(crate) fn column(self) -> &'static str {
        if self == Follows::Show { "shows" } else { "events" }
    }
}

pub(crate) const FOLLOWS_NOTHING: &str = "coalesce(shows, '[]') IN ('[]', 'null') AND coalesce(events, '[]') IN ('[]', 'null')";

/// When the next reminder has to leave. 0: look at all of them.
#[derive(Default)]
pub(crate) struct Reminders(AtomicI64);

fn minute(t: Time) -> Time {
    Time::from_unix(t.unix().div_euclid(60) * 60)
}

/// Puts an event in order before it is saved.
pub fn check(v: &mut Event) -> Result<()> {
    let line = |s: &str, n| short(&one_line(s), n);
    (v.title, v.place, v.address) = (line(&v.title, 120), line(&v.place, 120), line(&v.address, 250));
    v.text = text::clean(&v.text).trim().into();
    (v.starts_at, v.ends_at) = (minute(v.starts_at), minute(v.ends_at));
    v.remind = v.remind.clamp(0, 7 * 24 * 60);
    if !v.on_air {
        v.streamer_id = None;
    }
    let long = v.ends_at.since(v.starts_at);
    let year = v.starts_at.at(&TimeZone::UTC).year();
    if v.title.is_empty() {
        refuse!("give_the_event_a_title");
    } else if v.text.chars().count() > 5000 {
        refuse!("the_text_is_too_long");
    } else if !(2000..=2100).contains(&year) {
        refuse!("when_does_the_event_start");
    } else if long <= 0.0 {
        refuse!("the_event_ends_before_it_starts");
    } else if long > 31.0 * 86400.0 {
        refuse!("an_event_lasts_at_most_a_month");
    } else if v.on_air && long >= 86400.0 {
        refuse!("on_air_an_event_lasts_less_than_a_day");
    }
    if v.remind_at() > Time::now() {
        v.reminded_at = None; // moved to another day: there is time again
    }
    Ok(())
}

/// Gives the DJ of an event its time in the schedule, and takes back the one it had.
pub async fn give_slot(tx: &Tx, v: &Event, zone: &TimeZone) -> Result<()> {
    tx.run("DELETE FROM schedule_items WHERE event_id = $1", &[&v.id]).await?;
    if v.on_air && v.streamer_id.is_some() && !v.canceled && v.is_enabled {
        tx.insert(&mut slot(v, zone)).await?;
    }
    Ok(())
}

fn slot(v: &Event, zone: &TimeZone) -> ScheduleItem {
    let (from, to) = (v.starts_at.at(zone), v.ends_at.at(zone));
    let clock = |t: &jiff::ZonedDateTime| t.hour() as i64 * 100 + t.minute() as i64;
    let day = from.date().to_string();
    ScheduleItem {
        event_id: Some(v.id),
        streamer_id: v.streamer_id,
        start_time: clock(&from),
        end_time: clock(&to),
        start_date: day.clone(),
        end_date: day,
        ..Default::default()
    }
}

/// When and where, in a few words: "Tomorrow, 9:00 PM, Blue Room". Without `now` it says the date.
pub fn line(v: &Event, lang: &str, zone: &TimeZone, now: Option<Time>) -> String {
    const DAYS: [&str; 7] = ["monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"];
    let from = v.starts_at.at(zone);
    let far = now.map(|n| n.at(zone).date().duration_until(from.date()).as_hours() / 24);
    let day = match far {
        Some(0) => note("today", &[]),
        Some(1) => note("tomorrow", &[]),
        Some(2..=6) => note(DAYS[from.date().weekday().to_monday_zero_offset() as usize], &[]),
        _ => from.date().to_string(),
    };
    let when = i18n::t(lang, "day_at_time", &[("day", day), ("time", i18n::clock(&from.strftime("%H:%M").to_string()))]);
    if v.place.is_empty() { when } else { format!("{when}, {}", v.place) }
}

impl App {
    pub fn event_art(&self, id: i64) -> PathBuf {
        self.path("art/event").join(format!("{id}.jpg"))
    }

    /// Notes that somebody will be there, or that they will not. Who has no key gets one.
    pub async fn goes(&self, v: &Event, key: &str, on: bool) -> Result<String> {
        if !on {
            self.db.run("DELETE FROM event_goings WHERE event_id = $1 AND key_hash = $2", &[&v.id, &hash_token(key)]).await?;
            return Ok(key.into());
        }
        let key = if (20..=64).contains(&key.len()) { key.to_string() } else { token(18) };
        let sql = "INSERT INTO event_goings (event_id, key_hash, created_at) VALUES ($1, $2, now()) ON CONFLICT DO NOTHING";
        self.db.run(sql, &[&v.id, &hash_token(&key)]).await?;
        Ok(key)
    }

    /// Fills in how many people will be at each event.
    pub async fn count_going(&self, l: &mut [Event]) -> Result<()> {
        let ids: Vec<i64> = l.iter().map(|v| v.id).collect();
        let sql = "SELECT event_id, count(*) FROM event_goings WHERE event_id = ANY($1) GROUP BY event_id";
        let n: HashMap<i64, i64> = self.db.rows(sql, &[&ids]).await?.iter().map(|r| (r.get(0), r.get(1))).collect();
        l.iter_mut().for_each(|v| v.going = v.went + n.get(&v.id).copied().unwrap_or(0));
        Ok(())
    }

    /// Makes the next minute look at the reminders again.
    pub fn events_changed(&self) {
        self.reminders.0.store(0, SeqCst);
    }

    /// Sends the reminders. It runs every minute, and looks at the database only when there is one to send, or once an hour.
    pub(crate) async fn alert_events(&self) -> Result<()> {
        let now = Time::now();
        if self.reminders.0.load(SeqCst) > now.unix() {
            return Ok(());
        }
        let hour = now.unix() + 3600;
        self.reminders.0.store(hour, SeqCst); // before looking: who changes an event meanwhile puts it back to zero
        let l: Vec<Event> = self.db.all("WHERE reminded_at IS NULL", &[]).await.inspect_err(|_| self.events_changed())?;
        let mut next = hour;
        for v in l {
            let at = v.remind_at();
            if at > now {
                next = next.min(at.unix());
                continue;
            }
            if self.db.run("UPDATE events SET reminded_at = $2 WHERE id = $1 AND reminded_at IS NULL", &[&v.id, &now]).await? == 0 {
                continue;
            }
            let e = self.engine(v.station_id);
            let st = e.st();
            if v.remind > 0 && v.is_enabled && !v.canceled && v.starts_at > now && st.enable_public_page {
                let (a, zone) = (self.arc(), e.zone());
                tokio::spawn(async move { a.tell_event(&st, &v, |lang| line(&v, lang, &zone, Some(now))).await.noted("the reminder of an event") });
            }
        }
        let _ = self.reminders.0.compare_exchange(hour, next, SeqCst, SeqCst);
        Ok(())
    }

    async fn tell_event(&self, st: &Station, v: &Event, body: impl Fn(&str) -> String) -> Result<()> {
        let message = |lang: &str| PushMessage {
            title: v.title.clone(),
            body: body(lang),
            icon: format!("/api/public/{}/agenda/{}/art.jpg", st.short_name, v.id),
            url: format!("/{}/event/{}", st.short_name, v.id),
            tag: format!("event-{}", v.id),
            life: v.starts_at.since(Time::now()).max(1800.0) as i64,
            ..Default::default()
        };
        self.push_to(st.id, Follows::Event, v.id, message).await
    }

    /// Tells who had asked for the reminder.
    pub fn event_canceled(&self, v: Event) {
        let e = self.engine(v.station_id);
        let st = e.st();
        if st.enable_public_page && v.is_enabled && v.ends_at > Time::now() {
            let (a, zone) = (self.arc(), e.zone());
            tokio::spawn(async move {
                let body = |lang: &str| i18n::t(lang, "canceled_when", &[("when", line(&v, lang, &zone, Some(Time::now())))]);
                a.tell_event(&st, &v, body).await.noted("an event that was canceled")
            });
        }
    }

    /// Tells them that it has another time or another place, or that it is on again.
    pub fn event_moved(&self, v: Event) {
        let e = self.engine(v.station_id);
        let st = e.st();
        if st.enable_public_page && v.is_enabled && !v.canceled && v.starts_at > Time::now() {
            let (a, zone) = (self.arc(), e.zone());
            tokio::spawn(async move {
                let body = |lang: &str| i18n::t(lang, "changed_now_when", &[("when", line(&v, lang, &zone, Some(Time::now())))]);
                a.tell_event(&st, &v, body).await.noted("an event that moved")
            });
        }
    }

    /// Writes again the times of the DJs of the events that are still to come: they follow the clock of the station, which has changed, and
    /// an event begins at the same instant as before.
    pub async fn move_event_slots(&self, station: i64) -> Result<()> {
        let zone = self.engine(station).zone();
        let tx = self.db.begin().await?;
        for v in tx.all::<Event>("WHERE station_id = $1 AND streamer_id IS NOT NULL AND ends_at > now()", &[&station]).await? {
            give_slot(&tx, &v, &zone).await?;
        }
        Ok(tx.commit().await?)
    }

    /// Sends a message to everybody who follows something, each in their own language.
    pub(crate) async fn push_to(&self, station: i64, what: Follows, id: i64, message: impl Fn(&str) -> PushMessage) -> Result<()> {
        let sql = format!("WHERE station_id = $1 AND {} @> to_jsonb($2::int8)", what.column());
        let subs = self.db.all::<PushSub>(&sql, &[&station, &id]).await?;
        let all = subs.into_iter().map(|s| {
            let m = message(&s.locale);
            async move { (s.id, self.send_push(&s, &m).await) }
        });
        let done = crate::push::some_at_once(all).await;
        let gone: Vec<i64> = done.iter().filter(|(_, r)| matches!(r, Ok(true))).map(|(id, _)| *id).collect();
        if !gone.is_empty() {
            self.db.run("DELETE FROM push_subs WHERE id = ANY ($1)", &[&gone]).await?;
        }
        if !done.is_empty() {
            let sent = done.iter().filter(|(_, r)| matches!(r, Ok(false))).count();
            tracing::info!(station, about = message("en").tag, sent, gone = gone.len(), "alerts sent");
        }
        Ok(())
    }

    /// Forgets who had asked for the reminder of an event that is over or is not there any more. Until then they stay, because it may still be
    /// canceled.
    async fn forget_reminders(&self) -> Result<()> {
        let sql =
            "UPDATE push_subs p SET events = coalesce((SELECT jsonb_agg(e.id ORDER BY e.id) FROM events e WHERE p.events @> to_jsonb(e.id) AND e.ends_at > now()), '[]')
            WHERE EXISTS (SELECT 1 FROM jsonb_array_elements(CASE WHEN jsonb_typeof(p.events) = 'array' THEN p.events ELSE '[]' END) x
                WHERE NOT EXISTS (SELECT 1 FROM events e WHERE to_jsonb(e.id) = x AND e.ends_at > now()))";
        self.db.run(sql, &[]).await?;
        self.db.run(&format!("DELETE FROM push_subs WHERE {FOLLOWS_NOTHING}"), &[]).await?;
        Ok(())
    }

    /// Removes what an event leaves behind.
    pub async fn drop_event(&self, id: i64) -> Result<()> {
        self.discard_local(&self.event_art(id)).await;
        self.forget_reminders().await
    }

    /// Forgets who was at the events that are over, and keeps how many.
    pub(crate) async fn tend_events(&self) -> Result<()> {
        self.forget_reminders().await?;
        let sql = "WITH gone AS (DELETE FROM event_goings g USING events e WHERE e.id = g.event_id AND e.ends_at < $1 RETURNING g.event_id)
            UPDATE events SET went = went + n FROM (SELECT event_id, count(*) AS n FROM gone GROUP BY event_id) x WHERE events.id = x.event_id";
        self.db.run(sql, &[&Time::now().days(-FORGET)]).await?;
        Ok(())
    }
}

// ---------------------------------------------------------------- the file for the calendar

/// An event for the calendar of whoever opens it (RFC 5545).
pub fn calendar(st: &Station, v: &Event, page: &str) -> String {
    let at = |t: Time| t.at(&TimeZone::UTC).strftime("%Y%m%dT%H%M%SZ").to_string();
    let place = [&*v.place, &*v.address].into_iter().filter(|s| !s.is_empty()).collect::<Vec<_>>().join(", ");
    let mut out = String::new();
    let mut add = |k: &str, v: &str| ics_line(&mut out, &format!("{k}:{v}"));
    add("BEGIN", "VCALENDAR");
    add("VERSION", "2.0");
    add("PRODID", "-//OpenRegia//Events//EN");
    add("METHOD", "PUBLISH");
    add("BEGIN", "VEVENT");
    add("UID", &format!("{}-{}", st.uuid, v.id));
    add("DTSTAMP", &at(Time::now()));
    add("DTSTART", &at(v.starts_at));
    add("DTEND", &at(v.ends_at));
    add("STATUS", if v.canceled { "CANCELLED" } else { "CONFIRMED" });
    add("SUMMARY", &ics(&v.title));
    add("DESCRIPTION", &ics(format!("{}\n\n{page}", v.text).trim()));
    add("URL", page);
    if !place.is_empty() || v.on_air {
        add("LOCATION", &ics(either(&place, &st.name)));
    }
    add("END", "VEVENT");
    add("END", "VCALENDAR");
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    fn at(s: &str) -> Time {
        Time::parse(s).unwrap()
    }

    #[test]
    fn when_and_where() {
        base::i18n::load(std::path::Path::new("../../../locales"));
        let zone = TimeZone::get("Europe/Rome").unwrap();
        let mut v = Event { starts_at: at("2026-12-31T20:30:00Z"), place: "Blue Room".into(), ..Default::default() };
        let now = |s: &str| Some(at(s));
        for (t, want) in [
            (now("2026-12-31T08:00:00Z"), "Today, 9:30 PM, Blue Room"),
            (now("2026-12-30T22:30:00Z"), "Tomorrow, 9:30 PM, Blue Room"),
            (now("2026-12-30T23:30:00Z"), "Today, 9:30 PM, Blue Room"),
            (now("2026-12-26T12:00:00Z"), "Thursday, 9:30 PM, Blue Room"),
            (now("2026-12-20T12:00:00Z"), "2026-12-31, 9:30 PM, Blue Room"),
            (None, "2026-12-31, 9:30 PM, Blue Room"),
        ] {
            assert_eq!(line(&v, "en", &zone, t), want);
        }
        v.place.clear();
        assert_eq!(line(&v, "it", &zone, now("2026-12-31T08:00:00Z")), "Oggi, 21:30");
    }

    #[test]
    fn the_time_of_the_dj_in_the_schedule() {
        let zone = TimeZone::get("Europe/Rome").unwrap();
        let v = Event { id: 7, streamer_id: Some(3), starts_at: at("2026-07-01T22:30:00Z"), ends_at: at("2026-07-02T01:30:00Z"), ..Default::default() };
        let s = slot(&v, &zone);
        assert_eq!((s.start_time, s.end_time, &*s.start_date, &*s.end_date), (30, 330, "2026-07-02", "2026-07-02"));
        assert_eq!((s.event_id, s.streamer_id), (Some(7), Some(3)));
        let l = [s];
        let inside = |t: &str| base::schedule::active(&l, &at(t).at(&zone));
        assert!(inside("2026-07-01T22:31:00Z") && inside("2026-07-02T01:00:00Z") && !inside("2026-07-02T23:00:00Z") && !inside("2026-06-30T23:00:00Z"));
    }

    #[test]
    fn an_event_makes_sense() {
        let good = Event { title: " A \n night ".into(), starts_at: at("2026-07-01T20:30:40Z"), ends_at: at("2026-07-01T23:00:00Z"), ..Default::default() };
        let mut v = good.clone();
        check(&mut v).unwrap();
        assert_eq!((&*v.title, v.starts_at), ("A   night", at("2026-07-01T20:30:00Z")));
        let bad = |f: &dyn Fn(&mut Event)| {
            let mut v = good.clone();
            f(&mut v);
            assert!(check(&mut v).is_err());
        };
        bad(&|v| v.title = "\n".into());
        bad(&|v| v.ends_at = v.starts_at);
        bad(&|v| v.ends_at = v.starts_at.days(32));
        bad(&|v| (v.on_air, v.ends_at) = (true, v.starts_at.days(1)));
        bad(&|v| v.starts_at = Time::default());
        bad(&|v| v.text = "x".repeat(5001));
    }

    #[test]
    fn a_file_for_the_calendar() {
        let st = Station { uuid: "u".into(), name: "Radio, one".into(), ..Default::default() };
        let v = Event {
            id: 4,
            title: "Jazz; in the yard".into(),
            text: "è ".repeat(80),
            starts_at: at("2026-07-01T20:30:00Z"),
            ends_at: at("2026-07-01T23:00:00Z"),
            on_air: true,
            ..Default::default()
        };
        let s = calendar(&st, &v, "https://radio.example/a/event/4");
        assert!(s.starts_with("BEGIN:VCALENDAR\r\n") && s.ends_with("END:VCALENDAR\r\n"));
        assert!(s.split("\r\n").all(|l| l.len() <= 75), "{s}");
        let whole = s.replace("\r\n ", "");
        for x in ["SUMMARY:Jazz\\; in the yard", "DTSTART:20260701T203000Z", "LOCATION:Radio\\, one", "\\n\\nhttps://radio.example/a/event/4", "UID:u-4"] {
            assert!(whole.contains(x), "{x}: {whole}");
        }
    }
}
