//! The first setup, and signing in.

use crate::{Answer, Ctx, Fault, Server, Table, bad, fault, host, sign_in, slow};
use base::{Time, i18n};
use data::{LoginToken, Role, Session, User};
use hmac::{Hmac, KeyInit, Mac};
use http::header::SET_COOKIE;
use radio::{Noted, SESSION_DAYS, check_password, hash_password, hash_token, is_super, same, token, valid_password};
use serde::Deserialize;
use serde_json::{Value, json};
use std::collections::HashMap;
use std::sync::{LazyLock, Mutex};
use std::time::Duration;

const TEN: Duration = Duration::from_secs(600);
const HOUR: Duration = Duration::from_secs(3600);

pub fn routes(r: &mut Table) {
    r.on("GET", "/api/status", "public", "installation_status", status);
    r.on("POST", "/api/setup", "public", "first_setup", setup);
    r.on("POST", "/api/auth/login", "public", "sign_in_with_email_and_password", enter);
    r.on("POST", "/api/auth/2fa", "public", "second_factor", second_factor);
    r.on("POST", "/api/auth/logout", "public", "sign_out", leave);
    r.on("POST", "/api/auth/forgot", "public", "request_a_new_password", forgot);
    r.on("POST", "/api/auth/reset", "public", "set_the_new_password", reset);
}

/// What anybody may know of this installation.
pub fn about(s: &Server, host: &str) -> Value {
    let (a, st) = (&s.app, s.app.settings());
    let home = a.station_at(host).or_else(|| s.main_station().filter(|_| st.main_home)).map(|m| m.short_name.clone()).unwrap_or_default();
    json!({"setup_done": st.setup_done, "home_station": home, "main_station": st.main_station_id, "name": st.instance_name, "version": radio::VERSION, "update": "",
        "instance": a.instance_id(), "standby": a.is_standby(), "backpack": match a.is_bag() {
            false => "",
            true if a.passive() => "home",
            true => "out",
        }, "locale": st.locale, "public_home": st.public_home, "mail": st.mail_ready(), "custom_css": st.custom_css,
        "setup_code": !st.setup_done && !a.setup_code.is_empty(), "needs_2fa": false})
}

async fn status(c: Ctx) -> Answer {
    let mut v = about(&c.s, host(&c.head));
    if c.user.as_ref().is_some_and(is_super) {
        v["update"] = c.app.update_ready().into();
    }
    v["needs_2fa"] = c.session.as_ref().is_some_and(|s| !s.two_fa_ok).into();
    v["ways"] = crate::sign_ins::ways(&c.app).await;
    c.json(&v)
}

/// The address of an e-mail, and nothing else.
pub fn email(s: &str) -> Result<String, Fault> {
    let s = s.trim();
    radio::address(s).filter(|a| a == s).map(|a| a.to_lowercase()).ok_or_else(|| bad("invalid_email_address"))
}

impl Ctx {
    pub(crate) fn give_session(&self, token: &str, seconds: i64) {
        let safe = if self.secure { "; Secure" } else { "" };
        self.add(SET_COOKIE, &format!("{}={token}; Path=/; Max-Age={seconds}; HttpOnly{safe}; SameSite=Lax", crate::COOKIE));
    }

    pub(crate) async fn let_in(&self, u: &User, full: bool) -> Result<(), Fault> {
        let t = self.app.new_session(u.id, &self.ip, self.header("user-agent"), full).await?;
        self.give_session(&t, SESSION_DAYS * 86400);
        Ok(())
    }

    /// The address of this installation, to write in a message. The one in the request isn't believed: whoever sends it can write any, and
    /// the link with the key to the account would go there.
    pub(crate) fn home(&self) -> String {
        let s = self.app.settings();
        if !s.base_url.is_empty() {
            return s.base_url.clone();
        }
        if !s.https_domain.is_empty() {
            return format!("https://{}", s.https_domain);
        }
        let h = host(&self.head);
        let near = url::Url::parse(&format!("http://{h}")).is_ok_and(|u| match u.host() {
            Some(url::Host::Domain(d)) => d == "localhost",
            Some(url::Host::Ipv4(a)) => radio::outside::local(a.into()),
            Some(url::Host::Ipv6(a)) => radio::outside::local(a.into()),
            None => false,
        });
        if near { format!("http://{h}") } else { String::new() } // at home, or trying it out
    }

