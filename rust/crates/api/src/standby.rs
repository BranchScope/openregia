//! The second server: what it asks the main one, and the page of the administrators.

use crate::auth::valid_url;
use crate::{Answer, Ctx, Fault, Table, bad, fault, missing, send, slow};
use data::{STORE_BACKUP, StorageLocation, Time, User};
use radio::is_super;
use radio::standby::Listed;
use serde::Deserialize;
use serde_json::{Map, json};
use std::sync::Arc;
use std::time::Duration;
use store::Drive;

const KEY: &str = "x-standby-key";

pub fn routes(r: &mut Table) {
    // For the standby server, with its key.
    let mut peer = |only_bag: bool, how: &'static str, at: &'static str, what: &'static str, f: fn(Ctx) -> futures_util::future::BoxFuture<'static, Answer>| {
        r.on(how, at, "public", what, move |c| async move {
            let k = c.header(KEY);
            let good = if only_bag { c.app.bag_key(k).await } else { c.app.standby_key(k).await || c.app.bag_key(k).await };
            if !good {
                return Err(fault(403, "the_key_of_the_standby_server"));
            }
            f(c).await
        });
    };
    peer(false, "POST", "/api/standby/hello", "The standby server says it is there", |c| Box::pin(hello(c)));
    peer(false, "GET", "/api/standby/snapshot", "Database, images and keys for the standby server", |c| Box::pin(snapshot(c)));
    peer(false, "GET", "/api/standby/key", "The key of the secrets, closed for the standby server", |c| Box::pin(async move { c.json(&c.app.hand_key(c.header(KEY))) }));
    peer(false, "GET", "/api/standby/files", "Files of a storage, for the standby server", |c| Box::pin(files(c)));
    peer(false, "GET", "/api/standby/file", "One file of a storage, for the standby server", |c| Box::pin(file(c)));
    peer(false, "POST", "/api/standby/listeners", "The standby server says who listens from there", |c| {
        Box::pin(async move {
            let t: radio::Told = c.json_in().await?;
            c.json(&c.app.told_by_the_second(t).await)
        })
    });
    // And for a backpack.
    peer(true, "POST", "/api/standby/trip", "The backpack says what happened", |c| {
        Box::pin(async move {
            let r: radio::backpack::Rows = serde_json::from_slice(&c.bytes(64 << 20).await?)?;
            c.json(&c.app.from_the_bag(r).await?)
        })
    });
    peer(true, "POST", "/api/standby/parcel", "A recording or new music of the backpack", |c| Box::pin(parcel(c)));
    peer(true, "POST", "/api/standby/program", "The program of the backpack, a piece at a time", |c| {
        Box::pin(async move {
            let b = c.bytes(2 << 20).await?;
            let end = b.iter().position(|x| *x == b'\n').ok_or_else(missing)?;
            let h: radio::backpack::Heard = serde_json::from_slice(&b[..end])?;
            if c.app.db.get::<data::Station>(h.station).await?.is_none() {
                return Err(missing());
            }
            c.json(&c.app.hear_the_bag(h, b.slice(end + 1..)))
        })
    });
    peer(true, "GET", "/api/standby/certificate", "The certificate of the usual address, for the backpack", |c| {
        Box::pin(async move {
            let (domain, b) = c.app.hand_certificate().await?;
            c.set(http::HeaderName::from_static("x-domain"), &domain);
            c.text("application/x-pem-file", b)
        })
    });
    // For administrators.
    r.on("GET", "/api/standby", "super", "standby_server", show);
    r.on("POST", "/api/standby/code", "super", "create_the_code_that_pairs", pair);
    r.on("DELETE", "/api/standby/code", "super", "unpair_the_standby_server", |c| async move {
        if c.q("backpack") == "1" {
            c.app.forget_bag().await?;
        } else {
            c.app.forget_standby().await?;
        }
        c.audit("delete", "standby_server", "", "", Map::new()).await;
        c.ok()
    });
    r.on("POST", "/api/standby/join", "public", "turn_this_server_into_the_standby", join);
    r.on("PUT", "/api/standby", "super", "settings_of_the_standby_server", edit);
    r.on("POST", "/api/standby/{action}", "super", "work_on_the_standby_server_copy", action);
}

