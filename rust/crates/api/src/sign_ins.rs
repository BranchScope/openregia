//! Signing in with an account of another service, such as Google, Keycloak or Authentik:
//! https://openid.net/specs/openid-connect-core-1_0.html.

use crate::ctx::patch;
use crate::{Answer, Ctx, Fault, Table, bad, host, slow};
use aws_lc_rs::digest::{SHA256, digest};
use aws_lc_rs::signature::{self as sig, RsaPublicKeyComponents, UnparsedPublicKey, VerificationAlgorithm};
use base::Time;
use base64::Engine as _;
use base64::prelude::{BASE64_STANDARD, BASE64_URL_SAFE_NO_PAD};
use data::{Identity, Role, SignIn, User};
use hmac::{Hmac, KeyInit, Mac};
use http::header::SET_COOKIE;
use http::{Method, StatusCode};
use radio::{App, Error, other, said, same, token};
use serde::Deserialize;
use serde_json::{Map, Value, json};
use std::collections::HashMap;
use std::sync::{LazyLock, Mutex};
use std::time::{Duration, Instant};
use url::Url;

/// Where the other service sends people back. One for all: what they asked for is found by its number.
const BACK: &str = "/api/auth/back";
const COOKIE: &str = "openregia_way";
const TEN: Duration = Duration::from_secs(600);
const GOOGLE: &str = "https://accounts.google.com";

pub fn routes(r: &mut Table) {
    r.on("GET", "/api/sign-ins", "super", "other_services_to_sign_in_with", |c| async move {
        let l: Vec<_> = c.app.db.all::<SignIn>("ORDER BY id", &[]).await?;
        c.json(&json!({"list": l, "back": back(&c)}))
    });
    r.on("POST", "/api/sign-ins", "super", "add_a_service_to_sign_in_with", |c| async move { save(&c, SignIn { is_enabled: true, ..Default::default() }).await });
    r.on("PUT", "/api/sign-ins/{id}", "super", "edit_a_service_to_sign_in_with", |c| async move {
        let w = c.app.db.get::<SignIn>(c.id("id")).await?.ok_or(Error::Missing)?;
        save(&c, w).await
    });
    r.on("DELETE", "/api/sign-ins/{id}", "super", "remove_a_service_to_sign_in_with", |c| async move {
        let w = c.app.db.get::<SignIn>(c.id("id")).await?.ok_or(Error::Missing)?;
        c.app.db.run("DELETE FROM identities WHERE sign_in_id = $1", &[&w.id]).await?;
        c.app.db.delete::<SignIn>(w.id).await?;
        c.audit("delete", "sign_in", w.id, &w.name, Default::default()).await;
        c.ok()
    });
    r.on("POST", "/api/auth/with/{id}", "public", "start_signing_in_with_another_service", |c| async move { go(&c, 0).await });
    r.on("GET", BACK, "public", "come_back_from_another_service", come_back);
    r.on("GET", "/api/me/identities", "user", "my_accounts_of_other_services", |c| async move {
        let mut l = c.app.db.all::<Identity>("WHERE user_id = $1 ORDER BY id", &[&c.me().id]).await?;
        for i in &mut l {
            i.name = c.app.db.get::<SignIn>(i.sign_in_id).await?.map(|w| w.name).unwrap_or_default();
        }
        c.json(&l)
    });
    r.on("POST", "/api/me/identities/{id}", "user", "link_an_account_of_another_service", |c| async move {
        c.signed_in()?;
        go(&c, c.me().id).await
    });
    r.on("DELETE", "/api/me/identities/{id}", "user", "unlink_an_account_of_another_service", |c| async move {
        c.signed_in()?;
        c.app.db.run("DELETE FROM identities WHERE id = $1 AND user_id = $2", &[&c.id("id"), &c.me().id]).await?;
        c.ok()
    });
}

/// What the page of the sign-in shows.
pub async fn ways(app: &App) -> Value {
    let l = app.db.all::<SignIn>("WHERE is_enabled ORDER BY id", &[]).await.unwrap_or_default();
    l.iter().map(|w| json!({"id": w.id, "name": w.name})).collect()
}

fn back(c: &Ctx) -> String {
    let home = c.home();
    if home.is_empty() { home } else { home + BACK }
}

