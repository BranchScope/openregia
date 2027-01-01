//! The addresses people write in the settings of a station (integrations, relays, remote lists) are called from here, where doors are
//! open that nobody outside sees and, at many providers, there is a service that hands out the keys of the server. Those are refused,
//! even when a name or a redirect leads there. The local network isn't: many keep a server in it.

use crate::{App, Config, Result, refuse, said};
use md5::Digest;
use reqwest::dns::{Addrs, Name, Resolve, Resolving};
use std::net::{IpAddr, Ipv6Addr, SocketAddr};
use std::path::Path;
use std::sync::Arc;
use std::time::Duration;
use tokio::io::AsyncWriteExt;
use url::Url;

/// Of this computer, or of a network of its own.
pub fn local(ip: IpAddr) -> bool {
    match ip.to_canonical() {
        IpAddr::V4(a) => a.is_private() || a.is_loopback(),
        IpAddr::V6(a) => a.is_loopback() || a.is_unique_local(),
    }
}

pub fn off_limits(ip: IpAddr) -> bool {
    match ip.to_canonical() {
        IpAddr::V4(a) => a.is_loopback() || a.is_multicast() || a.is_link_local() || a.is_broadcast() || a.octets()[0] == 0,
        // The last one is where Amazon keeps those keys.
        IpAddr::V6(a) => {
            a.is_loopback() || a.is_unspecified() || a.is_multicast() || a.is_unicast_link_local() || a == Ipv6Addr::new(0xfd00, 0xec2, 0, 0, 0, 0, 0, 0x254)
        }
    }
}

/// The ports of this computer that everyone can reach anyway: a station can take the stream of another.
fn open_doors(cfg: &Config) -> [u16; 3] {
    [&cfg.http, &cfg.https, &cfg.stream].map(|a| Config::port(a))
}

fn allowed(doors: &[u16], ip: IpAddr, port: u16) -> bool {
    !off_limits(ip) || ip.to_canonical().is_loopback() && doors.contains(&port)
}

fn port_of(u: &Url) -> u16 {
    u.port_or_known_default().unwrap_or(match u.scheme() {
        "rtmp" => 1935,
        "rtmps" => 443,
        _ => 0,
    })
}

/// Finds the addresses of a name, and leaves out those where nobody may go. The port is not known here: the ones that depend on it are
/// checked before (see `Far`).
struct Careful;

impl Resolve for Careful {
    fn resolve(&self, name: Name) -> Resolving {
        Box::pin(async move {
            let all: Vec<SocketAddr> = tokio::net::lookup_host((name.as_str(), 0)).await?.collect();
            let good: Vec<SocketAddr> = all.into_iter().filter(|a| !off_limits(a.ip())).collect();
            if good.is_empty() {
                return Err(Box::new(base::err("this_address_leads_inside_the_server", &[])) as _);
            }
            Ok(Box::new(good.into_iter()) as Addrs)
        })
    }
}

/// How the server speaks with the rest of the world.
pub struct Clients {
    /// For what OpenRegia itself asks: news of its own, forecasts, platforms.
    pub near: reqwest::Client,
    /// The same, for answers that take their time.
    pub patient: reqwest::Client,
    /// For the addresses that people write. No limit of time.
    pub(crate) far: reqwest::Client,
    /// The same, for a message that has to arrive whole.
    hook: reqwest::Client,
    /// The same, which stays where it is when it is sent elsewhere.
    still: reqwest::Client,
    /// The same, for an address of this computer that is open to everybody.
    here: reqwest::Client,
    doors: [u16; 3],
}

impl Clients {
    pub fn new(cfg: &Config) -> Result<Clients> {
        let base = || {
            let b = reqwest::Client::builder()
                .user_agent(format!("OpenRegia/{}", crate::VERSION))
                .tls_info(true)
                .http1_title_case_headers() // there are servers that want them so
                .connect_timeout(Duration::from_secs(15))
                .pool_idle_timeout(Duration::from_secs(90));
            // In a trial nothing leaves: whatever tries finds a door that is closed.
            if cfg.trial { reqwest::Proxy::all("http://127.0.0.1:9").map(|p| b.proxy(p)) } else { Ok(b) }
        };
        let doors = open_doors(cfg);
        // A redirect goes only where a person could have sent us.
        let follow = |whole: bool| {
            reqwest::redirect::Policy::custom(move |a| {
                if a.previous().len() > 9 {
                    return a.error("too many redirects");
                }
                if whole && moved(a.status().as_u16(), &a.previous()[0], a.url()) {
                    let address = format!("{}://{}", a.url().scheme(), a.url().authority());
                    return a.error(base::err("the_address_has_moved_to", &[("address", &address)]));
                }
                match literal(a.url()) {
                    Some(ip) if !allowed(&doors, ip, port_of(a.url())) => a.error(base::err("this_address_leads_inside_the_server", &[])),
                    _ => a.follow(),
                }
            })
        };
        Ok(Clients {
            near: base()?.timeout(Duration::from_secs(20)).build()?,
            patient: base()?.build()?,
            far: base()?.dns_resolver(Arc::new(Careful)).redirect(follow(false)).build()?,
            hook: base()?.dns_resolver(Arc::new(Careful)).redirect(follow(true)).build()?,
            still: base()?.dns_resolver(Arc::new(Careful)).redirect(reqwest::redirect::Policy::none()).build()?,
            here: base()?.redirect(reqwest::redirect::Policy::none()).build()?,
            doors,
        })
    }

