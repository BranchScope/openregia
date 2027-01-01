//! The small programs that other people have written: installing one, saying yes to what it asks for, and trying it.

use crate::{Answer, As, Body, Ctx, Fault, Server, Table, Way, bad, empty, full};
use data::{Extension, Station, User};
use futures_util::FutureExt;
use futures_util::future::BoxFuture;
use http_body_util::BodyExt;
use radio::extensions::{self as ext, Inside};
use radio::{Error, GLOBAL_ACTIONS, STATION_ACTIONS};
use serde::Deserialize;
use serde_json::{Value, json};
use std::collections::BTreeMap;
use std::sync::{Arc, Weak};

pub fn routes(r: &mut Table) {
    r.on("GET", "/api/extensions", "super", "installed_extensions", |c| async move {
        let mut l = vec![];
        for x in c.app.db.all::<Extension>("ORDER BY slug", &[]).await? {
            l.push(shown(&c, &x).await?);
        }
        c.json(&l)
    });
    r.on("POST", "/api/extensions", "super", "install_an_extension_from_its_package", |c| async move {
        let f = c.save_body(ext::LARGEST + (1 << 20)).await?;
        let done = c.app.install_extension(&f, c.me().id).await;
        let _ = tokio::fs::remove_file(&f).await;
        let x = done?;
        c.audit("create", "extension", x.id, &format!("{} {}", x.about.name, x.about.version), Default::default()).await;
        c.created(&shown(&c, &x).await?)
    });
    r.on("PUT", "/api/extensions/{id}", "super", "choose_what_an_extension_may_do", save);
    r.on("DELETE", "/api/extensions/{id}", "super", "remove_an_extension", |c| async move {
        let x = one(&c).await?;
        c.app.remove_extension(x.id).await?;
        c.audit("delete", "extension", x.id, &x.about.name, Default::default()).await;
        c.ok()
    });
    r.on("GET", "/api/extensions/{id}/log", "super", "what_an_extension_has_written", |c| async move { c.json(&c.app.extension_lines(c.id("id"))) });
    r.on("POST", "/api/extensions/{id}/run", "super", "run_an_extension_now", |c| async move {
        #[derive(Deserialize, Default)]
        #[serde(default)]
        struct In {
            station_id: i64,
        }
        let i: In = c.json_in().await?;
        let x = one(&c).await?;
        if ext::asks_more(&x) {
            return Err(bad("say_yes_first_to_what_it"));
        }
        let st = c.app.db.get::<Station>(i.station_id).await?.ok_or(Error::Missing)?;
        c.app.run_extension(&Arc::new(x), st.id, ext::BUTTON, None).await.map_err(Fault::told)?;
        c.ok()
    });
}

async fn one(c: &Ctx) -> Result<Extension, Fault> {
    Ok(c.app.db.get::<Extension>(c.id("id")).await?.ok_or(Error::Missing)?)
}

/// With the names of what it asks for, in place of the words of extension.json.
async fn shown(c: &Ctx, x: &Extension) -> Result<Value, Fault> {
    let named = |l: &[String], all: &[(&str, &str)]| -> Vec<String> { all.iter().filter(|(k, _)| l.iter().any(|x| x == k)).map(|(_, id)| base::note(id, &[])).collect() };
    let mut v = serde_json::to_value(x)?;
    let w = &x.about.wants;
    v["asks"] = [named(&w.actions, &STATION_ACTIONS), named(&w.global, &GLOBAL_ACTIONS)].concat().into();
    let when: Vec<String> = radio::webhooks::triggers().into_iter().filter(|(k, _)| x.about.when.iter().any(|w| w == k)).map(|(_, t)| t).collect();
    v["starts"] = when.into();
    v["waits"] = ext::asks_more(x).into();
    v["settings"] = json!(ext::shown_settings(x));
    v["by"] = c.app.user_by_id(x.user_id).await?.map(|u| if u.name.is_empty() { u.email } else { u.name }).into();
    Ok(v)
}

async fn save(c: Ctx) -> Answer {
    #[derive(Deserialize, Default)]
    #[serde(default)]
    struct In {
        is_enabled: bool,
        stations: Vec<i64>,
        settings: BTreeMap<String, String>,
        /// The version to whose requests somebody says yes: another one may have arrived while they were reading.
        agreed: String,
    }
    let i: In = c.json_in().await?;
    let mut x = one(&c).await?;
    if !i.agreed.is_empty() {
        if i.agreed != x.about.version {
            return Err(bad("another_version_has_arrived_in_the"));
        }
        // It works in the name of whoever says yes.
        (x.granted, x.hosts, x.user_id) = (x.about.wants.clone(), x.about.hosts.clone(), c.me().id);
    }
    if i.is_enabled && ext::asks_more(&x) {
        return Err(bad("say_yes_first_to_what_it"));
    }
    x.is_enabled = i.is_enabled;
    x.stations = c.app.db.list::<i64>("SELECT id FROM stations WHERE id = ANY($1) ORDER BY id", &[&i.stations]).await?;
    if !i.stations.is_empty() && x.stations.is_empty() {
        return Err(Error::Missing.into()); // empty would mean all of them
    }
    ext::write_settings(&mut x, &i.settings)?;
    c.app.db.save(&mut x).await?;
    c.app.load_extensions().await?;
    c.audit("update", "extension", x.id, &x.about.name, Default::default()).await;
    c.json(&shown(&c, &x).await?)
}

/// Of an answer, in bytes.
const LONGEST: usize = 4 << 20;

/// The requests that the extensions make.
pub struct Door(pub Weak<Server>);

impl Inside for Door {
    fn ask(&self, who: User, method: String, path: String, body: Value) -> BoxFuture<'static, (u16, Value)> {
        let s = self.0.upgrade();
        async move {
            let Some(s) = s else { return (503, Value::Null) };
            let b: Body = if body.is_null() { empty() } else { full(body.to_string()) };
            let Ok(mut r) = http::Request::builder().method(&*method).uri(path).header("x-language", "en").header("content-type", "application/json").body(b) else {
                return (400, Value::Null);
            };
            r.extensions_mut().insert(As(who));
            let r = s.answer(r, Way { peer: ([127, 0, 0, 1], 0).into(), tls: false }).await;
            let code = r.status().as_u16();
            let (mut from, mut b) = (r.into_body(), Vec::new());
            while let Some(f) = from.frame().await {
                let Ok(f) = f else { return (502, Value::Null) };
                b.extend_from_slice(f.data_ref().map_or(&[], |d| d));
                if b.len() > LONGEST {
                    return (413, "the answer is too long".into()); // a whole song, or a flow that never ends, is not for them
                }
            }
            (code, serde_json::from_slice(&b).unwrap_or_else(|_| String::from_utf8_lossy(&b).into_owned().into()))
        }
        .boxed()
    }
}