async fn save(c: &Ctx, mut w: SignIn) -> Answer {
    let old = w.clone();
    patch(&mut w, c.change().await?)?;
    for s in [&mut w.name, &mut w.issuer, &mut w.client_id, &mut w.new_secret, &mut w.domain] {
        *s = s.trim().into();
    }
    w.domain = w.domain.trim_start_matches('@').to_lowercase();
    if !w.new_secret.is_empty() {
        w.secret = std::mem::take(&mut w.new_secret);
    } else if w.id != 0 && w.issuer != old.issuer && !w.secret.is_empty() {
        return Err(bad("type_the_secret_again")); // it would go to whoever is at the new address
    }
    if w.name.is_empty() || w.client_id.is_empty() {
        return Err(bad("write_the_name_and_the_client_id"));
    }
    if w.role_id != 0 {
        let r = c.app.db.get::<Role>(w.role_id).await?.ok_or(Error::Missing)?;
        if r.is_super {
            return Err(bad("who_arrives_by_themselves_cant_be"));
        }
        if w.domain.is_empty() && is_google(&w) {
            return Err(bad("without_a_domain_anyone_with_google")); // half of the world
        }
    }
    if w.is_enabled {
        discover(&c.app, &w).await.map_err(|why| Fault { code: 400, why, tag: "".into() })?;
    }
    c.app.db.save(&mut w).await?;
    w.has_secret = !w.secret.is_empty();
    c.audit(if old.id == 0 { "create" } else { "update" }, "sign_in", w.id, &w.name, Default::default()).await;
    c.json(&w)
}

fn is_google(w: &SignIn) -> bool {
    w.issuer.trim_end_matches('/') == GOOGLE
}

// ---------------------------------------------------------------- the other service

/// What a service says about itself.
#[derive(Debug, Default, Deserialize)]
#[serde(default)]
struct Service {
    issuer: String,
    authorization_endpoint: String,
    token_endpoint: String,
    userinfo_endpoint: String,
    jwks_uri: String,
    token_endpoint_auth_methods_supported: Vec<String>,
    authorization_response_iss_parameter_supported: bool,
}

async fn ask(app: &App, method: Method, address: &str, more: impl FnOnce(reqwest::RequestBuilder) -> reqwest::RequestBuilder) -> Result<Value, Error> {
    app.may_leave()?;
    let r = more(app.far(method, address).await?.timeout(Duration::from_secs(20))).send().await?;
    let code = r.status();
    let b = radio::outside::body(r, 1 << 20).await?;
    let v: Value = serde_json::from_slice(&b).unwrap_or_default();
    if !code.is_success() {
        // Its reasons ("invalid_client") are what one needs to put it right.
        let why: Vec<_> = ["error", "error_description"].iter().filter_map(|k| v[k].as_str()).collect();
        return Err(said!("the_sign_in_service_answers_error", "error" = format!("{} {}", code.as_u16(), radio::clip(&why.join(": "), 200)).trim_end()));
    }
    Ok(v)
}

async fn discover(app: &App, w: &SignIn) -> Result<Service, Error> {
    let issuer = w.issuer.trim_end_matches('/');
    if !issuer.starts_with("https://") && !issuer.starts_with("http://") {
        return Err(said!("invalid_address"));
    }
    let v = ask(app, Method::GET, &format!("{issuer}/.well-known/openid-configuration"), |r| r).await?;
    let s: Service = serde_json::from_value(v).unwrap_or_default();
    if s.authorization_endpoint.is_empty() || s.token_endpoint.is_empty() || s.issuer.trim_end_matches('/') != issuer {
        return Err(said!("this_address_isnt_a_sign_in_service"));
    }
    Ok(s)
}

