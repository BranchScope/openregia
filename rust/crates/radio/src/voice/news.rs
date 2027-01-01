//! The news: the headlines of the sites the station chose, read by a synthetic voice.

use super::*;
use crate::plan::Hours;
use crate::xml::{self, Node};
use crate::{Noted, one_line, token};
use data::{Announcement, Time};
use futures_util::future::{join_all, try_join_all};
use regex::Regex;
use std::collections::{HashMap, HashSet};

pub const MAX_FEEDS: usize = 6;
pub const MAX_HEADLINES: i64 = 10;
/// Seconds between two headlines.
const PAUSE: f64 = 0.55;

/// An entry of a site.
#[derive(Clone, Debug, Default, PartialEq)]
struct Headline {
    title: String,
    more: String,
    at: Option<Time>,
}

struct Site {
    list: Result<Vec<Headline>>,
    at: Time,
}

#[derive(Default)]
pub(super) struct Sites(Mutex<HashMap<String, Site>>);

static TAGS: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"(?s)<!--.*?-->|<(script|style)\b.*?</(script|style)>|<[^>]*>").unwrap());
static LINKS: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"https?://\S+").unwrap());

/// Takes out of a text what a voice cannot say.
fn readable(s: &str, n: usize) -> String {
    let s = html_escape::decode_html_entities(s).into_owned();
    let s = TAGS.replace_all(&s, " ").into_owned();
    let s = one_line(&html_escape::decode_html_entities(&s));
    let mut s = LINKS.replace_all(&s, "").split_whitespace().collect::<Vec<_>>().join(" ");
    if let Some((cut, _)) = s.char_indices().nth(n) {
        // Up to the last whole sentence, or the last whole word.
        s.truncate(cut);
        if let Some((i, c)) = s.char_indices().rfind(|(_, c)| matches!(c, '.' | '!' | '?' | '。' | '！' | '？')).filter(|(i, _)| *i > n / 3) {
            return s[..i + c.len_utf8()].trim().into();
        }
        if let Some(i) = s.rfind(' ').filter(|i| *i > 0) {
            s.truncate(i);
        }
    }
    if !s.is_empty() && !s.ends_with(['.', '!', '?', '…', '。']) {
        s = format!("{}.", s.trim_end_matches([',', ';', ':', '-', '–', ' ']));
    }
    s
}

fn when(s: &str) -> Option<Time> {
    let s = s.trim();
    let mail = || jiff::fmt::rfc2822::parse(s).ok().and_then(|z| Time::parse(&z.timestamp().to_string()));
    let other = || jiff::civil::DateTime::strptime("%Y-%m-%dT%H:%M:%S%z", s).ok().and_then(|d| Time::parse(&format!("{d}Z")));
    Time::parse(s).or_else(mail).or_else(other)
}

/// Understands RSS, RDF and Atom.
fn read_feed(b: &[u8]) -> Vec<Headline> {
    let Some(top) = xml::read(b) else { return vec![] };
    let rss = top.kid("channel").into_iter().flat_map(|c| c.all("item"));
    let entry = |x: &Node| {
        let first = |names: &[&str]| names.iter().map(|n| x.say(n)).find(|s| !s.is_empty()).unwrap_or_default().to_string();
        Headline {
            title: readable(x.say("title"), 220),
            more: readable(&first(&["description", "summary"]), 320),
            at: when(&first(&["pubDate", "published", "updated", "dc:date"])),
        }
    };
    rss.chain(top.all("item")).chain(top.all("entry")).map(entry).filter(|h| !h.title.is_empty()).take(100).collect()
}

impl App {
    /// Reads a site, at most every ten minutes. When it does not answer, what it said before is still good.
    async fn site(&self, address: &str) -> Result<Vec<Headline>> {
        let old = self.speech.news.0.lock().unwrap().get(address).map(|s| (s.at.ago(), s.list.clone()));
        if let Some((age, l)) = &old
            && *age < 600.0
        {
            return l.clone();
        }
        let get = async {
            let kinds = "application/rss+xml, application/atom+xml, application/xml;q=0.9, text/xml;q=0.8";
            let r = self.far(reqwest::Method::GET, address).await?.header("Accept", kinds).timeout(Duration::from_secs(8)).send().await?;
            let l = read_feed(&crate::outside::body(r.error_for_status()?, 4 << 20).await?);
            if l.is_empty() {
                refuse!("there_are_no_headlines_at_this_address");
            }
            Ok(l)
        };
        let new = get.await;
        if let (Err(_), Some((age, Ok(l)))) = (&new, &old)
            && *age < 10800.0
        {
            return Ok(l.clone());
        }
        let mut all = self.speech.news.0.lock().unwrap();
        if all.len() > 200 {
            all.clear();
        }
        all.insert(address.into(), Site { list: new.clone(), at: Time::now() });
        new
    }

