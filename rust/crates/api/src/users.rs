//! Who can sign in, and what they can do.

use crate::auth::email;
use crate::{Answer, Ctx, Fault, Table, bad, denied};
use base::{Time, i18n};
use data::{Db, Identity, LoginToken, Role, RolePermission, Streamer, User};
use radio::{Error, GLOBAL_ACTIONS, Noted, STATION_ACTIONS, can_global, can_station, covers, hash_password, hash_token, is_super, said, token, valid_password};
use serde::Deserialize;
use serde_json::{Value, json};
use std::sync::atomic::Ordering::Relaxed;

pub fn routes(r: &mut Table) {
    r.on("GET", "/api/permissions", "user", "available_permissions", |c| async move {
        let named = |l: &[(&str, &str)]| -> Value { l.iter().map(|(k, text)| json!([k, c.t(text, &[])])).collect() };
        c.json(&json!({"global": named(&GLOBAL_ACTIONS), "station": named(&STATION_ACTIONS)}))
    });
    r.on("GET", "/api/users", "global:users", "list_of_users", |c| async move { c.json(&c.app.users("ORDER BY name, email", &[]).await?) });
    r.on("POST", "/api/users", "global:users", "create_a_user", create);
    r.on("PUT", "/api/users/{id}", "global:users", "edit_a_user", edit);
    r.on("DELETE", "/api/users/{id}", "global:users", "delete_a_user", delete);
    r.on("GET", "/api/roles", "global:users", "list_of_roles", roles);
    r.on("POST", "/api/roles", "global:users", "create_a_role", create_role);
    r.on("PUT", "/api/roles/{id}", "global:users", "edit_a_role", edit_role);
    r.on("DELETE", "/api/roles/{id}", "global:users", "delete_a_role", delete_role);
}

async fn supers(db: &Db) -> Result<i64, Fault> {
    Ok(db.value("SELECT count(DISTINCT ur.user_id) FROM user_roles ur JOIN roles r ON r.id = ur.role_id WHERE r.is_super", &[]).await?)
}

async fn save(c: &Ctx, u: &mut User) -> Result<(), Fault> {
    let new = u.id == 0;
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        name: Option<String>,
        email: Option<String>,
        password: String,
        role_ids: Option<Vec<i64>>,
        disable_2fa: bool,
    }
    let i: In = c.json_in().await?;
    if !new && !covers(c.me(), &u.roles) {
        return Err(denied()); // whoever manages users cannot take over someone with more permissions
    }
    let db = &c.app.db;
    if let Some(n) = i.name {
        u.name = n.trim().into();
    }
    if i.email.is_some() || new {
        u.email = email(&i.email.unwrap_or_default())?;
        if db.count::<User>("WHERE email = $1 AND id <> $2", &[&u.email, &u.id]).await? > 0 {
            return Err(bad("a_user_with_this_email_address"));
        }
    }
    if !i.password.is_empty() || new {
        valid_password(&i.password)?;
        u.password_hash = hash_password(&i.password).await;
    }
    if i.disable_2fa {
        (u.totp_secret, u.recovery_codes) = Default::default();
    }
    let mut roles = None;
    if let Some(ids) = i.role_ids {
        let l = c.app.roles("WHERE id = ANY($1) ORDER BY id", &[&ids]).await?;
        if let Some(r) = l.iter().find(|r| !covers(c.me(), std::slice::from_ref(r))) {
            return Err(said!("the_role_role_has_permissions_you", "role" = r.name).into());
        }
        if !new && is_super(u) && !l.iter().any(|r| r.is_super) && supers(db).await? <= 1 {
            return Err(bad("at_least_one_administrator_must_remain"));
        }
        roles = Some(l);
    }
    if new {
        (u.locale, u.theme) = (String::new(), "system".into());
    }
    let tx = db.begin().await?;
    tx.save(u).await?;
    if let Some(l) = roles {
        tx.run("DELETE FROM user_roles WHERE user_id = $1", &[&u.id]).await?;
        for r in &l {
            tx.run("INSERT INTO user_roles (user_id, role_id) VALUES ($1, $2)", &[&u.id, &r.id]).await?;
        }
        u.roles = l;
    }
    if !new {
        tx.run("DELETE FROM login_tokens WHERE user_id = $1", &[&u.id]).await?;
    }
    if !i.password.is_empty() && !new {
        tx.run("DELETE FROM sessions WHERE user_id = $1", &[&u.id]).await?;
    }
    tx.commit().await?;
    u.is_super_role = is_super(u);
    (u.two_fa, u.has_password) = (!u.totp_secret.is_empty(), !u.password_hash.is_empty());
    Ok(())
}

