//! Alerts on the phones and computers of the listeners: Web Push, the standard that browsers use. The messages go through the service of
//! each browser (Google, Apple, Mozilla, Microsoft), which carries them without being able to read them.

use crate::{App, Error, Noted, Result, other, said};
use aws_lc_rs::aead::{AES_128_GCM, Aad, LessSafeKey, Nonce, UnboundKey};
use aws_lc_rs::agreement::{ECDH_P256, PrivateKey, UnparsedPublicKey, agree};
use aws_lc_rs::encoding::{AsBigEndian, EcPrivateKeyBin};
use aws_lc_rs::rand::SystemRandom;
use aws_lc_rs::signature::{ECDSA_P256_SHA256_FIXED_SIGNING, EcdsaKeyPair};
use base::{i18n, schedule};
use base64::Engine as _;
use base64::engine::general_purpose::URL_SAFE_NO_PAD as B64;
use data::{Alarm, PushSub, Time};
use futures_util::StreamExt;
use hmac::{Hmac, KeyInit, Mac};
use jiff::tz::TimeZone;
use serde::{Deserialize, Serialize};
use serde_json::json;
use sha2::Sha256;
use std::sync::{Arc, LazyLock};
use std::time::Duration;
use url::Url;

/// For each browser and station.
pub const MAX_ALARMS: i64 = 5;

/// The key that tells the browsers who is writing.
pub struct Writer {
    key: EcdsaKeyPair,
    public: String,
}

#[derive(Default)]
pub(crate) struct Push(tokio::sync::Mutex<Option<Arc<Writer>>>);

/// The services of the browsers. Anybody can register an address, so OpenRegia writes only to these.
static HOSTS: LazyLock<Vec<String>> = LazyLock::new(|| {
    let more = crate::env("PUSH_HOSTS", "");
    let known = ["fcm.googleapis.com", "push.services.mozilla.com", "push.apple.com", "notify.windows.com"];
    known.into_iter().chain(more.split_whitespace()).map(String::from).collect()
});

pub fn push_allowed(address: &str) -> bool {
    let Some(u) = Url::parse(address).ok().filter(|u| address.len() <= 1000 && u.username().is_empty() && u.password().is_none()) else { return false };
    let host = u.host_str().unwrap_or_default();
    HOSTS.iter().any(|h| match h.strip_prefix("http://") {
        // Only for the tests.
        Some(name) => u.scheme() == "http" && (name == host || u.port().is_some_and(|p| name == format!("{host}:{p}"))),
        None => u.scheme() == "https" && u.port().is_none() && (host == h || host.strip_suffix(h.as_str()).is_some_and(|s| s.ends_with('.'))),
    })
}

fn no(_: aws_lc_rs::error::Unspecified) -> Error {
    other("a key that makes no sense")
}

/// HKDF for no more than 32 bytes.
fn derive(secret: &[u8], salt: &[u8], what: &[u8], long: usize) -> Vec<u8> {
    let mac = |key: &[u8], parts: &[&[u8]]| {
        let mut m = Hmac::<Sha256>::new_from_slice(key).unwrap();
        parts.iter().for_each(|p| m.update(p));
        m.finalize().into_bytes()
    };
    mac(&mac(salt, &[secret]), &[what, &[1]])[..long].to_vec()
}

fn decode(s: &str) -> Result<Vec<u8>> {
    B64.decode(s.trim_end_matches('=')).map_err(other)
}

/// Encrypts a message for one browser (RFC 8291, with the format of RFC 8188).
fn seal(text: &[u8], key: &str, auth: &str, mine: &PrivateKey, salt: [u8; 16]) -> Result<Vec<u8>> {
    let (theirs, secret) = (decode(key)?, decode(auth)?);
    let public = mine.compute_public_key().map_err(no)?;
    let shared = agree(mine, UnparsedPublicKey::new(&ECDH_P256, &theirs), other("a key that makes no sense"), |s| Ok(s.to_vec()))?;
    let base = derive(&shared, &secret, &[b"WebPush: info\0", &*theirs, public.as_ref()].concat(), 32);
    let key = LessSafeKey::new(UnboundKey::new(&AES_128_GCM, &derive(&base, &salt, b"Content-Encoding: aes128gcm\0", 16)).map_err(no)?);
    let nonce = Nonce::try_assume_unique_for_key(&derive(&base, &salt, b"Content-Encoding: nonce\0", 12)).map_err(no)?;
    let mut body = [text, &[2]].concat();
    key.seal_in_place_append_tag(nonce, Aad::empty(), &mut body).map_err(no)?;
    Ok([&salt[..], &4096u32.to_be_bytes(), &[public.as_ref().len() as u8], public.as_ref(), &body].concat())
}