    /// Asks an address that people wrote. The check is on the address in use, not on the one written.
    pub async fn far(&self, method: reqwest::Method, address: &str) -> Result<reqwest::RequestBuilder> {
        self.ask(&self.far, method, address)
    }

    /// The same, for what an integration says.
    pub(crate) fn hook(&self, method: reqwest::Method, address: &str) -> Result<reqwest::RequestBuilder> {
        self.ask(if method == reqwest::Method::POST { &self.hook } else { &self.far }, method, address)
    }

    /// The same, without going where the answer sends.
    pub(crate) fn still(&self, method: reqwest::Method, address: &str) -> Result<reqwest::RequestBuilder> {
        self.ask(&self.still, method, address)
    }

    fn ask(&self, with: &reqwest::Client, method: reqwest::Method, address: &str) -> Result<reqwest::RequestBuilder> {
        let u = Url::parse(address).ok().filter(|u| u.has_host()).ok_or_else(|| said!("invalid_address"))?;
        let port = port_of(&u);
        if let Some(ip) = literal(&u)
            && !allowed(&self.doors, ip, port)
        {
            refuse!("this_address_leads_inside_the_server");
        }
        let here = self.doors.contains(&port) && u.host_str().is_some_and(|h| matches!(h, "localhost" | "[::1]") || h.starts_with("127."));
        Ok(if here { &self.here } else { with }.request(method, u))
    }
}

/// Whether an address only sends to its twin, almost always from http to https: a message that follows it arrives empty. The services that
/// take the message and then show another page are fine.
fn moved(code: u16, from: &Url, to: &Url) -> bool {
    let place = |u: &Url| format!("{}{}", u.host_str().unwrap_or_default().trim_start_matches("www."), u.path().trim_end_matches('/'));
    (301..=303).contains(&code) && place(from) == place(to)
}

/// The address, when it is written as a number.
fn literal(u: &Url) -> Option<IpAddr> {
    match u.host()? {
        url::Host::Ipv4(a) => Some(a.into()),
        url::Host::Ipv6(a) => Some(a.into()),
        url::Host::Domain(d) if d.eq_ignore_ascii_case("localhost") => Some(IpAddr::from([127, 0, 0, 1])),
        _ => None,
    }
}

/// TLS with the authorities that this computer trusts.
pub fn connector() -> Result<tokio_rustls::TlsConnector> {
    use rustls_platform_verifier::BuilderVerifierExt;
    let ring = Arc::new(rustls::crypto::aws_lc_rs::default_provider());
    let c = rustls::ClientConfig::builder_with_provider(ring).with_safe_default_protocol_versions().map_err(crate::other)?;
    Ok(tokio_rustls::TlsConnector::from(Arc::new(c.with_platform_verifier().map_err(crate::other)?.with_no_client_auth())))
}

impl App {
    /// Before anything leaves for the outside: a trial keeps it all to itself.
    pub fn may_leave(&self) -> Result<()> {
        match () {
            () if self.cfg.trial => Err(said!("a_trial_sends_nothing_outside")),
            () if self.is_bag() => Err(said!("a_backpack_sends_nothing_outside")),
            () => Ok(()),
        }
    }

    /// The same for the addresses that other programs will call (the process of a station, ffmpeg): when they are saved, and when they
    /// are used. A name that is not found is accepted: that server may be off.
    pub async fn check_address(&self, address: &str) -> Result<()> {
        let u = Url::parse(address).ok().filter(|u| u.has_host()).ok_or_else(|| said!("invalid_address"))?;
        let (doors, port) = (open_doors(&self.cfg), port_of(&u));
        let ips: Vec<IpAddr> = match literal(&u) {
            Some(ip) => vec![ip],
            None => {
                let name = u.host_str().unwrap_or_default().to_string();
                let found = tokio::time::timeout(Duration::from_secs(3), tokio::net::lookup_host((name, 0))).await;
                found.ok().and_then(|r| r.ok()).map(|l| l.map(|a| a.ip()).collect()).unwrap_or_default()
            }
        };
        match ips.into_iter().all(|ip| allowed(&doors, ip, port)) {
            true => Ok(()),
            false => Err(said!("this_address_leads_inside_the_server")),
        }
    }

    /// Asks an address that people wrote.
    pub async fn far(&self, method: reqwest::Method, address: &str) -> Result<reqwest::RequestBuilder> {
        self.http.far(method, address).await
    }

    /// The same, and reads all of the answer: at most so many bytes, in twenty seconds.
    pub async fn fetch(&self, address: &str, most: usize) -> Result<Vec<u8>> {
        let r = self.far(reqwest::Method::GET, address).await?.timeout(Duration::from_secs(20)).send().await?;
        body(r, most).await
    }
}

