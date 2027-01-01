//! The letters of the telephone (SIP): what they look like, how a password is proved, where a provider answers.

use md5::{Digest, Md5};
use sha2::Sha256;
use std::fmt::Write as _;
use std::net::{IpAddr, SocketAddr};
use std::time::Duration;
use tokio::net::UdpSocket;
use tokio::time::timeout;

#[derive(Clone, Debug, Default, PartialEq)]
pub struct Msg {
    pub first: String,
    pub head: Vec<(String, String)>,
    pub body: Vec<u8>,
}

/// The short names of the headers.
const SHORT: [(&str, &str); 10] = [
    ("v", "Via"),
    ("f", "From"),
    ("t", "To"),
    ("i", "Call-ID"),
    ("m", "Contact"),
    ("l", "Content-Length"),
    ("c", "Content-Type"),
    ("k", "Supported"),
    ("s", "Subject"),
    ("e", "Content-Encoding"),
];

impl Msg {
    pub fn read(b: &[u8]) -> Option<Msg> {
        let end = find(b, b"\r\n\r\n")?;
        let text = String::from_utf8_lossy(&b[..end]);
        let mut lines = text.split("\r\n");
        let first = lines.next()?.to_string();
        if !first.contains("SIP/2.0") {
            return None;
        }
        let mut head: Vec<(String, String)> = vec![];
        for l in lines {
            if l.starts_with([' ', '\t']) {
                // The one before goes on.
                let last = head.last_mut()?;
                last.1 += " ";
                last.1 += l.trim();
                continue;
            }
            let (k, v) = l.split_once(':')?;
            let k = k.trim();
            let k = SHORT.iter().find(|(s, _)| s.eq_ignore_ascii_case(k)).map_or(k, |(_, n)| n);
            head.push((k.into(), v.trim().into()));
        }
        let mut m = Msg { first, head, body: b[end + 4..].to_vec() };
        if let Some(n) = m.get("Content-Length").and_then(|n| n.parse().ok()) {
            m.body.truncate(n);
        }
        Some(m)
    }

    /// How long the letter at the beginning of a stream is. None: it has not arrived whole.
    pub fn length(b: &[u8]) -> Option<usize> {
        let end = find(b, b"\r\n\r\n")?;
        let text = String::from_utf8_lossy(&b[..end]);
        let n = text.split("\r\n").filter_map(|l| l.split_once(':')).find(|(k, _)| {
            let k = k.trim();
            k.eq_ignore_ascii_case("content-length") || k.eq_ignore_ascii_case("l")
        });
        let n = n.and_then(|(_, v)| v.trim().parse::<usize>().ok()).unwrap_or(0);
        Some(end + 4 + n).filter(|n| b.len() >= *n)
    }

    pub fn write(&self) -> Vec<u8> {
        let mut s = format!("{}\r\n", self.first);
        for (k, v) in self.head.iter().filter(|(k, _)| !k.eq_ignore_ascii_case("Content-Length")) {
            let _ = write!(s, "{k}: {v}\r\n");
        }
        let _ = write!(s, "Content-Length: {}\r\n\r\n", self.body.len());
        let mut b = s.into_bytes();
        b.extend(&self.body);
        b
    }

    pub fn get(&self, k: &str) -> Option<&str> {
        self.head.iter().find(|(n, _)| n.eq_ignore_ascii_case(k)).map(|(_, v)| v.as_str())
    }

    pub fn all<'a>(&'a self, k: &'a str) -> impl Iterator<Item = &'a str> {
        self.head.iter().filter(move |(n, _)| n.eq_ignore_ascii_case(k)).flat_map(|(_, v)| split(v))
    }

    pub fn put(&mut self, k: &str, v: impl Into<String>) {
        self.head.push((k.into(), v.into()));
    }

    /// Of an answer. 0: it is a request.
    pub fn code(&self) -> u16 {
        self.first.strip_prefix("SIP/2.0 ").and_then(|f| f.split(' ').next()?.parse().ok()).unwrap_or(0)
    }

    pub fn reason(&self) -> &str {
        self.first.splitn(3, ' ').nth(2).unwrap_or_default()
    }

