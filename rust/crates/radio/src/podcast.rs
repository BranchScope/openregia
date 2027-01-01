//! Podcasts: their episodes, and the feed that apps read.

use crate::{App, Noted, Result, base_name, either, ext, token};
use base::Time;
use data::{Episode, Media, Podcast, Station};
use std::collections::{HashMap, HashSet};

/// People can hear it: it has some sound, and its moment has come.
pub fn published(e: &Episode) -> bool {
    (!e.media_path.is_empty() || e.media_id.is_some()) && e.publish_at.is_none_or(|t| t <= Time::now())
}

/// The same, as the database says it.
pub const PUBLISHED: &str = "(publish_at IS NULL OR publish_at <= now()) AND (media_path <> '' OR media_id IS NOT NULL)";

pub fn episode_of(p: &Podcast, m: &Media) -> Episode {
    Episode {
        podcast_id: p.id,
        guid: token(12),
        title: either(&m.title, &m.path).into(),
        description: m.artist.clone(),
        media_id: Some(m.id),
        media_name: base_name(&m.path).into(),
        mime: files::mime(&m.path).into(),
        size: m.size,
        length: m.length,
        ..Default::default()
    }
}

/// Text inside an XML.
pub fn xml(s: &str) -> String {
    let mut out = String::with_capacity(s.len());
    for c in s.chars() {
        match c {
            '&' => out += "&amp;",
            '<' => out += "&lt;",
            '>' => out += "&gt;",
            '"' => out += "&#34;",
            '\'' => out += "&#39;",
            '\t' => out += "&#x9;",
            '\n' => out += "&#xA;",
            '\r' => out += "&#xD;",
            c if c < ' ' || matches!(c, '\u{fffe}' | '\u{ffff}') => out.push('\u{fffd}'),
            c => out.push(c),
        }
    }
    out
}

/// Writes one element after the other, each on its line.
struct Page(String, usize);

impl Page {
    fn line(&mut self, s: &str) {
        self.0 += &"  ".repeat(self.1);
        self.0 += s;
        self.0.push('\n');
    }
    fn text(&mut self, name: &str, s: &str) {
        self.line(&format!("<{name}>{}</{name}>", xml(s)));
    }
    fn open(&mut self, s: &str) {
        self.line(&format!("<{s}>"));
        self.1 += 1;
    }
    fn close(&mut self, s: &str) {
        self.1 -= 1;
        self.line(&format!("</{s}>"));
    }
    fn alone(&mut self, name: &str, with: &[(&str, &str)]) {
        let all: String = with.iter().map(|(k, v)| format!(" {k}=\"{}\"", xml(v))).collect();
        self.line(&format!("<{name}{all}></{name}>"));
    }
}

