//! The certificate of the domain: asked for as soon as there is one, without waiting for the first visit. nginx sits in front and reads
//! the finished files; this server uses the same ones on its own ports.

use crate::vitals::Warning;
use crate::{App, Noted, Result, other};
use arc_swap::ArcSwap;
use base::{Time, note};
use instant_acme::{Account, AccountCredentials, AuthorizationStatus, ChallengeType, Identifier, LetsEncrypt, NewAccount, NewOrder, OrderStatus, RetryPolicy};
use rustls::pki_types::pem::PemObject;
use rustls::pki_types::{CertificateDer, PrivateKeyDer};
use rustls::server::{ClientHello, ResolvesServerCert};
use rustls::sign::CertifiedKey;
use std::collections::HashMap;
use std::path::PathBuf;
use std::sync::{Arc, Mutex};
use std::time::Duration;
use url::Url;

pub const PROBE: &str = "/.well-known/acme-challenge/openregia";
const CHALLENGE: &str = "/.well-known/acme-challenge/";
const RENEW: f64 = 30.0 * 86400.0; // before it expires, at most

/// How the certificate is doing.
#[derive(Clone, Debug, Default, PartialEq, serde::Serialize)]
pub struct Cert {
    pub domain: String,
    pub expires: Option<Time>,
    pub error: String,
    /// It should have been renewed by now: why it was not.
    pub late: String,
    /// It was good until then.
    #[serde(skip)]
    ended: Option<Time>,
}

/// From when to when a certificate is good.
#[derive(Clone, Copy, Debug, PartialEq)]
pub(crate) struct Life {
    from: Time,
    pub until: Time,
}

impl Life {
    fn left(&self, now: Time) -> f64 {
        self.until.since(now)
    }

    /// It is renewed when a third of its life is left, a month at most.
    fn renews(&self) -> f64 {
        (self.until.since(self.from) / 3.0).min(RENEW)
    }

    /// Halfway through the time there is to renew it something is wrong, and there is still time.
    fn late(&self, now: Time) -> bool {
        self.left(now) < self.renews() / 2.0
    }
}

pub struct Https {
    /// How each domain is doing. The first is the one of this server, the others belong to the stations.
    certs: ArcSwap<Vec<Arc<Cert>>>,
    key: Arc<Shown>,
    answers: Mutex<HashMap<String, String>>, // to the questions of who issues the certificates
    /// Secret answer: whoever gives it when the domain is called is this server.
    probe: String,
}

/// The certificates shown to whoever comes in with TLS, by domain.
#[derive(Debug, Default)]
struct Shown(ArcSwap<Vec<(String, Arc<CertifiedKey>)>>);

impl ResolvesServerCert for Shown {
    fn resolve(&self, h: ClientHello<'_>) -> Option<Arc<CertifiedKey>> {
        let all = self.0.load();
        let mine = match h.server_name() {
            Some(n) => all.iter().find(|c| n.eq_ignore_ascii_case(&c.0)),
            None => all.first(),
        };
        mine.map(|c| c.1.clone())
    }
}

impl Default for Https {
    fn default() -> Https {
        Https { certs: Default::default(), key: Default::default(), answers: Default::default(), probe: crate::token(16) }
    }
}

/// The attempts for a domain.
#[derive(Default)]
struct Try {
    domain: String,
    next: Time, // next check
    ask: Time,  // who issues the certificates is left alone until then
    fails: u32,
    looks: u32, // checks so far
    here: bool, // at the last check the domain led here
}

/// Provisional addresses, used before having a domain.
pub fn temporary(address: &str) -> bool {
    if address.is_empty() {
        return true;
    }
    Url::parse(address).is_ok_and(|u| u.scheme() == "http" && u.host().is_some_and(|h| !matches!(h, url::Host::Domain(d) if d != "localhost")))
}

impl App {
    /// The first letters of the secret answer: enough to tell one server from another.
    pub fn who(&self) -> &str {
        &self.https.probe[..8]
    }