async fn create(c: Ctx) -> Answer {
    let mut u = User::default();
    save(&c, &mut u).await?;
    c.audit("create", "user", u.id, &u.email, Default::default()).await;
    c.json(&u)
}

/// Gives a station to somebody: they can do everything there, and nothing anywhere else. Who is not here yet receives a link to choose a
/// password.
pub async fn give(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        name: String,
        email: String,
    }
    let i: In = c.json_in().await?;
    let (db, email) = (&c.app.db, email(&i.email)?);
    let home = c.home();
    if home.is_empty() {
        return Err(bad("the_public_address_is_missing"));
    }
    // One role for each station, whoever it is given to.
    let all: Vec<String> = STATION_ACTIONS.iter().map(|a| a.0.to_string()).collect();
    let fits = |r: &Role| !r.is_super && r.global.is_empty() && matches!(&r.permissions[..], [p] if p.station_id == c.st.id && all.iter().all(|a| p.actions.contains(a)));
    let found = c.app.roles("ORDER BY id", &[]).await?.into_iter().find(fits);
    let new = Role {
        name: c.t("station_manager_of_station", &[("station", c.st.name.clone())]),
        permissions: vec![RolePermission { station_id: c.st.id, actions: all.clone(), ..Default::default() }],
        ..Default::default()
    };
    let mut role = found.unwrap_or(new);
    if !covers(c.me(), std::slice::from_ref(&role)) {
        return Err(denied());
    }
    let here = db.one::<User>("WHERE email = $1", &[&email]).await?;
    let mut u = here.unwrap_or_else(|| User { name: i.name.trim().into(), email, theme: "system".into(), ..Default::default() });
    let tx = db.begin().await?;
    if role.id == 0 {
        let p = std::mem::take(&mut role.permissions);
        tx.insert(&mut role).await?;
        for mut p in p {
            p.role_id = role.id;
            tx.insert(&mut p).await?;
        }
    }
    if u.id == 0 {
        tx.insert(&mut u).await?;
    }
    tx.run("INSERT INTO user_roles (user_id, role_id) SELECT $1, $2 WHERE NOT EXISTS (SELECT 1 FROM user_roles WHERE user_id = $1 AND role_id = $2)", &[&u.id, &role.id])
        .await?;
    // Whoever has a way in already keeps it.
    let way_in = !u.password_hash.is_empty() || tx.count::<Identity>("WHERE user_id = $1", &[&u.id]).await? > 0;
    let mut link = format!("{home}/login");
    if !way_in {
        let t = token(32);
        tx.insert(&mut LoginToken { user_id: u.id, hash: hash_token(&t), expires_at: Time::now().plus(7.0 * 86400.0), ..Default::default() }).await?;
        link = format!("{home}/recover?token={t}");
    }
    tx.commit().await?;
    c.audit("update", "user", u.id, &u.email, Default::default()).await;
    let s = c.app.settings();
    let mail = s.mail_ready() && {
        let lang = i18n::matching(&u.locale).unwrap_or_else(|| s.locale.clone());
        let what = if way_in { "hi_name_station_is_yours_too" } else { "hi_name_station_is_yours" };
        let text = i18n::t(&lang, what, &[("name", u.name.clone()), ("station", c.st.name.clone()), ("address", link.clone())]);
        c.app
            .send_mail(&[&u.email], &i18n::t(&lang, "station_is_yours", &[("station", c.st.name.clone())]), &text)
            .await
            .noted("the letter for whoever gets a station")
            .is_some()
    };
    c.json(&json!({"link": link, "new": !way_in, "mailed": mail}))
}

async fn edit(c: Ctx) -> Answer {
    let mut u = c.app.user_by_id(c.id("id")).await?.ok_or(Error::Missing)?;
    save(&c, &mut u).await?;
    c.audit("update", "user", u.id, &u.email, Default::default()).await;
    off_air(&c).await;
    c.json(&u)
}

