//! Letters: through the server that the administrator chose.

use crate::{App, Error, Result, other, refuse, said};
use base::Time;
use base64::Engine as _;
use base64::prelude::BASE64_STANDARD;
use std::time::Duration;
use tokio::io::{AsyncBufReadExt, AsyncWriteExt, BufReader};
use tokio::net::TcpStream;
use tokio::time::timeout;

/// Who a letter is for: the plain address, if it is one.
pub fn address(s: &str) -> Option<String> {
    let s = s.trim();
    let s = match s.rsplit_once('<') {
        Some((_, a)) => a.strip_suffix('>')?,
        None => s,
    };
    let (who, at) = s.rsplit_once('@')?;
    let good = |c: char| c.is_alphanumeric() || "!#$%&'*+-/=?^_`{|}~.".contains(c);
    let fine = !who.is_empty() && who.chars().all(good) && !who.starts_with('.') && !who.ends_with('.') && !who.contains("..");
    let place = !at.is_empty() && at.chars().all(|c| c.is_alphanumeric() || "-._".contains(c)) && !at.starts_with('.') && !at.ends_with('.');
    (fine && place).then(|| s.to_string())
}

/// A piece of a header in any alphabet.
fn word(s: &str) -> String {
    if s.chars().all(|c| (' '..='~').contains(&c)) {
        return s.into();
    }
    // A word may take 75 letters, and never half of a character.
    let mut out: Vec<String> = vec![];
    let mut now = String::new();
    for c in s.chars() {
        if now.len() + c.len_utf8() > 42 {
            out.push(std::mem::take(&mut now));
        }
        now.push(c);
    }
    out.push(now);
    out.iter().map(|w| format!("=?utf-8?b?{}?=", BASE64_STANDARD.encode(w))).collect::<Vec<_>>().join("\r\n ")
}

fn letter(from: &str, name: &str, to: &[String], subject: &str, body: &str, page: &str) -> String {
    let name = if name.chars().all(|c| (' '..='~').contains(&c)) { format!("\"{}\"", name.replace('\\', "\\\\").replace('"', "\\\"")) } else { word(name) };
    let mut s = format!(
        "From: {name} <{from}>\r\nTo: {}\r\nSubject: {}\r\nDate: {}\r\nMessage-ID: <{}@openregia>\r\nMIME-Version: 1.0\r\n",
        to.join(", "),
        word(&crate::one_line(subject)),
        Time::now().utc().strftime("%a, %d %b %Y %H:%M:%S +0000"),
        crate::token(12)
    );
    let part = |s: &mut String, kind: &str, text: &str| {
        *s += &format!("Content-Type: text/{kind}; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n");
        for l in BASE64_STANDARD.encode(text).as_bytes().chunks(76) {
            *s += std::str::from_utf8(l).unwrap();
            *s += "\r\n";
        }
    };
    if page.is_empty() {
        part(&mut s, "plain", body);
        return s;
    }
    let edge = crate::token(18);
    s += &format!("Content-Type: multipart/alternative; boundary=\"{edge}\"\r\n\r\n--{edge}\r\n");
    part(&mut s, "plain", body);
    s += &format!("--{edge}\r\n");
    part(&mut s, "html", page);
    s + &format!("--{edge}--\r\n")
}

struct Post(BufReader<Box<dyn crate::Line>>);

impl Post {
    async fn answer(&mut self) -> Result<(u16, String)> {
        let mut all = String::new();
        loop {
            let mut l = String::new();
            if self.0.read_line(&mut l).await? == 0 {
                return Err(other("the mail server closed the connection"));
            }
            let code = l.get(..3).and_then(|c| c.parse().ok()).ok_or_else(|| other(format!("an answer that is not one of a mail server: {}", l.trim())))?;
            all += l.get(4..).unwrap_or_default();
            if l.as_bytes().get(3) != Some(&b'-') {
                return Ok((code, all.trim().to_string()));
            }
        }
    }

    async fn say(&mut self, s: &str, want: u16) -> Result<String> {
        self.0.write_all(format!("{s}\r\n").as_bytes()).await?;
        self.0.flush().await?;
        self.wait(want).await
    }

    async fn wait(&mut self, want: u16) -> Result<String> {
        let (code, text) = self.answer().await?;
        if code / 100 == want / 100 { Ok(text) } else { Err(other(format!("{code} {text}"))) }
    }
}

impl App {
    pub async fn send_mail(&self, to: &[&str], subject: &str, body: &str) -> Result<()> {
        self.send_page(to, subject, body, "").await
    }