/// What the page's service worker shows.
#[derive(Clone, Debug, Default, Serialize)]
pub struct PushMessage {
    pub title: String,
    pub body: String,
    pub icon: String,
    pub url: String,
    /// A new alert takes the place of the old one with the same tag.
    pub tag: String,
    /// It stays until they touch it.
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    pub alarm: bool,
    /// Seconds it may wait for a phone that is off. 0: half an hour.
    #[serde(skip)]
    pub life: i64,
}

/// Does many things, a few at the same time.
pub(crate) async fn some_at_once<F: Future>(l: impl IntoIterator<Item = F>) -> Vec<F::Output> {
    futures_util::stream::iter(l).buffer_unordered(16).collect().await
}

#[derive(Default, Serialize, Deserialize)]
struct Kept {
    private: String,
}

impl App {
    async fn writer(&self) -> Result<Arc<Writer>> {
        let mut w = self.push.0.lock().await;
        if let Some(w) = &*w {
            return Ok(w.clone());
        }
        let kept = self.db.setting::<Kept>("push").await?.unwrap_or_default();
        let text = self.db.vault.read("push.private", &kept.private);
        if vault::locked(&text) {
            return Err(said!("a_key_is_locked")); // a new one would leave out every phone that has said yes
        }
        let known = decode(&text).ok().and_then(|b| PrivateKey::from_private_key(&ECDH_P256, &b).ok());
        let key = match known {
            Some(k) => k,
            None => {
                let k = PrivateKey::generate(&ECDH_P256).map_err(no)?;
                let b: EcPrivateKeyBin = k.as_be_bytes().map_err(no)?;
                self.db.put_setting("push", &Kept { private: self.db.vault.seal("push.private", &B64.encode(b.as_ref())) }).await?;
                k
            }
        };
        let (secret, public): (EcPrivateKeyBin, _) = (key.as_be_bytes().map_err(no)?, key.compute_public_key().map_err(no)?);
        let key = EcdsaKeyPair::from_private_key_and_public_key(&ECDSA_P256_SHA256_FIXED_SIGNING, secret.as_ref(), public.as_ref()).map_err(other)?;
        let new = Arc::new(Writer { key, public: B64.encode(public.as_ref()) });
        *w = Some(new.clone());
        Ok(new)
    }

    /// The key that the browsers need: made once, then kept with the settings.
    pub async fn push_key(&self) -> Result<String> {
        Ok(self.writer().await?.public.clone())
    }

