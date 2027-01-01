//! The settings of the whole installation.

use crate::auth::valid_url;
use crate::ctx::{change_of, diff, patch_value, to_map};
use crate::{Answer, Ctx, Fault, Table, bad};
use base::{i18n, note};
use data::{AuditLog, CustomField, Station};
use http::header::CONTENT_TYPE;
use radio::{Error, Settings, is_super, said, slug};
use regex::Regex;
use serde::Deserialize;
use serde_json::{Map, Value, json};
use std::sync::LazyLock;

pub fn routes(r: &mut Table) {
    r.on("GET", "/api/settings", "global:settings", "system_settings", get);
    r.on("PUT", "/api/settings", "global:settings", "change_the_settings", put);
    r.on("POST", "/api/settings/test-email", "global:settings", "send_a_test_email", test_mail);
    r.on("POST", "/api/settings/geo", "global:settings", "download_or_upload_the_geolocation_database", geo);
    r.on("DELETE", "/api/settings/geo", "global:settings", "remove_the_geolocation_database", |c| async move {
        c.app.remove_geo().await;
        c.ok()
    });
    r.on("GET", "/api/custom-fields", "user", "custom_fields", |c| async move { c.json(&c.app.db.all::<CustomField>("ORDER BY id", &[]).await?) });
    r.on("POST", "/api/custom-fields", "global:custom_fields", "create_a_field", |c| async move { save_field(&c, CustomField::default()).await });
    r.on("PUT", "/api/custom-fields/{id}", "global:custom_fields", "edit_a_field", |c| async move {
        let f = c.app.db.get::<CustomField>(c.id("id")).await?.ok_or(Error::Missing)?;
        save_field(&c, f).await
    });
    r.on("DELETE", "/api/custom-fields/{id}", "global:custom_fields", "delete_a_field", |c| async move {
        c.app.db.delete::<CustomField>(c.id("id")).await?;
        c.ok()
    });
    r.on("GET", "/api/audit", "global:logs", "activity_log", activity);
}

fn view(s: &Settings) -> Map<String, Value> {
    let mut m = to_map(s);
    for k in ["secret", "smtp_password", "turn_password"] {
        m.remove(k);
    }
    m.insert("has_smtp_password".into(), (!s.smtp_password.is_empty()).into());
    m.insert("has_turn_password".into(), (!s.turn_password.is_empty()).into());
    m
}

/// Puts new settings in order, and refuses those that cannot work.
fn check(old: &Settings, n: &mut Settings, all: bool, recoverable: bool) -> Result<(), Error> {
    if !all {
        // From here one could read everyone's email, and with it get into their accounts.
        let o = old.clone();
        (n.base_url, n.https_domain, n.force_https, n.trust_proxy) = (o.base_url, o.https_domain, o.force_https, o.trust_proxy);
        (n.smtp_host, n.smtp_port, n.smtp_secure, n.smtp_user) = (o.smtp_host, o.smtp_port, o.smtp_secure, o.smtp_user);
        (n.smtp_password, n.smtp_from, n.smtp_from_name) = (o.smtp_password, o.smtp_from, o.smtp_from_name);
    }
    (n.secret, n.setup_done, n.backup_last, n.backup_last_error) = (old.secret.clone(), true, old.backup_last, old.backup_last_error.clone());
    (n.backup_continuous_id, n.backup_continuous_days) = (old.backup_continuous_id.clone(), n.backup_continuous_days.clamp(1, 90));
    if n.smtp_password.is_empty() {
        n.smtp_password = old.smtp_password.clone();
    }
    n.turn_url = n.turn_url.trim().into();
    if n.turn_url.is_empty() {
        (n.turn_user, n.turn_password) = Default::default();
    } else if n.turn_password.is_empty() {
        n.turn_password = old.turn_password.clone();
    }
    if n.backup_encrypt && !old.backup_encrypt && !recoverable {
        return Err(said!("encrypted_backups_need_a_way")); // with the server gone, nobody could open them anymore
    }
    n.stun_url = n.stun_url.trim().into();
    for (all, kinds) in [(&n.stun_url, ["stun", "stuns"]), (&n.turn_url, ["turn", "turns"])] {
        for u in all.split_whitespace() {
            if u == "none" && kinds[0] == "stun" {
                continue;
            }
            if !u.split_once(':').is_some_and(|(k, rest)| kinds.contains(&k) && !rest.is_empty()) {
                return Err(said!("this_address_starts_with_kind", "address" = u, "kind" = format!("{}:", kinds[0])));
            }
        }
    }
    n.base_url = n.base_url.trim().trim_end_matches('/').into();
    if !n.base_url.is_empty() {
        valid_url(&n.base_url).map_err(|f| f.why)?;
    }
    n.https_domain = n.https_domain.trim().to_lowercase();
    if !n.https_domain.is_empty() && !is_domain(&n.https_domain) {
        return Err(said!("only_write_the_domain_for_example"));
    }
    n.locale = i18n::matching(&n.locale).ok_or_else(|| said!("unknown_language"))?;
    if !matches!(&*n.analytics_level, "full" | "anonymous" | "none") {
        return Err(said!("invalid_statistics_level"));
    }
    if n.backup_time < 0 || n.backup_time / 100 > 23 || n.backup_time % 100 > 59 {
        return Err(said!("invalid_backup_time"));
    }
    (n.sync_minutes, n.cache_gb) = (n.sync_minutes.clamp(1, 1440), n.cache_gb.clamp(1, 100_000));
    Ok(())
}