async fn delete(c: Ctx) -> Answer {
    let u = c.app.user_by_id(c.id("id")).await?.ok_or(Error::Missing)?;
    if u.id == c.me().id {
        return Err(bad("you_cant_delete_your_own_account"));
    }
    if !covers(c.me(), &u.roles) {
        return Err(denied());
    }
    c.app.drop_practices("user_id = $1", &[&u.id]).await?;
    let tx = c.app.db.begin().await?;
    for t in ["sessions", "api_keys", "passkeys", "identities", "login_tokens", "user_roles"] {
        tx.run(&format!("DELETE FROM {t} WHERE user_id = $1"), &[&u.id]).await?;
    }
    tx.delete::<User>(u.id).await?;
    tx.commit().await?;
    c.audit("delete", "user", u.id, &u.email, Default::default()).await;
    off_air(&c).await;
    c.ok()
}

/// Ends the live shows from the browser of those who may not make them anymore.
async fn off_air(c: &Ctx) {
    c.s.staff.fetch_add(1, Relaxed);
    for e in c.app.engines() {
        let Some(l) = e.live() else { continue };
        let Ok(Some(d)) = c.app.db.get::<Streamer>(l.streamer).await else { continue };
        let Some(id) = d.username.strip_prefix("studio-").and_then(|n| n.parse().ok()) else { continue };
        if let Ok(u) = c.app.user_by_id(id).await
            && !u.is_some_and(|u| can_station(&u, d.station_id, "studio"))
        {
            e.kick_live(0).await;
        }
    }
}

async fn roles(c: Ctx) -> Answer {
    let mut l = c.app.roles("ORDER BY id", &[]).await?;
    for r in &mut l {
        r.user_count = c.app.db.value("SELECT count(*) FROM user_roles WHERE role_id = $1", &[&r.id]).await?;
    }
    c.json(&l)
}

async fn save_role(c: &Ctx, r: &mut Role) -> Result<(), Fault> {
    if r.is_super {
        return Err(bad("the_administrator_role_cant_be_changed"));
    }
    let mut i: Role = c.json_in().await?;
    if i.name.trim().is_empty() {
        return Err(bad("give_the_role_a_name"));
    }
    // A name that means nothing is left out.
    i.global.retain(|a| radio::GLOBAL_ACTIONS.iter().any(|k| k.0 == a));
    for p in &mut i.permissions {
        p.actions.retain(|a| radio::STATION_ACTIONS.iter().any(|k| k.0 == a));
    }
    // Nobody can grant more than they have.
    let mine = i.global.iter().all(|g| can_global(c.me(), g)) && i.permissions.iter().all(|p| p.actions.iter().all(|a| can_station(c.me(), p.station_id, a)));
    if !mine {
        return Err(bad("you_cant_grant_a_permission_you"));
    }
    (r.name, r.global) = (i.name.trim().into(), i.global);
    let tx = c.app.db.begin().await?;
    tx.save(r).await?;
    tx.run("DELETE FROM role_permissions WHERE role_id = $1", &[&r.id]).await?;
    r.permissions.clear();
    for p in i.permissions.into_iter().filter(|p| !p.actions.is_empty()) {
        let mut p = RolePermission { id: 0, role_id: r.id, ..p };
        tx.insert(&mut p).await?;
        r.permissions.push(p);
    }
    Ok(tx.commit().await?)
}

async fn create_role(c: Ctx) -> Answer {
    let mut r = Role::default();
    save_role(&c, &mut r).await?;
    c.audit("create", "role", r.id, &r.name, Default::default()).await;
    c.json(&r)
}

async fn role(c: &Ctx) -> Result<Role, Fault> {
    let r = c.app.roles("WHERE id = $1", &[&c.id("id")]).await?.pop().ok_or(Error::Missing)?;
    if covers(c.me(), std::slice::from_ref(&r)) { Ok(r) } else { Err(denied()) }
}

async fn edit_role(c: Ctx) -> Answer {
    let mut r = role(&c).await?;
    save_role(&c, &mut r).await?;
    c.audit("update", "role", r.id, &r.name, Default::default()).await;
    off_air(&c).await;
    c.json(&r)
}

async fn delete_role(c: Ctx) -> Answer {
    let r = role(&c).await?;
    if r.is_super {
        return Err(bad("the_administrator_role_cant_be_deleted"));
    }
    let tx = c.app.db.begin().await?;
    tx.run("DELETE FROM user_roles WHERE role_id = $1", &[&r.id]).await?;
    tx.run("DELETE FROM role_permissions WHERE role_id = $1", &[&r.id]).await?;
    tx.delete::<Role>(r.id).await?;
    tx.commit().await?;
    c.audit("delete", "role", r.id, &r.name, Default::default()).await;
    off_air(&c).await;
    c.ok()
}
