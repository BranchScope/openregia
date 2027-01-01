//! On the first morning of the month the page of the one that ended goes to who asked for it, and to the sponsors. Every destination is
//! written down before anything leaves: it arrives once, also when the server was off at that moment or the mail did not work for a while.

use crate::mail::address;
use crate::month::{Month, SponsorMonth, first_day, months_from, name_of, span};
use crate::text::html;
use crate::{App, Engine, Error, Noted, Result, either, hash_token, refuse, said, token};
use base::i18n::{self, decimal_comma, t};
use base::{Time, schedule};
use data::{Campaign, MonthPost, MonthSent, MonthSponsor};
use jiff::ZonedDateTime;
use std::collections::HashMap;

/// In the morning, where the station is.
const AT: i64 = 800;
/// About two days.
const TRIES: i64 = 12;
const MOST: usize = 20;

/// Who a private link is for.
pub enum Reader {
    Station,
    Sponsor(Box<Campaign>),
}

/// Which month was the last to end, and when its page leaves.
fn due(now: &ZonedDateTime) -> (String, Time) {
    let first = now.date().first_of_month();
    (name_of(months_from(first, -1)), schedule::moment(first, AT, now.time_zone()))
}

/// When to try again something that did not leave: after ten minutes, then later and later, up to five hours.
fn again_at(x: &MonthSent) -> Option<Time> {
    x.tried_at.map(|t| t.plus(600.0 * f64::from(1 << (x.tries - 1).clamp(0, 5))))
}

fn mail_of(s: &str) -> Result<String> {
    address(s).ok_or_else(|| said!("invalid_email_address_address", "address" = s.trim()))
}

/// A new key for a private link, with what finds it again.
pub(crate) fn new_key(on: bool) -> (String, String) {
    let key = if on { token(18) } else { String::new() };
    let hash = if on { hash_token(&key) } else { String::new() };
    (key, hash)
}

impl App {
    pub async fn month_post(&self, station: i64) -> Result<MonthPost> {
        let p = self.db.one("WHERE station_id = $1", &[&station]).await?;
        Ok(p.unwrap_or(MonthPost { station_id: station, ..Default::default() }))
    }

    /// Makes a new private link to the months of a station, and the one before stops working. Off: no link at all.
    pub async fn month_link(&self, station: i64, on: bool) -> Result<()> {
        let mut p = self.month_post(station).await?;
        (p.key, p.hash) = new_key(on);
        Ok(self.db.save(&mut p).await?)
    }

    pub async fn month_sponsor(&self, c: &Campaign) -> Result<MonthSponsor> {
        let s = self.db.one("WHERE campaign_id = $1", &[&c.id]).await?;
        Ok(s.unwrap_or(MonthSponsor { campaign_id: c.id, station_id: c.station_id, ..Default::default() }))
    }

    /// The same for a sponsor.
    pub async fn sponsor_link(&self, c: &Campaign, on: bool) -> Result<()> {
        let mut s = self.month_sponsor(c).await?;
        (s.key, s.hash) = new_key(on);
        Ok(self.db.save(&mut s).await?)
    }

    /// Finds who a private link is for.
    pub async fn month_reader(&self, station: i64, key: &str) -> Result<Option<Reader>> {
        if key.is_empty() {
            return Ok(None);
        }
        let hash = hash_token(key);
        let sql = "WHERE id IN (SELECT campaign_id FROM month_sponsors WHERE station_id = $1 AND hash = $2)";
        if let Some(c) = self.db.one::<Campaign>(sql, &[&station, &hash]).await? {
            return Ok(Some(Reader::Sponsor(Box::new(c))));
        }
        let p = self.db.one::<MonthPost>("WHERE station_id = $1 AND hash = $2", &[&station, &hash]).await?;
        Ok(p.map(|_| Reader::Station))
    }