    /// Tells whether an address has headlines, and which.
    pub async fn check_feed(&self, address: &str) -> Result<Vec<String>> {
        Ok(self.site(address).await?.into_iter().take(3).map(|h| h.title).collect())
    }

    /// The latest headlines of an announcement, taking turns between the sites. Those of more than a day ago are not news.
    pub(super) async fn news(&self, n: &Announcement) -> Vec<String> {
        let read = n.feeds.iter().take(MAX_FEEDS).map(|f| async move {
            let mut l = self.site(f).await.inspect_err(|e| tracing::info!(from = f, err = %e, "no headlines")).unwrap_or_default();
            l.retain(|h| h.at.is_none_or(|t| t.ago() < 26.0 * 3600.0));
            l.sort_by_key(|h| std::cmp::Reverse(h.at));
            l
        });
        let all = join_all(read).await;
        let want = if n.news_count == 0 { 4 } else { n.news_count.clamp(1, MAX_HEADLINES) } as usize;
        let mut seen = HashSet::new();
        let longest = all.iter().map(Vec::len).max().unwrap_or(0);
        let turns = (0..longest).flat_map(|i| all.iter().filter_map(move |l| l.get(i)));
        turns
            .filter(|h| seen.insert(h.title.to_lowercase()))
            .take(want)
            .map(|h| {
                let same = h.more.to_lowercase().starts_with(&h.title.trim_end_matches('.').to_lowercase());
                if n.news_more && !h.more.is_empty() && !same { format!("{} {}", h.title, h.more) } else { h.title.clone() }
            })
            .collect()
    }

    /// Reads the headlines aloud a few minutes before they are needed: on a small server the voice takes its time.
    pub(crate) async fn prepare_news(&self) {
        if !self.bots_on() {
            return;
        }
        let l: Vec<Announcement> = self.db.all("WHERE is_enabled AND text LIKE '%{news}%'", &[]).await.noted("the news").unwrap_or_default();
        for n in l {
            let e = self.engine(n.station_id);
            let at = Time::now().plus(300.0);
            let local = at.at(&e.zone());
            let hours = Hours { from: n.start_time, to: n.end_time, days: &n.days, ..Default::default() };
            if hours.holding(at, &local).is_none() || !e.running() || (local.minute() as i64 - n.minute).rem_euclid(60) >= 5 {
                continue;
            }
            if let Err(err) = e.prepare_announcement(&n, at, Duration::from_secs(180)).await {
                tracing::warn!(station = n.station_id, name = n.name, %err, "news not ready");
            }
        }
    }
}

/// A track that plays with the news, and what it needs to reach the volume of the voice.
pub(crate) struct Under {
    pub file: PathBuf,
    pub gain: f64,
}

