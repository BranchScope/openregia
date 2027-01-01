//! Reads the XML that other sites write, also when it is not quite right.

use std::borrow::Cow;

#[derive(Clone, Debug, Default, PartialEq)]
pub struct Node {
    /// With its prefix, as it is written: "dc:date".
    pub name: String,
    pub attrs: Vec<(String, String)>,
    pub text: String,
    pub kids: Vec<Node>,
}

impl Node {
    /// The first with this name, one level below.
    pub fn kid(&self, name: &str) -> Option<&Node> {
        self.kids.iter().find(|k| k.name == name)
    }

    pub fn all<'a>(&'a self, name: &'a str) -> impl Iterator<Item = &'a Node> {
        self.kids.iter().filter(move |k| k.name == name)
    }

    /// What one of them says. Empty when there is none.
    pub fn say(&self, name: &str) -> &str {
        self.kid(name).map_or("", |k| k.text.trim())
    }

    pub fn attr(&self, name: &str) -> &str {
        self.attrs.iter().find(|a| a.0 == name).map_or("", |a| &a.1)
    }
}

/// The text of a file, in whatever alphabet it says it is.
fn letters(b: &[u8]) -> Cow<'_, str> {
    let head = String::from_utf8_lossy(&b[..b.len().min(200)]).to_lowercase();
    let named = head.split("?>").next().and_then(|h| h.split("encoding=").nth(1)).map(|e| e.trim_start_matches(['"', '\'']));
    let named = named.and_then(|e| encoding_rs::Encoding::for_label(e.split(['"', '\'']).next()?.as_bytes()));
    named.unwrap_or(encoding_rs::UTF_8).decode(b).0
}

/// The first element of a document. None: this is not XML.
pub fn read(b: &[u8]) -> Option<Node> {
    let all = letters(b);
    let mut s = &*all;
    let mut open: Vec<Node> = vec![Node::default()];
    while let Some(at) = s.find('<') {
        let top = open.last_mut()?;
        top.text += &html_escape::decode_html_entities(&s[..at]);
        s = &s[at..];
        let until = |end: &str| s.find(end).map(|i| (i, i + end.len()));
        if let Some(c) = s.strip_prefix("<![CDATA[") {
            let end = c.find("]]>").unwrap_or(c.len());
            top.text += &c[..end];
            s = c.get(end + 3..).unwrap_or_default();
            continue;
        }
        if s.starts_with("<!--") || s.starts_with("<!") || s.starts_with("<?") {
            let end = if s.starts_with("<!--") { "-->" } else { ">" };
            s = &s[until(end)?.1..];
            continue;
        }
        if let Some(c) = s.strip_prefix("</") {
            let end = c.find('>')?;
            let name = c[..end].trim();
            // One that was never opened is skipped. One that closes others with it is believed.
            if let Some(i) = open.iter().rposition(|n| n.name == name).filter(|i| *i > 0) {
                while open.len() > i {
                    let n = open.pop()?;
                    open.last_mut()?.kids.push(n);
                }
            }
            s = &c[end + 1..];
            continue;
        }
        let (n, whole, rest) = tag(&s[1..])?;
        match whole {
            true => top.kids.push(n),
            false if open.len() > 200 => return None,
            false => open.push(n),
        }
        s = rest;
    }
    while open.len() > 1 {
        let n = open.pop()?;
        open.last_mut()?.kids.push(n);
    }
    open.pop()?.kids.into_iter().next()
}

/// What is between < and >: its name, its attributes, whether it closes itself, and what follows.
fn tag(s: &str) -> Option<(Node, bool, &str)> {
    let stop = |c: char| c.is_whitespace() || matches!(c, '>' | '/' | '=');
    let end = s.find(stop)?;
    let mut n = Node { name: s[..end].into(), ..Default::default() };
    if n.name.is_empty() {
        return None;
    }
    let mut s = s[end..].trim_start();
    loop {
        if let Some(r) = s.strip_prefix('>') {
            return Some((n, false, r));
        }
        if let Some(r) = s.strip_prefix('/') {
            if let Some(r) = r.strip_prefix('>') {
                return Some((n, true, r));
            }
            s = r.trim_start();
            continue;
        }
        let end = s.find(stop)?;
        let name = s[..end].to_string();
        s = s[end..].trim_start();
        let mut value = String::new();
        if let Some(r) = s.strip_prefix('=') {
            let r = r.trim_start();
            let (v, rest) = match r.chars().next()? {
                q @ ('"' | '\'') => r[1..].split_once(q)?,
                _ => r.split_at(r.find(|c: char| c.is_whitespace() || c == '>')?),
            };
            value = html_escape::decode_html_entities(v).into_owned();
            s = rest.trim_start();
        } else if end == 0 {
            return None;
        }
        n.attrs.push((name, value));
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn nothing_that_arrives_breaks_it() {
        let feed = "<?xml version=\"1.0\" encoding=\"iso-8859-1\"?><!DOCTYPE x [<!ENTITY a \"b\">]><rss><channel><!-- no --><item><title>A &amp; B &#233; &#x1F4FB;</title><description><![CDATA[<b>x</b> ]] y]]></description><a:b c='d' e=\"f\"/></item></channel></rss>";
        noise::spoil(&[feed.as_bytes()], 50_000, |b| drop(read(b)));
    }

    #[test]
    fn good_and_bad_documents() {
        let n = read(b"<?xml version='1.0'?><!DOCTYPE x><rss v=\"2&amp;3\"><channel><!-- <no> --><title>A &eacute; <![CDATA[<b>&amp;</b>]]></title><br/><item a=1 b>x</item><item>y</channel></rss>").unwrap();
        assert_eq!((&*n.name, n.attr("v")), ("rss", "2&3"));
        let c = n.kid("channel").unwrap();
        assert_eq!(c.say("title"), "A é <b>&amp;</b>");
        assert_eq!(c.all("item").map(|i| &*i.text).collect::<Vec<_>>(), ["x", "y"]);
        assert_eq!(c.kid("item").unwrap().attrs, [("a".into(), "1".into()), ("b".into(), String::new())]);
        assert_eq!(read(b"<?xml version=\"1.0\" encoding=\"iso-8859-1\"?><a>caff\xe8</a>").unwrap().text, "caffè");
        assert!(read(b"nothing").is_none() && read(b"<").is_none() && read(b"<a b='").is_none());
    }
}