    /// Sends what has to leave. Every five minutes, and a minute after the start.
    pub(crate) async fn post_months(&self) -> Result<()> {
        if self.may_leave().is_err() {
            return Ok(());
        }
        let _one = self.posting.lock().await;
        let sql = "WHERE enabled OR station_id IN (SELECT station_id FROM month_sents WHERE sent_at IS NULL AND tries < $1) ORDER BY station_id";
        for p in self.db.all::<MonthPost>(sql, &[&TRIES]).await? {
            let e = self.engine(p.station_id);
            if !e.st().is_enabled {
                continue;
            }
            let (month, at) = due(&Time::now().at(&e.zone()));
            if p.enabled && p.last != month && Time::now() >= at {
                let Some(()) = e.plan_month(&month, false).await.noted("the page of the month") else { continue };
            }
            for x in self.db.all::<MonthSent>("WHERE station_id = $1 AND sent_at IS NULL AND tries < $2 ORDER BY id", &[&e.id, &TRIES]).await? {
                if again_at(&x).is_none_or(|t| Time::now() > t) {
                    e.deliver_month(&x).await?;
                }
            }
        }
        Ok(())
    }
}

impl Engine {
    /// Changes who receives the page. A month that had to leave before it was turned on does not leave now.
    pub async fn save_month_post(&self, was: bool, p: &mut MonthPost) -> Result<()> {
        let mut mails: Vec<String> = vec![];
        for m in p.mails.iter().filter(|m| !m.trim().is_empty()) {
            let m = mail_of(m)?;
            if !mails.iter().any(|x| x.eq_ignore_ascii_case(&m)) {
                mails.push(m);
            }
        }
        if mails.len() > MOST {
            refuse!("too_many_addresses");
        }
        p.mails = mails;
        if p.enabled && !was {
            let (month, at) = due(&Time::now().at(&self.zone()));
            if Time::now() >= at {
                p.last = month;
            }
        }
        if p.enabled && p.key.is_empty() {
            (p.key, p.hash) = new_key(true);
        }
        Ok(self.app.db.save(p).await?)
    }

    /// Chooses where the page of each sponsor goes. Empty: nowhere.
    pub async fn sponsor_mails(&self, to: &HashMap<i64, String>) -> Result<()> {
        let mut good = HashMap::new();
        for (id, m) in to {
            good.insert(*id, if m.trim().is_empty() { String::new() } else { mail_of(m)? });
        }
        let ids: Vec<i64> = to.keys().copied().collect();
        for c in self.app.db.all::<Campaign>("WHERE station_id = $1 AND id = ANY ($2) ORDER BY id", &[&self.id, &ids]).await? {
            let mut s = self.app.month_sponsor(&c).await?;
            if s.mail != good[&c.id] {
                s.mail = good[&c.id].clone();
                self.app.db.save(&mut s).await?;
            }
        }
        Ok(())
    }

    /// The address of a page with its key. Empty when there is no key.
    pub fn month_url(&self, key: &str, month: &str, lang: &str) -> String {
        if key.is_empty() {
            return String::new();
        }
        let u = self.app.url(&format!("/{}/month/{key}", self.st().short_name));
        if month.is_empty() { u } else { format!("{u}?m={month}&lang={lang}") }
    }

    /// Sends a month that is over again, or for the first time, to everybody.
    pub async fn send_month(&self, month: &str) -> Result<()> {
        if !span(month, &Time::now().at(&self.zone()))?.over {
            refuse!("this_month_is_not_over");
        }
        self.app.may_leave()?;
        self.plan_month(month, true).await?;
        let a = self.app.clone();
        tokio::spawn(async move { a.post_months().await.noted("the page of the month") });
        Ok(())
    }

    /// Writes down who has to receive a month. `again`: also who already has it.
    async fn plan_month(&self, month: &str, again: bool) -> Result<()> {
        let (a, p, m) = (&self.app, self.app.month_post(self.id).await?, self.month(month).await?);
        let mut l: Vec<(i64, String)> = vec![];
        // A station that was off all the time has nothing to tell.
        if m.heard.seconds > 0.0 || !m.tracks.is_empty() {
            l.extend(p.mails.iter().map(|m| (0, m.clone())));
            if p.telegram && a.has_telegram() {
                l.extend(a.chats_of(self.id, "reports").await?.iter().map(|(c, _)| (0, format!("telegram {}", c.id))));
            }
            for s in a.db.all::<MonthSponsor>("WHERE station_id = $1 AND mail <> '' ORDER BY campaign_id", &[&self.id]).await? {
                if !self.sponsor_months(s.campaign_id).await?.iter().any(|m| m == month) {
                    continue;
                }
                if s.key.is_empty()
                    && let Some(c) = a.db.get::<Campaign>(s.campaign_id).await?
                {
                    a.sponsor_link(&c, true).await?;
                }
                l.push((s.campaign_id, s.mail));
            }
        }
        if again && l.is_empty() {
            refuse!("nobody_to_send_the_month_to");
        }
        let tx = a.db.begin().await?;
        let twice = if again { "(station_id, month, campaign_id, dest) DO UPDATE SET sent_at = NULL, tries = 0, tried_at = NULL, error = ''" } else { "DO NOTHING" };
        for (campaign, dest) in &l {
            let sql = format!("INSERT INTO month_sents (station_id, month, campaign_id, dest, tries, error) VALUES ($1, $2, $3, $4, 0, '') ON CONFLICT {twice}");
            tx.run(&sql, &[&self.id, &month, campaign, dest]).await?;
        }
        // Otherwise an old one, sent by hand.
        if month == due(&Time::now().at(&self.zone())).0 {
            tx.run("UPDATE month_posts SET last = $2 WHERE station_id = $1", &[&self.id, &month]).await?;
        }
        Ok(tx.commit().await?)
    }

