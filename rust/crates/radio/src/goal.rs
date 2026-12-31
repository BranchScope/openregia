//! What the station needs money for, and thanks to who gives it. One goal at a time. No money passes from here.

use crate::gifts::{self, Gave};
use crate::quiz::Card;
use crate::{App, Engine, Result, clip, hash_token, one_line, refuse, token};
use data::{Gift, GiftDoor, Goal, Time};
use serde::Serialize;
use std::sync::Arc;

/// Seconds that thanks stay in the video.
const SHOWN: f64 = 12.0;
/// For who wants the goal in the video only now and then.
const EVERY: i64 = 5 * 60 * 1000;
const FOR: i64 = 25 * 1000;
/// Thanks waiting to be shown: the others are only on the page.
const MOST: usize = 20;

#[derive(Default)]
pub(crate) struct Goals {
    read: bool,
    goal: Option<Goal>,
    names: Vec<String>,
    thanks: Vec<Thanks>,
}

/// It is said to one person.
#[derive(Clone, Debug, Serialize)]
struct Thanks {
    name: String,
    /// 0: it is not said.
    amount: i64,
    currency: String,
    #[serde(skip)]
    from: Time,
    #[serde(skip)]
    title: String,
}

/// What the listeners see.
#[derive(Clone, Debug, Serialize)]
pub struct PublicGoal {
    pub id: i64,
    pub title: String,
    pub target: i64,
    pub got: i64,
    pub currency: String,
    pub link: String,
    /// The last ones who gave.
    pub names: Vec<String>,
}

/// The goal as the video shows it.
#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct Bar {
    pub title: String,
    pub share: f64,
    pub sum: String,
    pub left: String,
}

fn is_currency(s: &str) -> bool {
    s.len() == 3 && s.bytes().all(|b| b.is_ascii_uppercase())
}

/// Puts a goal in order.
pub fn check_goal(g: &mut Goal) -> Result<()> {
    (g.title, g.link) = (clip(&one_line(&g.title), 80).trim().into(), g.link.trim().into());
    g.currency = g.currency.trim().to_uppercase();
    if g.title.is_empty() {
        refuse!("write_what_you_need_the_money_for");
    }
    if !is_currency(&g.currency) {
        refuse!("choose_a_currency");
    }
    if [g.target, g.before].iter().any(|n| !(0..=1_000_000_000_000).contains(n)) {
        refuse!("write_an_amount");
    }
    if !g.link.is_empty() && !url::Url::parse(&g.link).is_ok_and(|u| matches!(u.scheme(), "http" | "https") && u.has_host()) {
        refuse!("invalid_address");
    }
    if !matches!(&*g.video, "always" | "sometimes") {
        g.video.clear();
    }
    Ok(())
}

impl App {
    /// Fills in how much was collected.
    pub async fn count_goals(&self, l: &mut [Goal]) -> Result<()> {
        let ids: Vec<i64> = l.iter().map(|g| g.id).collect();
        let sql = "SELECT goal_id, coalesce(sum(counts), 0)::bigint, count(*), count(*) FILTER (WHERE counts = 0) FROM gifts WHERE goal_id = ANY ($1) GROUP BY 1";
        for g in l.iter_mut() {
            g.got = g.before;
        }
        for r in self.db.rows(sql, &[&ids]).await? {
            let id: i64 = r.get(0);
            for g in l.iter_mut().filter(|g| g.id == id) {
                (g.got, g.gifts, g.others) = (g.before + r.get::<_, i64>(1), r.get(2), r.get(3));
            }
        }
        Ok(())
    }

    /// Writes down a gift for the goal that is on, and says thanks. False: it was already there. `show` decides about the name, when
    /// somebody of the station writes it.
    pub async fn add_gift(&self, station: i64, service: &str, i: Gave, show: Option<bool>) -> Result<bool> {
        let e = self.engine(station);
        let goal = e.goal().await?.0;
        let mut g = Gift {
            station_id: station,
            service: service.into(),
            r#ref: if i.r#ref.is_empty() { token(12) } else { clip(&i.r#ref, 200).into() },
            name: clip(&one_line(&i.name), 40).trim().into(),
            text: clip(i.text.trim(), 500).into(),
            amount: i.amount,
            currency: i.currency,
            created_at: Time::now(),
            ..Default::default()
        };
        if let Some(goal) = &goal {
            (g.goal_id, g.shown) = (goal.id, goal.thanks && !goal.ask);
            if g.currency == goal.currency {
                g.counts = g.amount;
            }
        }
        g.shown = show.unwrap_or(g.shown);
        match self.db.insert(&mut g).await {
            Err(data::Error::Taken(_)) => return Ok(false),
            r => r?,
        }
        e.goal_changed().await;
        if let Some(goal) = goal.filter(|_| g.shown) {
            e.say_thanks(&goal, &g);
        }
        Ok(true)
    }

