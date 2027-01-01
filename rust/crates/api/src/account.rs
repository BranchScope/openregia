//! What people do with their own account.

use crate::auth::{check_totp, email};
use crate::{Answer, Ctx, Fault, Table, bad, fault, slow};
use base::i18n;
use base64::Engine as _;
use base64::prelude::BASE64_STANDARD;
use data::{ApiKey, KeyLimits, Session, Station, Time};
use radio::{GLOBAL_ACTIONS, STATION_ACTIONS, can_global, can_station, check_password, hash_password, hash_token, is_super, token, valid_password};
use serde::Deserialize;
use serde_json::{Map, Value, json};
use std::time::Duration;

pub fn routes(r: &mut Table) {
    r.on("GET", "/api/me", "user", "user_permissions_and_stations", me);
    r.on("PUT", "/api/me", "user", "edit_the_profile", edit);
    r.on("POST", "/api/me/password", "user", "change_the_password", password);
    r.on("POST", "/api/me/2fa/begin", "user", "prepare_two_step_verification", begin_two);
    r.on("POST", "/api/qr", "user", "an_image_with_the_link", picture);
    r.on("POST", "/api/me/2fa/enable", "user", "turn_on_two_step_verification", enable_two);
    r.on("POST", "/api/me/2fa/disable", "user", "turn_off_two_step_verification", disable_two);
    r.on("GET", "/api/me/keys", "user", "my_api_keys", keys);
    r.on("POST", "/api/me/keys", "user", "create_an_api_key", new_key);
    r.on("DELETE", "/api/me/keys/{id}", "user", "delete_an_api_key", delete_key);
    r.on("GET", "/api/me/sessions", "user", "signed_in_devices", devices);
    r.on("DELETE", "/api/me/sessions/{id}", "user", "sign_out_a_device", sign_out);
}

async fn me(c: Ctx) -> Answer {
    // Whoever keeps using it stays signed in.
    if let (Some(k), Some(_)) = (c.cookie(crate::COOKIE), &c.session) {
        c.give_session(&k, radio::SESSION_DAYS * 86400);
    }
    let u = c.me();
    let mut stations = vec![];
    for s in c.app.db.all::<Station>("ORDER BY name", &[]).await? {
        let may: Vec<&str> = STATION_ACTIONS.iter().map(|a| a.0).filter(|a| can_station(u, s.id, a)).collect();
        if may.is_empty() {
            continue;
        }
        stations.push(
            json!({"id": s.id, "uuid": s.uuid, "name": s.name, "short_name": s.short_name, "is_enabled": s.is_enabled, "accent": s.branding.accent, "room": s.room.enabled, "permissions": may}),
        );
    }
    let global: Vec<&str> = GLOBAL_ACTIONS.iter().map(|a| a.0).filter(|a| can_global(u, a)).collect();
    c.json(&json!({"user": u, "global": global, "stations": stations, "locked": c.app.some_locked() && is_super(u)}))
}

impl Ctx {
    /// Guards what decides who can sign in as this person: an API key, which often lives in a script, isn't enough.
    pub fn signed_in(&self) -> Result<(), Fault> {
        if self.session.is_none() { Err(fault(403, "this_takes_signing_in")) } else { Ok(()) }
    }

    /// Compares the password of whoever makes the request. Not too many times.
    pub async fn my_password(&self, typed: &str, wrong: &str) -> Result<(), Fault> {
        if !self.s.limit.allow(&format!("pw|{}", self.me().id), 8, Duration::from_secs(600)) {
            return Err(slow());
        }
        if check_password(&self.me().password_hash, typed).await { Ok(()) } else { Err(bad(wrong)) }
    }
}

async fn edit(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        name: Option<String>,
        email: Option<String>,
        locale: Option<String>,
        theme: Option<String>,
        current_password: String,
    }
    let i: In = c.json_in().await?;
    let mut u = c.me().clone();
    if let Some(n) = i.name {
        u.name = n.trim().into();
    }
    if let Some(l) = i.locale {
        match i18n::matching(&l) {
            Some(l) => u.locale = l,
            None if l.is_empty() => u.locale.clear(),
            None => {}
        }
    }
    if let Some(t) = i.theme.filter(|t| matches!(&**t, "system" | "light" | "dark")) {
        u.theme = t;
    }
    if let Some(e) = i.email.filter(|e| *e != u.email) {
        c.signed_in()?;
        let e = email(&e)?;
        c.my_password(&i.current_password, "to_change_your_email_type").await?;
        u.email = e;
        c.app.drop_links(u.id).await?;
    }
    c.app.db.update(&mut u, &["name", "locale", "theme", "email"]).await?;
    c.ok()
}