/// Checks the signature of a token with the keys of the service, or with the secret that the two share.
fn signed(alg: &str, kid: &str, keys: &Value, secret: &str, what: &[u8], mark: &[u8]) -> bool {
    if alg == "HS256" {
        let Ok(mut m) = Hmac::<sha2::Sha256>::new_from_slice(secret.as_bytes()) else { return false };
        m.update(what);
        return !secret.is_empty() && m.verify_slice(mark).is_ok();
    }
    let one = |k: &Value| -> Option<()> {
        let word = |n: &str| k[n].as_str().unwrap_or_default();
        if word("use") == "enc" || !kid.is_empty() && !word("kid").is_empty() && word("kid") != kid {
            return None;
        }
        let part = |n: &str| BASE64_URL_SAFE_NO_PAD.decode(word(n).trim_end_matches('=')).ok();
        let (how, curve, n): (&dyn VerificationAlgorithm, _, _) = match alg {
            "ES256" => (&sig::ECDSA_P256_SHA256_FIXED, "P-256", 32),
            "ES384" => (&sig::ECDSA_P384_SHA384_FIXED, "P-384", 48),
            "ES512" => (&sig::ECDSA_P521_SHA512_FIXED, "P-521", 66),
            "EdDSA" => (&sig::ED25519, "Ed25519", 32),
            _ => {
                let how = match alg {
                    "RS256" => &sig::RSA_PKCS1_2048_8192_SHA256,
                    "RS384" => &sig::RSA_PKCS1_2048_8192_SHA384,
                    "RS512" => &sig::RSA_PKCS1_2048_8192_SHA512,
                    "PS256" => &sig::RSA_PSS_2048_8192_SHA256,
                    "PS384" => &sig::RSA_PSS_2048_8192_SHA384,
                    "PS512" => &sig::RSA_PSS_2048_8192_SHA512,
                    _ => return None, // "none" too
                };
                let (n, e) = (part("n")?, part("e")?);
                let n = &n[n.iter().take_while(|b| **b == 0).count()..];
                return RsaPublicKeyComponents { n, e: &*e }.verify(how, what, mark).ok();
            }
        };
        let x = part("x")?;
        if word("crv") != curve || x.len() != n {
            return None;
        }
        let key = if curve == "Ed25519" {
            x
        } else {
            let y = part("y").filter(|y| y.len() == n)?;
            [&[4], &*x, &*y].concat()
        };
        UnparsedPublicKey::new(how, key).verify(what, mark).ok()
    };
    keys["keys"].as_array().is_some_and(|l| l.iter().any(|k| one(k).is_some()))
}

/// The pieces of a token: how it is signed, what it says, and the signature with what it covers.
fn open(t: &str) -> Option<(Value, Value, &str, Vec<u8>)> {
    let (what, mark) = t.rsplit_once('.')?;
    let (head, said) = what.split_once('.')?;
    let json = |s: &str| serde_json::from_slice::<Value>(&BASE64_URL_SAFE_NO_PAD.decode(s).ok()?).ok();
    Some((json(head)?, json(said)?, what, BASE64_URL_SAFE_NO_PAD.decode(mark).ok()?))
}

/// What is wrong with a token: it must be of this service, for this installation, for this request, and still good.
fn wrong(v: &Value, issuer: &str, client: &str, nonce: &str, now: f64) -> Option<&'static str> {
    let aud = &v["aud"];
    let ours = aud == client || aud.as_array().is_some_and(|l| l.iter().any(|a| a == client) && (l.len() == 1 || v["azp"] == client));
    Some(match () {
        _ if v["iss"] != issuer => "it comes from somebody else",
        _ if !ours => "it is for somebody else",
        _ if !same(v["nonce"].as_str().unwrap_or_default(), nonce) => "it answers another request",
        _ if v["exp"].as_f64().is_none_or(|t| t + 60.0 < now) => "it is over",
        _ if v["sub"].as_str().unwrap_or_default().is_empty() => "it doesn't say whose it is",
        _ => return None,
    })
}

/// A person, as the service describes them.
#[derive(Debug, Default, PartialEq)]
struct Who {
    subject: String,
    name: String,
    email: String,
    /// The service answers for the address: it is really theirs.
    sure: bool,
    /// What to compare with the domain of the radio.
    domain: String,
}

