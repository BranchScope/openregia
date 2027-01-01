//! The page of the month, for who runs the station and, through a private link, for who has to read it without an account.

use crate::ctx::patch;
use crate::public::branding;
use crate::{Answer, Ctx, Fault, Table, bad, missing, slow};
use base::{Time, i18n};
use data::{Campaign, MonthSent, MonthSponsor};
use http::header::{CACHE_CONTROL, HeaderName};
use radio::month::name_of;
use radio::month_post::Reader;
use serde::Deserialize;
use serde_json::{Map, Value, json};
use std::collections::HashMap;
use std::time::Duration;

pub fn routes(r: &mut Table) {
    const BASE: &str = "/api/stations/{station}/reports/month";
    macro_rules! on {
        ($method:literal, $sub:literal, $access:literal, $summary:literal, $h:expr) => {
            r.on($method, &format!("{BASE}{}", $sub), $access, $summary, $h)
        };
    }
    on!("GET", "", "station:reports", "the_page_of_a_month", month);
    on!("GET", "/sponsors/{id}", "station:reports", "a_month_of_a_sponsor", sponsor);
    on!("GET", "/post", "station:profile", "who_receives_the_page_of_the_month", post);
    on!("PUT", "/post", "station:profile", "choose_who_receives_the_page_of_the_month", save_post);
    on!("POST", "/send", "station:profile", "send_the_page_of_a_month_now", send);
    on!("POST", "/link", "station:profile", "new_private_link_to_the_months", |c| link(c, true));
    on!("DELETE", "/link", "station:profile", "close_the_private_link_to_the_months", |c| link(c, false));
    on!("POST", "/sponsors/{id}/link", "station:profile", "new_private_link_for_a_sponsor", |c| sponsor_link(c, true));
    on!("DELETE", "/sponsors/{id}/link", "station:profile", "close_the_private_link_of_a_sponsor", |c| sponsor_link(c, false));
    r.public("GET", "/month/{key}", "the_page_of_a_month_through_its_link", true, open);
}

/// The month in the address, or the last one that is over.
fn asked(c: &Ctx, l: &[String]) -> String {
    let now = name_of(Time::now().at(&c.zone()).date());
    match c.q("m") {
        m if !m.is_empty() => m,
        _ => l.iter().find(|m| **m != now).cloned().unwrap_or(now),
    }
}

async fn month(c: Ctx) -> Answer {
    let e = c.engine();
    let l = e.months().await?;
    let m = e.month(&asked(&c, &l)).await?;
    c.json(&json!({"months": l, "page": m}))
}

async fn sponsor(c: Ctx) -> Answer {
    let (x, e): (Campaign, _) = (c.own().await?, c.engine());
    let l = e.sponsor_months(x.id).await?;
    c.json(&e.sponsor_month(&x, &asked(&c, &l)).await?)
}

async fn post(c: Ctx) -> Answer {
    let (a, e, p) = (&c.app, c.engine(), c.app.month_post(c.st.id).await?);
    let how = a.db.all::<MonthSponsor>("WHERE station_id = $1 ORDER BY id", &[&c.st.id]).await?;
    let all = a.db.all::<Campaign>("WHERE station_id = $1 ORDER BY name", &[&c.st.id]).await?;
    let sponsor = |x: &Campaign| {
        let s = how.iter().find(|s| s.campaign_id == x.id);
        json!({"id": x.id, "name": x.name, "mail": s.map(|s| &*s.mail).unwrap_or_default(), "link": s.map(|s| e.month_url(&s.key, "", "")).unwrap_or_default()})
    };
    let sponsors: Vec<Value> = all.iter().map(sponsor).collect();
    let sent = match c.q("m") {
        m if m.is_empty() => vec![],
        m => a.db.all::<MonthSent>("WHERE station_id = $1 AND month = $2 ORDER BY campaign_id, dest", &[&c.st.id, &m]).await?,
    };
    c.json(&json!({"enabled": p.enabled, "mails": p.mails, "telegram": p.telegram, "locale": p.locale, "link": e.month_url(&p.key, "", ""), "sponsors": sponsors,
        "sent": sent, "mail_ready": a.settings().mail_ready(), "bot": a.telegram_name()}))
}

async fn save_post(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct To {
        id: i64,
        mail: String,
    }
    let (e, mut p) = (c.engine(), c.app.month_post(c.st.id).await?);
    let was = p.enabled;
    let mut change = c.change().await?;
    let sponsors: Vec<To> = data::loose(change.remove("sponsors").unwrap_or_default()).map_err(|_| bad("invalid_data"))?;
    patch(&mut p, change)?;
    if !p.locale.is_empty() {
        p.locale = i18n::matching(&p.locale).unwrap_or_default();
    }
    e.sponsor_mails(&sponsors.into_iter().map(|t| (t.id, t.mail)).collect::<HashMap<_, _>>()).await?;
    e.save_month_post(was, &mut p).await?;
    c.audit("update", "page_of_the_month", "", &c.st.name, Map::new()).await;
    post(c).await
}

async fn send(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        month: String,
    }
    let i: In = c.json_in().await?;
    c.engine().send_month(&i.month).await?;
    c.audit("action", "page_of_the_month", &i.month, &c.st.name, Map::new()).await;
    c.ok()
}

async fn link(c: Ctx, on: bool) -> Answer {
    c.app.month_link(c.st.id, on).await?;
    c.audit("update", "page_of_the_month", "", &c.st.name, Map::new()).await;
    c.ok()
}

async fn sponsor_link(c: Ctx, on: bool) -> Answer {
    let x: Campaign = c.own().await?;
    c.app.sponsor_link(&x, on).await?;
    c.audit("update", "page_of_the_month", x.id, &x.name, Map::new()).await;
    c.ok()
}

/// The page behind a private link, which works also when the public page of the station is off. Only the months that are over: a page that
/// changes every day is not a report.
async fn open(c: Ctx) -> Answer {
    if !c.s.limit.allow(&format!("month|{}", c.net()), 60, Duration::from_secs(60)) {
        return Err(slow());
    }
    let who = c.app.month_reader(c.st.id, c.piece("key")).await?.ok_or_else(missing)?;
    c.set(CACHE_CONTROL, "no-store");
    c.set(HeaderName::from_static("x-robots-tag"), "noindex");
    let e = c.engine();
    let l = match &who {
        Reader::Sponsor(x) => e.sponsor_months(x.id).await?,
        Reader::Station => {
            let now = name_of(Time::now().at(&c.zone()).date());
            e.months().await?.into_iter().filter(|m| *m != now).collect()
        }
    };
    let month = asked(&c, &l);
    let page: Result<Value, Fault> = match &who {
        _ if l.is_empty() => Ok(Value::Null),
        _ if !l.contains(&month) => Err(missing()),
        Reader::Sponsor(x) => Ok(serde_json::to_value(e.sponsor_month(x, &month).await?)?),
        Reader::Station => Ok(serde_json::to_value(e.month(&month).await?)?),
    };
    c.json(&json!({"station": c.st.name, "branding": branding(&c.st), "sponsor": matches!(who, Reader::Sponsor(_)), "months": l, "page": page?}))
}
