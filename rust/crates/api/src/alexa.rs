//! The Alexa skill of a station, and where Amazon asks what to do.

use crate::ctx::patch_value;
use crate::{Answer, Ctx, Fault, Table, missing, slow};
use http::header::{CACHE_CONTROL, CONTENT_DISPOSITION};
use radio::alexa::Signed;
use serde_json::{Map, Value, json};
use std::time::Duration;

const MINUTE: Duration = Duration::from_secs(60);

pub fn routes(r: &mut Table) {
    const BASE: &str = "/api/stations/{station}/alexa";
    let access = "station:webhooks";
    r.on("GET", BASE, access, "the_alexa_skill_of_the_station", state);
    r.on("PUT", BASE, access, "change_the_alexa_skill", save);
    r.on("POST", &format!("{BASE}/try"), access, "check_that_amazon_can_reach_it", attempt);
    r.on("GET", &format!("{BASE}/package"), access, "the_alexa_skill_ready_to_publish", package);
    r.public("POST", "/alexa", "what_alexa_asks", true, ask);
    r.public("GET", "/alexa/{file}", "the_pictures_alexa_shows", true, picture);
}

async fn state(c: Ctx) -> Answer {
    let e = c.engine();
    let st = e.st();
    let mut x = st.alexa.clone();
    if x.locale.is_empty() {
        x.locale = radio::alexa_pack::alexa_language(&c.app.settings().locale).into();
    }
    if x.name.is_empty() {
        x.name = radio::alexa_pack::alexa_guess(&st.name, &x.locale);
    }
    let address = e.alexa_url();
    c.json(&json!({
        "enabled": x.enabled,
        "skill_id": x.skill_id,
        "name": x.name,
        "locale": x.locale,
        "saved": !st.alexa.name.is_empty(), // the name was chosen, not only proposed
        "languages": radio::alexa_pack::LANGUAGES,
        "secure": radio::alexa_can_open(&address), // that address is one Amazon accepts
        "address": address,
        "stream": e.alexa_stream(),
        "texts": e.alexa_texts(&x),
        "call": c.app.last_alexa(st.id),
    }))
}

async fn save(c: Ctx) -> Answer {
    let mut x = c.st.alexa.clone();
    patch_value(&mut x, c.json_in::<Map<String, Value>>().await?)?;
    c.engine().save_alexa(x).await?;
    c.audit("update", "alexa_skill", "", &c.st.name, Map::new()).await;
    state(c).await
}

async fn attempt(c: Ctx) -> Answer {
    c.engine().try_alexa().await?;
    c.ok()
}

async fn package(c: Ctx) -> Answer {
    let b = c.engine().alexa_package().await?;
    c.set(CONTENT_DISPOSITION, &format!("attachment; filename=\"alexa-{}.zip\"", c.st.short_name));
    c.text("application/zip", b)
}

/// What Amazon did not sign gets a 400, as its rules want.
async fn ask(c: Ctx) -> Answer {
    if !c.st.alexa.enabled {
        return Err(missing());
    }
    if !c.s.limit.allow(&format!("alexa|{}", c.net()), 1200, MINUTE) {
        return Err(slow());
    }
    let refused = |e: Fault| Fault { code: 400, ..e };
    let body = c.bytes(64 << 10).await.map_err(refused)?;
    let q = Signed { chain: c.header("signaturecertchainurl"), signature: c.header("signature-256"), body: &body };
    let may = || c.s.limit.allow(&format!("alexa-certificate|{}", c.net()), 10, MINUTE);
    let r = c.engine().ask_alexa(&q, &may).await.map_err(|e| refused(e.into()))?;
    c.json(&r)
}

async fn picture(c: Ctx) -> Answer {
    if !c.st.alexa.enabled {
        return Err(missing());
    }
    let b = c.engine().alexa_picture(c.piece("file")).await?.ok_or_else(missing)?;
    c.set(CACHE_CONTROL, "public, max-age=86400");
    c.text("image/png", b)
}