    /// Sends a page to one destination. It is marked as sent before it leaves: if the server stops in between, better once less than twice.
    async fn deliver_month(&self, x: &MonthSent) -> Result<()> {
        let db = &self.app.db;
        let sql = "UPDATE month_sents SET sent_at = $2, tried_at = $2, tries = tries + 1, error = '' WHERE id = $1 AND sent_at IS NULL";
        if db.run(sql, &[&x.id, &Time::now()]).await? == 0 {
            return Ok(());
        }
        match self.write_month(x).await {
            Ok(()) => {}
            // Whoever it was for is not there any more.
            Err(Error::Missing | Error::Gone) => drop(db.delete::<MonthSent>(x.id).await?),
            Err(e) => {
                tracing::warn!(station = self.id, month = x.month, err = %e, "the page of the month did not leave");
                db.run("UPDATE month_sents SET sent_at = NULL, error = $2 WHERE id = $1", &[&x.id, &e.pack()]).await?;
            }
        }
        Ok(())
    }

    async fn write_month(&self, x: &MonthSent) -> Result<()> {
        let (a, p, st) = (&self.app, self.app.month_post(self.id).await?, self.st());
        let lang = either(&p.locale, &a.settings().locale).to_string();
        if let Some(id) = x.dest.strip_prefix("telegram ") {
            let id: i64 = id.parse().unwrap_or_default();
            let (chat, lang) = a.chats_of(self.id, "reports").await?.into_iter().find(|(c, _)| c.id == id).ok_or(Error::Missing)?;
            let (title, lines) = self.month_words(&lang, &self.month(&x.month).await?);
            let mut text = format!("📅 {title}\n\n{}", lines.join("\n"));
            let u = self.month_url(&p.key, &x.month, &lang);
            if u.starts_with("http") {
                text += &format!("\n\n{u}");
            }
            return a.write_to(&chat, &text).await;
        }
        let station = [("station", st.name.clone())];
        if x.campaign_id == 0 {
            let (title, lines) = self.month_words(&lang, &self.month(&x.month).await?);
            let link = self.month_url(&p.key, &x.month, &lang);
            return self.mail_month(&x.dest, &lang, &title, &lines, &t(&lang, "open_the_page_of_the_month", &[]), &link, &t(&lang, "why_this_mail", &station)).await;
        }
        let c = a.db.get::<Campaign>(x.campaign_id).await?.filter(|c| c.station_id == self.id).ok_or(Error::Missing)?;
        let s = a.month_sponsor(&c).await?;
        if s.mail != x.dest {
            return Err(Error::Missing);
        }
        let (title, lines) = self.sponsor_words(&lang, &self.sponsor_month(&c, &x.month).await?);
        let link = self.month_url(&s.key, &x.month, &lang);
        self.mail_month(&x.dest, &lang, &title, &lines, &t(&lang, "open_the_report", &[]), &link, &t(&lang, "why_this_mail_sponsor", &station)).await
    }