    /// Signs who is writing, for one service.
    async fn push_token(&self, to: &Url) -> Result<String> {
        let w = self.writer().await?;
        // Some services want to know whom to write to about problems.
        let me = Some(self.settings().base_url.clone()).filter(|u| u.starts_with("https://")).unwrap_or("https://github.com/BranchScope/openregia".into());
        let body = json!({"aud": to.origin().ascii_serialization(), "exp": base::time::unix() + 12 * 3600, "sub": me});
        let text = format!("{}.{}", B64.encode(r#"{"typ":"JWT","alg":"ES256"}"#), B64.encode(body.to_string()));
        let signed = w.key.sign(&SystemRandom::new(), text.as_bytes()).map_err(no)?;
        Ok(format!("vapid t={text}.{}, k={}", B64.encode(signed.as_ref()), w.public))
    }

    /// Delivers a message to one browser. True: it does not want alerts anymore.
    pub(crate) async fn send_push(&self, s: &PushSub, m: &PushMessage) -> Result<bool> {
        self.may_leave()?;
        let Some(to) = Url::parse(&s.endpoint).ok().filter(|_| push_allowed(&s.endpoint)) else { return Ok(true) };
        let mine = PrivateKey::generate(&ECDH_P256).map_err(no)?;
        let Ok(body) = seal(&serde_json::to_vec(m)?, &s.key, &s.auth, &mine, vault::random()) else { return Ok(true) }; // keys that make no sense
        let token = self.push_token(&to).await?;
        let r = self.http.near.post(to).timeout(Duration::from_secs(20)).header("Authorization", token).header("Content-Encoding", "aes128gcm");
        let r =
            r.header("Content-Type", "application/octet-stream").header("TTL", if m.life > 0 { m.life } else { 1800 }).header("Urgency", "high").body(body).send().await;
        match r.map_err(|_| said!("the_platform_does_not_answer"))?.status().as_u16() {
            404 | 410 => Ok(true),
            n if n >= 300 => Err(other(format!("the service of the browser answered {n}"))),
            _ => Ok(false),
        }
    }

    /// Wakes people up, every minute. A phone does not let a page make noise by itself: the alarm is an alert that opens the radio.
    pub(crate) async fn ring(&self) -> Result<()> {
        let now = Time::now();
        let mut due = vec![];
        for x in self.db.all::<Alarm>("", &[]).await? {
            // A minute may be late, for example during an update.
            let since = now.plus(-180.0).max(x.rang.unwrap_or_default()).max(x.created_at);
            let st = self.engine(x.station_id).st();
            if st.enable_public_page && next_ring(&x, since).is_some_and(|t| t <= now) {
                due.push((x, st));
            }
        }
        let all = due.into_iter().map(|(x, st)| async move {
            self.db.run("UPDATE alarms SET rang = $2 WHERE id = $1", &[&x.id, &now]).await.noted("an alarm");
            let to = PushSub { endpoint: x.endpoint.clone(), key: x.key.clone(), auth: x.auth.clone(), ..Default::default() };
            let m = PushMessage {
                title: format!("⏰ {}", st.name),
                body: i18n::t(&x.locale, "good_morning_touch_to_listen", &[]),
                icon: format!("/api/public/{}/art/default.jpg", st.short_name),
                url: format!("/{}?wake=1", st.short_name),
                tag: format!("alarm-{}", st.id),
                alarm: true,
                life: 0,
            };
            let r = self.send_push(&to, &m).await;
            // Once is once.
            if matches!(r, Ok(true)) || x.days.is_empty() && r.is_ok() {
                self.db.delete::<Alarm>(x.id).await.noted("an alarm");
            }
            r.noted("an alarm was not delivered");
        });
        some_at_once(all).await;
        Ok(())
    }
}

/// When an alarm rings next, after a moment.
pub fn next_ring(l: &Alarm, after: Time) -> Option<Time> {
    let zone = TimeZone::get(&l.timezone).unwrap_or(TimeZone::UTC);
    let mut day = after.at(&zone).date();
    for _ in 0..8 {
        let t = schedule::moment(day, l.clock, &zone);
        if t > after && (l.days.is_empty() || l.days.contains(&schedule::weekday(day))) {
            return Some(t);
        }
        day = day.tomorrow().ok()?;
    }
    None
}

#[cfg(test)]
mod tests {
    use super::*;

    fn key(s: &str) -> PrivateKey {
        PrivateKey::from_private_key(&ECDH_P256, &decode(s).unwrap()).unwrap()
    }

    /// The example of RFC 8291, appendix A.
    #[test]
    fn sealed_like_the_standard() {
        let salt = decode("DGv6ra1nlYgDCS1FRnbzlw").unwrap().try_into().unwrap();
        let theirs = "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4";
        let mine = key("yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw");
        let got = seal(b"When I grow up, I want to be a watermelon", theirs, "BTBZMqHH6r4Tts7J_aSIgg", &mine, salt).unwrap();
        let want = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN";
        assert_eq!(B64.encode(got), want);
        assert!(seal(b"x", "nonsense", "x", &mine, salt).is_err());
    }

    #[test]
    fn only_the_services_of_the_browsers() {
        for (u, want) in [
            ("https://fcm.googleapis.com/fcm/send/abc", true),
            ("https://updates.push.services.mozilla.com/wpush/v2/x", true),
            ("https://web.push.apple.com/Qx", true),
            ("https://db5p.notify.windows.com/w/?token=x", true),
            ("http://fcm.googleapis.com/x", false),
            ("https://fcm.googleapis.com.evil.test/x", false),
            ("https://evil.test/?fcm.googleapis.com", false),
            ("https://127.0.0.1/", false),
            ("https://fcm.googleapis.com:8443/x", false),
            ("https://a@fcm.googleapis.com/x", false),
            ("", false),
            ("https://xfcm.googleapis.com/", false),
        ] {
            assert_eq!(push_allowed(u), want, "{u}");
        }
    }

    #[test]
    fn alarms() {
        let at = |s: &str| Time::parse(s).unwrap();
        let mut l = Alarm { clock: 730, timezone: "Europe/Rome".into(), ..Default::default() };
        assert_eq!(next_ring(&l, at("2026-12-31T06:29:00Z")), Some(at("2026-12-31T06:30:00Z")));
        assert_eq!(next_ring(&l, at("2026-12-31T06:30:00Z")), Some(at("2027-01-01T06:30:00Z")));
        l.days = vec![1];
        assert_eq!(next_ring(&l, at("2026-12-31T06:29:00Z")), Some(at("2027-01-04T06:30:00Z")));
    }
}