    /// How the certificate of this server is doing.
    pub fn cert(&self) -> Option<Arc<Cert>> {
        self.cert_of(&self.settings().https_domain)
    }

    pub fn cert_of(&self, domain: &str) -> Option<Arc<Cert>> {
        self.https.certs.load().iter().find(|c| !domain.is_empty() && c.domain == domain).cloned()
    }

    /// The domain has a valid certificate, so people can be sent there.
    pub fn cert_ready(&self) -> bool {
        self.domain_ready(&self.settings().https_domain)
    }

    pub fn domain_ready(&self, domain: &str) -> bool {
        self.cert_of(domain).is_some_and(|c| c.error.is_empty())
    }

    /// The domains to keep a certificate for. Without one for this server, HTTPS is the work of somebody else: for the stations too.
    fn domains(&self) -> Vec<String> {
        let mut all = vec![self.settings().https_domain.clone()];
        if all[0].is_empty() {
            return vec![];
        }
        for e in self.engines() {
            let d = e.st().domain.clone();
            if !d.is_empty() && !all.contains(&d) {
                all.push(d);
            }
        }
        all
    }

    /// Answers at /.well-known/acme-challenge/.
    pub fn acme_answer(&self, path: &str) -> Option<String> {
        if path == PROBE {
            return Some(self.https.probe.clone());
        }
        self.https.answers.lock().unwrap().get(path.strip_prefix(CHALLENGE)?).cloned()
    }

    /// For the ports of this server that speak TLS.
    pub fn tls(&self, only_http1: bool) -> Result<Arc<rustls::ServerConfig>> {
        let ring = Arc::new(rustls::crypto::aws_lc_rs::default_provider());
        let mut c = rustls::ServerConfig::builder_with_provider(ring)
            .with_safe_default_protocol_versions()
            .map_err(other)?
            .with_no_client_auth()
            .with_cert_resolver(self.https.key.clone());
        // Many programs and radio receivers do not go beyond this.
        c.alpn_protocols = if only_http1 { vec![b"http/1.1".to_vec()] } else { vec![b"h2".to_vec(), b"http/1.1".to_vec()] };
        Ok(Arc::new(c))
    }

    fn cert_file(&self, domain: &str) -> PathBuf {
        self.cfg.certs.join(domain)
    }

    /// Reads the certificate kept on the disk: the key, then the chain, in one file.
    async fn use_cert(&self, domain: &str) -> Result<Life> {
        let pem = tokio::fs::read(self.cert_file(domain)).await?;
        let key = PrivateKeyDer::from_pem_slice(&pem).map_err(other)?;
        let chain: Vec<_> = CertificateDer::pem_slice_iter(&pem).collect::<Result<_, _>>().map_err(other)?;
        let first = chain.first().ok_or_else(|| other("no certificate"))?;
        let life = life(first).ok_or_else(|| other("a certificate that cannot be read"))?;
        let key = rustls::crypto::aws_lc_rs::sign::any_supported_type(&key).map_err(other)?;
        let (new, main) = (Arc::new(CertifiedKey::new(chain, key)), self.settings().https_domain == domain);
        self.https.key.0.rcu(|all| {
            let mut all: Vec<_> = all.iter().filter(|c| c.0 != domain).cloned().collect();
            all.insert(if main { 0 } else { all.len() }, (domain.to_string(), new.clone()));
            all
        });
        Ok(life)
    }