/// The feed of a podcast. `base` is the address of this server.
pub fn feed(st: &Station, p: &Podcast, l: &[Episode], base: &str) -> String {
    let page = format!("{base}/{}/podcast/{}", st.short_name, p.id);
    let api = format!("{base}/api/public/{}/podcasts/{}", st.short_name, p.id);
    let author = either(&p.author, &st.name);
    let mut x = Page("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n".into(), 0);
    x.open(
        "rss version=\"2.0\" xmlns:itunes=\"http://www.itunes.com/dtds/podcast-1.0.dtd\" xmlns:atom=\"http://www.w3.org/2005/Atom\" xmlns:podcast=\"https://podcastindex.org/namespace/1.0\"",
    );
    x.open("channel");
    x.text("title", &p.title);
    x.text("link", either(&p.link, &page));
    x.alone("atom:link", &[("href", &format!("{page}/feed")), ("rel", "self"), ("type", "application/rss+xml")]);
    x.text("description", &p.description);
    x.text("language", &p.language);
    x.text("generator", "OpenRegia");
    x.text("itunes:author", author);
    if !p.email.is_empty() {
        x.open("itunes:owner");
        x.text("itunes:name", author);
        x.text("itunes:email", &p.email);
        x.close("itunes:owner");
    }
    x.alone("itunes:image", &[("href", &format!("{api}/art.jpg?v={}", p.art_at))]);
    for c in &p.categories {
        match c.split_once('|') {
            Some((a, b)) if !b.is_empty() => {
                x.open(&format!("itunes:category text=\"{}\"", xml(a)));
                x.alone("itunes:category", &[("text", b)]);
                x.close("itunes:category");
            }
            _ => x.alone("itunes:category", &[("text", c.trim_end_matches('|'))]),
        }
    }
    x.text("itunes:explicit", &p.explicit.to_string());
    x.text("podcast:guid", &p.guid);
    for e in l.iter().filter(|e| published(e)) {
        let kind = match e.media_name.rfind('.') {
            Some(i) if i > 0 => e.media_name[i + 1..].to_lowercase(),
            _ => "mp3".into(),
        };
        x.open("item");
        x.text("title", &e.title);
        x.text("link", either(&e.link, &format!("{page}?episode={}", e.id)));
        let marks = crate::chapters::marks(e);
        let (mut about, mut size) = (e.description.clone(), e.size);
        // Who already wrote the times by hand keeps their own.
        if !marks.is_empty() && !crate::chapters::has_times(&about) {
            about = format!("{about}\n\n{}", crate::chapters::list(&marks)).trim().into();
        }
        if !marks.is_empty() && crate::chapters::in_file(e, &e.media_name) {
            size += files::chapters_size(&crate::chapters::file_marks(e), e.length) as i64;
        }
        x.text("description", &about);
        x.line(&format!("<guid isPermaLink=\"false\">{}</guid>", xml(&e.guid)));
        x.text("pubDate", &e.publish_at.unwrap_or(e.created_at).utc().strftime("%a, %d %b %Y %H:%M:%S +0000").to_string());
        // The length is in bytes, as the standard requires: not in seconds.
        x.alone("enclosure", &[("url", &format!("{api}/episodes/{}/audio.{kind}", e.id)), ("length", &size.to_string()), ("type", &e.mime)]);
        x.text("itunes:duration", &((e.length + 0.5) as i64).to_string());
        x.text("itunes:explicit", &(e.explicit || p.explicit).to_string());
        for (k, n) in [("itunes:season", e.season), ("itunes:episode", e.number)] {
            if n != 0 {
                x.text(k, &n.to_string());
            }
        }
        x.alone("itunes:image", &[("href", &format!("{api}/episodes/{}/art.jpg?v={}", e.id, e.art_at))]);
        if !marks.is_empty() {
            x.alone("podcast:chapters", &[("url", &format!("{api}/episodes/{}/chapters.json", e.id)), ("type", "application/json+chapters")]);
        }
        x.close("item");
    }
    x.close("channel");
    x.close("rss");
    x.0
}

/// Where the sound of an episode is.
pub struct Sound {
    pub storage: i64,
    pub path: String,
    pub name: String,
}

impl App {
    /// Works out again how much the podcasts of a storage take. The tracks of the library are not theirs.
    pub async fn count_podcasts(&self, storage: i64) -> Result<()> {
        let sql = "UPDATE storage_locations SET used_bytes = (SELECT coalesce(sum(e.size), 0)::bigint FROM episodes e JOIN podcasts p ON p.id = e.podcast_id WHERE p.storage_id = storage_locations.id AND e.media_path <> '') WHERE id = $1";
        self.db.run(sql, &[&storage]).await?;
        Ok(())
    }

    /// Saves the sound of an episode, and nothing else: somebody may be writing the title at the same time. The words of the one it had
    /// before go away.
    pub async fn save_sound(&self, p: &Podcast, e: &mut Episode) -> Result<()> {
        self.db.update(e, &["media_path", "media_name", "mime", "size", "length", "media_id", "recording_id", "cuts", "chapters"]).await?;
        self.forget_words(e.id).await;
        self.count_podcasts(p.storage_id).await
    }

    /// Who cannot read the episodes says so: podcast apps take away what is no longer in there.
    pub async fn podcast_feed(&self, st: &Station, p: &Podcast, base: &str) -> Result<String> {
        let mut l = self.db.all::<Episode>(&format!("WHERE podcast_id = $1 AND {PUBLISHED} ORDER BY coalesce(publish_at, created_at) DESC LIMIT 1000"), &[&p.id]).await?;
        self.fresh_sound(&mut l).await?;
        Ok(feed(st, p, &l, base))
    }

    /// Says how long and how large the tracks behind the episodes are now: their file may have been cut, or written again with other tags.
    pub async fn fresh_sound(&self, l: &mut [Episode]) -> Result<()> {
        let ids: Vec<i64> = l.iter().filter_map(|e| e.media_id).collect();
        if ids.is_empty() {
            return Ok(());
        }
        let rows = self.db.rows("SELECT id, coalesce(size, 0), coalesce(length, 0)::float8 FROM media WHERE id = ANY($1)", &[&ids]).await?;
        let now: HashMap<i64, (i64, f64)> = rows.iter().map(|r| (r.get(0), (r.get(1), r.get(2)))).collect();
        for e in l {
            if let Some(n) = e.media_id.and_then(|id| now.get(&id)) {
                (e.size, e.length) = *n;
            }
        }
        Ok(())
    }