    /// Empty: it is an answer.
    pub fn method(&self) -> &str {
        if self.code() > 0 { "" } else { self.first.split(' ').next().unwrap_or_default() }
    }

    /// Who a request is for.
    pub fn to_whom(&self) -> &str {
        self.first.split(' ').nth(1).unwrap_or_default()
    }

    pub fn call(&self) -> &str {
        self.get("Call-ID").unwrap_or_default()
    }

    /// The mark of the exchange it belongs to.
    pub fn branch(&self) -> String {
        self.all("Via").next().and_then(|v| param(v, "branch")).unwrap_or_default().into()
    }

    /// The method that an answer is about.
    pub fn about(&self) -> &str {
        self.get("CSeq").and_then(|c| c.split_whitespace().nth(1)).unwrap_or_default()
    }

    /// An answer to this request, that goes back the way it came. Nobody knows us by name: the mark is what tells one call from another.
    pub fn answer(&self, code: u16, why: &str, from: SocketAddr, tag: &str) -> Msg {
        let mut r = Msg { first: format!("SIP/2.0 {code} {why}"), ..Default::default() };
        for (i, v) in self.all("Via").enumerate() {
            let mut v = v.to_string();
            if i == 0 {
                if param(&v, "rport").is_some() {
                    v = without(&v, "rport");
                    let _ = write!(v, ";rport={}", from.port());
                }
                let _ = write!(v, ";received={}", from.ip().to_canonical());
            }
            r.put("Via", v);
        }
        for v in self.all("Record-Route") {
            r.put("Record-Route", v);
        }
        for k in ["From", "To", "Call-ID", "CSeq"] {
            let mut v = self.get(k).unwrap_or_default().to_string();
            if k == "To" && param(&v, "tag").is_none() && code > 100 {
                let _ = write!(v, ";tag={tag}");
            }
            r.put(k, v);
        }
        r.put("Server", "OpenRegia");
        r
    }
}

pub fn find(b: &[u8], what: &[u8]) -> Option<usize> {
    b.windows(what.len()).position(|w| w == what)
}

/// The values of a header written one after the other, with commas.
fn split(v: &str) -> Vec<&str> {
    let (mut out, mut from, mut quoted, mut inside) = (vec![], 0, false, false);
    for (i, c) in v.char_indices() {
        match c {
            '"' => quoted = !quoted,
            '<' if !quoted => inside = true,
            '>' if !quoted => inside = false,
            ',' if !quoted && !inside => {
                out.push(v[from..i].trim());
                from = i + 1;
            }
            _ => {}
        }
    }
    out.push(v[from..].trim());
    out
}

/// What follows the address.
fn after(v: &str) -> &str {
    v.rfind('>').map_or(v, |i| &v[i + 1..])
}

/// A parameter of a header, not of the address in it. Empty: it is there without a value.
pub fn param<'a>(v: &'a str, name: &str) -> Option<&'a str> {
    after(v).split(';').skip(1).find_map(|p| {
        let (k, x) = p.split_once('=').unwrap_or((p, ""));
        k.trim().eq_ignore_ascii_case(name).then(|| x.trim().trim_matches('"'))
    })
}

fn without(v: &str, name: &str) -> String {
    v.split(';').filter(|p| !p.split('=').next().unwrap_or_default().trim().eq_ignore_ascii_case(name)).collect::<Vec<_>>().join(";")
}

/// The address in a header, without the angle brackets.
pub fn uri(v: &str) -> &str {
    match v.split_once('<') {
        Some((_, u)) => u.split('>').next().unwrap_or_default(),
        None => v.split(';').next().unwrap_or_default().trim(),
    }
}

/// The name in front of an address, if there is one.
pub fn display(v: &str) -> &str {
    v.split_once('<').map_or("", |(n, _)| n.trim().trim_matches('"').trim())
}

/// The part before the @ of an address.
pub fn user(uri: &str) -> &str {
    let u = uri.split_once(':').map_or(uri, |(_, r)| r);
    u.split_once('@').map_or("", |(u, _)| u.split([';', ':']).next().unwrap_or_default())
}