    pub(crate) async fn keep_certificate(self: Arc<Self>) {
        let mut tries: HashMap<String, Try> = HashMap::new();
        loop {
            let all = self.domains();
            tries.retain(|d, _| all.contains(d));
            self.https.key.0.rcu(|l| l.iter().filter(|c| all.contains(&c.0)).cloned().collect::<Vec<_>>());
            self.https.certs.rcu(|l| l.iter().filter(|c| all.contains(&c.domain)).cloned().collect::<Vec<_>>());
            for d in all.iter().filter(|_| !self.cfg.trial) {
                let t = tries.entry(d.clone()).or_insert_with(|| Try { domain: d.clone(), ..Default::default() });
                if Time::now() <= t.next {
                    continue;
                }
                let c = self.obtain(t).await;
                let old = self.cert_of(d);
                if !c.error.is_empty() && old.as_ref().is_none_or(|o| o.error != c.error) {
                    tracing::warn!(domain = d, reason = c.error, "HTTPS certificate not obtained");
                } else if c.error.is_empty() && old.is_none_or(|o| !o.error.is_empty()) {
                    tracing::info!(domain = d, "HTTPS certificate ready");
                }
                let c = Arc::new(c);
                self.https.certs.rcu(|l| l.iter().filter(|x| x.domain != *d).cloned().chain([c.clone()]).collect::<Vec<_>>());
            }
            let s = self.settings();
            if self.cert_ready() && s.setup_done && temporary(&s.base_url) {
                // Until now the links used the IP address.
                self.update_settings(|s| {
                    s.base_url = format!("https://{}", s.https_domain);
                    Ok(())
                })
                .await
                .noted("the address of this server");
            }
            tokio::time::sleep(Duration::from_secs(3)).await;
        }
    }

    async fn obtain(&self, t: &mut Try) -> Cert {
        let now = Time::now();
        t.looks += 1;
        // When everything has just been turned on, the first looks come before the web server answers.
        t.next = now.plus(if t.looks < 7 { 10.0 } else { 60.0 });
        let saved = self.use_cert(&t.domain).await.ok();
        let (have, ended) = match saved {
            Some(l) if l.until > now => (Some(l), None),
            l => (None, l.map(|l| l.until)),
        };
        let domain = t.domain.clone();
        let fail = |e: String| Cert { domain: domain.clone(), error: e, ended, ..Default::default() };
        let good = |l: Life| Cert { domain: domain.clone(), expires: Some(l.until), ..Default::default() };
        if let Some(l) = have.filter(|l| l.left(now) > l.renews()) {
            t.next = now.plus(3600.0);
            return good(l);
        }
        if self.is_bag() {
            // The main server renews it, and a copy takes it along.
            return have.map_or_else(|| fail(note("the_main_server_has_no_certificate", &[])), good);
        }
        if have.is_none() {
            // Never had one, or it has expired: first see where the domain leads.
            if tokio::net::lookup_host((&*t.domain, 80)).await.is_err() {
                t.here = false;
                return fail(note("the_domain_doesnt_exist_yet", &[]));
            }
            let here = self.points_here(&t.domain).await;
            if here && !t.here {
                (t.ask, t.fails) = (Time::default(), 0); // it has just arrived here: request it right away
            }
            t.here = here;
        }
        if now < t.ask {
            let was = self.cert_of(&t.domain).map(|c| (*c).clone()).filter(|c| have.is_none() || !c.late.is_empty());
            return was.or_else(|| have.map(good)).unwrap_or_else(|| Cert { ended, ..fail(String::new()) });
        }
        match self.ask_certificate(&t.domain).await {
            Ok(l) => {
                (t.fails, t.next) = (0, now.plus(3600.0));
                good(l)
            }
            Err(e) => {
                tracing::debug!(err = %e, "acme");
                if let Some(l) = have {
                    t.ask = now.plus(3600.0); // the old one is still good
                    let mut c = good(l);
                    if l.late(now) {
                        c.late = match self.points_here(&t.domain).await {
                            true => note("the_domain_leads_here_but_lets", &[("domain", &t.domain)]),
                            false => note("the_domain_doesnt_lead", &[]),
                        };
                    }
                    return c;
                }
                // Those who insist are blocked: after each error the wait gets longer, up to two hours.
                t.ask = now.plus((600.0 * (1 << t.fails.min(4)) as f64).min(7200.0));
                t.fails += 1;
                if e.to_string().contains("rateLimited") {
                    t.ask = now.plus(7200.0);
                    return fail(note("lets_encrypt_has_received_too_many", &[]));
                }
                if !t.here {
                    return fail(note("the_domain_doesnt_lead", &[]));
                }
                fail(note("the_domain_leads_here_but_lets", &[("domain", &t.domain)]))
            }
        }
    }