async fn password(c: Ctx) -> Answer {
    c.signed_in()?;
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        current: String,
        password: String,
    }
    let i: In = c.json_in().await?;
    if c.me().has_password {
        c.my_password(&i.current, "the_current_password_isnt_right").await?;
    }
    valid_password(&i.password)?;
    c.app.db.run("UPDATE users SET password_hash = $2 WHERE id = $1", &[&c.me().id, &hash_password(&i.password).await]).await?;
    c.app.drop_links(c.me().id).await?;
    // Whoever was signed in elsewhere has to sign in again.
    let here = c.session.as_ref().map_or("", |s| &s.id);
    c.app.db.run("DELETE FROM sessions WHERE user_id = $1 AND id <> $2", &[&c.me().id, &here]).await?;
    c.ok()
}

fn base32(b: &[u8]) -> String {
    let mut out = String::new();
    let (mut have, mut n) = (0u32, 0);
    for x in b {
        (have, n) = (have << 8 | *x as u32, n + 8);
        while n >= 5 {
            n -= 5;
            out.push(b"ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"[(have >> n & 31) as usize] as char);
        }
    }
    if n > 0 {
        out.push(b"ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"[(have << (5 - n) & 31) as usize] as char);
    }
    out
}

/// Draws a text for the camera of a phone, with squares of `side` points.
pub(crate) fn draw(text: &str, side: u32) -> Option<String> {
    let q = qrcodegen::QrCode::encode_text(text, qrcodegen::QrCodeEcc::Medium).ok()?;
    let edge = q.size() as u32 + 4; // two squares of white around it
    let img = image::GrayImage::from_fn(edge * side, edge * side, |x, y| {
        let dark = q.get_module((x / side) as i32 - 2, (y / side) as i32 - 2);
        image::Luma([if dark { 0 } else { 255 }])
    });
    let mut out = std::io::Cursor::new(vec![]);
    img.write_to(&mut out, image::ImageFormat::Png).ok()?;
    Some(format!("data:image/png;base64,{}", BASE64_STANDARD.encode(out.into_inner())))
}

async fn begin_two(c: Ctx) -> Answer {
    c.signed_in()?;
    let secret = base32(&vault::random::<20>());
    let e = |s: &str| percent_encoding::utf8_percent_encode(s, percent_encoding::NON_ALPHANUMERIC).to_string();
    let name = c.app.settings().instance_name.clone();
    let link = format!("otpauth://totp/{0}:{1}?algorithm=SHA1&digits=6&issuer={0}&period=30&secret={secret}", e(&name), e(&c.me().email));
    c.json(&json!({"secret": secret, "qr": draw(&link, 5)}))
}

async fn picture(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        text: String,
    }
    let i: In = c.json_in().await?;
    let image = if i.text.is_empty() || i.text.len() > 1000 { None } else { draw(&i.text, 6) };
    c.json(&json!({"image": image.ok_or_else(|| bad("the_text_is_too_long"))?}))
}

async fn enable_two(c: Ctx) -> Answer {
    c.signed_in()?;
    let mut u = c.me().clone();
    if !u.totp_secret.is_empty() {
        return Err(bad("two_step_verification_is_already_on"));
    }
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        secret: String,
        code: String,
    }
    let i: In = c.json_in().await?;
    check_totp(u.id, &i.secret, i.code.trim(), base::time::unix()).map_err(|e| bad(if e == "wrong_code" { "the_code_doesnt_match_check" } else { e }))?;
    let (mut codes, mut kept) = (vec![], vec![]);
    for _ in 0..8 {
        let t = token(8).replace('-', "a").replace('_', "b").to_lowercase();
        codes.push(format!("{}-{}", &t[..5], &t[5..10]));
        kept.push(hash_token(&t[..10]));
    }
    (u.totp_secret, u.recovery_codes) = (i.secret, kept);
    c.app.db.update(&mut u, &["totp_secret", "recovery_codes"]).await?;
    c.audit("update", "user", u.id, &u.email, Map::from_iter([("2fa".to_string(), Value::Bool(true))])).await;
    c.json(&json!({"recovery_codes": codes}))
}

