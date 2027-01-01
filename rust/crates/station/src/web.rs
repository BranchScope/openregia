//! A small HTTP client for sound that never ends. Radio servers answer in ways of their own, and a line that goes silent has to be noticed:
//! this is why it is not one of the usual libraries.

use rustls::pki_types::ServerName;
use rustls::{ClientConfig, ClientConnection, RootCertStore, StreamOwned};
use std::io::{BufRead, BufReader, Error, ErrorKind, Read, Result, Write};
use std::net::{TcpStream, ToSocketAddrs};
use std::sync::{Arc, LazyLock};
use std::time::Duration;
use url::Url;

pub struct Answer {
    pub headers: Vec<(String, String)>,
    pub body: Box<dyn Read + Send + Sync>,
}

impl Answer {
    pub fn header(&self, name: &str) -> &str {
        self.headers.iter().find(|h| h.0.eq_ignore_ascii_case(name)).map_or("", |h| &h.1)
    }
}

pub fn bad(why: impl Into<String>) -> Error {
    Error::other(why.into())
}

pub fn connect(host: &str, port: u16, silence: Duration) -> Result<TcpStream> {
    let mut last = bad("the address does not exist");
    for a in (host, port).to_socket_addrs()? {
        match TcpStream::connect_timeout(&a, Duration::from_secs(8)) {
            Ok(s) => {
                s.set_read_timeout(Some(silence))?;
                s.set_write_timeout(Some(silence))?;
                s.set_nodelay(true)?;
                return Ok(s);
            }
            Err(e) => last = e,
        }
    }
    Err(last)
}

fn secure(s: TcpStream, host: &str) -> Result<StreamOwned<ClientConnection, TcpStream>> {
    static CONFIG: LazyLock<Arc<ClientConfig>> = LazyLock::new(|| {
        Arc::new(
            ClientConfig::builder_with_provider(Arc::new(rustls::crypto::aws_lc_rs::default_provider()))
                .with_safe_default_protocol_versions()
                .expect("the usual versions of TLS")
                .with_root_certificates(RootCertStore { roots: webpki_roots::TLS_SERVER_ROOTS.to_vec() })
                .with_no_client_auth(),
        )
    });
    let name = ServerName::try_from(host.to_string()).map_err(|e| bad(e.to_string()))?;
    Ok(StreamOwned::new(ClientConnection::new(CONFIG.clone(), name).map_err(|e| bad(e.to_string()))?, s))
}

pub fn basic(user: &str, password: &str) -> String {
    use base64::Engine;
    base64::engine::general_purpose::STANDARD.encode(format!("{user}:{password}"))
}

/// Asks for an address, and goes where it says to go. `silence` is how long the line may stay without a byte.
pub fn get(address: &str, agent: &str, titles: bool, silence: Duration) -> Result<Answer> {
    let mut url = Url::parse(address).map_err(|e| bad(e.to_string()))?;
    for _ in 0..6 {
        let host = url.host_str().ok_or_else(|| bad("no host"))?.trim_matches(['[', ']']).to_string();
        let port = url.port_or_known_default().unwrap_or(80);
        let tcp = connect(&host, port, silence)?;
        let mut line: Box<dyn Talk> = match url.scheme() {
            "https" => Box::new(secure(tcp, &host)?),
            "http" => Box::new(tcp),
            other => return Err(bad(format!("{other} is not known"))),
        };
        let path = &url[url::Position::BeforePath..url::Position::AfterQuery];
        let named = &url[url::Position::BeforeHost..url::Position::AfterPort];
        let mut ask = format!("GET {path} HTTP/1.1\r\nHost: {named}\r\nUser-Agent: {agent}\r\nAccept: */*\r\nConnection: close\r\n");
        if titles {
            ask += "Icy-MetaData: 1\r\n";
        }
        if !url.username().is_empty() {
            ask += &format!("Authorization: Basic {}\r\n", basic(url.username(), url.password().unwrap_or_default()));
        }
        line.write_all((ask + "\r\n").as_bytes())?;
        line.flush()?;
        let mut line = BufReader::with_capacity(16 << 10, line);
        let (status, headers) = head(&mut line)?;
        let mut a = Answer { headers, body: Box::new(std::io::empty()) };
        match status {
            200 | 206 => {
                a.body =
                    if a.header("Transfer-Encoding").eq_ignore_ascii_case("chunked") { Box::new(Chunked { from: line, left: 0, begun: false }) } else { Box::new(line) };
                return Ok(a);
            }
            301 | 302 | 303 | 307 | 308 => url = url.join(a.header("Location")).map_err(|e| bad(e.to_string()))?,
            n => return Err(bad(format!("it answered {n}"))),
        }
    }
    Err(bad("it sends from an address to another without end"))
}

trait Talk: Read + Write + Send + Sync {}
impl<T: Read + Write + Send + Sync> Talk for T {}

