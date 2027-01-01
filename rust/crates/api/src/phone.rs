//! The phone number of a station: what the VoIP provider gave, and whether it works.

use crate::{Answer, Ctx, Fault, bad, ctx};
use data::PhoneLine;
use radio::{clip, numbers, one_line};
use regex::Regex;
use serde::Serialize;
use serde_json::Map;
use std::net::IpAddr;
use std::sync::LazyLock;

#[derive(Serialize)]
struct Said {
    #[serde(flatten)]
    line: PhoneLine,
    /// A password is saved.
    set: bool,
    up: bool,
    error: String,
    code: u16,
    /// This server can talk with the browser of the host, without which nobody can be put on air.
    ready: bool,
}

async fn of(c: &Ctx) -> Result<PhoneLine, Fault> {
    let l = c.app.db.one::<PhoneLine>("WHERE station_id = $1", &[&c.st.id]).await?;
    Ok(l.unwrap_or_else(|| PhoneLine { station_id: c.st.id, transport: "udp".into(), ..Default::default() }))
}

pub async fn show(c: Ctx) -> Answer {
    let p = of(&c).await?;
    says(&c, p)
}

fn says(c: &Ctx, mut line: PhoneLine) -> Answer {
    let s = c.app.phone_state(c.st.id).unwrap_or_default();
    let set = !line.password.is_empty() && !radio::locked(&line.password);
    line.password.clear();
    c.json(&Said { line, set, up: s.up, error: base::i18n::show(&c.lang, &s.error), code: s.code, ready: c.app.rtc.get().is_some() })
}

/// The name, and the port if there is one.
fn split(server: &str) -> (&str, Option<&str>) {
    match server.rsplit_once(':') {
        Some((h, p)) if !h.contains(':') || h.ends_with(']') => (h, Some(p)),
        _ => (server, None),
    }
}

pub async fn save(c: Ctx) -> Answer {
    static NAME: LazyLock<Regex> = LazyLock::new(|| Regex::new("^[a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?$").unwrap());
    let mut p = of(&c).await?;
    let (id, password, server) = (p.id, p.password.clone(), p.server.clone());
    ctx::patch(&mut p, c.change().await?)?;
    (p.id, p.station_id) = (id, c.st.id);
    p.number = clip(&one_line(&p.number), 40).into();
    p.server = p.server.trim().to_lowercase();
    for x in ["sips:", "sip:"] {
        p.server = p.server.strip_prefix(x).unwrap_or(&p.server).into();
    }
    (p.user, p.login) = (clip(&one_line(&p.user), 80).into(), clip(&one_line(&p.login), 80).into());
    // Some write it as an address.
    if let Some((u, h)) = p.user.clone().split_once('@') {
        p.user = u.into();
        if p.server.is_empty() {
            p.server = h.to_lowercase();
        }
    }
    let same = server.is_empty() || crate::outputs::same_host(&format!("sip://{server}"), &format!("sip://{}", p.server));
    if p.password.is_empty() && same {
        p.password = password;
    } else if p.password.is_empty() && !password.is_empty() && !p.server.is_empty() {
        return Err(bad("type_the_secret_again")); // it would go to whoever is at the new address
    }
    p.blocked = numbers(&p.blocked);
    if !["udp", "tcp", "tls"].contains(&&*p.transport) {
        return Err(bad("invalid_address"));
    }
    if p.is_enabled || !p.server.is_empty() {
        let (host, port) = split(&p.server);
        if port.is_some_and(|n| n.parse::<u16>().unwrap_or(0) == 0) {
            return Err(bad("invalid_address"));
        }
        match host.trim_matches(['[', ']']).parse::<IpAddr>() {
            Ok(IpAddr::V6(a)) => c.app.check_address(&format!("http://[{a}]:5060")).await?,
            Ok(a) => c.app.check_address(&format!("http://{a}:5060")).await?,
            Err(_) if !NAME.is_match(host) => return Err(bad("invalid_address")),
            Err(_) => {}
        }
    }
    if p.is_enabled && (p.user.is_empty() || p.user.contains([' ', '<', '>', '"', ';', ':', '/'])) {
        return Err(bad("write_the_user_of_the_phone_number"));
    }
    if p.is_enabled && (p.password.is_empty() || radio::locked(&p.password)) {
        return Err(bad("write_the_password_of_the_phone_number"));
    }
    c.app.db.put(&mut p).await?;
    c.audit("update", "phone", p.id, &p.number, Map::new()).await;
    c.app.tend_phones().await;
    if p.is_enabled {
        c.app.wait_phone(c.st.id).await;
    }
    c.s.rooms.phones(c.st.id).await;
    says(&c, p)
}
