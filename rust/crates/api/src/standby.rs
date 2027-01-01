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
    let mut peer = |how: &'static str, at: &'static str, what: &'static str, f: fn(Ctx) -> futures_util::future::BoxFuture<'static, Answer>| {
        r.on(how, at, "public", what, move |c| async move {
            if !c.app.standby_key(c.header(KEY)).await {
                return Err(fault(403, "the_key_of_the_standby_server"));
            }
            f(c).await
        });
    };
    peer("POST", "/api/standby/hello", "The standby server says it is there", |c| Box::pin(hello(c)));
    peer("GET", "/api/standby/snapshot", "Database, images and keys for the standby server", |c| Box::pin(snapshot(c)));
    peer("GET", "/api/standby/key", "The key of the secrets, closed for the standby server", |c| Box::pin(async move { c.json(&c.app.hand_key(c.header(KEY))) }));
    peer("GET", "/api/standby/files", "Files of a storage, for the standby server", |c| Box::pin(files(c)));
    peer("GET", "/api/standby/file", "One file of a storage, for the standby server", |c| Box::pin(file(c)));
    peer("POST", "/api/standby/listeners", "The standby server says who listens from there", |c| {
        Box::pin(async move {
            let t: radio::Told = c.json_in().await?;
            c.json(&c.app.told_by_the_second(t).await)
        })
    });
    // For administrators.
    r.on("GET", "/api/standby", "super", "standby_server", show);
    r.on("POST", "/api/standby/code", "super", "create_the_code_that_pairs", pair);
    r.on("DELETE", "/api/standby/code", "super", "unpair_the_standby_server", |c| async move {
        c.app.forget_standby().await?;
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
    c.app.standby_hello(&i.address, &i.version, i.copied).await?;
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
    let l = c.app.db.one::<StorageLocation>("WHERE adapter = 'local' AND type <> $1 AND id = $2", &[&STORE_BACKUP, &c.q_int("storage", 0, 1 << 30)]).await?;
    Ok(c.app.store.get(&l.ok_or_else(missing)?).map_err(radio::Error::from)?)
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
        return c.json(&json!({"role": "standby", "state": s}));
    }
    let mut p = c.app.standby_peer().await;
    let paired = !std::mem::take(&mut p.key_hash).is_empty();
    let (there, ready) = c.app.second_state();
    c.json(&json!({"role": "main", "paired": paired, "peer": p, "there": there, "ready": ready, "version": radio::VERSION}))
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Join {
    code: String,
    address: String,
    setup: String,
}

async fn pair(c: Ctx) -> Answer {
    if c.app.is_standby() {
        return Err(bad("this_is_already_a_standby_server"));
    }
    let i: Join = c.json_in().await?;
    valid_url(&i.address)?;
    let code = c.app.new_standby_code(&i.address).await?;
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
        "on" => app.take_over(true).await,
        "off" => _ = tokio::spawn(async move { app.give_back().await }),
        "promote" => app.promote().await?,
        _ => return Err(missing()),
    }
    c.ok()
}
