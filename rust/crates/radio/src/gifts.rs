//! Reads what the services where people give money tell about it. Nothing here moves money: it only knows that some arrived.

use data::Time;
use hmac::{Hmac, KeyInit, Mac};
use serde::Deserialize;
use serde_json::Value;
use sha2::Sha256;
use std::collections::HashMap;

/// What somebody gave.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct Gave {
    /// How the service calls it: it may tell the same one twice.
    pub r#ref: String,
    /// Empty when they want to stay unknown.
    pub name: String,
    pub text: String,
    /// Cents.
    pub amount: i64,
    pub currency: String,
}

/// The ones that are understood. "other" is any program that sends a name and an amount.
pub const SERVICES: [&str; 5] = ["kofi", "stripe", "paypal", "coffee", "other"];

#[derive(Debug, PartialEq)]
pub enum Wrong {
    /// It did not come from the service.
    Forged,
    /// It says nothing about a gift.
    Unclear,
    /// The service that has to confirm it does not answer: it tries again by itself.
    Silent(String),
}

type Told = Result<Option<Gave>, Wrong>;

/// Understands a message. `secret` is what the service gives to recognize it, and may be missing.
pub async fn read(service: &str, secret: &str, h: &http::HeaderMap, body: &[u8], web: &reqwest::Client) -> Told {
    let head = |k: &str| h.get(k).and_then(|v| v.to_str().ok()).unwrap_or_default();
    match service {
        "kofi" => kofi(secret, body),
        "stripe" => stripe(secret, head("Stripe-Signature"), body, Time::now()),
        "coffee" => coffee(secret, head("X-Signature-Sha256"), body),
        "paypal" => paypal(body, web).await,
        "other" => other(head("Content-Type"), body),
        _ => Err(Wrong::Unclear),
    }
}

fn sign(secret: &str, parts: &[&[u8]]) -> String {
    let mut m = Hmac::<Sha256>::new_from_slice(secret.as_bytes()).expect("a key of any length");
    parts.iter().for_each(|p| m.update(p));
    hex::encode(m.finalize().into_bytes())
}

fn same(a: &str, b: &str) -> bool {
    aws_lc_rs::constant_time::verify_slices_are_equal(a.as_bytes(), b.as_bytes()).is_ok()
}

/// Reads an amount as people and programs write it: 5, "5.00", "1,234.50", "5,50".
fn money(v: &Value) -> Result<i64, Wrong> {
    let n = match v {
        Value::Number(n) => n.as_f64(),
        Value::String(s) => {
            let s = s.trim();
            let whole = |s: &str| s.replace(['.', ','], "");
            match s.rfind(['.', ',']).filter(|i| s.len() - i - 1 != 3) {
                // That one is before the cents, the others are among the thousands.
                Some(i) => format!("{}.{}", whole(&s[..i]), &s[i + 1..]).parse().ok(),
                None => whole(s).parse().ok(),
            }
        }
        _ => None,
    };
    n.filter(|n| (0.0..=1e9).contains(n)).map(|n: f64| (n * 100.0).round() as i64).ok_or(Wrong::Unclear)
}

fn whole(mut g: Gave) -> Told {
    g.currency = g.currency.trim().to_uppercase();
    if g.amount <= 0 || g.currency.len() != 3 || !g.currency.bytes().all(|b| b.is_ascii_uppercase()) {
        return Err(Wrong::Unclear);
    }
    Ok(Some(g))
}

fn form(body: &[u8]) -> HashMap<String, String> {
    let mut out = HashMap::new();
    for (k, v) in url::form_urlencoded::parse(body) {
        out.entry(k.into_owned()).or_insert_with(|| v.into_owned());
    }
    out
}

fn read_json<'a, T: Deserialize<'a>>(b: &'a [u8]) -> Result<T, Wrong> {
    serde_json::from_slice(b).map_err(|_| Wrong::Unclear)
}