fn who(w: &SignIn, v: &Value) -> Who {
    let s = |k: &str| v[k].as_str().unwrap_or_default().trim().to_string();
    let email = s("email").to_lowercase();
    let checked = v["email_verified"] == true || v["email_verified"] == "true";
    let (hd, at) = (s("hd").to_lowercase(), email.rsplit_once('@').map_or("", |e| e.1).to_string());
    // Google looks after the addresses of its own, and of the companies that are with it. Of the others it only says that years ago a
    // letter arrived there: https://developers.google.com/identity/gsi/web/guides/verify-google-id-token.
    let (sure, domain) = if is_google(w) { (checked && (at == "gmail.com" || !hd.is_empty()), hd) } else { (checked || w.trusts_email, at) };
    let name = [s("name"), s("preferred_username"), email.split('@').next().unwrap_or_default().into()].into_iter().find(|n| !n.is_empty());
    Who { subject: s("sub"), name: name.unwrap_or_default(), sure: sure && !email.is_empty(), email, domain }
}

// ---------------------------------------------------------------- going and coming back

struct Asked {
    way: i64,
    nonce: String,
    verifier: String,
    /// The page to go to, once inside.
    next: String,
    /// Who wants to link an account, instead of signing in.
    link: i64,
    back: String,
    at: Instant,
}

/// Who went to the other service and is not back yet.
static ASKED: LazyLock<Mutex<HashMap<String, Asked>>> = LazyLock::new(Default::default);

async fn go(c: &Ctx, link: i64) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        next: String,
    }
    let i: In = c.json_in().await?;
    if !c.s.limit.allow(&format!("way|{}", c.net()), 60, TEN) {
        return Err(slow());
    }
    let w = c.app.db.get::<SignIn>(c.id("id")).await?.filter(|w| w.is_enabled).ok_or(Error::Missing)?;
    let back = back(c);
    if back.is_empty() {
        return Err(bad("the_public_address_is_missing"));
    }
    // The browser comes back to the public address: what it was given here would not be there.
    let (home, here) = (Url::parse(&back).map_err(|_| bad("the_public_address_is_missing"))?, host(&c.head));
    let name = Url::parse(&format!("http://{here}")).ok().and_then(|u| u.host_str().map(str::to_string));
    if name.as_deref() != home.host_str() {
        return Err(said!("to_sign_in_this_way_open", "address" = home.origin().ascii_serialization()).into());
    }
    let s = discover(&c.app, &w).await.map_err(|why| {
        tracing::warn!(service = w.name, error = %why, "signing in with another service");
        Fault { code: 502, why, tag: "".into() }
    })?;
    let (state, nonce, verifier) = (token(24), token(24), token(48));
    let hash = BASE64_URL_SAFE_NO_PAD.encode(digest(&SHA256, verifier.as_bytes()));
    let mut to =
        Url::parse(&s.authorization_endpoint).ok().filter(|u| ["http", "https"].contains(&u.scheme())).ok_or_else(|| bad("this_address_isnt_a_sign_in_service"))?;
    {
        let mut q = to.query_pairs_mut();
        q.append_pair("response_type", "code").append_pair("client_id", &w.client_id).append_pair("redirect_uri", &back);
        q.append_pair("scope", "openid email profile").append_pair("state", &state).append_pair("nonce", &nonce);
        q.append_pair("code_challenge", &hash).append_pair("code_challenge_method", "S256");
        if is_google(&w) && !w.domain.is_empty() {
            q.append_pair("hd", &w.domain);
        }
    }
    {
        let mut all = ASKED.lock().unwrap();
        all.retain(|_, a| a.at.elapsed() < TEN);
        if all.len() >= 10_000 {
            return Err(slow());
        }
        let next = if i.next.starts_with('/') && !i.next.starts_with("//") && !i.next.contains('\\') { i.next } else { String::new() };
        all.insert(state.clone(), Asked { way: w.id, nonce, verifier, next, link, back, at: Instant::now() });
    }
    c.leave_word(&state, TEN.as_secs());
    c.json(&json!({"address": to.as_str()}))
}

impl Ctx {
    /// Only the browser that left can come back.
    fn leave_word(&self, state: &str, seconds: u64) {
        let safe = if self.secure { "; Secure" } else { "" };
        self.add(SET_COOKIE, &format!("{COOKIE}={state}; Path=/api/auth; Max-Age={seconds}; HttpOnly{safe}; SameSite=Lax"));
    }
}

/// Why somebody did not get in: the pages have a text for each one.
type Problem = &'static str;