impl Engine {
    /// Puts the news together: a jingle, the voice with a breath between the headlines, music under it.
    pub(super) async fn bulletin(&self, n: &Announcement, parts: &[String], limit: Duration) -> Result<PathBuf> {
        if parts.is_empty() {
            refuse!("there_is_no_news_right_now");
        }
        let until = Instant::now() + limit;
        // Asked all together: the voice goes from one to the next without waiting.
        let files = try_join_all(parts.iter().map(|p| self.speak(&n.voice, p, n.speed, limit))).await?;
        let (intro, bed) = (self.under(n.intro_id).await, self.under(n.bed_id).await);
        let says = |u: &Option<Under>| u.as_ref().map_or(String::new(), |u| format!("{} {}", u.file.display(), u.gain));
        let names: Vec<String> = files.iter().map(|f| f.display().to_string()).collect();
        let id = hex::encode(&Sha256::digest(format!("news 1|{}|{}|{}", names.join("|"), says(&intro), says(&bed)))[..12]);
        let to = self.app.path("cache/speech").join(format!("{id}.wav"));
        if to.exists() {
            return Ok(to);
        }
        let mut args: Vec<String> = ["-y", "-v", "error"].map(String::from).into();
        let (mut graph, mut voices, mut length) = (String::new(), String::new(), 0.0);
        for (i, f) in files.iter().enumerate() {
            args.extend(files::input(f));
            length += files::probe(f).await?.duration + PAUSE;
            graph += &format!("[{i}:a]aresample=48000,aformat=channel_layouts=mono,apad=pad_dur={PAUSE:.2}[v{i}];");
            voices += &format!("[v{i}]");
        }
        let stereo = "aformat=sample_fmts=fltp:channel_layouts=stereo";
        graph += &format!("{voices}concat=n={}:v=0:a=1,loudnorm=I=-16:TP=-1.5:LRA=11,aresample=48000,{stereo}[voice]", files.len());
        let (mut last, mut at) = ("[voice]", files.len());
        if let Some(b) = &bed {
            args.extend(["-stream_loop".into(), "-1".into()]);
            args.extend(files::input(&b.file));
            let whole = length + 3.5; // the music starts before the voice, and leaves after it
            graph += &format!(
                ";[voice]adelay=1500:all=1[late];[{at}:a]aresample=48000,{stereo},atrim=0:{whole:.2},volume={:.2}dB,afade=t=in:d=0.5,afade=t=out:st={:.2}:d=2[bed];[bed][late]amix=inputs=2:duration=first:normalize=0[mixed]",
                b.gain - 17.0,
                whole - 2.0
            );
            (last, at) = ("[mixed]", at + 1);
        }
        if let Some(i) = &intro {
            args.extend(files::input(&i.file));
            graph += &format!(";[{at}:a]aresample=48000,{stereo},atrim=0:30,volume={:.2}dB[intro];[intro]{last}concat=n=2:v=0:a=1[all]", i.gain);
            last = "[all]";
        }
        let tmp = to.with_extension(format!("{}.wav", token(4)));
        args.extend(["-filter_complex", &graph, "-map", last, "-ar", "48000", "-ac", "2", "-c:a", "pcm_s16le"].map(String::from));
        args.push(tmp.to_string_lossy().into_owned());
        tokio::fs::create_dir_all(self.app.path("cache/speech")).await?;
        let made = files::run("ffmpeg", until.saturating_duration_since(Instant::now()), &args).await;
        if let Err(e) = made {
            let _ = tokio::fs::remove_file(&tmp).await;
            return Err(e.into());
        }
        tokio::fs::rename(&tmp, &to).await?;
        Ok(to)
    }

    /// Finds a track that plays with the news. Without it the news goes on air anyway.
    pub(crate) async fn under(&self, id: Option<i64>) -> Option<Under> {
        let m: Media = self.app.db.one("WHERE storage_id = $1 AND id = $2", &[&self.st().media_storage_id, &id?]).await.ok()??;
        let d = self.app.driver(m.storage_id).await.ok()?;
        let file = timeout(Duration::from_secs(8), d.local(&m.path)).await.ok()?.ok()?;
        Some(Under { file, gain: m.loudness.map_or(0.0, |l| (-16.0 - l).clamp(-24.0, 12.0)) })
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn sites_of_every_kind() {
        let rss = br#"<rss><channel><title>Site</title><item><title>One &amp;amp; two</title><description><![CDATA[<p>More <b>of</b> it https://a.example/x</p>]]></description>
			<pubDate>Wed, 30 Dec 2026 07:00:00 +0100</pubDate></item><item><title></title></item></channel></rss>"#;
        let l = read_feed(rss);
        assert_eq!(l.len(), 1);
        assert_eq!((&*l[0].title, &*l[0].more, l[0].at), ("One & two.", "More of it.", Time::parse("2026-12-30T06:00:00Z")));
        let atom = br#"<feed xmlns="x"><entry><title type="html">Sun!</title><summary>And rain</summary><updated>2026-12-30T06:00:00Z</updated></entry></feed>"#;
        let l = read_feed(atom);
        assert_eq!((&*l[0].title, &*l[0].more, l[0].at.is_some()), ("Sun!", "And rain.", true));
        assert_eq!(
            read_feed(b"<rdf:RDF><item><title>Old</title><dc:date>2026-12-30T06:00:00+01:00</dc:date></item></rdf:RDF>")[0].at,
            Time::parse("2026-12-30T05:00:00Z")
        );
        assert!(read_feed(b"<html><body>no</body></html>").is_empty());
        assert_eq!(readable("First one here. Second one that goes on and on", 24), "First one here.");
        assert_eq!(readable("no point to stop at, anywhere", 21), "no point to stop at.");
    }
}