    /// Sends a letter as text and, for the programs that show it, as a page too.
    pub async fn send_page(&self, to: &[&str], subject: &str, body: &str, page: &str) -> Result<()> {
        let s = self.settings();
        if !s.mail_ready() {
            refuse!("first_set_up_the_email_server");
        }
        if vault::locked(&s.smtp_password) {
            refuse!("a_key_is_locked");
        }
        let mut all = vec![];
        for t in to.iter().map(|t| t.trim()).filter(|t| !t.is_empty()) {
            all.push(address(t).ok_or_else(|| said!("invalid_email_address_address", "address" = t))?);
        }
        if all.is_empty() {
            refuse!("no_recipient");
        }
        self.may_leave()?;
        let cannot = |e: Error| said!("the_email_server_cant_be_reached", "error" = e.pack());
        let long = Duration::from_secs(15);
        let port = u16::try_from(s.smtp_port).unwrap_or(25);
        let c = match timeout(long, TcpStream::connect((&*s.smtp_host, port))).await {
            Ok(c) => c.map_err(|e| cannot(Error::from_net(&e, &s.smtp_host)))?,
            Err(_) => return Err(cannot(Error::Network(crate::Network::Late))),
        };
        let tls = async |c: Box<dyn crate::Line>| -> Result<Box<dyn crate::Line>> {
            let name = rustls::pki_types::ServerName::try_from(s.smtp_host.clone()).map_err(other)?;
            let c = timeout(long, crate::outside::connector()?.connect(name, c)).await.map_err(|_| Error::Network(crate::Network::Late))?;
            let c = c.map_err(|e| cannot(Error::from_net(&e, &s.smtp_host)))?;
            Ok(Box::new(c) as Box<dyn crate::Line>)
        };
        let talk = async {
            let mut c: Box<dyn crate::Line> = Box::new(c);
            if s.smtp_secure && port == 465 {
                c = tls(c).await?;
            }
            let mut p = Post(BufReader::new(c));
            p.wait(220).await?;
            let mut can = p.say("EHLO localhost", 250).await?;
            if s.smtp_secure && port != 465 {
                if !can.to_uppercase().contains("STARTTLS") {
                    refuse!("the_email_server_doesnt_support_encrypted");
                }
                p.say("STARTTLS", 220).await?;
                p = Post(BufReader::new(tls(p.0.into_inner()).await?));
                can = p.say("EHLO localhost", 250).await?;
            }
            if !s.smtp_user.is_empty() {
                let no = |e: Error| said!("the_email_server_refused_the_sign", "error" = e);
                if can.to_uppercase().lines().any(|l| l.starts_with("AUTH") && l.contains("PLAIN")) || !can.to_uppercase().contains("LOGIN") {
                    let key = BASE64_STANDARD.encode(format!("\0{}\0{}", s.smtp_user, s.smtp_password));
                    p.say(&format!("AUTH PLAIN {key}"), 235).await.map_err(no)?;
                } else {
                    p.say("AUTH LOGIN", 334).await.map_err(no)?;
                    p.say(&BASE64_STANDARD.encode(&s.smtp_user), 334).await.map_err(no)?;
                    p.say(&BASE64_STANDARD.encode(&s.smtp_password), 235).await.map_err(no)?;
                }
            }
            p.say(&format!("MAIL FROM:<{}>", s.smtp_from), 250).await?;
            for t in &all {
                p.say(&format!("RCPT TO:<{t}>"), 250).await?;
            }
            p.say("DATA", 354).await?;
            let name = crate::either(&s.smtp_from_name, &s.instance_name);
            p.say(&format!("{}.", letter(&s.smtp_from, name, &all, subject, body, page)), 250).await?;
            let _ = p.say("QUIT", 221).await;
            Ok(())
        };
        timeout(Duration::from_secs(45), talk).await.map_err(|_| Error::Network(crate::Network::Late))?
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn addresses() {
        for (s, want) in [
            ("a@b.example", Some("a@b.example")),
            (" Name <a.b+c@b.example> ", Some("a.b+c@b.example")),
            ("a@localhost", Some("a@localhost")),
            ("a", None),
            ("@b.example", None),
            ("a@", None),
            ("a b@c.example", None),
            ("a@b.example\r\nBcc: x@y.example", None),
            ("a..b@c.example", None),
        ] {
            assert_eq!(address(s).as_deref(), want, "{s}");
        }
    }

    #[test]
    fn letters_in_every_alphabet() {
        let l = letter("radio@b.example", "Radio Però", &["a@b.example".into()], "Ciao\r\nBcc: x", "Perché?\n", "");
        assert!(l.contains("From: =?utf-8?b?UmFkaW8gUGVyw7I=?= <radio@b.example>\r\n"), "{l}");
        assert!(l.contains("Subject: Ciao  Bcc: x\r\n") && l.ends_with("\r\n\r\nUGVyY2jDqT8K\r\n"), "{l}");
        let l = letter("radio@b.example", "Radio", &["a@b.example".into()], "Ciao", "Testo", "<p>Testo</p>");
        let edge = l.split("boundary=\"").nth(1).and_then(|s| s.split('"').next()).unwrap();
        assert!(l.matches(&format!("\r\n--{edge}\r\nContent-Type: text/")).count() == 2 && l.ends_with(&format!("\r\n--{edge}--\r\n")), "{l}");
        let long = word(&"è".repeat(60));
        assert!(long.split("\r\n ").all(|w| w.len() <= 75), "{long}");
    }
}