/// The first lines of an answer: its number and the headers. "ICY 200 OK" is an answer too.
pub fn head(from: &mut impl BufRead) -> Result<(u16, Vec<(String, String)>)> {
    let mut from = from.take(64 << 10);
    let mut line = String::new();
    let mut read = |line: &mut String| -> Result<()> {
        let mut b = vec![];
        from.read_until(b'\n', &mut b)?;
        if !b.ends_with(b"\n") {
            return Err(ErrorKind::UnexpectedEof.into());
        }
        *line = String::from_utf8_lossy(&b).trim_end().to_string(); // old servers write names in their own alphabet
        Ok(())
    };
    read(&mut line)?;
    let status = line.split_whitespace().nth(1).and_then(|s| s.parse().ok()).ok_or_else(|| bad(format!("not an answer: {:.60}", line)))?;
    let mut headers = vec![];
    loop {
        read(&mut line)?;
        if line.is_empty() {
            return Ok((status, headers));
        }
        if let Some((k, v)) = line.split_once(':') {
            headers.push((k.trim().to_string(), v.trim().to_string()));
        }
    }
}

struct Chunked<R> {
    from: R,
    left: usize,
    begun: bool,
}

impl<R: BufRead> Read for Chunked<R> {
    fn read(&mut self, b: &mut [u8]) -> Result<usize> {
        if self.left == 0 {
            let mut line = vec![];
            if self.begun {
                (&mut self.from).take(2).read_until(b'\n', &mut line)?;
                line.clear();
            }
            self.begun = true;
            (&mut self.from).take(1024).read_until(b'\n', &mut line)?;
            let text = String::from_utf8_lossy(&line);
            let size = text.split(';').next().unwrap_or_default().trim();
            self.left = usize::from_str_radix(size, 16).map_err(|_| bad("pieces of an unknown size"))?;
            if self.left == 0 {
                return Ok(0);
            }
        }
        let n = b.len().min(self.left);
        let n = self.from.read(&mut b[..n])?;
        self.left -= n;
        Ok(n)
    }
}

/// Takes the titles out of the sound, and hands them over.
pub struct Titled<R, F> {
    from: R,
    every: usize,
    left: usize,
    each: F,
}

impl<R: Read, F: FnMut(String)> Titled<R, F> {
    pub fn new(from: R, every: usize, each: F) -> Self {
        Titled { from, every, left: every, each }
    }
}

impl<R: Read, F: FnMut(String)> Read for Titled<R, F> {
    fn read(&mut self, b: &mut [u8]) -> Result<usize> {
        if self.every == 0 {
            return self.from.read(b);
        }
        if self.left == 0 {
            let mut n = [0u8];
            self.from.read_exact(&mut n)?;
            let mut text = vec![0u8; n[0] as usize * 16];
            self.from.read_exact(&mut text)?;
            if let Some(t) = title(&text) {
                (self.each)(t);
            }
            self.left = self.every;
        }
        let n = b.len().min(self.left);
        let n = self.from.read(&mut b[..n])?;
        self.left -= n;
        Ok(n)
    }
}

fn title(block: &[u8]) -> Option<String> {
    let text = match std::str::from_utf8(block) {
        Ok(s) => s.to_string(),
        Err(_) => block.iter().map(|b| *b as char).collect(), // Latin-1
    };
    let t = text.split_once("StreamTitle='")?.1;
    let t = t.split_once("';").map_or(t, |t| t.0);
    Some(t.chars().map(|c| if c.is_control() { ' ' } else { c }).collect::<String>().trim().to_string())
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::net::TcpListener;

    #[test]
    fn nothing_that_arrives_breaks_it() {
        noise::spoil(&["StreamTitle='Perché no - L'aria';StreamUrl='http://x';\0\0".as_bytes()], 50_000, |b| drop(title(b)));
    }

    fn server(answer: &'static [u8]) -> String {
        let l = TcpListener::bind("127.0.0.1:0").unwrap();
        let at = l.local_addr().unwrap();
        std::thread::spawn(move || {
            for c in l.incoming() {
                let mut c = c.unwrap();
                let _ = c.read(&mut [0; 4096]);
                let _ = c.write_all(answer);
            }
        });
        format!("http://{at}/live")
    }

    #[test]
    fn old_servers_and_pieces() {
        let silence = Duration::from_secs(2);
        let a = get(
            &server(b"ICY 200 OK\r\nicy-metaint:4\r\nContent-Type: audio/mpeg\r\n\r\nabcd\x02StreamTitle='Caf\xe9 - B';\0\0\0\0\0\0\0\0\0efgh\0"),
            "x",
            true,
            silence,
        )
        .unwrap();
        assert_eq!((a.header("Content-Type"), a.header("icy-metaint")), ("audio/mpeg", "4"));
        let mut heard = vec![];
        let mut sound = vec![];
        let _ = Titled::new(a.body, 4, |t| heard.push(t)).read_to_end(&mut sound);
        assert_eq!((&sound[..], &heard[..]), (&b"abcdefgh"[..], &["Café - B".to_string()][..]));
        let mut a = get(&server(b"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n3\r\nabc\r\n5;x\r\ndefgh\r\n0\r\n\r\n"), "x", false, silence).unwrap();
        let mut s = String::new();
        a.body.read_to_string(&mut s).unwrap();
        assert_eq!(s, "abcdefgh");
        assert!(get(&server(b"HTTP/1.1 404 No\r\n\r\n"), "x", false, silence).is_err());
        assert!(get("ftp://somewhere/x", "x", false, silence).is_err());
    }
}
