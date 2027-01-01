//! Alexa: "Alexa, open Radio Example". Whoever runs the station publishes a skill with their own account at Amazon, and Amazon asks this
//! server what to do. Every question is signed: what is not from Amazon, or is for the skill of somebody else, gets no answer. The rules
//! are those of Amazon: https://developer.amazon.com/docs/alexa/custom-skills/host-a-custom-skill-as-a-web-service.html

use crate::engine::Engine;
use crate::{App, Error, Result, clean, clip, one_line, refuse, said};
use base::{Message, Time, err, i18n};
use base64::Engine as _;
use data::{Alexa, Station};
use percent_encoding::{AsciiSet, NON_ALPHANUMERIC};
use rustls::pki_types::pem::PemObject;
use rustls::pki_types::{CertificateDer, ServerName, TrustAnchor, UnixTime};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use std::collections::HashMap;
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};
use url::Url;
use webpki::{ALL_VERIFICATION_ALGS, EndEntityCert, KeyUsage, anchor_from_trusted_cert};

/// What of the name of a stream can stay as it is in an address.
const NAME: &AsciiSet = &NON_ALPHANUMERIC.remove(b'-').remove(b'_').remove(b'.').remove(b'~');
/// How old a question can be, in seconds.
const LATE: f64 = 150.0;
/// Who signs.
const SIGNS: &str = "echo-api.amazon.com";
const STORE: &str = "https://s3.amazonaws.com";
/// Streams that did not start, before giving up.
const TRIES: u32 = 3;
const DAY: Duration = Duration::from_secs(86_400);
/// Amazon waits for eight seconds.
const PATIENCE: Duration = Duration::from_secs(4);

#[derive(Default)]
pub(crate) struct Skills {
    /// The certificates, by address.
    certs: Mutex<HashMap<String, Arc<Signer>>>,
    /// One certificate at a time: who comes meanwhile finds it ready.
    fetch: tokio::sync::Mutex<()>,
    /// The last call of each station.
    calls: Mutex<HashMap<i64, AlexaCall>>,
    /// What the devices with a screen show.
    pub(crate) pics: tokio::sync::Mutex<HashMap<String, bytes::Bytes>>,
}

/// The certificate Amazon signs with and the ones behind it, or why it is not good.
struct Signer {
    chain: std::result::Result<Chain, String>,
    until: Instant,
}

struct Chain {
    certs: Vec<CertificateDer<'static>>,
    roots: Vec<TrustAnchor<'static>>,
}

/// The last time that Amazon called, or that somebody called in its place.
#[derive(Clone, Debug, Default, Serialize)]
pub struct AlexaCall {
    pub good: Option<Time>,
    pub refused: Option<Time>,
    pub reason: String,
    /// Of a call really from Amazon, but with the id of another skill.
    pub skill: String,
}

/// What comes with a question.
pub struct Signed<'a> {
    /// Where the certificate is.
    pub chain: &'a str,
    pub signature: &'a str,
    pub body: &'a [u8],
}

/// Checks where a request says that its certificate is.
fn certificate_at(s: &str) -> Option<String> {
    let u = Url::parse(s).ok()?;
    let good = u.scheme() == "https"
        && u.host_str() == Some("s3.amazonaws.com")
        && u.port().is_none()
        && u.username().is_empty()
        && u.password().is_none()
        && u.query().is_none();
    (good && u.path().starts_with("/echo.api/")).then(|| format!("{STORE}{}", u.path()))
}

impl Chain {
    fn read(pem: &[u8], roots: Vec<TrustAnchor<'static>>) -> std::result::Result<Chain, String> {
        let certs: Vec<_> = CertificateDer::pem_slice_iter(pem).collect::<std::result::Result<_, _>>().map_err(|e| e.to_string())?;
        let c = Chain { certs, roots };
        c.check()?;
        Ok(c)
    }

