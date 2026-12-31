//! The key that seals the secrets, and the ways back when it gets lost. Who holds them opens every backup, so each action that shows or
//! changes one asks for the password of the account again.

use crate::{Answer, Ctx, Fault, Table, bad, bad_with, fault, full, slow};
use base::{err, note};
use http::header::{CACHE_CONTROL, CONTENT_DISPOSITION, CONTENT_TYPE, HeaderValue};
use serde::Deserialize;
use serde_json::{Map, json};
use std::time::Duration;

/// Characters of the password of the backups.
const SHORTEST: usize = 12;

#[derive(Default, Deserialize)]
#[serde(default)]
struct Asked {
    /// Of the account.
    password: String,
    /// Of the backups.
    new: String,
}

pub fn routes(r: &mut Table) {
    r.on("GET", "/api/keys", "super", "the_key_of_the_secrets", |c| async move { c.json(&c.app.key_state().await) });
    r.on("POST", "/api/keys/code", "super", "make_a_recovery_code", |c| async move {
        c.is_me().await?;
        let code = c.app.new_recovery_code().await?;
        c.audit("create", "recovery_code", "", "", Map::new()).await;
        c.json(&json!({"code": code}))
    });
    r.on("PUT", "/api/keys/password", "super", "choose_the_backup_password", password);
    r.on("POST", "/api/keys/change", "super", "change_the_key", |c| async move {
        c.is_me().await?;
        let code = c.app.change_key().await?;
        c.audit("update", "secrets_key", "", "", Map::new()).await;
        c.json(&json!({"code": code}))
    });
    r.on("POST", "/api/keys/file", "super", "download_the_key", |c| async move {
        c.is_me().await?;
        c.audit("action", "secrets_key", "", &note("downloaded", &[]), Map::new()).await;
        let mut r = crate::Response::new(full(c.app.key_file()));
        for (k, v) in [(CONTENT_TYPE, "text/plain; charset=utf-8"), (CONTENT_DISPOSITION, "attachment; filename=\"openregia.key\""), (CACHE_CONTROL, "no-store")] {
            r.headers_mut().insert(k, HeaderValue::from_static(v));
        }
        Ok(r)
    });
    r.on("POST", "/api/keys/unlock", "super", "open_the_locked_secrets", unlock);
    r.on("POST", "/api/keys/give-up", "super", "start_over_with_the_locked_secrets", |c| async move {
        c.is_me().await?;
        c.app.give_up().await?;
        c.audit("delete", "secrets_key", "", &note("locked_secrets", &[]), Map::new()).await;
        c.ok()
    });
}

impl Ctx {
    /// A standby server has the key of the main one, and works on it there.
    fn may_write(&self) -> Result<(), Fault> {
        if self.app.standby().is_some() { Err(fault(409, "do_this_on_the_main_server")) } else { Ok(()) }
    }

    /// Lets an action pass only after the password of the account, and never with an API key.
    async fn is_me(&self) -> Result<Asked, Fault> {
        self.signed_in()?;
        self.may_write()?;
        let i: Asked = self.json_in().await?;
        self.my_password(&i.password, "the_password_isnt_right").await?;
        self.set(CACHE_CONTROL, "no-store");
        Ok(i)
    }
}

async fn password(c: Ctx) -> Answer {
    let i = c.is_me().await?;
    let new = &i.new;
    if !new.is_empty() {
        if new.chars().count() < SHORTEST {
            return Err(bad_with(err("the_backup_password_needs_n_characters", &[("n", &SHORTEST)])));
        }
        if *new == i.password {
            return Err(bad("the_backup_password_must_be_different"));
        }
        let first = new.chars().next();
        if new.trim() != new || new.chars().all(|c| Some(c) == first) {
            return Err(bad("the_backup_password_is_too_simple"));
        }
    }
    c.app.set_backup_password(new).await.map_err(Fault::told)?;
    let set = Map::from_iter([("set".to_string(), (!new.is_empty()).into())]);
    c.audit("update", "backup_password", "", "", set).await;
    c.ok()
}

async fn unlock(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        secret: String,
    }
    c.signed_in()?;
    c.may_write()?;
    let i: In = c.json_in().await?;
    if !c.s.limit.allow(&format!("pw|{}", c.me().id), 8, Duration::from_secs(600)) {
        return Err(slow());
    }
    c.app.unlock(&i.secret).await.map_err(Fault::told)?;
    c.audit("action", "secrets_key", "", &note("unlocked", &[]), Map::new()).await;
    c.json(&c.app.key_state().await)
}