    // ------------------------------------------------------------ where the services knock

    /// Its key is made the first time, and again on request.
    pub async fn gift_door(&self, station: i64, renew: bool) -> Result<GiftDoor> {
        let mut d: GiftDoor = self.db.one("WHERE station_id = $1", &[&station]).await?.unwrap_or_default();
        if d.id != 0 && !renew && !d.key.is_empty() && !crate::locked(&d.key) {
            return Ok(d);
        }
        (d.station_id, d.key) = (station, token(18));
        d.key_hash = hash_token(&d.key);
        self.db.save(&mut d).await?;
        Ok(d)
    }

    /// Lets in what a service says.
    pub async fn knock(&self, station: i64, key: &str) -> Result<Option<GiftDoor>> {
        if key.is_empty() {
            return Ok(None);
        }
        Ok(self.db.one("WHERE station_id = $1 AND key_hash = $2", &[&station, &hash_token(key)]).await?)
    }

    /// Understands what a service says. Nothing and no error: it is about something else.
    pub async fn read_gift(&self, service: &str, secret: &str, h: &http::HeaderMap, body: &[u8]) -> std::result::Result<Option<Gave>, gifts::Wrong> {
        gifts::read(service, secret, h, body, &self.http.far).await
    }
}

impl Engine {
    /// The one that is on now, and the names of the last ones who gave.
    pub async fn goal(&self) -> Result<(Option<Goal>, Vec<String>)> {
        if let Some(z) = Some(self.goals.lock().unwrap()).filter(|z| z.read) {
            return Ok((z.goal.clone(), z.names.clone()));
        }
        let db = &self.app.db;
        let mut l: Vec<Goal> = db.one("WHERE station_id = $1 AND is_enabled ORDER BY id DESC", &[&self.id]).await?.into_iter().collect();
        self.app.count_goals(&mut l).await?;
        let (goal, mut names) = (l.pop(), vec![]);
        if let Some(g) = goal.as_ref().filter(|g| g.thanks) {
            names = db.list("SELECT name FROM gifts WHERE goal_id = $1 AND shown AND name <> '' ORDER BY id DESC LIMIT 12", &[&g.id]).await?;
        }
        let mut z = self.goals.lock().unwrap();
        (z.read, z.goal, z.names) = (true, goal.clone(), names.clone());
        Ok((goal, names))
    }

    /// None when the page does not show it.
    pub async fn public_goal(&self) -> Option<PublicGoal> {
        let (goal, names) = self.goal().await.ok()?;
        let g = goal.filter(|g| g.page)?;
        Some(PublicGoal { id: g.id, title: g.title, target: g.target, got: g.got, currency: g.currency, link: g.link, names })
    }

    /// Tells everybody.
    pub async fn goal_changed(&self) {
        self.goals.lock().unwrap().read = false;
        self.app.bus.tell(self.id, "goal", &self.public_goal().await, true);
        self.app.bus.tell(self.id, "gifts", &(), false);
        self.refresh_video();
    }

    /// Lets everybody read a name that was waiting, and says thanks.
    pub async fn show_gift(self: &Arc<Self>, g: &mut Gift) -> Result<()> {
        g.shown = true;
        self.app.db.update(g, &["shown"]).await?;
        self.goal_changed().await;
        if let Some(goal) = self.goal().await?.0.filter(|x| x.id == g.goal_id) {
            self.say_thanks(&goal, g);
        }
        Ok(())
    }

    /// Shows how it looks.
    pub fn try_thanks(self: &Arc<Self>, g: &Goal, name: &str) {
        self.say_thanks(g, &Gift { name: name.into(), amount: 500, currency: g.currency.clone(), ..Default::default() });
    }

    fn say_thanks(self: &Arc<Self>, goal: &Goal, g: &Gift) {
        let mut t = Thanks {
            name: g.name.clone(),
            amount: if goal.amounts { g.amount } else { 0 },
            currency: g.currency.clone(),
            from: Time::now(),
            title: goal.title.clone(),
        };
        {
            let mut z = self.goals.lock().unwrap();
            z.thanks.retain(|x| x.from.ago() <= SHOWN);
            if z.thanks.len() > MOST {
                return;
            }
            if let Some(last) = z.thanks.last() {
                t.from = last.from.plus(SHOWN);
            }
            z.thanks.push(t.clone());
        }
        let (e, page) = (self.clone(), goal.page);
        tokio::spawn(async move {
            tokio::time::sleep(base::time::seconds(-t.from.ago())).await;
            if page {
                e.app.bus.tell(e.id, "thanks", &t, true);
            }
            e.refresh_video();
            tokio::time::sleep(base::time::seconds(SHOWN)).await;
            e.refresh_video();
        });
    }

