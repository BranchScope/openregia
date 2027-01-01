//! What a browser may do with a page, and what may be written in a request.

use crate::{Ctx, Fault, Response, bad, empty, host};
use base64::Engine as _;
use base64::prelude::BASE64_STANDARD;
use http::header::{CONTENT_TYPE, HeaderName, HeaderValue, LOCATION, STRICT_TRANSPORT_SECURITY};
use http::{StatusCode, request::Parts};
use radio::App;
use regex::Regex;
use serde_json::Value;
use sha2::{Digest, Sha256};
use std::sync::LazyLock;

/// For the public page of a station where an administrator added their own code: it often brings in that of others.
pub const ANY_SCRIPT: &str = "'self' 'unsafe-inline' https:";

/// Nobody could read a longer one in a list.
const LONGEST_NAME: usize = 300;

/// The scripts written inside our own page, by what they contain.
pub fn own_scripts(page: &str) -> String {
    static INLINE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"(?s)<script>(.*?)</script>").unwrap());
    let own = INLINE.captures_iter(page).map(|c| format!(" 'sha256-{}'", BASE64_STANDARD.encode(Sha256::digest(&c[1]))));
    format!("'self'{}", own.collect::<String>())
}

pub fn page_rules(scripts: &str, secure: bool, embeddable: bool) -> String {
    // Without a domain everything travels like this, the standby server included.
    let calls = if secure { "" } else { " http: ws:" };
    let mut l = format!(
        "default-src 'self'; script-src {scripts}; worker-src 'self' blob:; style-src 'self' 'unsafe-inline' https:; font-src 'self' data: https:; \
         img-src 'self' data: blob: http: https:; media-src 'self' data: blob: http: https:; connect-src 'self' blob: data: https: wss:{calls}; \
         frame-src 'self' http: https:; object-src 'none'; base-uri 'none'; form-action 'self'"
    );
    if !embeddable {
        // The control panel and the public pages cannot be shown inside other sites; the players can.
        l += "; frame-ancestors 'self'";
    }
    l
}

/// Sends whoever comes without HTTPS to the right address, when the administrator wants it.
pub fn only_https(app: &App, h: &Parts, secure: bool) -> (Option<(HeaderName, HeaderValue)>, Option<Response>) {
    let s = app.settings();
    // The domain of a station does as the one of the server.
    let here = radio::bare(host(h));
    let domain = if here.eq_ignore_ascii_case(&s.https_domain) { s.https_domain.clone() } else { app.station_at(here).map(|s| s.domain.clone()).unwrap_or_default() };
    if s.https_domain.is_empty() || domain.is_empty() {
        return (None, None);
    }
    let rule = |v: &'static str| (Some((STRICT_TRANSPORT_SECURITY, HeaderValue::from_static(v))), None);
    match secure {
        true if !s.force_https => rule("max-age=0"),                  // whoever changed their mind must be able to come back
        true if app.domain_ready(&domain) => rule("max-age=2592000"), // as long as a certificate has left when it is renewed
        false if s.force_https && app.domain_ready(&domain) => {
            let mut r = Response::new(empty());
            *r.status_mut() = StatusCode::PERMANENT_REDIRECT;
            let to = format!("https://{domain}{}", h.uri.path_and_query().map_or("/", |p| p.as_str()));
            r.headers_mut().insert(LOCATION, HeaderValue::from_str(&to).unwrap_or(HeaderValue::from_static("/")));
            (None, Some(r))
        }
        _ => (None, None),
    }
}

/// Before a request reaches who answers it: what the database cannot hold, and names nobody could read in a list.
pub async fn check_words(c: &Ctx) -> Result<(), Fault> {
    let u = &c.head.uri;
    if u.path().contains("%00") || u.query().is_some_and(|q| q.contains("%00")) {
        return Err(bad("invalid_data"));
    }
    if !c.header(CONTENT_TYPE.as_str()).starts_with("application/json") {
        return Ok(());
    }
    let b = c.bytes(crate::ctx::LONGEST).await?;
    *c.read.lock().unwrap() = Some(b.clone());
    match serde_json::from_slice::<Value>(&b) {
        Ok(v) => walk("", &v),
        Err(_) => Ok(()), // some requests may come without a body: whoever answers knows
    }
}

fn walk(key: &str, v: &Value) -> Result<(), Fault> {
    match v {
        Value::String(s) if s.contains('\0') => Err(bad("invalid_data")),
        Value::String(s) if matches!(key, "name" | "title" | "display_name" | "username") && s.chars().count() > LONGEST_NAME => Err(bad("the_text_is_too_long")),
        Value::Array(l) => l.iter().try_for_each(|v| walk("", v)),
        Value::Object(m) => m.iter().try_for_each(|(k, v)| walk(k, v)),
        _ => Ok(()),
    }
}

/// A color, as "#2f6f73".
pub fn is_color(s: &str) -> bool {
    s.len() == 7 && s.starts_with('#') && s[1..].bytes().all(|x| x.is_ascii_hexdigit())
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    #[test]
    fn scripts_of_our_own() {
        // The digest of an empty text is known to everybody.
        assert_eq!(own_scripts("<script></script><script src=x></script>"), "'self' 'sha256-47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU='");
        let r = page_rules("'self'", true, false);
        assert!(r.contains("script-src 'self';") && r.ends_with("frame-ancestors 'self'") && !r.contains(" ws:"));
        assert!(page_rules("'self'", false, true).contains("wss: http: ws:"));
    }

    #[test]
    fn words() {
        let long = "x".repeat(301);
        for (v, ok) in [
            (json!({"name": "x"}), true),
            (json!({"text": long}), true),
            (json!({"name": long}), false),
            (json!([{"a": {"title": long}}]), false),
            (json!({"title": "é".repeat(300)}), true),
            (json!(["a\u{0}b"]), false),
        ] {
            assert_eq!(walk("", &v).is_ok(), ok);
        }
    }
}