    /// Accepts the code from the app or a recovery code, which works only once.
    async fn check_code(&self, u: &mut User, code: &str) -> Result<(), &'static str> {
        let code = code.trim().to_lowercase();
        // After a restore elsewhere the recovery codes still work.
        let wrong = if vault::locked(&u.totp_secret) { Err("the_codes_of_the_app_are_locked") } else { check_totp(u.id, &u.totp_secret, &code, base::time::unix()) };
        if wrong.is_ok() {
            return Ok(());
        }
        let h = hash_token(&code.replace('-', ""));
        let Some(i) = u.recovery_codes.iter().position(|r| *r == h) else { return wrong };
        u.recovery_codes.remove(i);
        self.app.db.update(u, &["recovery_codes"]).await.noted("a recovery code stays good");
        Ok(())
    }
}

/// The code of six digits for a moment.
pub fn code_at(secret: &str, step: i64) -> Option<String> {
    let mut key = vec![];
    let (mut have, mut n) = (0u32, 0);
    for c in secret.trim().trim_end_matches('=').bytes() {
        let v = match c.to_ascii_uppercase() {
            c @ b'A'..=b'Z' => c - b'A',
            c @ b'2'..=b'7' => c - b'2' + 26,
            _ => return None,
        };
        (have, n) = (have << 5 | v as u32, n + 5);
        if n >= 8 {
            n -= 8;
            key.push((have >> n) as u8);
        }
    }
    let mut m = Hmac::<sha1::Sha1>::new_from_slice(&key).ok()?;
    m.update(&step.to_be_bytes());
    let h = m.finalize().into_bytes();
    let at = (h[19] & 15) as usize;
    let v = u32::from_be_bytes(h[at..at + 4].try_into().ok()?) & 0x7fff_ffff;
    Some(format!("{:06}", v % 1_000_000))
}

/// Remembers the last code each person signed in with: whoever read it over their shoulder can't use it again.
pub fn check_totp(user: i64, secret: &str, code: &str, now: i64) -> Result<(), &'static str> {
    static USED: LazyLock<Mutex<HashMap<i64, i64>>> = LazyLock::new(Default::default);
    for d in [0, -1, 1] {
        let step = now.div_euclid(30) + d;
        if code_at(secret, step).is_some_and(|c| same(&c, code)) {
            let mut used = USED.lock().unwrap();
            let last = used.entry(user).or_default();
            if step <= *last {
                return Err("this_code_was_already_used");
            }
            *last = step;
            return Ok(());
        }
    }
    Err("wrong_code")
}

/// One first setup at a time.
pub static SETUP: tokio::sync::Mutex<()> = tokio::sync::Mutex::const_new(());

/// Whoever sets up a server without administrators must know its code.
pub fn setup_code(c: &Ctx, code: &str) -> Result<(), Fault> {
    let want = &c.app.setup_code;
    if !want.is_empty() && !same(want, code.trim()) {
        return Err(Fault { tag: "setup_code".into(), ..fault(403, "the_setup_code_isnt_right") });
    }
    Ok(())
}