    /// The certificate that signs, if it is the one of Amazon and it is still good.
    fn check(&self) -> std::result::Result<EndEntityCert<'_>, String> {
        let (first, between) = self.certs.split_first().ok_or("there is no certificate")?;
        let c = EndEntityCert::try_from(first).map_err(|e| e.to_string())?;
        c.verify_for_usage(ALL_VERIFICATION_ALGS, &self.roots, between, UnixTime::now(), KeyUsage::server_auth(), None, None).map_err(|e| e.to_string())?;
        c.verify_is_valid_for_subject_name(&ServerName::try_from(SIGNS).unwrap()).map_err(|e| e.to_string())?;
        Ok(c)
    }

    fn signed(&self, q: &Signed) -> std::result::Result<(), Message> {
        let c = self.check().map_err(|e| err("alexa_certificate_not_good", &[("error", &e)]))?;
        let wrong = || err("alexa_signature_wrong", &[]);
        let sign = base64::engine::general_purpose::STANDARD.decode(q.signature).ok().filter(|s| !s.is_empty()).ok_or_else(wrong)?;
        c.verify_signature(webpki::aws_lc_rs::RSA_PKCS1_2048_8192_SHA256, q.body, &sign).map_err(|_| wrong())
    }
}

impl App {
    /// The chain behind an address, which is fetched once a day. `may` tells whether whoever asks can make the server fetch a new one.
    async fn alexa_signer(&self, at: &str, may: &(dyn Fn() -> bool + Sync)) -> std::result::Result<Arc<Signer>, Message> {
        let at = certificate_at(at).ok_or_else(|| err("alexa_certificate_from_elsewhere", &[]))?;
        let known = || self.alexa.certs.lock().unwrap().get(&at).filter(|s| Instant::now() < s.until).cloned();
        if let Some(s) = known() {
            return Ok(s);
        }
        let _one = self.alexa.fetch.lock().await;
        if let Some(s) = known() {
            return Ok(s);
        }
        if !may() {
            return Err(err("alexa_certificate_not_good", &[("error", &"too many different ones, wait a minute")]));
        }
        let test = self.cfg.alexa_certs.trim_end_matches('/');
        let read = async {
            let roots = match test {
                "" => webpki_roots::TLS_SERVER_ROOTS.to_vec(),
                t => {
                    let b = self.small(&format!("{t}/root.pem")).await?;
                    let c = CertificateDer::from_pem_slice(&b).map_err(|e| e.to_string())?;
                    vec![anchor_from_trusted_cert(&c).map_err(|e| e.to_string())?.to_owned()]
                }
            };
            let from = if test.is_empty() { at.clone() } else { at.replacen(STORE, test, 1) };
            Chain::read(&self.small(&from).await?, roots)
        };
        let chain = read.await;
        let until = Instant::now() + if chain.is_ok() { DAY } else { Duration::from_secs(60) };
        let s = Arc::new(Signer { chain, until });
        let mut all = self.alexa.certs.lock().unwrap();
        if all.len() > 20 {
            all.clear(); // Amazon has one or two
        }
        all.insert(at, s.clone());
        Ok(s)
    }

    /// Gets something short from the network.
    async fn small(&self, u: &str) -> std::result::Result<Vec<u8>, String> {
        let get = async {
            let mut r = self.http.near.get(u).send().await.map_err(|e| e.without_url().to_string())?;
            if !r.status().is_success() {
                return Err(format!("the certificate: {}", r.status()));
            }
            let mut b = vec![];
            while let Some(p) = r.chunk().await.map_err(|e| e.without_url().to_string())? {
                b.extend_from_slice(&p);
                if b.len() > 64 << 10 {
                    return Err("the certificate is too long".into());
                }
            }
            Ok(b)
        };
        tokio::time::timeout(PATIENCE, get).await.unwrap_or_else(|_| Err("the certificate does not arrive".into()))
    }

    pub fn last_alexa(&self, station: i64) -> AlexaCall {
        self.alexa.calls.lock().unwrap().get(&station).cloned().unwrap_or_default()
    }
}

// ------------------------------------------------------------ what it asks

