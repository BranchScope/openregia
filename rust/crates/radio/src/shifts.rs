//! The shifts of the DJs: the times they see in their own calendar, the reminders, and who takes the place of whom.

use crate::live::dj_name;
use crate::{App, Noted, Result, one_line, refuse, short};
use base::i18n::{self, clock};
use base::schedule::{between, current};
use data::{DjChat, ScheduleItem, Shift, Streamer, Time};
use hmac::{Hmac, KeyInit, Mac};
use jiff::ToSpan;
use serde::Serialize;
use sha2::Sha256;
use std::collections::HashMap;

/// A shift as it will really be.
#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct Turn {
    pub start: Time,
    pub end: Time,
    pub dj: i64,
    pub name: String,
    /// Whose place it is, when it is not theirs.
    #[serde(rename = "for")]
    pub instead: String,
    /// The request for somebody to take it, still open.
    pub asking: i64,
    pub note: String,
}

/// Two starts closer than fifteen minutes are the same shift: times of the week may have been moved a little.
fn same(a: Time, b: Time) -> bool {
    a.since(b).abs() < 900.0
}

impl App {
    /// The shifts of a station that changed hands, or look for somebody.
    async fn swaps(&self, station: i64, from: Time) -> Result<Vec<Shift>> {
        Ok(self.db.all("WHERE station_id = $1 AND until > $2 ORDER BY start, id", &[&station, &from]).await?)
    }

    pub(crate) async fn djs(&self, station: i64) -> Result<Vec<Streamer>> {
        let mut l: Vec<Streamer> = self.db.all("WHERE station_id = $1 AND is_active ORDER BY id", &[&station]).await?;
        self.with_hours(&mut l).await?;
        Ok(l)
    }

    /// Adds to some DJs the times when they can go live.
    pub async fn with_hours(&self, l: &mut [Streamer]) -> Result<()> {
        let ids: Vec<i64> = l.iter().map(|d| d.id).collect();
        for s in self.db.all::<ScheduleItem>("WHERE streamer_id = ANY($1) ORDER BY id", &[&ids]).await? {
            l.iter_mut().filter(|d| Some(d.id) == s.streamer_id).for_each(|d| d.schedule.push(s.clone()));
        }
        Ok(())
    }

    /// The shifts of a DJ, or of everybody with 0, with the changes in place.
    pub async fn turns(&self, station: i64, dj: i64, from: Time, to: Time) -> Result<Vec<Turn>> {
        let zone = self.engine(station).zone();
        let djs = self.djs(station).await?;
        let names: HashMap<i64, &str> = djs.iter().map(|d| (d.id, dj_name(d))).collect();
        let swaps = self.swaps(station, from).await?;
        let mut out = vec![];
        for d in &djs {
            for (_, s) in between(&d.schedule, &from.at(&zone), &to.at(&zone)).into_iter().filter(|s| !s.1.point) {
                let mut t = Turn { start: s.start, end: s.end, dj: d.id, name: names[&d.id].into(), ..Default::default() };
                if let Some(x) = swaps.iter().find(|x| x.streamer_id == d.id && same(x.start, s.start)) {
                    match x.taken_by.and_then(|by| Some((by, *names.get(&by)?))) {
                        Some((by, name)) => (t.dj, t.instead) = (by, std::mem::replace(&mut t.name, name.into())),
                        None => (t.asking, t.note) = (x.id, x.note.clone()),
                    }
                }
                if dj == 0 || t.dj == dj {
                    out.push(t);
                }
            }
        }
        out.sort_by_key(|t| t.start);
        Ok(out)
    }

    /// Whether it is the time of a DJ, counting who took whose place.
    pub async fn on_shift(&self, station: i64, s: &Streamer, at: Time) -> Result<bool> {
        let swaps = self.swaps(station, at.plus(-60.0)).await?;
        if swaps.iter().any(|x| x.taken_by == Some(s.id) && at >= x.start && at < x.end) {
            return Ok(true);
        }
        let now = current(&s.schedule, &at.at(&self.engine(station).zone()));
        Ok(now.is_some_and(|(_, o)| !swaps.iter().any(|x| x.streamer_id == s.id && x.taken_by.is_some() && same(x.start, o.start))))
    }