/// A question about the password, as a provider asks it.
#[derive(Clone, Debug, Default)]
pub struct Challenge {
    realm: String,
    nonce: String,
    opaque: String,
    sha: bool,
    qop: bool,
    /// The header where the answer goes.
    pub header: &'static str,
}

impl Challenge {
    /// The best of those in an answer that we know how to answer.
    pub fn of(m: &Msg) -> Option<Challenge> {
        let (from, header) = if m.code() == 407 { ("Proxy-Authenticate", "Proxy-Authorization") } else { ("WWW-Authenticate", "Authorization") };
        let mut out: Option<Challenge> = None;
        for (_, v) in m.head.iter().filter(|(k, _)| k.eq_ignore_ascii_case(from)) {
            let Some(rest) = v.get(..7).filter(|s| s.eq_ignore_ascii_case("digest ")).map(|_| &v[7..]) else { continue };
            let mut c = Challenge { header, ..Default::default() };
            let mut known = true;
            for p in split(rest) {
                let Some((k, x)) = p.split_once('=') else { continue };
                let x = x.trim().trim_matches('"');
                match k.trim().to_ascii_lowercase().as_str() {
                    "realm" => c.realm = x.into(),
                    "nonce" => c.nonce = x.into(),
                    "opaque" => c.opaque = x.into(),
                    "qop" => c.qop = x.split(',').any(|q| q.trim().eq_ignore_ascii_case("auth")),
                    "algorithm" => {
                        c.sha = x.eq_ignore_ascii_case("SHA-256");
                        known = c.sha || x.eq_ignore_ascii_case("MD5");
                    }
                    _ => {}
                }
            }
            if known && out.as_ref().is_none_or(|o| c.sha && !o.sha) {
                out = Some(c);
            }
        }
        out
    }

    fn hash(&self, s: &str) -> String {
        if self.sha { hex::encode(Sha256::digest(s)) } else { hex::encode(Md5::digest(s)) }
    }

    /// Proves that we know the password, without saying it.
    pub fn answer(&self, method: &str, uri: &str, name: &str, password: &str, once: &str) -> String {
        let (one, two) = (self.hash(&format!("{name}:{}:{password}", self.realm)), self.hash(&format!("{method}:{uri}")));
        let quoted = |s: &str| s.replace(['"', '\\'], "");
        let mut out = format!("Digest username=\"{}\", realm=\"{}\", nonce=\"{}\", uri=\"{uri}\"", quoted(name), self.realm, self.nonce);
        let proof = if self.qop {
            let _ = write!(out, ", qop=auth, nc=00000001, cnonce=\"{once}\"");
            self.hash(&format!("{one}:{}:00000001:{once}:auth:{two}", self.nonce))
        } else {
            self.hash(&format!("{one}:{}:{two}", self.nonce))
        };
        let _ = write!(out, ", response=\"{proof}\", algorithm={}", if self.sha { "SHA-256" } else { "MD5" });
        if !self.opaque.is_empty() {
            let _ = write!(out, ", opaque=\"{}\"", self.opaque);
        }
        out
    }
}

/// Asks the name server of this computer where a service of a domain is (SRV). The first one to call, with its port.
pub async fn service(name: &str) -> Option<(String, u16)> {
    let conf = tokio::fs::read_to_string("/etc/resolv.conf").await.ok()?;
    let servers = conf.lines().filter_map(|l| l.trim().strip_prefix("nameserver")?.trim().parse::<IpAddr>().ok());
    let id = rand::random::<u16>();
    let ask = question(id, name)?;
    for s in servers.take(3) {
        let asked = async {
            let u = UdpSocket::bind(if s.is_ipv4() { "0.0.0.0:0" } else { "[::]:0" }).await.ok()?;
            u.connect((s, 53)).await.ok()?;
            u.send(&ask).await.ok()?;
            let mut b = [0; 4096];
            loop {
                let n = u.recv(&mut b).await.ok()?;
                if n > 12 && b[..2] == id.to_be_bytes() {
                    return Some(b[..n].to_vec());
                }
            }
        };
        if let Ok(Some(b)) = timeout(Duration::from_secs(2), asked).await {
            return services(&b).into_iter().min_by_key(|s| (s.0, u16::MAX - s.1)).map(|s| (s.3, s.2)).filter(|s| !s.0.is_empty());
        }
    }
    None
}