async fn come_back(c: Ctx) -> Answer {
    if !c.s.limit.allow(&format!("way|back|{}", c.net()), 120, TEN) {
        return Err(slow());
    }
    let state = c.q("state");
    let mine = c.cookie(COOKIE).is_some_and(|k| !state.is_empty() && same(&k, &state));
    let asked = if mine { ASKED.lock().unwrap().remove(&state).filter(|a| a.at.elapsed() < TEN) } else { None };
    c.leave_word("", 0);
    let Some(a) = asked else { return c.go("/login?problem=late", StatusCode::SEE_OTHER) };
    let page = if a.link == 0 { "/login" } else { "/account/security" };
    match enter(&c, &a).await {
        Ok(to) => c.go(&to, StatusCode::SEE_OTHER),
        Err(p) => c.go(&format!("{page}?problem={p}"), StatusCode::SEE_OTHER),
    }
}

async fn enter(c: &Ctx, a: &Asked) -> Result<String, Problem> {
    let db = &c.app.db;
    let gone = |e: data::Error| {
        tracing::error!(error = %e, "signing in with another service");
        "service"
    };
    let w = db.get::<SignIn>(a.way).await.map_err(gone)?.filter(|w| w.is_enabled).ok_or("late")?;
    if c.q("error") == "access_denied" {
        return Err("canceled");
    }
    let p = learn(c, &w, a).await.map_err(|e| {
        tracing::warn!(service = w.name, error = %e, "signing in with another service");
        "service"
    })?;
    if a.link != 0 {
        // Whoever began is still the one who is here.
        if !c.session.as_ref().is_some_and(|s| s.two_fa_ok && s.user_id == a.link) {
            return Err("late");
        }
    }
    let u = whose(&c.app, &w, &p, a.link).await?;
    if a.link != 0 {
        return Ok("/account/security".into());
    }
    let two = !u.totp_secret.is_empty();
    c.let_in(&u, !two).await.map_err(|_| "service")?;
    let next = percent_encoding::utf8_percent_encode(&a.next, percent_encoding::NON_ALPHANUMERIC);
    Ok(match (two, a.next.is_empty()) {
        (true, true) => "/login".into(),
        (true, false) => format!("/login?next={next}"),
        (false, true) => "/stations".into(),
        (false, false) => a.next.clone(),
    })
}

/// Asks the service who has just been there.
async fn learn(c: &Ctx, w: &SignIn, a: &Asked) -> Result<Who, Error> {
    let code = c.q("code");
    if code.is_empty() {
        return Err(other(radio::clip(&format!("{} {}", c.q("error"), c.q("error_description")), 300)));
    }
    let s = discover(&c.app, w).await?;
    let iss = c.q("iss");
    if iss != s.issuer && (!iss.is_empty() || s.authorization_response_iss_parameter_supported) {
        return Err(other("the answer comes from somebody else"));
    }
    let mut f = vec![("grant_type", "authorization_code"), ("code", &*code), ("redirect_uri", &a.back), ("code_verifier", &a.verifier)];
    let ways = &s.token_endpoint_auth_methods_supported;
    let basic = !w.secret.is_empty() && (ways.is_empty() || ways.iter().any(|m| m == "client_secret_basic"));
    if !basic {
        f.push(("client_id", &w.client_id));
        if !w.secret.is_empty() {
            f.push(("client_secret", &w.secret));
        }
    }
    let t = ask(&c.app, Method::POST, &s.token_endpoint, |r| {
        let word = |s: &str| url::form_urlencoded::byte_serialize(s.as_bytes()).collect::<String>();
        let r = if basic { r.header("Authorization", format!("Basic {}", BASE64_STANDARD.encode(format!("{}:{}", word(&w.client_id), word(&w.secret))))) } else { r };
        r.header("Accept", "application/json").form(&f)
    })
    .await?;
    let (head, mut v, what, mark) = open(t["id_token"].as_str().unwrap_or_default()).ok_or_else(|| other("there is no token that says who it is"))?;
    let alg = head["alg"].as_str().unwrap_or_default();
    let keys = if alg == "HS256" { Value::Null } else { ask(&c.app, Method::GET, &s.jwks_uri, |r| r).await? };
    if !signed(alg, head["kid"].as_str().unwrap_or_default(), &keys, &w.secret, what.as_bytes(), &mark) {
        return Err(other(format!("the signature of the token ({alg}) isn't right")));
    }
    if let Some(why) = wrong(&v, &s.issuer, &w.client_id, &a.nonce, base::time::unix() as f64) {
        return Err(other(format!("the token isn't good: {why}")));
    }
    // Some say the address only when they are asked for it.
    if v["email"].as_str().unwrap_or_default().is_empty() && !s.userinfo_endpoint.is_empty() {
        let more = ask(&c.app, Method::GET, &s.userinfo_endpoint, |r| r.bearer_auth(t["access_token"].as_str().unwrap_or_default())).await?;
        if more["sub"] == v["sub"]
            && let (Value::Object(all), Value::Object(more)) = (&mut v, more)
        {
            let new: Map<_, _> = more.into_iter().filter(|(k, _)| ["email", "email_verified", "name", "preferred_username", "hd"].contains(&&**k)).collect();
            all.extend(new);
        }
    }
    Ok(who(w, &v))
}