fn address(s: &str) -> Result<(), Fault> {
    if s.is_empty() { Ok(()) } else { valid_url(s) }
}

async fn hello(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        address: String,
        version: String,
        copied: Option<Time>,
    }
    let i: In = c.json_in().await?;
    address(&i.address)?;
    if c.app.bag_key(c.header(KEY)).await {
        c.app.bag_hello(&i.address, &i.version, i.copied).await?;
    } else {
        c.app.standby_hello(&i.address, &i.version, i.copied).await?;
    }
    c.json(&json!({"version": radio::VERSION}))
}

async fn snapshot(c: Ctx) -> Answer {
    let f = c.app.snapshot().await?;
    let r = send::file(&c.head.headers, &f, "application/gzip").await;
    let _ = tokio::fs::remove_file(&f).await; // whoever has it open goes on reading
    r
}

async fn storage(c: &Ctx) -> Result<Drive, Fault> {
    if c.q("storage") == "0" {
        return Ok(c.app.tv_drive().map_err(radio::Error::from)?);
    }
    // A standby server reaches the storages on the internet by itself. A backpack goes where there is none: it takes everything along.
    let any = c.app.bag_key(c.header(KEY)).await;
    let sql = "WHERE (adapter = 'local' OR $3) AND type <> $1 AND id = $2";
    let l = c.app.db.one::<StorageLocation>(sql, &[&STORE_BACKUP, &c.q_int("storage", 0, 1 << 30), &any]).await?;
    Ok(c.app.driver(l.ok_or_else(missing)?.id).await?)
}

async fn files(c: Ctx) -> Answer {
    let mut out = vec![];
    // The last line is empty: without it the list was cut short.
    let all = storage(&c).await?.walk().await.map_err(radio::Error::from)?;
    for i in all.into_iter().chain([Default::default()]) {
        serde_json::to_writer(&mut out, &Listed { path: i.path, size: i.size, mtime: i.mtime, dir: i.dir })?;
        out.push(b'\n');
    }
    c.text("application/x-ndjson", out)
}

async fn file(c: Ctx) -> Answer {
    let at = storage(&c).await?.local(&store::clean(&c.q("path"))).await.map_err(radio::Error::from)?;
    send::file(&c.head.headers, &at, "application/octet-stream").await
}