    /// Tells a month in a few lines, for a message.
    fn month_words(&self, lang: &str, m: &Month) -> (String, Vec<String>) {
        let say = |id: &str, args: &[(&str, String)]| t(lang, id, args);
        let n = |n: f64| ("n", figure(lang, n));
        let title = say("month_of_station", &[("month", month_name(lang, &m.month, 0)), ("station", self.st().name.clone())]);
        let mut l = vec![amount(lang, "month_hours_listened", m.heard.seconds / 3600.0)];
        if let Some(b) = &m.before {
            let (p, month) = ((b.change * 100.0).round(), ("month", month_name(lang, &b.month, 0)));
            l.push(match p {
                p if p > 0.0 => say("month_more_than", &[n(p), month]),
                p if p < 0.0 => say("month_less_than", &[n(-p), month]),
                _ => say("month_same_as", &[month]),
            });
        }
        if m.heard.people > 0 {
            l.push(amount(lang, if m.level == "full" { "month_people" } else { "month_people_a_day" }, m.heard.people as f64));
        }
        if let Some(at) = m.peak_at.filter(|_| m.peak > 0) {
            l.push(say("month_peak", &[n(m.peak as f64), ("day", month_name(lang, &m.month, at.at(&self.zone()).day()))]));
        }
        if let Some(s) = m.shows.first() {
            l.push(say("month_first_show", &[("name", s.name.clone())]));
        }
        if let Some(s) = m.tracks.first() {
            l.push(say("month_first_track", &[("title", s.title.clone()), ("artist", either(&s.artist, "?").into())]));
        }
        if !m.tips.is_empty() {
            l.push(say("month_has_advice", &[]));
        }
        (title, l)
    }

    fn sponsor_words(&self, lang: &str, m: &SponsorMonth) -> (String, Vec<String>) {
        let n = |id: &str, n: i64| amount(lang, id, n as f64);
        let title = t(lang, "month_of_sponsor", &[("name", m.name.clone()), ("month", month_name(lang, &m.month, 0)), ("station", self.st().name.clone())]);
        let mut l = vec![n("sponsor_plays", m.plays)];
        if m.contacts > 0 {
            l.push(n("sponsor_contacts", m.contacts));
        }
        if m.people > 0 {
            l.push(n("sponsor_people", m.people));
        }
        (title, l)
    }

    #[allow(clippy::too_many_arguments)]
    pub(crate) async fn mail_month(&self, to: &str, lang: &str, title: &str, lines: &[String], open: &str, link: &str, why: &str) -> Result<()> {
        let link = if link.starts_with("http") { link } else { "" }; // OpenRegia does not know its own address yet
        let st = self.st();
        let logo = match &*st.branding.logo {
            v if !v.is_empty() && !link.is_empty() => self.app.url(&format!("/api/public/{}/branding/logo?v={v}", st.short_name)),
            _ => String::new(),
        };
        let mut text = format!("{title}\n\n{}", lines.join("\n"));
        if !link.is_empty() {
            text += &format!("\n\n{open}:\n{link}");
        }
        text += &format!("\n\n{why}\n");
        self.app.send_page(&[to], title, &text, &page(lang, &logo, title, lines, open, link, why)).await
    }
}

const MONTHS: [&str; 12] = ["january", "february", "march", "april", "may", "june", "july", "august", "september", "october", "november", "december"];

/// The days too: many languages write the name of a month in another way next to a day.
const DAYS: [&str; 12] = [
    "day_in_january",
    "day_in_february",
    "day_in_march",
    "day_in_april",
    "day_in_may",
    "day_in_june",
    "day_in_july",
    "day_in_august",
    "day_in_september",
    "day_in_october",
    "day_in_november",
    "day_in_december",
];

/// "December 2026". With a day, "December 13".
pub(crate) fn month_name(lang: &str, month: &str, day: i8) -> String {
    let Some(d) = first_day(month) else { return month.into() };
    let n = d.month() as usize - 1;
    if day > 0 {
        return t(lang, DAYS[n], &[("day", day.to_string())]);
    }
    t(lang, "month_and_year", &[("month", t(lang, MONTHS[n], &[])), ("year", d.year().to_string())])
}

/// A number the way a language writes it: 12,345 or 12.345, and 1.5 or 1,5 below ten.
fn figure(lang: &str, n: f64) -> String {
    let (point, mark) = if decimal_comma(lang) { (",", ".") } else { (".", ",") };
    if n < 10.0 && (n * 10.0).round() != n.round() * 10.0 {
        return format!("{n:.1}").replace('.', point);
    }
    let mut s = format!("{:.0}", n.round());
    if s.len() > 4 {
        for i in (1..s.len()).rev().filter(|i| (s.len() - i).is_multiple_of(3)).collect::<Vec<_>>() {
            s.insert_str(i, mark);
        }
    }
    s
}