    /// Who to thank right now, in the video.
    pub(crate) fn thanks_card(&self, now: Time) -> Option<Card> {
        let z = self.goals.lock().unwrap();
        z.goal.as_ref().filter(|g| !g.video.is_empty())?;
        let t = z.thanks.iter().find(|t| (0.0..SHOWN).contains(&now.since(t.from)))?;
        let mut args = vec![];
        let mut how = String::from(if t.name.is_empty() { "thank_you_to_who_gave" } else { "thank_you_name" });
        if !t.name.is_empty() {
            args.push(("name", t.name.clone()));
        }
        if t.amount > 0 {
            how += "_amount";
            args.push(("amount", money(t.amount, &t.currency, &self.app.settings().locale)));
        }
        Some(Card { author: t.title.clone(), text: self.app.t(&how, &args) })
    }

    pub(crate) async fn goal_bar(&self, now: Time) -> Option<Bar> {
        let g = self.goal().await.ok()?.0.filter(|g| !g.video.is_empty() && g.target > 0)?;
        let thanked = || self.goals.lock().unwrap().thanks.iter().any(|t| (0.0..SHOWN + FOR as f64 / 1000.0).contains(&now.since(t.from)));
        if g.video == "sometimes" && now.millis() % EVERY >= FOR && !thanked() {
            return None;
        }
        let say = |n: i64| money(n, &g.currency, &self.app.settings().locale);
        Some(Bar {
            share: (g.got as f64 / g.target as f64).min(1.0),
            sum: format!("{} / {}", say(g.got), say(g.target)),
            left: if g.got < g.target { self.app.t("amount_to_go", &[("amount", say(g.target - g.got))]) } else { self.app.t("goal_reached", &[]) },
            title: g.title,
        })
    }
}

/// A sum of cents as people read it in that language.
pub fn money(cents: i64, currency: &str, locale: &str) -> String {
    const SIGNS: [(&str, &str); 14] = [
        ("EUR", "€"),
        ("USD", "$"),
        ("GBP", "£"),
        ("JPY", "¥"),
        ("CNY", "¥"),
        ("BRL", "R$"),
        ("UAH", "₴"),
        ("RUB", "₽"),
        ("TRY", "₺"),
        ("PLN", "zł"),
        ("INR", "₹"),
        ("KRW", "₩"),
        ("CHF", "CHF"),
        ("RON", "lei"),
    ];
    let (comma, point) = if matches!(locale, "en" | "ja" | "zh" | "") { (',', '.') } else { ('.', ',') };
    let first = matches!(locale, "en" | "ja" | "zh" | "nl" | "pt" | "");
    let digits = (cents / 100).to_string();
    let mut n = String::new();
    for (i, c) in digits.chars().enumerate() {
        if i > 0 && (digits.len() - i) % 3 == 0 && digits.len() > 4 {
            n.push(comma);
        }
        n.push(c);
    }
    if cents % 100 != 0 {
        n += &format!("{point}{:02}", cents % 100);
    }
    let sign = SIGNS.iter().find(|s| s.0 == currency).map_or(currency, |s| s.1);
    if !first {
        return format!("{n}\u{a0}{sign}");
    }
    let letters = sign.len() > 2 && sign.bytes().all(|b| b.is_ascii_uppercase());
    if letters || matches!(locale, "nl" | "pt") { format!("{sign}\u{a0}{n}") } else { format!("{sign}{n}") }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn money_is_written_as_people_read_it() {
        for (cents, currency, locale, want) in [
            (500, "EUR", "it", "5 €"),
            (123_450, "EUR", "it", "1234,50 €"),
            (1_234_500, "EUR", "it", "12.345 €"),
            (1_234_505, "USD", "en", "$12,345.05"),
            (100_000_000, "USD", "", "$1,000,000"),
            (500, "CHF", "en", "CHF 5"),
            (500, "RON", "ro", "5 lei"),
            (500, "BRL", "pt", "R$ 5"),
            (500, "XOF", "fr", "5 XOF"),
        ] {
            assert_eq!(money(cents, currency, locale).replace('\u{a0}', " "), want);
        }
    }
}