/// What a file has to be, for sure.
pub enum Sum<'a> {
    Md5(&'a str),
    Sha1(&'a str),
    Sha256(&'a str),
}

impl App {
    /// Saves a public file, only if it is exactly the expected one. `told` hears how much has arrived.
    pub async fn download(&self, from: &str, to: &Path, sum: Sum<'_>, largest: u64, told: &(dyn Fn(u64) + Send + Sync)) -> Result<()> {
        let mut r = self.http.patient.get(from).send().await?.error_for_status()?;
        let folder = to.parent().unwrap_or(Path::new("/"));
        tokio::fs::create_dir_all(folder).await?;
        let part = Part(folder.join(format!(".part-{}", crate::token(8))));
        let mut f = tokio::fs::File::create(&part.0).await?;
        let (mut md5, mut sha1, mut sha256, mut got) = (md5::Md5::new(), sha1::Sha1::new(), sha2::Sha256::new(), 0);
        while let Some(b) = r.chunk().await? {
            got += b.len() as u64;
            if got > largest {
                break;
            }
            match sum {
                Sum::Md5(_) => md5.update(&b),
                Sum::Sha1(_) => sha1.update(&b),
                Sum::Sha256(_) => sha256.update(&b),
            }
            f.write_all(&b).await?;
            told(got);
        }
        f.sync_all().await?;
        let (is, want) = match sum {
            Sum::Md5(w) => (hex::encode(md5.finalize()), w),
            Sum::Sha1(w) => (hex::encode(sha1.finalize()), w),
            Sum::Sha256(w) => (hex::encode(sha256.finalize()), w),
        };
        if is != want {
            return Err(crate::other("wrong checksum"));
        }
        tokio::fs::rename(&part.0, to).await?;
        Ok(())
    }

    /// Asks one of the services that OpenRegia uses.
    pub async fn get_json(&self, from: &str, limit: Duration) -> Result<serde_json::Value> {
        let name = format!("OpenRegia/{} (+https://github.com/BranchScope/openregia)", crate::VERSION);
        let r = self.http.near.get(from).header("User-Agent", name).timeout(limit).send().await?.error_for_status()?;
        serde_json::from_slice(&body(r, 8 << 20).await?).map_err(crate::other)
    }
}

/// A file that is not whole goes away by itself.
pub(crate) struct Part(pub std::path::PathBuf);

impl Drop for Part {
    fn drop(&mut self) {
        let _ = std::fs::remove_file(&self.0);
    }
}

/// Reads at most so many bytes of an answer.
pub async fn body(mut r: reqwest::Response, most: usize) -> Result<Vec<u8>> {
    let mut out = vec![];
    while let Some(b) = r.chunk().await? {
        out.extend_from_slice(&b);
        if out.len() >= most {
            out.truncate(most);
            break;
        }
    }
    Ok(out)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::Error;

    #[test]
    fn where_nobody_may_go() {
        for (ip, off) in [
            ("127.0.0.1", true),
            ("::1", true),
            ("::ffff:127.0.0.1", true),
            ("169.254.169.254", true),
            ("fe80::1", true),
            ("fd00:ec2::254", true),
            ("0.0.0.0", true),
            ("255.255.255.255", true),
            ("224.0.0.1", true),
            ("192.168.1.10", false),
            ("10.0.0.2", false),
            ("8.8.8.8", false),
            ("2606:4700::1111", false),
        ] {
            assert_eq!(off_limits(ip.parse().unwrap()), off, "{ip}");
        }
        assert!(allowed(&[8000], "127.0.0.1".parse().unwrap(), 8000) && !allowed(&[8000], "127.0.0.1".parse().unwrap(), 6010));
        assert!(!allowed(&[80], "169.254.169.254".parse().unwrap(), 80));
    }

    #[test]
    fn a_message_that_would_get_lost() {
        for (code, from, to, lost) in [
            (301, "http://a.example/hook", "https://a.example/hook", true),
            (302, "http://a.example/hook", "https://www.a.example/hook/", true),
            (308, "http://a.example/hook", "https://a.example/hook", false),
            (302, "https://a.example/hook", "https://a.example/thanks", false),
            (303, "https://a.example/hook", "https://b.example/hook", false),
        ] {
            assert_eq!(moved(code, &from.parse().unwrap(), &to.parse().unwrap()), lost, "{code} {from} {to}");
        }
    }

    #[tokio::test]
    async fn a_client_that_stays_outside() {
        let door = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
        let at = door.local_addr().unwrap();
        let c = Clients::new(&Config::default()).unwrap();
        for a in [format!("http://{at}/"), format!("http://localhost:{}/", at.port()), "http://169.254.169.254/latest".into(), "nothing".into()] {
            assert!(matches!(c.far(reqwest::Method::GET, &a).await, Err(Error::Said(_))), "{a}");
        }
        // A name that leads here.
        let e = c.far.get(format!("http://localhost.:{}/", at.port())).send().await.unwrap_err();
        assert!(!Error::from(e).say("en").is_empty());
    }
}