    pub async fn episode_sound(&self, p: &Podcast, e: &Episode) -> Result<Option<Sound>> {
        if let Some(id) = e.media_id {
            let m = self.db.get::<Media>(id).await?;
            return Ok(m.map(|m| Sound { storage: m.storage_id, name: base_name(&m.path).into(), path: m.path }));
        }
        Ok((!e.media_path.is_empty()).then(|| Sound { storage: p.storage_id, path: e.media_path.clone(), name: e.media_name.clone() }))
    }

    /// Makes the episodes of the podcasts that follow a playlist.
    pub async fn sync_podcasts(&self) {
        let l = self.db.all::<Podcast>("WHERE source = 'playlist' AND playlist_id IS NOT NULL ORDER BY id", &[]).await;
        for p in l.noted("the podcasts").unwrap_or_default() {
            self.sync_podcast(&p).await.noted("the episodes of a podcast");
        }
    }

    pub async fn sync_podcast(&self, p: &Podcast) -> Result<i64> {
        static FEEDING: tokio::sync::Mutex<()> = tokio::sync::Mutex::const_new(());
        let Some(playlist) = p.playlist_id else { return Ok(0) };
        let _one = FEEDING.lock().await; // the one of every ten minutes and the one of who saves the podcast would both add the same tracks
        if self.db.value::<i64>("SELECT count(*) FROM playlists WHERE id = $1", &[&playlist]).await? == 0 {
            return Ok(0); // without its playlist, a podcast keeps the episodes it has
        }
        let there = self.db.all::<Media>("JOIN playlist_media pm ON pm.media_id = media.id WHERE pm.playlist_id = $1 ORDER BY pm.position", &[&playlist]).await?;
        let on: HashSet<i64> = there.iter().map(|m| m.id).collect();
        let mut have = HashSet::new();
        for e in self.db.all::<Episode>("WHERE podcast_id = $1", &[&p.id]).await? {
            let Some(id) = e.media_id else { continue };
            have.insert(id);
            if !on.contains(&id) {
                self.forget_words(e.id).await;
                self.db.delete::<Episode>(e.id).await?;
            }
        }
        let mut added = 0;
        for m in there.iter().filter(|m| !have.contains(&m.id)) {
            let mut e = episode_of(p, m);
            // A draft until somebody publishes it.
            e.publish_at = Some(if p.auto_publish { Time::now() } else { Time::parse("9999-01-01T00:00:00Z").unwrap_or_default() });
            self.db.insert(&mut e).await?;
            added += 1;
        }
        Ok(added)
    }
}

/// The sound of an episode that arrived with this name.
pub fn episode_path(podcast: i64, episode: i64, name: &str) -> String {
    let now = u64::try_from(base::time::unix()).unwrap_or(0);
    store::clean(&format!("podcast-{podcast}/{episode}-{}{}", crate::base36(now), ext(name).to_lowercase()))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_feed_for_the_apps() {
        let st = Station { name: "One & only".into(), short_name: "one".into(), ..Default::default() };
        let p =
            Podcast { id: 3, title: "A <show>".into(), email: "a@b.example".into(), categories: vec!["Music|Music History".into(), "Arts".into()], ..Default::default() };
        let done =
            Episode { id: 8, title: "First".into(), media_path: "x".into(), media_name: "First.FLAC".into(), size: 1234, length: 61.6, number: 1, ..Default::default() };
        let later = Episode { id: 9, title: "Later".into(), publish_at: Some(Time::now().plus(3600.0)), ..done.clone() };
        let f = feed(&st, &p, &[done, later], "https://radio.example");
        for want in [
            "<title>A &lt;show&gt;</title>",
            "<link>https://radio.example/one/podcast/3</link>",
            "<itunes:author>One &amp; only</itunes:author>",
            "<itunes:category text=\"Music\">\n      <itunes:category text=\"Music History\"></itunes:category>",
            "<itunes:category text=\"Arts\"></itunes:category>",
            "<enclosure url=\"https://radio.example/api/public/one/podcasts/3/episodes/8/audio.flac\" length=\"1234\"",
            "<itunes:duration>62</itunes:duration>",
            "<itunes:episode>1</itunes:episode>",
            "</channel>\n</rss>\n",
        ] {
            assert!(f.contains(want), "{want} is not in:\n{f}");
        }
        assert!(!f.contains("Later") && !f.contains("itunes:season"));
    }
}