async fn show(c: Ctx) -> Answer {
    if let Some(mut s) = c.app.standby_state() {
        (s.set.key, s.set.dns_token) = Default::default();
        return c.json(&json!({"role": "standby", "state": s, "now": Time::now(), "version": radio::VERSION}));
    }
    let mut p = c.app.standby_peer().await;
    let paired = !std::mem::take(&mut p.key_hash).is_empty();
    let (there, ready) = c.app.second_state();
    let mut b = c.app.bag_peer().await;
    let bag = (!std::mem::take(&mut b.peer.key_hash).is_empty()).then_some(b);
    c.json(&json!({"role": "main", "paired": paired, "peer": p, "there": there, "ready": ready, "backpack": bag, "version": radio::VERSION}))
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Join {
    code: String,
    address: String,
    setup: String,
    backpack: bool,
}

async fn pair(c: Ctx) -> Answer {
    if c.app.is_standby() {
        return Err(bad("this_is_already_a_standby_server"));
    }
    let i: Join = c.json_in().await?;
    valid_url(&i.address)?;
    let code = if i.backpack { c.app.new_bag_code(&i.address).await? } else { c.app.new_standby_code(&i.address).await? };
    c.audit("create", "standby_server", "", "", Map::new()).await;
    c.json(&json!({"code": code}))
}

async fn join(c: Ctx) -> Answer {
    let _one = crate::auth::SETUP.lock().await;
    if !c.s.limit.allow(&format!("setup|{}", c.net()), 10, Duration::from_secs(600)) {
        return Err(slow());
    }
    let i: Join = c.json_in().await?;
    if c.app.db.count::<User>("", &[]).await? > 0 {
        if !c.user.as_ref().is_some_and(is_super) {
            return Err(crate::denied());
        }
    } else {
        crate::auth::setup_code(&c, &i.setup)?;
    }
    address(&i.address)?;
    c.app.join_main(&i.code, &i.address).await?;
    c.ok()
}

async fn edit(c: Ctx) -> Answer {
    let Some(s) = c.app.standby_state() else { return share(c).await };
    let mut n = s.set.clone();
    n.dns_token = String::new();
    crate::ctx::patch_value(&mut n, c.change().await?)?;
    (n.address, n.dns_name) = (n.address.trim().trim_end_matches('/').into(), n.dns_name.trim().to_lowercase());
    address(&n.address)?;
    if n.dns_token.is_empty() {
        n.dns_token = s.set.dns_token;
    }
    if n.dns_name.is_empty() {
        n.dns_token.clear();
    } else if !crate::settings::is_domain(&n.dns_name) {
        return Err(bad("only_write_the_domain_for_example"));
    } else if n.dns_token.is_empty() {
        return Err(bad("the_cloudflare_key_is_missing"));
    } else {
        c.app.check_dns(&n.dns_token, &n.dns_name).await?;
    }
    c.app.set_standby(|s| {
        (s.address, s.wait, s.every, s.dns_token, s.dns_name, s.dns_ip) = (n.address, n.wait, n.every, n.dns_token, n.dns_name, n.dns_ip.trim().into());
        if let (Some(b), Some(n)) = (&mut s.bag, n.bag) {
            // The trips are written by the trips.
            *b = radio::backpack::Bag { trip: b.trip.take(), last: b.last.take(), name: radio::clip(n.name.trim(), 60).into(), ..n };
        }
    });
    show(c).await
}

/// On the main server there is one choice: how to share the listeners.
async fn share(c: Ctx) -> Answer {
    let mut p = c.app.standby_peer().await;
    if p.key_hash.is_empty() {
        return Err(bad("there_is_no_standby_server_yet"));
    }
    crate::ctx::patch_value(&mut p, c.change().await?)?;
    let mut s = p.share;
    s.beyond = s.beyond.clamp(0, 1_000_000);
    s.countries.retain(|c| c.len() == 2 && c.bytes().all(|b| b.is_ascii_uppercase()));
    s.countries.dedup();
    if s.on && s.beyond == 0 && s.countries.is_empty() {
        return Err(bad("choose_who_goes_to_the_other"));
    }
    c.app.share_listeners(s).await?;
    c.audit("update", "standby_server", "", "", Map::new()).await;
    show(c).await
}

async fn action(c: Ctx) -> Answer {
    if !c.app.is_standby() {
        return Err(bad("this_isnt_a_standby_server"));
    }
    let app: Arc<radio::App> = c.app.clone();
    match c.piece("action") {
        "copy" => _ = app.copy_main(),
        "on" | "off" | "promote" if app.is_bag() => return Err(missing()),
        "on" => app.take_over(true).await,
        "off" => _ = tokio::spawn(async move { app.give_back().await }),
        "promote" => app.promote().await?,
        "leave" => app.bag_leaves().await?,
        "home" => app.bag_is_back().await?,
        "forget" => app.forget_trip().await?,
        _ => return Err(missing()),
    }
    c.ok()
}

/// Longer than any show.
const LONGEST: u64 = 64 << 30;

async fn parcel(c: Ctx) -> Answer {
    let n = |k: &str| c.q_int(k, 0, i64::MAX);
    let x = radio::backpack::Parcel { kind: c.q("kind"), station: n("station"), show: n("show"), path: c.q("path") };
    if c.app.db.get::<data::Station>(x.station).await?.is_none() {
        return Err(missing());
    }
    let Some(file) = crate::upload::part_of(&c, "backpack", LONGEST).await? else { return c.not_done() };
    c.app.parcel(x, file).await?;
    c.ok()
}