    /// Looks for somebody who can take a shift.
    pub async fn ask_swap(&self, d: &Streamer, start: Time, text: &str) -> Result<()> {
        if start < Time::now() {
            refuse!("this_shift_has_already_started");
        }
        let l = self.turns(d.station_id, d.id, start.plus(-60.0), start.plus(60.0)).await?;
        let Some(t) = l.into_iter().find(|t| same(t.start, start) && t.instead.is_empty() && t.asking == 0) else {
            refuse!("this_shift_is_not_there_any_more");
        };
        let mut x = Shift {
            station_id: d.station_id,
            streamer_id: d.id,
            start: t.start,
            end: t.end,
            note: short(&one_line(text), 200),
            created_at: Time::now(),
            ..Default::default()
        };
        self.db.insert(&mut x).await?;
        let (name, more) = (dj_name(d).to_string(), if x.note.is_empty() { String::new() } else { format!("\n{}", x.note) });
        let say =
            move |lang: &str, when: &str| format!("🔁 {}{more}", i18n::t(lang, "name_looks_for_somebody_for_when", &[("name", name.clone()), ("when", when.into())]));
        self.tell_shift(&x, 0, say).await;
        Ok(())
    }

    /// Gives a shift to who offered to do it. Taking one's own back closes the request.
    pub async fn take_shift(&self, d: &Streamer, id: i64) -> Result<()> {
        let x: Option<Shift> = self.db.one("WHERE station_id = $1 AND id = $2", &[&d.station_id, &id]).await?;
        let Some(x) = x else { refuse!("this_shift_is_not_there_any_more") };
        if x.streamer_id == d.id {
            if x.taken_by.is_some() {
                refuse!("somebody_already_took_this_shift");
            }
            self.db.run("DELETE FROM shifts WHERE id = $1 AND taken_by IS NULL", &[&x.id]).await?;
            return Ok(());
        }
        if x.end < Time::now() {
            refuse!("this_shift_is_not_there_any_more");
        }
        // Only one of two who press together.
        if self.db.run("UPDATE shifts SET taken_by = $2 WHERE id = $1 AND taken_by IS NULL", &[&x.id, &d.id]).await? == 0 {
            refuse!("somebody_already_took_this_shift");
        }
        let who = self.db.get::<Streamer>(x.streamer_id).await?.unwrap_or_default();
        let (name, other) = (dj_name(d).to_string(), dj_name(&who).to_string());
        let say = move |lang: &str, when: &str| {
            let words = [("name", name.clone()), ("other", other.clone()), ("when", when.to_string())];
            format!("✅ {}", i18n::t(lang, "name_takes_the_shift_of_other_when", &words))
        };
        self.tell_shift(&x, d.id, say).await;
        Ok(())
    }

    /// Writes to the DJs and to the people of the station.
    async fn tell_shift(&self, x: &Shift, but: i64, text: impl Fn(&str, &str) -> String + Clone + Send + 'static) {
        let when = clock(&x.start.at(&self.engine(x.station_id).zone()).strftime("%H:%M").to_string());
        let say = move |lang: &str| text(lang, &i18n::show(lang, &when));
        self.tell(x.station_id, "streamers", say.clone()).await;
        let l: Vec<DjChat> = self.db.all("WHERE station_id = $1 AND streamer_id <> $2", &[&x.station_id, &but]).await.noted("the DJs to write to").unwrap_or_default();
        let me = self.arc();
        tokio::spawn(async move {
            for c in l {
                me.tell_dj(&c, &say(&c.locale)).await;
            }
        });
    }