/// <https://ko-fi.com/manage/webhooks>
fn kofi(secret: &str, body: &[u8]) -> Told {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct Said {
        verification_token: String,
        message_id: String,
        is_public: Option<bool>,
        from_name: Option<String>,
        message: Option<String>,
        amount: Value,
        currency: String,
    }
    let f = form(body);
    let m: Said = read_json(f.get("data").map(|s| s.as_bytes()).unwrap_or_default())?;
    if m.message_id.is_empty() {
        return Err(Wrong::Unclear);
    }
    if !secret.is_empty() && !same(secret, &m.verification_token) {
        return Err(Wrong::Forged);
    }
    let amount = money(&m.amount)?;
    let seen = m.is_public != Some(false);
    let say = |s: Option<String>| s.filter(|_| seen).unwrap_or_default();
    whole(Gave { r#ref: m.message_id, name: say(m.from_name), text: say(m.message), amount, currency: m.currency })
}

/// These are written without cents: <https://docs.stripe.com/currencies#zero-decimal>
const ROUND: [&str; 16] = ["BIF", "CLP", "DJF", "GNF", "JPY", "KMF", "KRW", "MGA", "PYG", "RWF", "UGX", "VND", "VUV", "XAF", "XOF", "XPF"];

/// <https://docs.stripe.com/webhooks#verify-manually>
fn stripe(secret: &str, signature: &str, body: &[u8], now: Time) -> Told {
    if !secret.is_empty() {
        let (mut at, mut good) = ("", false);
        for part in signature.split(',') {
            match part.trim().split_once('=') {
                Some(("t", v)) => at = v,
                Some(("v1", v)) => good |= same(v, &sign(secret, &[at.as_bytes(), b".", body])),
                _ => {}
            }
        }
        if !good || (now.unix() - at.parse::<i64>().unwrap_or(0)).abs() > 600 {
            return Err(Wrong::Forged);
        }
    }
    let m: Value = read_json(body)?;
    let kind = m["type"].as_str().filter(|k| !k.is_empty()).ok_or(Wrong::Unclear)?;
    let o = &m["data"]["object"];
    if !matches!(kind, "checkout.session.completed" | "checkout.session.async_payment_succeeded") || o["payment_status"] != "paid" {
        return Ok(None);
    }
    let text = |v: &Value| v.as_str().unwrap_or_default().to_string();
    // The name on the card is not for everybody: only the one written in a field of its own.
    let mut g = Gave { r#ref: text(&o["id"]), amount: o["amount_total"].as_i64().unwrap_or(0), currency: text(&o["currency"]), ..Default::default() };
    if ROUND.contains(&&*g.currency.to_uppercase()) {
        g.amount = g.amount.saturating_mul(100);
    }
    for f in o["custom_fields"].as_array().into_iter().flatten() {
        let (k, v) = (text(&f["key"]).to_lowercase(), text(&f["text"]["value"]));
        if k.contains("name") || k.contains("nome") {
            g.name = v;
        } else if k.contains("mess") {
            g.text = v;
        }
    }
    whole(g)
}

/// <https://help.buymeacoffee.com/en/articles/7950646-webhooks>
fn coffee(secret: &str, signature: &str, body: &[u8]) -> Told {
    if !secret.is_empty() && !same(&signature.strip_prefix("sha256=").unwrap_or(signature).to_lowercase(), &sign(secret, &[body])) {
        return Err(Wrong::Forged);
    }
    let m: Value = read_json(body)?;
    let kind = m["type"].as_str().filter(|k| !k.is_empty()).ok_or(Wrong::Unclear)?;
    if !["donation.created", "extra_purchase.created", "membership.started", "recurring_donation.started"].contains(&kind) {
        return Ok(None);
    }
    let d = &m["data"];
    let text = |k: &str| d[k].as_str().unwrap_or_default().to_string();
    let mut g =
        Gave { r#ref: text("transaction_id"), name: text("supporter_name"), text: text("support_note"), currency: text("currency"), amount: money(&d["amount"])? };
    if g.r#ref.is_empty() {
        g.r#ref = format!("{kind} {}", d["id"].to_string().trim_matches('"'));
    }
    if d["note_hidden"] == true || d["note_hidden"] == "true" {
        g.text.clear();
    }
    if matches!(&*g.name.to_lowercase(), "someone" | "anonymous") {
        g.name.clear();
    }
    whole(g)
}

/// <https://developer.paypal.com/api/nvp-soap/ipn/IPNImplementation/>
async fn paypal(body: &[u8], web: &reqwest::Client) -> Told {
    let mut f = form(body);
    let mut take = |k: &str| f.remove(k).unwrap_or_default();
    let id = take("txn_id");
    if id.is_empty() {
        return Err(Wrong::Unclear);
    }
    if take("payment_status") != "Completed" || take("test_ipn") == "1" {
        return Ok(None);
    }
    // Only PayPal can say whether a message is really its own.
    const TO: &str = "https://ipnpb.paypal.com/cgi-bin/webscr";
    let silent = |e: String| Wrong::Silent(format!("PayPal does not answer: {e}"));
    let q = web.post(TO).header("Content-Type", "application/x-www-form-urlencoded").body([b"cmd=_notify-validate&", body].concat());
    let r = q.timeout(std::time::Duration::from_secs(20)).send().await.map_err(|e| silent(e.to_string()))?;
    let (code, said) = (r.status(), r.text().await.map_err(|e| silent(e.to_string()))?);
    if said.trim() != "VERIFIED" {
        return Err(if code.is_success() { Wrong::Forged } else { silent(code.to_string()) });
    }
    // Never the surname.
    whole(Gave { r#ref: id, name: take("first_name"), text: take("memo"), currency: take("mc_currency"), amount: money(&take("mc_gross").into())? })
}

fn other(kind: &str, body: &[u8]) -> Told {
    let m: HashMap<String, Value> =
        if kind.starts_with("application/x-www-form-urlencoded") { form(body).into_iter().map(|(k, v)| (k, v.into())).collect() } else { read_json(body)? };
    let text = |k: &str| m.get(k).and_then(|v| v.as_str()).unwrap_or_default().to_string();
    let amount = money(m.get("amount").unwrap_or(&Value::Null))?;
    whole(Gave { r#ref: text("id"), name: text("name"), text: text("message"), currency: text("currency"), amount })
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    #[test]
    fn amounts_are_read_as_they_are_written() {
        for (v, want) in [
            (json!(5), 500),
            (json!("5.00"), 500),
            (json!("1,234.50"), 123_450),
            (json!("5,50"), 550),
            (json!("1.234"), 123_400),
            (json!("1.234,5"), 123_450),
            (json!(" 12 "), 1200),
        ] {
            assert_eq!(money(&v), Ok(want), "{v}");
        }
        for v in [json!(null), json!("free"), json!(-1), json!("1e30"), json!([])] {
            assert_eq!(money(&v), Err(Wrong::Unclear), "{v}");
        }
    }

    #[test]
    fn kofi_says_who_only_when_they_want() {
        let send = |public: bool, secret: &str| {
            let d =
                json!({"verification_token": "abc", "message_id": "m1", "is_public": public, "from_name": "Jo", "message": "Ciao", "amount": "3.00", "currency": "USD"});
            kofi(secret, url::form_urlencoded::Serializer::new(String::new()).append_pair("data", &d.to_string()).finish().as_bytes())
        };
        let g = send(true, "abc").unwrap().unwrap();
        assert_eq!((&*g.r#ref, &*g.name, &*g.text, g.amount), ("m1", "Jo", "Ciao", 300));
        assert_eq!(send(false, "").unwrap().unwrap().name, "");
        assert_eq!(send(true, "other"), Err(Wrong::Forged));
        assert_eq!(kofi("", b"data=%7B%7D"), Err(Wrong::Unclear));
    }

    #[test]
    fn stripe_signs_with_the_time() {
        let now = Time::from_unix(1_700_000_000);
        let o = json!({"type": "checkout.session.completed", "data": {"object": {"id": "cs", "payment_status": "paid", "amount_total": 700, "currency": "jpy",
            "customer_details": {"name": "On the card"}, "custom_fields": [{"key": "yourname", "text": {"value": "Ann"}}]}}});
        let b = o.to_string().into_bytes();
        let head = |t: i64| format!("t={t},v1=00,v1={}", sign("whsec", &[t.to_string().as_bytes(), b".", &b]));
        let g = stripe("whsec", &head(now.unix()), &b, now).unwrap().unwrap();
        assert_eq!((&*g.name, g.amount, &*g.currency), ("Ann", 70_000, "JPY"));
        assert_eq!(stripe("whsec", &head(now.unix() - 700), &b, now), Err(Wrong::Forged), "an old one");
        assert_eq!(stripe("wrong", &head(now.unix()), &b, now), Err(Wrong::Forged));
        assert_eq!(stripe("", "", json!({"type": "charge.failed"}).to_string().as_bytes(), now), Ok(None));
    }

    #[test]
    fn coffee_and_the_others() {
        let b = json!({"type": "donation.created", "data": {"id": 9, "amount": 5, "currency": "USD", "supporter_name": "Someone", "support_note": "x", "note_hidden": "true"}}).to_string().into_bytes();
        let g = coffee("k", &sign("k", &[&b]), &b).unwrap().unwrap();
        assert_eq!((&*g.r#ref, &*g.name, &*g.text, g.amount), ("donation.created 9", "", "", 500));
        assert_eq!(coffee("k", "00", &b), Err(Wrong::Forged));
        let g = other("application/x-www-form-urlencoded", b"name=Al&amount=2,50&currency=eur").unwrap().unwrap();
        assert_eq!((&*g.name, g.amount, &*g.currency), ("Al", 250, "EUR"));
        assert_eq!(other("", b"[]"), Err(Wrong::Unclear));
    }
}