async fn get(c: Ctx) -> Answer {
    let mut m = view(&c.app.settings());
    m.insert("geo".into(), c.app.geo.info());
    m.insert("cert".into(), serde_json::to_value(c.app.cert().as_deref())?);
    let p = c.cfg();
    m.insert("ports".into(), json!({"stream": p.public_stream, "shoutcast": p.public_shoutcast, "sftp": p.public_sftp}));
    c.json(&m)
}

async fn put(c: Ctx) -> Answer {
    let change = change_of(&c.bytes(1 << 20).await?)?;
    if let Some(id) = change.get("main_station_id").and_then(|v| v.as_i64()).filter(|i| *i != 0)
        && c.app.db.get::<Station>(id).await?.is_none()
    {
        return Err(bad("station_not_found"));
    }
    let (all, recoverable) = (is_super(c.me()), c.app.recoverable().await);
    let (mut old, mut now, mut wrong) = (Settings::default(), Settings::default(), None::<Fault>);
    let done = c
        .app
        .update_settings(|n| {
            old = n.clone();
            if let Err(f) = patch_value(n, change) {
                let why = f.why.clone();
                wrong = Some(f);
                return Err(why);
            }
            check(&old, n, all, recoverable)?;
            now = n.clone();
            Ok(())
        })
        .await;
    if let Some(f) = wrong {
        return Err(f);
    }
    done?;
    c.audit("update", "settings", "", "", diff(&view(&old), &view(&now))).await;
    c.json(&view(&now))
}

async fn test_mail(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        to: String,
    }
    let i: In = c.json_in().await?;
    let subject = c.t("test_from_name", &[("name", c.app.settings().instance_name.clone())]);
    let sent = c.app.send_mail(&[&i.to], &subject, &c.t("if_you_can_read_this_message", &[])).await;
    sent.map_err(|e| Fault { code: 400, why: e, tag: "".into() })?;
    c.ok()
}

async fn geo(c: Ctx) -> Answer {
    if c.header(CONTENT_TYPE.as_str()).starts_with("application/octet-stream") {
        let body = c.take_body().unwrap_or_else(crate::empty);
        c.app.install_geo(crate::send::reader(body)).await?;
    } else {
        c.app.download_geo().await.map_err(|e| said!("download_failed_error", "error" = e.pack()))?;
    }
    c.json(&c.app.geo.info())
}

async fn save_field(c: &Ctx, mut f: CustomField) -> Answer {
    let i: CustomField = c.json_in().await?;
    if i.name.trim().is_empty() {
        return Err(bad("give_the_field_a_name"));
    }
    if f.short_name.is_empty() {
        f.short_name = slug(radio::either(&i.short_name, &i.name)).replace('-', "_");
    }
    (f.name, f.auto_tag) = (i.name.trim().into(), i.auto_tag.trim().into());
    c.app.db.save(&mut f).await?;
    c.json(&f)
}

async fn activity(c: Ctx) -> Answer {
    let q = c.q("q");
    let like = format!("%{}%", radio::like(&q.to_lowercase()));
    let which = "WHERE ($1 = '' OR lower(user_name) LIKE $2 OR lower(target) LIKE $2 OR lower(class) LIKE $2)";
    let total = c.app.db.count::<AuditLog>(which, &[&q, &like]).await?;
    let (limit, from) = (c.q_int("limit", 50, 200), c.q_int("offset", 0, 1 << 30));
    let mut l = c.app.db.all::<AuditLog>(&format!("{which} ORDER BY id DESC LIMIT $3 OFFSET $4"), &[&q, &like, &limit, &from]).await?;
    let old = note("broadcast", &[]);
    for a in l.iter_mut().filter(|a| a.class == old) {
        a.target = note(&a.target, &[]); // up to 1.4 these were written without a mark
    }
    c.json(&json!({"total": total, "rows": l}))
}

pub fn is_domain(s: &str) -> bool {
    static DOMAIN: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]$").unwrap());
    DOMAIN.is_match(s)
}