    /// For who looks after the server: without a certificate nobody can listen over HTTPS any more.
    pub(crate) fn cert_trouble(&self) -> Option<Warning> {
        let c = self.cert().filter(|_| !self.passive())?;
        let day = |t: Time| t.utc().strftime("%Y-%m-%d").to_string();
        let warn = |id: &str, when: Time, why: &String| Warning {
            id: "certificate",
            text: note(id, &[("domain", &c.domain), ("date", &day(when)), ("error", why)]),
            advice: note("port_80_has_to_reach_this_server", &[]),
        };
        match (c.expires, c.ended) {
            (Some(t), _) if !c.late.is_empty() => Some(warn("the_certificate_expires_and_is_not_renewed", t, &c.late)),
            (_, Some(t)) if !c.error.is_empty() => Some(warn("the_certificate_has_expired", t, &c.error)),
            _ => None,
        }
    }

    /// Calls the domain as a visitor would, and checks whether this server answers.
    async fn points_here(&self, domain: &str) -> bool {
        let ask = async {
            let r = self.http.near.get(format!("http://{domain}{PROBE}")).timeout(Duration::from_secs(10)).send().await?;
            crate::outside::body(r, 64).await
        };
        ask.await.is_ok_and(|b| b == self.https.probe.as_bytes())
    }

    async fn acme(&self) -> Result<Account> {
        let at = self.cfg.certs.join("acme_account.json");
        if let Ok(b) = tokio::fs::read(&at).await {
            let c: AccountCredentials = serde_json::from_slice(&b)?;
            return Account::builder().map_err(other)?.from_credentials(c).await.map_err(other);
        }
        let directory = if self.cfg.acme.is_empty() { LetsEncrypt::Production.url().to_string() } else { self.cfg.acme.clone() };
        let new = NewAccount { contact: &[], terms_of_service_agreed: true, only_return_existing: false };
        let (a, c) = Account::builder().map_err(other)?.create(&new, directory, None).await.map_err(other)?;
        write_private(&at, &serde_json::to_vec(&c)?).await?;
        Ok(a)
    }

    async fn ask_certificate(&self, domain: &str) -> Result<Life> {
        let account = self.acme().await?;
        let mut order = account.new_order(&NewOrder::new(&[Identifier::Dns(domain.into())])).await.map_err(other)?;
        let mut tokens = vec![];
        let done = async {
            let mut all = order.authorizations();
            while let Some(a) = all.next().await {
                let mut a = a.map_err(other)?;
                if a.status == AuthorizationStatus::Valid {
                    continue;
                }
                let mut c = a.challenge(ChallengeType::Http01).ok_or_else(|| other("no question that can be answered"))?;
                tokens.push(c.token.clone());
                self.https.answers.lock().unwrap().insert(c.token.clone(), c.key_authorization().as_str().into());
                c.set_ready().await.map_err(other)?;
            }
            let how = RetryPolicy::default();
            if order.poll_ready(&how).await.map_err(other)? != OrderStatus::Ready {
                return Err(other("the domain was not confirmed"));
            }
            let key = order.finalize().await.map_err(other)?;
            let chain = order.poll_certificate(&how).await.map_err(other)?;
            write_private(&self.cert_file(domain), format!("{key}{chain}").as_bytes()).await
        }
        .await;
        self.https.answers.lock().unwrap().retain(|k, _| !tokens.contains(k));
        done?;
        self.use_cert(domain).await
    }
}