fn question(id: u16, name: &str) -> Option<Vec<u8>> {
    let mut b = id.to_be_bytes().to_vec();
    b.extend([1, 0, 0, 1, 0, 0, 0, 0, 0, 0]);
    for l in name.trim_end_matches('.').split('.') {
        if l.is_empty() || l.len() > 63 {
            return None;
        }
        b.push(l.len() as u8);
        b.extend(l.as_bytes());
    }
    b.extend([0, 0, 33, 0, 1]);
    Some(b)
}

/// Reads the services in an answer: priority, weight, port, name.
fn services(b: &[u8]) -> Vec<(u16, u16, u16, String)> {
    fn name(b: &[u8], mut at: usize) -> Option<(String, usize)> {
        let (mut out, mut end) = (String::new(), 0);
        for _ in 0..64 {
            let n = *b.get(at)? as usize;
            if n == 0 {
                return Some((out, if end > 0 { end } else { at + 1 }));
            }
            if n >= 0xc0 {
                end = if end > 0 { end } else { at + 2 };
                at = (n & 0x3f) << 8 | *b.get(at + 1)? as usize;
                continue;
            }
            if !out.is_empty() {
                out.push('.');
            }
            out += &String::from_utf8_lossy(b.get(at + 1..at + 1 + n)?);
            at += 1 + n;
        }
        None
    }
    let read = || -> Option<Vec<_>> {
        let n = |i: usize| Some(u16::from_be_bytes(b.get(i..i + 2)?.try_into().ok()?));
        let mut at = 12;
        for _ in 0..n(4)? {
            at = name(b, at)?.1 + 4;
        }
        let mut out = vec![];
        for _ in 0..n(6)? {
            at = name(b, at)?.1;
            let (kind, len) = (n(at)?, n(at + 8)? as usize);
            at += 10;
            if kind == 33 {
                out.push((n(at)?, n(at + 2)?, n(at + 4)?, name(b, at + 6)?.0));
            }
            at += len;
        }
        Some(out)
    };
    read().unwrap_or_default()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn nothing_that_arrives_breaks_it() {
        let invite = b"INVITE sip:abc@1.2.3.4:5060 SIP/2.0\r\nv: SIP/2.0/UDP 10.0.0.1:5060;branch=z9hG4bK1;rport\r\nf: \"Marta\" <sip:+39010@phones;user=phone>;tag=abc\r\nTo: <sip:radio@phones>\r\ni: 77\r\nCSeq: 3 INVITE\r\nl: 3\r\n\r\nabcd";
        let refused =
            b"SIP/2.0 401 Unauthorized\r\nWWW-Authenticate: Digest realm=\"a\", qop=\"auth\", nonce=\"b\", opaque=\"c\"\r\nCSeq: 1 REGISTER\r\nContent-Length: 0\r\n\r\n";
        noise::spoil(&[invite, refused], 50_000, |b| {
            Msg::length(b);
            if let Some(m) = Msg::read(b) {
                let _ = (m.code(), m.method().len(), m.branch(), m.call().len(), m.write());
                Challenge::of(&m).map(|c| c.answer("REGISTER", "sip:x", "a", "b", "c"));
            }
        });
        noise::spoil(
            &[b"\0\x01\x81\x80\0\x01\0\x01\0\0\0\0\x04_sip\x04_udp\x01x\0\0\x21\0\x01\xc0\x0c\0\x21\0\x01\0\0\0\x3c\0\x0a\0\x01\0\x02\x13\xc4\x01y\xc0\x16"],
            50_000,
            |b| drop(services(b)),
        );
    }

    #[test]
    fn letters() {
        let raw = b"INVITE sip:abc@1.2.3.4:5060 SIP/2.0\r\nv: SIP/2.0/UDP 10.0.0.1:5060;branch=z9hG4bK1;rport, SIP/2.0/UDP x;branch=2\r\nf: \"Marta, of the shop\" <sip:+39010@phones;user=phone>;tag=abc\r\nTo: <sip:radio@phones>\r\ni: 77\r\nCSeq: 3 INVITE\r\nX-Long: one\r\n two\r\nl: 3\r\n\r\nabcd";
        let m = Msg::read(raw).unwrap();
        assert_eq!((m.method(), m.to_whom(), m.call(), m.code()), ("INVITE", "sip:abc@1.2.3.4:5060", "77", 0));
        assert_eq!((m.branch().as_str(), m.about(), m.get("x-long"), &*m.body), ("z9hG4bK1", "INVITE", Some("one two"), &b"abc"[..]));
        let f = m.get("From").unwrap();
        assert_eq!((user(uri(f)), display(f), param(f, "tag"), param(f, "user")), ("+39010", "Marta, of the shop", Some("abc"), None));
        assert_eq!((Msg::length(raw), Msg::length(&raw[..raw.len() - 2])), (Some(raw.len() - 1), None));

        let a = m.answer(200, "OK", "9.9.9.9:700".parse().unwrap(), "mine");
        assert_eq!(a.all("Via").collect::<Vec<_>>(), ["SIP/2.0/UDP 10.0.0.1:5060;branch=z9hG4bK1;rport=700;received=9.9.9.9", "SIP/2.0/UDP x;branch=2"]);
        assert_eq!((a.code(), a.reason(), a.get("To")), (200, "OK", Some("<sip:radio@phones>;tag=mine")));
        assert_eq!(Msg::read(&a.write()).unwrap().get("CSeq"), Some("3 INVITE"));
        for bad in ["", "\r\n\r\n", "GET / HTTP/1.1\r\n\r\n", "OPTIONS sip:x SIP/2.0\r\nbad\r\n\r\n"] {
            assert_eq!(Msg::read(bad.as_bytes()), None, "{bad:?}");
        }
    }

    /// The example of RFC 2617, and that of RFC 7616 for SHA-256.
    #[test]
    fn the_password_is_proved() {
        let ask = |s: &str| {
            let mut m = Msg { first: "SIP/2.0 401 Unauthorized".into(), ..Default::default() };
            s.lines().for_each(|l| m.put("WWW-Authenticate", l));
            Challenge::of(&m)
        };
        let c =
            ask("Digest realm=\"testrealm@host.com\", qop=\"auth,auth-int\", nonce=\"dcd98b7102dd2f0e8b11d0f600bfb0c093\", opaque=\"5ccc069c403ebaf9f0171e9517f40e41\"")
                .unwrap();
        let a = c.answer("GET", "/dir/index.html", "Mufasa", "Circle Of Life", "0a4f113b");
        assert!(a.contains("response=\"6629fae49393a05397450978507c4ef1\"") && a.contains("opaque=\"5ccc069c403ebaf9f0171e9517f40e41\""), "{a}");
        let both = "Digest realm=\"r\", nonce=\"n\", algorithm=MD5\nDigest realm=\"r\", nonce=\"n\", algorithm=SHA-256, qop=\"auth\"\nDigest realm=\"r\", nonce=\"n\", algorithm=SHA-512-256";
        assert!(ask(both).unwrap().sha, "the strongest one it knows");
        assert!(ask("Basic realm=\"x\"").is_none());
    }

    #[test]
    fn where_a_service_is() {
        let mut b = question(5, "_sip._udp.phones.example").unwrap();
        b[7] = 2;
        for (priority, port, name) in [(20u16, 5070u16, &b"\x03two"[..]), (10, 5080, &b"\x03one"[..])] {
            b.extend([0xc0, 12, 0, 33, 0, 1, 0, 0, 0, 60, 0, 12]);
            [priority, 5, port].iter().for_each(|n| b.extend(n.to_be_bytes()));
            b.extend(name);
            b.extend([0xc0, 22]); // the rest is in the question
        }
        assert_eq!(services(&b), [(20, 5, 5070, "two.phones.example".into()), (10, 5, 5080, "one.phones.example".into())]);
        assert!(services(&b[..40]).is_empty() && services(&[0xc0; 40]).is_empty());
    }
}