/// The person of this installation that this is, or a new one when the service may bring them.
async fn whose(app: &App, w: &SignIn, p: &Who, link: i64) -> Result<User, Problem> {
    let db = &app.db;
    let gone = |e: data::Error| {
        tracing::error!(error = %e, "signing in with another service");
        "service"
    };
    let known = db.one::<Identity>("WHERE sign_in_id = $1 AND subject = $2", &[&w.id, &p.subject]).await.map_err(gone)?;
    let mut i = known.unwrap_or_else(|| Identity { sign_in_id: w.id, subject: p.subject.clone(), ..Default::default() });
    (i.email, i.last_used) = (p.email.clone(), Some(Time::now()));
    if i.id != 0 {
        if link != 0 && i.user_id != link {
            return Err("taken");
        }
        db.update(&mut i, &["email", "last_used"]).await.map_err(gone)?;
        return app.user_by_id(i.user_id).await.ok().flatten().ok_or("unknown");
    }
    i.user_id = link;
    if link == 0 {
        if !p.sure {
            return Err("unsure");
        }
        let here = db.one::<User>("WHERE email = $1", &[&p.email]).await.map_err(gone)?;
        i.user_id = match here {
            Some(u) => u.id,
            None => new_person(app, w, p).await?,
        };
    }
    db.insert(&mut i).await.map_err(gone)?;
    app.user_by_id(i.user_id).await.ok().flatten().ok_or("unknown")
}

async fn new_person(app: &App, w: &SignIn, p: &Who) -> Result<i64, Problem> {
    let gone = |e: data::Error| {
        tracing::error!(error = %e, "a new person from another service");
        "service"
    };
    let role = if w.role_id == 0 { None } else { app.db.get::<Role>(w.role_id).await.map_err(gone)? };
    let role = role.filter(|r| !r.is_super).ok_or("unknown")?;
    if !w.domain.is_empty() && w.domain != p.domain || w.domain.is_empty() && is_google(w) {
        return Err("unknown");
    }
    let email = crate::auth::email(&p.email).map_err(|_| "unsure")?;
    let mut u = User { name: p.name.clone(), email, theme: "system".into(), ..Default::default() };
    let tx = app.db.begin().await.map_err(gone)?;
    tx.insert(&mut u).await.map_err(gone)?;
    tx.run("INSERT INTO user_roles (user_id, role_id) VALUES ($1, $2)", &[&u.id, &role.id]).await.map_err(gone)?;
    tx.commit().await.map_err(gone)?;
    app.audit(Some(&u), "create", "user", &u.id.to_string(), &u.email, 0, Default::default()).await;
    Ok(u.id)
}

#[cfg(test)]
mod tests {
    use super::*;
    use aws_lc_rs::rand::SystemRandom;
    use aws_lc_rs::signature::{ECDSA_P256_SHA256_FIXED_SIGNING, EcdsaKeyPair, KeyPair};

    fn b64(b: impl AsRef<[u8]>) -> String {
        BASE64_URL_SAFE_NO_PAD.encode(b)
    }