async fn disable_two(c: Ctx) -> Answer {
    c.signed_in()?;
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        password: String,
    }
    let i: In = c.json_in().await?;
    c.my_password(&i.password, "the_password_isnt_right").await?;
    let mut u = c.me().clone();
    (u.totp_secret, u.recovery_codes) = Default::default();
    c.app.db.update(&mut u, &["totp_secret", "recovery_codes"]).await?;
    c.audit("update", "user", u.id, &u.email, Map::from_iter([("2fa".to_string(), Value::Bool(false))])).await;
    c.ok()
}

async fn keys(c: Ctx) -> Answer {
    c.json(&c.app.db.all::<ApiKey>("WHERE user_id = $1 ORDER BY created_at", &[&c.me().id]).await?)
}

async fn new_key(c: Ctx) -> Answer {
    c.signed_in()?;
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        comment: String,
        expires_at: Option<Time>,
        limits: Option<KeyLimits>,
    }
    let i: In = c.json_in().await?;
    if i.comment.trim().is_empty() {
        return Err(bad("write_what_the_key_is_for"));
    }
    if i.expires_at.is_some_and(|t| t.ago() > 0.0) {
        return Err(bad("choose_a_day_that_has_yet_to_come"));
    }
    if let Some(l) = &i.limits {
        if l.actions.is_empty() && l.global.is_empty() {
            return Err(bad("choose_at_least_one_permission"));
        }
        let known = |all: &[(&str, &str)], l: &[String]| l.iter().all(|a| all.iter().any(|k| k.0 == a));
        if !known(&STATION_ACTIONS, &l.actions) || !known(&GLOBAL_ACTIONS, &l.global) {
            return Err(bad("unknown_permission"));
        }
    }
    let secret = token(24);
    let (mut hash, mut sealed) = (hash_token(&secret), String::new());
    if i.limits.is_some() || i.expires_at.is_some() {
        std::mem::swap(&mut hash, &mut sealed);
    }
    let mut k = ApiKey {
        id: hash_token(&token(8))[..12].into(),
        user_id: c.me().id,
        hash,
        sealed,
        comment: i.comment,
        expires_at: i.expires_at,
        limits: i.limits,
        ..Default::default()
    };
    c.app.db.insert(&mut k).await?;
    k.secret = format!("{}:{secret}", k.id);
    c.audit("create", "api_key", &k.id, &k.comment, Map::new()).await;
    c.json(&k)
}

async fn delete_key(c: Ctx) -> Answer {
    let Some(k) = c.app.db.one::<ApiKey>("WHERE user_id = $1 AND id = $2", &[&c.me().id, &c.piece("id")]).await? else { return c.ok() };
    c.app.db.run("DELETE FROM api_keys WHERE user_id = $1 AND id = $2", &[&k.user_id, &k.id]).await?;
    c.audit("delete", "api_key", &k.id, &k.comment, Default::default()).await;
    c.ok()
}

async fn devices(c: Ctx) -> Answer {
    let mut l = c.app.db.all::<Session>("WHERE user_id = $1 AND two_fa_ok AND expires_at > now() ORDER BY last_seen DESC", &[&c.me().id]).await?;
    for s in &mut l {
        s.current = c.session.as_ref().is_some_and(|x| x.id == s.id);
    }
    c.json(&l)
}

async fn sign_out(c: Ctx) -> Answer {
    c.signed_in()?;
    c.app.db.run("DELETE FROM sessions WHERE user_id = $1 AND id = $2", &[&c.me().id, &c.piece("id")]).await?;
    c.ok()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn letters_for_the_app() {
        assert_eq!(base32(b"12345678901234567890"), "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ");
        assert_eq!(base32(b"a"), "ME");
        assert!(draw("https://radio.example/x", 6).unwrap().starts_with("data:image/png;base64,iVBOR"));
    }
}
