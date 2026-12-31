//! Who is really calling, when something stands in front of this server.

use crate::App;
use http::HeaderMap;
use ipnet::IpNet;
use std::collections::HashSet;
use std::net::{IpAddr, SocketAddr};
use std::sync::LazyLock;
use std::time::{Duration, Instant};

/// The nginx installed together with OpenRegia. Only that one is believed when it says who the visitor is: on ports open to everyone,
/// anyone could write a fake address.
#[derive(Default)]
pub(crate) struct Front {
    ips: HashSet<IpAddr>,
    at: Option<Instant>,
}

/// Networks Cloudflare calls the sites it protects from (https://www.cloudflare.com/ips/).
static CLOUDFLARE: LazyLock<Vec<IpNet>> = LazyLock::new(|| {
    "173.245.48.0/20 103.21.244.0/22 103.22.200.0/22 103.31.4.0/22 141.101.64.0/18 108.162.192.0/18 190.93.240.0/20
		188.114.96.0/20 197.234.240.0/22 198.41.128.0/17 162.158.0.0/15 104.16.0.0/13 104.24.0.0/14 172.64.0.0/13 131.0.72.0/22
		2400:cb00::/32 2606:4700::/32 2803:f800::/32 2405:b500::/32 2405:8100::/32 2a06:98c0::/29 2c0f:f248::/32"
        .split_whitespace()
        .map(|n| n.parse().unwrap())
        .collect()
});

fn cloudflare(ip: IpAddr) -> bool {
    CLOUDFLARE.iter().any(|n| n.contains(&ip.to_canonical()))
}

/// An address of this computer, of its network or of Cloudflare: the places a proxy can be in.
pub fn near(ip: IpAddr) -> bool {
    let link = match ip {
        IpAddr::V4(a) => a.is_link_local(),
        IpAddr::V6(a) => a.is_unicast_link_local(),
    };
    crate::outside::local(ip) || link || cloudflare(ip)
}

/// Finds the visitor in X-Forwarded-For. Every proxy adds at the end who called it, while the start is written by whoever calls: so it is
/// read from the end, leaving out the proxies. `known` is how many of the last ones surely are.
fn behind(h: &HeaderMap, known: usize) -> Option<IpAddr> {
    let all: Vec<&str> = h.get_all("x-forwarded-for").iter().filter_map(|v| v.to_str().ok()).flat_map(|v| v.split(',')).collect();
    let mut last = None;
    for v in all[..all.len().saturating_sub(known)].iter().rev() {
        let Ok(ip) = v.trim().parse::<IpAddr>() else { break };
        last = last.or(Some(ip));
        if !near(ip) {
            return Some(ip);
        }
    }
    last // everyone is on the same network
}

fn head(h: &HeaderMap, name: &str) -> Option<IpAddr> {
    h.get(name)?.to_str().ok()?.trim().parse().ok()
}

fn visitor(h: &HeaderMap, peer: IpAddr, ours: bool, theirs: bool) -> IpAddr {
    let named: &[&str] = match (ours, theirs) {
        // Another proxy, then ours, which adds the address of the other.
        (true, true) => &["cf-connecting-ip", "x-real-ip"],
        (true, false) if head(h, "x-real-ip").is_some_and(cloudflare) => &["cf-connecting-ip"],
        (true, false) => &["x-real-ip"],
        (false, true) => &["x-real-ip", "cf-connecting-ip"],
        (false, false) => &[],
    };
    let found = if theirs { behind(h, ours as usize) } else { None };
    found.or_else(|| named.iter().find_map(|n| head(h, n))).unwrap_or(peer).to_canonical()
}

impl App {
    async fn is_front(&self, peer: IpAddr) -> bool {
        if self.cfg.proxy.is_empty() {
            return false;
        }
        let mut f = self.front.lock().await;
        // The address changes when the container is created again: when someone new shows up it is checked again.
        let age = f.at.map(|t| t.elapsed());
        if age.is_none_or(|a| a > Duration::from_secs(30) || a > Duration::from_secs(1) && !f.ips.contains(&peer.to_canonical())) {
            let found = tokio::time::timeout(Duration::from_secs(2), tokio::net::lookup_host((&*self.cfg.proxy, 0))).await;
            if let Ok(Ok(l)) = found {
                f.ips = l.map(|a| a.ip().to_canonical()).collect();
            }
            f.at = Some(Instant::now());
        }
        f.ips.contains(&peer.to_canonical())
    }

    /// Works out the visitor's address, and whether they arrived over HTTPS. Headers count only if written by the nginx installed together,
    /// or if the administrator declared another proxy in front. Cloudflare is recognized by itself: whoever calls from its networks tells the
    /// truth about who is behind.
    pub async fn who_calls(&self, peer: SocketAddr, h: &HeaderMap, tls: bool) -> (String, bool) {
        let (ours, theirs) = (self.is_front(peer.ip()).await, self.settings().trust_proxy);
        let secure = tls || (ours || theirs) && h.get("x-forwarded-proto").is_some_and(|v| v == "https");
        (visitor(h, peer.ip(), ours, theirs).to_string(), secure)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn who_is_behind() {
        let peer: IpAddr = "172.18.0.5".parse().unwrap();
        let with = |l: &[(&'static str, &str)]| {
            let mut h = HeaderMap::new();
            for (k, v) in l {
                h.append(*k, v.parse().unwrap());
            }
            h
        };
        let near = with(&[("x-real-ip", "203.0.113.9"), ("cf-connecting-ip", "198.51.100.1"), ("x-forwarded-for", "9.9.9.9, 203.0.113.9")]);
        let cloud = with(&[("x-real-ip", "162.158.1.1"), ("cf-connecting-ip", "198.51.100.1")]);
        let two = with(&[("x-forwarded-for", "6.6.6.6, 203.0.113.7, 10.0.0.3"), ("x-real-ip", "10.0.0.3")]);
        for (h, ours, theirs, want) in [
            (&near, false, false, "172.18.0.5"), // anyone can write a header
            (&near, true, false, "203.0.113.9"),
            (&cloud, true, false, "198.51.100.1"),
            (&two, true, true, "203.0.113.7"),
            (&two, false, true, "203.0.113.7"),
            (&with(&[]), true, true, "172.18.0.5"),
            (&with(&[("x-forwarded-for", "x, 192.168.1.4")]), false, true, "192.168.1.4"),
            (&with(&[("x-real-ip", "::ffff:203.0.113.9")]), true, false, "203.0.113.9"),
        ] {
            assert_eq!(visitor(h, peer, ours, theirs).to_string(), want, "{h:?} {ours} {theirs}");
        }
    }
}