    #[test]
    fn signatures() {
        let rng = SystemRandom::new();
        let k = EcdsaKeyPair::generate(&ECDSA_P256_SHA256_FIXED_SIGNING).unwrap();
        let p = k.public_key().as_ref();
        let keys =
            json!({"keys": [{"kty": "RSA", "kid": "old", "n": "AQAB", "e": "AQAB"}, {"kty": "EC", "crv": "P-256", "kid": "1", "x": b64(&p[1..33]), "y": b64(&p[33..])}]});
        let t = format!("{}.{}", b64(r#"{"alg":"ES256","kid":"1"}"#), b64(r#"{"sub":"7"}"#));
        let t = format!("{t}.{}", b64(k.sign(&rng, t.as_bytes()).unwrap()));
        let (head, said, what, mark) = open(&t).unwrap();
        assert_eq!((head["kid"].as_str(), said["sub"].as_str()), (Some("1"), Some("7")));
        let ok = |alg: &str, kid: &str, keys: &Value, what: &str| signed(alg, kid, keys, "secret", what.as_bytes(), &mark);
        assert!(ok("ES256", "1", &keys, what) && ok("ES256", "", &keys, what));
        assert!(!ok("ES256", "old", &keys, what) && !ok("ES256", "1", &keys, &what[1..]) && !ok("ES256", "1", &Value::Null, what));
        // The one who writes the token does not choose to have no signature, or the public key as the secret of both.
        assert!(!ok("none", "1", &keys, what) && !ok("", "1", &keys, what) && !ok("RS256", "1", &keys, what));
        assert!(!signed("ES256", "1", &keys, "", what.as_bytes(), &[]) && !signed("none", "", &keys, "", what.as_bytes(), &[]));
        let mut m = Hmac::<sha2::Sha256>::new_from_slice(b"secret").unwrap();
        m.update(b"a.b");
        let h = m.finalize().into_bytes();
        assert!(
            signed("HS256", "", &Value::Null, "secret", b"a.b", &h)
                && !signed("HS256", "", &Value::Null, "", b"a.b", &h)
                && !signed("HS256", "", &keys, "other", b"a.b", &h)
        );
    }

    #[test]
    fn a_token_for_us_and_for_now() {
        let v = json!({"iss": "https://a", "aud": "me", "nonce": "n", "exp": 1000, "sub": "7"});
        let with = |k: &str, x: Value| {
            let mut v = v.clone();
            v[k] = x;
            wrong(&v, "https://a", "me", "n", 900.0)
        };
        assert_eq!(wrong(&v, "https://a", "me", "n", 1050.0), None);
        assert!(wrong(&v, "https://a", "me", "n", 1061.0).is_some());
        assert_eq!((with("aud", json!(["me"])), with("sub", json!("8"))), (None, None));
        assert!(with("aud", json!(["me", "them"])).is_some() && with("aud", json!("them")).is_some() && with("aud", json!([])).is_some());
        assert!(with("iss", json!("https://b")).is_some() && with("nonce", json!("m")).is_some() && with("nonce", Value::Null).is_some());
        assert!(with("sub", json!("")).is_some() && with("exp", Value::Null).is_some());
    }

    #[test]
    fn whose_address() {
        let mine = SignIn { issuer: "https://auth.example.com/realms/radio".into(), ..Default::default() };
        let p = who(&mine, &json!({"sub": "1", "email": "Ann@Radio.example", "email_verified": true, "name": " Ann "}));
        assert_eq!(p, Who { subject: "1".into(), name: "Ann".into(), email: "ann@radio.example".into(), sure: true, domain: "radio.example".into() });
        let said = json!({"sub": "1", "email": "ann@radio.example", "preferred_username": "ann"});
        assert!(!who(&mine, &said).sure && who(&SignIn { trusts_email: true, ..mine.clone() }, &said).sure && who(&mine, &said).name == "ann");
        assert!(!who(&SignIn { trusts_email: true, ..mine }, &json!({"sub": "1"})).sure, "no address at all");
        let google = SignIn { issuer: format!("{GOOGLE}/"), trusts_email: true, ..Default::default() };
        assert!(who(&google, &json!({"email": "a@gmail.com", "email_verified": true})).sure);
        assert!(!who(&google, &json!({"email": "a@radio.example", "email_verified": true})).sure, "a letter that arrived there years ago");
        let p = who(&google, &json!({"email": "a@radio.example", "email_verified": true, "hd": "radio.example"}));
        assert!(p.sure && p.domain == "radio.example");
    }
}