    /// Every minute.
    pub(crate) async fn remind_shifts(&self) -> Result<()> {
        if !self.has_telegram() {
            return Ok(());
        }
        for id in self.db.list::<i64>("SELECT DISTINCT station_id FROM dj_chats", &[]).await? {
            let now = Time::now();
            let turns = self.turns(id, 0, now, now.days(1)).await?;
            let djs: Vec<Streamer> = self.db.all("WHERE station_id = $1 AND is_active AND remind_minutes > 0", &[&id]).await?;
            for d in djs {
                let near =
                    |t: &&Turn| t.dj == d.id && t.start >= now && t.start.since(now) <= 60.0 * d.remind_minutes as f64 && d.reminded_at.is_none_or(|r| !same(r, t.start));
                let Some(t) = turns.iter().find(near) else { continue };
                self.db.run("UPDATE streamers SET reminded_at = $2 WHERE id = $1", &[&d.id, &t.start]).await?;
                let e = self.engine(id);
                let time = t.start.at(&e.zone()).strftime("%H:%M").to_string();
                for c in self.db.all::<DjChat>("WHERE streamer_id = $1", &[&d.id]).await? {
                    let words = [("station", e.st().name.clone()), ("time", time.clone())];
                    self.tell_dj(&c, &format!("⏰ {}", i18n::t(&c.locale, "your_show_on_station_starts_at", &words))).await;
                }
            }
        }
        Ok(())
    }

    /// The secret part of the address of the calendar of a DJ. A new password makes a new one.
    pub fn shifts_key(&self, d: &Streamer) -> String {
        let mut m = Hmac::<Sha256>::new_from_slice(self.engine(d.station_id).st().api_secret.as_bytes()).unwrap();
        m.update(format!("shifts {} {}", d.id, d.password_hash).as_bytes());
        hex::encode(m.finalize().into_bytes())[..40].into()
    }

    /// What the calendars of phones and computers read.
    pub async fn shifts_calendar(&self, d: &Streamer) -> Result<String> {
        let st = self.engine(d.station_id).st();
        let now = Time::now();
        let zone = self.engine(st.id).zone();
        let far = now.at(&zone).checked_add(3.months()).map(|t| Time::from(&t)).unwrap_or(now);
        let mut out = String::new();
        let mut line = |k: &str, v: &str| ics_line(&mut out, &format!("{k}:{v}"));
        let name = ics(&st.name);
        for (k, v) in [
            ("BEGIN", "VCALENDAR"),
            ("VERSION", "2.0"),
            ("PRODID", "-//OpenRegia//Shifts//EN"),
            ("X-WR-CALNAME", &*name),
            ("REFRESH-INTERVAL;VALUE=DURATION", "PT1H"),
            ("X-PUBLISHED-TTL", "PT1H"),
        ] {
            line(k, v);
        }
        let at = |t: Time| t.at(&jiff::tz::TimeZone::UTC).strftime("%Y%m%dT%H%M%SZ").to_string();
        for t in self.turns(st.id, d.id, now.days(-14), far).await? {
            line("BEGIN", "VEVENT");
            line("UID", &format!("{}-{}@openregia", d.id, at(t.start)));
            line("DTSTAMP", &at(now));
            line("DTSTART", &at(t.start));
            line("DTEND", &at(t.end));
            line("SUMMARY", &name);
            if !t.instead.is_empty() {
                line("DESCRIPTION", &ics(&self.t("in_place_of_name", &[("name", t.instead.clone())])));
            }
            line("END", "VEVENT");
        }
        line("END", "VCALENDAR");
        Ok(out)
    }

    pub(crate) async fn shifts_near(&self) {
        self.remind_shifts().await.noted("the reminders of the DJs");
    }
}

pub(crate) fn ics(s: &str) -> String {
    s.replace('\\', "\\\\").replace(';', "\\;").replace(',', "\\,").replace('\r', "").replace('\n', "\\n")
}

/// No line is longer than 75 bytes: the rest goes on the next one, after a space.
pub(crate) fn ics_line(out: &mut String, mut s: &str) {
    while s.len() > 73 {
        let n = s.floor_char_boundary(73);
        *out += &s[..n];
        *out += "\r\n ";
        s = &s[n..];
    }
    *out += s;
    *out += "\r\n";
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn long_lines_of_a_calendar() {
        let (s, mut out) = ("è".repeat(100), String::new());
        ics_line(&mut out, &s);
        assert!(out.lines().all(|l| l.len() <= 75), "{out}");
        assert_eq!(out.replace("\r\n ", ""), format!("{s}\r\n"));
        assert_eq!(ics("a,b;c\\\nd"), "a\\,b\\;c\\\\\\nd");
    }
}