/// How many, with the plural of the language.
fn amount(lang: &str, id: &str, n: f64) -> String {
    let shown = if n < 10.0 { (n * 10.0).round() / 10.0 } else { n.round() }; // what `figure` writes
    i18n::plural(lang, shown, id, &[("n", figure(lang, n))])
}

/// The letter as a page. The colors are written in it, because programs for the mail ignore everything else.
fn page(lang: &str, logo: &str, title: &str, lines: &[String], open: &str, link: &str, why: &str) -> String {
    let logo = match logo {
        "" => String::new(),
        l => format!("<img src=\"{}\" alt=\"\" height=\"56\" style=\"height:56px;width:auto;border-radius:8px;display:block;margin:0 0 16px\">", html(l)),
    };
    let line = |(i, l): (usize, &String)| {
        let size = if i == 0 { "22px;font-weight:700" } else { "15px" };
        format!("<p style=\"margin:0 0 8px;font-size:{size};line-height:1.45\">{}</p>\n", html(l))
    };
    let lines: String = lines.iter().enumerate().map(line).collect();
    let button = match link {
        "" => String::new(),
        l => format!(
            "<p style=\"margin:24px 0 0\"><a href=\"{}\" style=\"display:inline-block;background:#1d1b18;color:#ffffff;text-decoration:none;font-weight:600;padding:12px 20px;border-radius:8px\">{}</a></p>",
            html(l),
            html(open)
        ),
    };
    format!(
        "<!DOCTYPE html><html lang=\"{}\"><body style=\"margin:0;background:#f4f2ee;padding:24px 12px;font-family:system-ui,-apple-system,'Segoe UI',Roboto,sans-serif;color:#1d1b18\">\n\
        <table role=\"presentation\" width=\"100%\" cellpadding=\"0\" cellspacing=\"0\"><tr><td align=\"center\"><table role=\"presentation\" width=\"100%\" cellpadding=\"0\" cellspacing=\"0\" \
        style=\"max-width:520px;background:#ffffff;border-radius:12px\"><tr><td style=\"padding:28px\">\n\
        {logo}<h1 style=\"font-size:20px;line-height:1.3;margin:0 0 16px\">{}</h1>\n{lines}{button}\n\
        </td></tr></table><p style=\"max-width:520px;margin:16px auto 0;font-size:12px;line-height:1.5;color:#6a655d\">{}</p></td></tr></table></body></html>",
        html(lang),
        html(title),
        html(why)
    )
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn when_it_leaves() {
        for (now, month, passed) in [
            ("2027-01-01T07:59:00[UTC]", "2026-12", false),
            ("2027-01-01T08:00:00[UTC]", "2026-12", true),
            ("2027-01-31T23:00:00[UTC]", "2026-12", true),
            ("2027-03-31T12:00:00[UTC]", "2027-02", true), // not every month has a 31st
        ] {
            let now: ZonedDateTime = now.parse().unwrap();
            let (m, at) = due(&now);
            assert_eq!((&*m, Time::from(&now) >= at), (month, passed), "{now}");
        }
    }

    #[test]
    fn later_and_later() {
        let at = Time::from_unix(1_800_000_000);
        assert!(again_at(&MonthSent::default()).is_none(), "what was never tried does not wait");
        let wait = |n| again_at(&MonthSent { tried_at: Some(at), tries: n, ..Default::default() }).unwrap().since(at);
        let all: Vec<f64> = (1..TRIES).map(wait).collect();
        assert!(all.is_sorted() && all[0] == 600.0 && all.iter().all(|w| *w <= 6.0 * 3600.0), "{all:?}");
        assert!(all.iter().sum::<f64>() > 30.0 * 3600.0, "it gives up too early: {all:?}");
    }

    #[test]
    fn figures() {
        for (n, want) in [(0.0, "0"), (1.25, "1.2"), (9.96, "10"), (999.6, "1000"), (12345.4, "12,345"), (1234567.0, "1,234,567"), (123456.0, "123,456")] {
            assert_eq!(figure("en", n), want);
        }
    }
}