async fn setup(c: Ctx) -> Answer {
    let _one = SETUP.lock().await;
    let db = &c.app.db;
    if db.count::<User>("", &[]).await? > 0 {
        return Err(bad("the_first_setup_has_already_been"));
    }
    if !c.s.limit.allow(&format!("setup|{}", c.net()), 10, TEN) {
        return Err(slow());
    }
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        name: String,
        email: String,
        password: String,
        instance_name: String,
        base_url: String,
        demo: bool,
        timezone: String,
        code: String,
    }
    let i: In = c.json_in().await?;
    setup_code(&c, &i.code)?;
    let email = email(&i.email)?;
    valid_password(&i.password)?;
    if !i.base_url.is_empty() {
        valid_url(&i.base_url)?;
    }
    let role = db.one::<Role>("WHERE is_super", &[]).await?.ok_or(radio::Error::Missing)?;
    let mut u = User { name: i.name.trim().into(), email, password_hash: hash_password(&i.password).await, theme: "system".into(), ..Default::default() };
    let tx = db.begin().await?;
    tx.insert(&mut u).await?;
    tx.run("INSERT INTO user_roles (user_id, role_id) VALUES ($1, $2)", &[&u.id, &role.id]).await?;
    tx.commit().await?;
    let lang = c.lang.clone();
    c.app
        .update_settings(|s| {
            (s.setup_done, s.locale) = (true, lang);
            if !i.instance_name.trim().is_empty() {
                s.instance_name = i.instance_name.trim().into();
            }
            s.base_url = i.base_url.trim_end_matches('/').into();
            Ok(())
        })
        .await?;
    c.let_in(&u, true).await?;
    let mut out = json!({"ok": true});
    if i.demo {
        let (st, wrong) = c.app.create_demo(&i.timezone).await;
        if let Some(e) = wrong {
            out["warning"] = base::note("the_demo_station_wasnt_completed_error", &[("error", &e.pack())]).into();
        }
        if let Some(s) = st {
            out["station"] = s.short_name.clone().into();
        }
    }
    c.json(&out)
}

async fn enter(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        email: String,
        password: String,
    }
    let i: In = c.json_in().await?;
    let email = i.email.trim().to_lowercase();
    let wrong = || fault(401, "wrong_email_or_password");
    if email.len() > 254 {
        return Err(wrong());
    }
    let (here, l) = (format!("login|{}", c.net()), &c.s.limit);
    if !l.allow(&here, 20, TEN) || !l.allow(&format!("{here}|{email}"), 8, TEN) {
        return Err(slow());
    }
    let u = c.app.db.one::<User>("WHERE email = $1", &[&email]).await?;
    // Many computers trying the same account are stopped too, without shutting out its owner where they already signed in.
    if !l.allow(&format!("login|{email}"), 60, TEN) {
        let id = u.as_ref().map_or(0, |u| u.id);
        if c.app.db.count::<Session>("WHERE user_id = $1 AND two_fa_ok AND ip = $2", &[&id, &c.ip]).await? == 0 {
            return Err(slow());
        }
    }
    let Some(u) = u else {
        hash_password(&i.password).await; // the same time: it does not reveal which emails exist
        return Err(wrong());
    };
    if !check_password(&u.password_hash, &i.password).await {
        return Err(wrong());
    }
    l.reset(&format!("{here}|{email}"));
    let two = !u.totp_secret.is_empty();
    c.let_in(&u, !two).await?;
    c.json(&json!({"two_factor": two}))
}

async fn second_factor(c: Ctx) -> Answer {
    let Some(s) = c.session.as_ref().filter(|s| !s.two_fa_ok) else { return Err(sign_in()) };
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        code: String,
    }
    let i: In = c.json_in().await?;
    let who = format!("2fa|{}", s.user_id); // not by session: with the password one can open as many as they want
    if !c.s.limit.allow(&who, 10, TEN) || !c.s.limit.allow(&format!("{who}|day"), 100, HOUR * 24) {
        return Err(slow());
    }
    let mut u = c.app.db.get::<User>(s.user_id).await?.ok_or_else(sign_in)?;
    c.check_code(&mut u, &i.code).await.map_err(|e| fault(401, e))?;
    c.s.limit.reset(&who);
    c.app.db.run("DELETE FROM sessions WHERE id = $1", &[&s.id]).await?;
    c.let_in(&u, true).await?;
    c.ok()
}

async fn leave(c: Ctx) -> Answer {
    if let Some(s) = &c.session {
        c.app.db.run("DELETE FROM sessions WHERE id = $1", &[&s.id]).await?;
    }
    c.give_session("", 0);
    c.ok()
}