#[derive(Default, Deserialize)]
#[serde(default)]
struct Skill {
    #[serde(rename = "applicationId")]
    id: String,
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Holder {
    application: Skill,
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Context {
    #[serde(rename = "System")]
    system: Holder,
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Named {
    name: String,
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Failed {
    #[serde(rename = "type")]
    kind: String,
    message: String,
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Request {
    #[serde(rename = "type")]
    kind: String,
    timestamp: Time,
    locale: String,
    token: String,
    intent: Named,
    error: Failed,
}

/// What we read of a question.
#[derive(Default, Deserialize)]
#[serde(default)]
struct Question {
    session: Option<Holder>,
    context: Context,
    request: Request,
}

impl Question {
    fn skill(&self) -> &str {
        match (&*self.context.system.application.id, &self.session) {
            ("", Some(s)) => &s.application.id,
            (id, _) => id,
        }
    }
}

// ------------------------------------------------------------ what it answers

fn reply(r: Value) -> Value {
    json!({"version": "1.0", "response": r})
}

fn says(text: &str) -> Value {
    json!({"outputSpeech": {"type": "PlainText", "text": text}, "shouldEndSession": true})
}

/// Amazon only accepts HTTPS, on the usual port.
pub fn alexa_can_open(s: &str) -> bool {
    Url::parse(s).is_ok_and(|u| u.scheme() == "https" && u.has_host() && u.port().is_none())
}

impl Engine {
    /// Answers a question of Amazon. An error means that it did not come from there, or is not for this station.
    pub async fn ask_alexa(&self, q: &Signed<'_>, may: &(dyn Fn() -> bool + Sync)) -> Result<Value> {
        let st = self.st();
        let note = |f: &dyn Fn(&mut AlexaCall)| f(self.app.alexa.calls.lock().unwrap().entry(self.id).or_default());
        let refused = |why: Message, skill: &str| {
            // Without a certificate it is our own check, or somebody who wanders around: not worth a warning.
            if !q.chain.is_empty() {
                note(&|c| (c.refused, c.reason, c.skill) = (Some(Time::now()), why.pack(), skill.into()));
            }
            Error::Said(why)
        };
        let signer = self.app.alexa_signer(q.chain, may).await.map_err(|e| refused(e, ""))?;
        let chain = signer.chain.as_ref().map_err(|e| refused(err("alexa_certificate_not_good", &[("error", e)]), ""))?;
        chain.signed(q).map_err(|e| refused(e, ""))?;
        let asks: Question = serde_json::from_slice(q.body).map_err(|_| refused(err("invalid_data", &[]), ""))?;
        if asks.request.timestamp.ago().abs() > LATE {
            return Err(refused(err("alexa_too_old", &[]), ""));
        }
        let id = asks.skill();
        if id.is_empty() || id != st.alexa.skill_id {
            return Err(refused(err("alexa_for_another_skill", &[]), clip(&clean(id), 120)));
        }
        note(&|c| *c = AlexaCall { good: Some(Time::now()), ..Default::default() });
        Ok(self.answer_alexa(&asks).await)
    }

    async fn answer_alexa(&self, q: &Question) -> Value {
        let st = self.st();
        let lang = i18n::matching(&q.request.locale).unwrap_or("en".into());
        let t = |id: &str, args: &[(&str, String)]| i18n::t(&lang, id, args);
        let station = || [("station", st.name.clone())];
        let now = || Some(self.alexa_stream()).filter(|u| !u.is_empty() && self.running());
        let play = |words: &str| {
            let Some(u) = now() else { return reply(says(&t("alexa_off_air", &station()))) };
            let mut r = if words.is_empty() { json!({"shouldEndSession": true}) } else { says(words) };
            r["directives"] = json!([self.alexa_play(&st, &u, "REPLACE_ALL", 0, "")]);
            reply(r)
        };
        let silence = || reply(json!({}));
        let (kind, about) = (clean(&q.request.error.kind), clean(&q.request.error.message));
        match &*q.request.kind {
            "LaunchRequest" => play(&t("alexa_here_is", &station())),
            "IntentRequest" => match &*q.request.intent.name {
                "PlayRadioIntent" | "AMAZON.ResumeIntent" | "AMAZON.StartOverIntent" => play(""),
                "AMAZON.PauseIntent" | "AMAZON.StopIntent" | "AMAZON.CancelIntent" => {
                    reply(json!({"directives": [{"type": "AudioPlayer.Stop"}], "shouldEndSession": true}))
                }
                "WhatsPlayingIntent" => reply(says(&self.alexa_now(&lang).await)),
                "AMAZON.NextIntent"
                | "AMAZON.PreviousIntent"
                | "AMAZON.RepeatIntent"
                | "AMAZON.ShuffleOnIntent"
                | "AMAZON.ShuffleOffIntent"
                | "AMAZON.LoopOnIntent"
                | "AMAZON.LoopOffIntent" => reply(says(&t("alexa_it_is_live", &[]))),
                "AMAZON.NavigateHomeIntent" => silence(),
                _ => {
                    let mut help = says(&t("alexa_help", &station()));
                    help["shouldEndSession"] = false.into();
                    help["reprompt"] = json!({"outputSpeech": help["outputSpeech"]});
                    reply(help)
                }
            },
            // The buttons, on the device or on its screen: no voice allowed here.
            "PlaybackController.PlayCommandIssued" => match now() {
                Some(u) => reply(json!({"directives": [self.alexa_play(&st, &u, "REPLACE_ALL", 0, "")]})),
                None => silence(),
            },
            "PlaybackController.PauseCommandIssued" => reply(json!({"directives": [{"type": "AudioPlayer.Stop"}]})),
            // A live ends only when the connection does: the next thing to play is the same.
            "AudioPlayer.PlaybackNearlyFinished" => match now() {
                Some(u) => reply(json!({"directives": [self.alexa_play(&st, &u, "ENQUEUE", 0, &q.request.token)]})),
                None => silence(),
            },
            "AudioPlayer.PlaybackFailed" => {
                tracing::warn!(station = self.id, kind = clip(&kind, 80), why = clip(&about, 200), "Alexa cannot play the station");
                let tried = q.request.token.strip_prefix("live-").and_then(|t| t.split('-').next()?.parse::<u32>().ok());
                match (tried.filter(|n| n + 1 < TRIES), now()) {
                    (Some(n), Some(u)) => reply(json!({"directives": [self.alexa_play(&st, &u, "REPLACE_ALL", n + 1, "")]})),
                    _ => silence(),
                }
            }
            "System.ExceptionEncountered" => {
                tracing::warn!(station = self.id, kind = clip(&kind, 80), why = clip(&about, 200), "Alexa did not understand an answer");
                silence()
            }
            _ => silence(),
        }
    }

    /// Starts the stream. The names on the screens stay as they are until somebody starts again: Alexa has no way to change them during a
    /// live, so the track is not there.
    fn alexa_play(&self, st: &Station, u: &str, how: &str, tries: u32, after: &str) -> Value {
        let mut stream = json!({"url": u, "token": format!("live-{tries}-{}", Time::now().millis()), "offsetInMilliseconds": 0});
        if !after.is_empty() {
            stream["expectedPreviousToken"] = after.into();
        }
        let look = crate::alexa_pack::look(st);
        let pic = |name: &str| json!({"sources": [{"url": self.app.url(&format!("/api/public/{}/alexa/{name}?v={look}", st.short_name))}]});
        let about = clip(&one_line(&st.description), 100).to_string();
        let under = [&st.branding.tagline, &about, &st.genre, &st.name].into_iter().find(|s| !s.is_empty());
        let words = json!({"title": st.name, "subtitle": under, "art": pic("icon.png"), "backgroundImage": pic("background.png")});
        json!({"type": "AudioPlayer.Play", "playBehavior": how, "audioItem": {"stream": stream, "metadata": words}})
    }

    async fn alexa_now(&self, lang: &str) -> String {
        let np = self.now_playing().await;
        let t = |id: &str, args: &[(&str, &str)]| i18n::t(lang, id, &args.iter().map(|(k, v)| (*k, v.to_string())).collect::<Vec<_>>());
        let station = ("station", &*np.station.name);
        if np.online && np.live.active {
            return t("alexa_who_is_live", &[("name", &np.live.streamer), station]);
        }
        match &np.now {
            Some(s) if s.title.is_empty() => t("alexa_who_knows", &[station]),
            None => t("alexa_who_knows", &[station]),
            Some(s) if s.artist.is_empty() => t("alexa_title_on_air", &[("title", &s.title)]),
            Some(s) => t("alexa_on_air", &[("title", &s.title), ("artist", &s.artist)]),
        }
    }

    /// What an Echo can play: MP3 first, then AAC, up to 384 kbps, then HLS. It wants HTTPS on the usual port.
    pub fn alexa_stream(&self) -> String {
        let (st, all) = (self.st(), self.mounts());
        let rank = |f: &str| match f {
            "mp3" => Some(1),
            "aac" | "aacplus" => Some(2),
            _ => None,
        };
        let address = |m: &data::Mount| {
            let own = || format!("{}?on=alexa", self.app.url(&format!("/listen/{}/{}", st.short_name, percent_encoding::utf8_percent_encode(&m.name, NAME))));
            Some(if m.custom_url.is_empty() { own() } else { m.custom_url.clone() }).filter(|u| alexa_can_open(u))
        };
        let good = all.iter().filter(|m| m.is_visible && m.bitrate <= 384).filter_map(|m| Some((rank(&m.format)?, address(m)?)));
        let hls = || Some(self.app.url(&format!("/hls/{}/live.m3u8", st.short_name))).filter(|u| st.enable_hls && alexa_can_open(u));
        good.min_by_key(|(k, _)| *k).map(|(_, u)| u).or_else(hls).unwrap_or_default()
    }

    /// Where Amazon has to send its questions.
    pub fn alexa_url(&self) -> String {
        self.app.url(&format!("/api/public/{}/alexa", self.st().short_name))
    }

    /// Calls this server from outside, like Amazon would: an unsigned question has to be refused, and by us.
    pub async fn try_alexa(&self) -> Result<()> {
        let u = self.alexa_url();
        if !alexa_can_open(&u) {
            refuse!("alexa_needs_a_domain_with_https");
        }
        if !self.st().alexa.enabled {
            refuse!("alexa_turn_it_on_first");
        }
        // It wants a certificate that everybody trusts, like Amazon.
        let ask = self.app.http.near.post(&u).timeout(Duration::from_secs(15)).header("content-type", "application/json").body("{}");
        let r = ask.send().await.map_err(|e| said!("alexa_cannot_reach_it", "error" = Error::from_net(&e, &u).pack()))?;
        let who = r.headers().get("x-openregia").and_then(|v| v.to_str().ok()).unwrap_or_default();
        if who != self.app.who() || r.status() != 400 {
            refuse!("alexa_somebody_else_answers", "address" = u);
        }
        Ok(())
    }

    /// Changes the skill of a station.
    pub async fn save_alexa(&self, mut x: Alexa) -> Result<()> {
        x.skill_id = x.skill_id.trim().into();
        x.name = x.name.to_lowercase().split_whitespace().collect::<Vec<_>>().join(" ");
        if !x.skill_id.is_empty() && !crate::alexa_pack::is_skill(&x.skill_id) {
            refuse!("alexa_wrong_skill_id");
        }
        if x.enabled && x.skill_id.is_empty() {
            refuse!("alexa_first_the_skill_id");
        }
        if crate::alexa_pack::countries(&x.locale).is_empty() {
            refuse!("alexa_does_not_speak_this_language");
        }
        if !x.name.is_empty() {
            crate::alexa_pack::check_name(&x.name, &x.locale)?;
        }
        let mut st = (*self.st()).clone();
        st.alexa = x;
        self.app.db.update(&mut st, &["alexa"]).await?;
        self.reload().await?;
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn where_a_certificate_can_be() {
        let good = Some("https://s3.amazonaws.com/echo.api/echo-api-cert.pem".to_string());
        for s in [
            "https://s3.amazonaws.com/echo.api/echo-api-cert.pem",
            "https://s3.amazonaws.com:443/echo.api/echo-api-cert.pem",
            "https://s3.amazonaws.com/echo.api/../echo.api/echo-api-cert.pem",
            "HTTPS://S3.AmazonAWS.com/echo.api/echo-api-cert.pem",
        ] {
            assert_eq!(certificate_at(s), good, "{s}");
        }
        for s in [
            "http://s3.amazonaws.com/echo.api/echo-api-cert.pem",
            "https://notamazon.com/echo.api/echo-api-cert.pem",
            "https://s3.amazonaws.com/EcHo.aPi/echo-api-cert.pem",
            "https://s3.amazonaws.com/invalid.path/echo-api-cert.pem",
            "https://s3.amazonaws.com:563/echo.api/echo-api-cert.pem",
            "https://s3.amazonaws.com/echo.api/../other/cert.pem",
            "https://me@s3.amazonaws.com/echo.api/cert.pem",
            "https://s3.amazonaws.com/echo.api/cert.pem?x=1",
            "",
        ] {
            assert_eq!(certificate_at(s), None, "{s}");
        }
    }

    #[test]
    fn what_an_echo_opens() {
        assert!(alexa_can_open("https://radio.example/listen/a/b") && alexa_can_open("https://radio.example:443/a"));
        assert!(!alexa_can_open("http://radio.example/a") && !alexa_can_open("https://radio.example:8443/a") && !alexa_can_open(""));
    }
}