/// Whoever reads it sees either the old file or the new one, and nobody else reads it.
async fn write_private(to: &std::path::Path, b: &[u8]) -> Result<()> {
    use std::os::unix::fs::OpenOptionsExt;
    if let Some(d) = to.parent() {
        tokio::fs::create_dir_all(d).await?;
    }
    let tmp = to.with_extension("new");
    let _ = tokio::fs::remove_file(&tmp).await;
    let mut o = std::fs::OpenOptions::new();
    let f = o.create_new(true).write(true).mode(0o600).open(&tmp)?;
    let mut f = tokio::fs::File::from_std(f);
    tokio::io::AsyncWriteExt::write_all(&mut f, b).await?;
    f.sync_all().await?;
    Ok(tokio::fs::rename(&tmp, to).await?)
}

/// From when to when a certificate is good: the two dates written in it.
pub(crate) fn life(cert: &[u8]) -> Option<Life> {
    // SEQUENCE { SEQUENCE { [0] version?, serial, algorithm, issuer, SEQUENCE { from, until }, ...
    fn next(b: &[u8]) -> Option<(u8, &[u8], &[u8])> {
        let (kind, mut long, mut at) = (*b.first()?, *b.get(1)? as usize, 2);
        if long & 0x80 != 0 {
            let n = long & 0x7f;
            long = b.get(2..2 + n)?.iter().fold(0, |l, x| l << 8 | *x as usize);
            at += n;
        }
        Some((kind, b.get(at..at + long)?, b.get(at + long..)?))
    }
    let (_, body, _) = next(next(cert)?.1)?;
    let (kind, _, mut rest) = next(body)?;
    if kind == 0xa0 {
        rest = next(rest)?.2; // the serial number
    }
    for _ in 0..2 {
        rest = next(rest)?.2;
    }
    let dates = next(rest)?.1;
    let moment = |b: &[u8]| {
        let (kind, s, _) = next(b)?;
        let s = std::str::from_utf8(s).ok()?;
        let s = if kind == 0x17 { format!("{}{s}", if s < "50" { "20" } else { "19" }) } else { s.to_string() };
        let n = |r: std::ops::Range<usize>| s.get(r)?.parse::<i8>().ok();
        let day = jiff::civil::date(s.get(..4)?.parse().ok()?, n(4..6)?, n(6..8)?).at(n(8..10)?, n(10..12)?, n(12..14)?, 0);
        Some(Time::from(&day.in_tz("UTC").ok()?))
    };
    Some(Life { from: moment(dates)?, until: moment(next(dates)?.2)? })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn addresses_from_before_the_domain() {
        for (a, is) in [
            ("", true),
            ("http://203.0.113.5:8090", true),
            ("http://localhost:8080", true),
            ("http://[::1]", true),
            ("https://203.0.113.5", false),
            ("http://radio.example", false),
        ] {
            assert_eq!(temporary(a), is, "{a}");
        }
    }

    #[test]
    fn the_end_of_a_certificate() {
        let k = rcgen::KeyPair::generate().unwrap();
        let mut p = rcgen::CertificateParams::new(vec!["radio.example".into()]).unwrap();
        (p.not_before, p.not_after) = (rcgen::date_time_ymd(2031, 2, 16), rcgen::date_time_ymd(2031, 5, 17));
        let l = life(p.self_signed(&k).unwrap().der()).unwrap();
        assert_eq!([l.from, l.until].map(|t| t.utc().strftime("%Y-%m-%d").to_string()), ["2031-02-16", "2031-05-17"]);
        let days = |n: f64| l.until.plus(-n * 86400.0);
        assert!(l.left(days(29.0)) < l.renews() && l.left(days(31.0)) > l.renews());
        assert!(!l.late(days(16.0)) && l.late(days(14.0)) && l.late(days(-1.0)));
        // One that lasts six days.
        let l = Life { from: days(6.0), ..l };
        assert!(l.left(days(3.0)) > l.renews() && l.left(days(1.9)) < l.renews() && !l.late(days(1.1)) && l.late(days(0.9)));
    }
}