async fn forgot(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        email: String,
    }
    let i: In = c.json_in().await?;
    if !c.s.limit.allow(&format!("forgot|{}", c.net()), 5, HOUR) {
        return Err(slow());
    }
    let s = c.app.settings();
    if !s.mail_ready() {
        return Err(bad("sending_email_isnt_set_up"));
    }
    let home = c.home();
    if home.is_empty() {
        return Err(bad("the_public_address_is_missing"));
    }
    let u = c.app.db.one::<User>("WHERE email = $1", &[&i.email.trim().to_lowercase()]).await?;
    if let Some(u) = u.filter(|u| c.s.limit.allow(&format!("forgot|{}", u.id), 5, HOUR)) {
        let t = token(32);
        c.app.db.insert(&mut LoginToken { user_id: u.id, hash: hash_token(&t), expires_at: Time::now().plus(3600.0), ..Default::default() }).await?;
        let lang = i18n::matching(&u.locale).unwrap_or_else(|| s.locale.clone());
        let app = c.app.clone();
        tokio::spawn(async move {
            let subject = i18n::t(&lang, "new_password_for_name", &[("name", s.instance_name.clone())]);
            let text = i18n::t(&lang, "hi_name_to_choose_a_new", &[("name", u.name), ("address", format!("{home}/recover?token={t}"))]);
            app.send_mail(&[&u.email], &subject, &text).await.noted("the letter for a new password");
        });
    }
    c.ok() // the same answer even if the email does not exist
}

async fn reset(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        token: String,
        password: String,
    }
    let i: In = c.json_in().await?;
    valid_password(&i.password)?;
    let db = &c.app.db;
    let t = db.one::<LoginToken>("WHERE hash = $1 AND expires_at > now()", &[&hash_token(&i.token)]).await?;
    let t = t.ok_or_else(|| bad("the_link_has_expired_or_was"))?;
    db.run("DELETE FROM login_tokens WHERE user_id = $1", &[&t.user_id]).await?;
    db.run("DELETE FROM sessions WHERE user_id = $1", &[&t.user_id]).await?;
    db.run("UPDATE users SET password_hash = $2 WHERE id = $1", &[&t.user_id, &hash_password(&i.password).await]).await?;
    c.ok()
}

/// An address without what opens it: a user with a password, or a key among the parameters.
pub fn bare(s: &str) -> String {
    let Ok(mut u) = url::Url::parse(s) else { return String::new() };
    let _ = (u.set_username(""), u.set_password(None));
    u.set_query(None);
    u.into()
}

pub fn valid_url(s: &str) -> Result<(), Fault> {
    let good = url::Url::parse(s).is_ok_and(|u| matches!(u.scheme(), "http" | "https") && u.has_host());
    if good { Ok(()) } else { Err(bad("invalid_address_it_must_start")) }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn codes_of_the_app() {
        // The secret and the codes of RFC 6238, cut to six digits.
        let secret = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ";
        for (at, want) in [(59, "287082"), (1_111_111_109, "081804"), (1_234_567_890, "005924"), (20_000_000_000, "353130")] {
            assert_eq!(code_at(secret, at / 30).unwrap(), want);
        }
        let now = 1_234_567_890;
        assert_eq!(check_totp(7, secret, "000000", now), Err("wrong_code"));
        assert_eq!(check_totp(7, secret, "005924", now + 30), Ok(())); // the one of a moment ago
        assert_eq!(check_totp(7, secret, "005924", now), Err("this_code_was_already_used"));
        assert_eq!(check_totp(8, secret, "005924", now), Ok(()));
        assert_eq!(code_at("not a secret!", 1), None);
    }

    #[test]
    fn one_address_and_nothing_else() {
        assert_eq!(email(" A@B.example ").unwrap(), "a@b.example");
        assert!(email("Name <a@b.example>").is_err() && email("").is_err());
    }
}
