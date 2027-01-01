//! Everything that was said in a station, and where: a search in the words of its recordings and of its episodes.
//!
//! The words of 500 hours are 27 MB of letters: reading them all takes less than a tenth of a second, so there is no index in the database.
//! Next to each transcript the first search leaves a file with the sentences one after the other, without accents and signs.

use crate::clips::{Listening, Transcript, best_moments, episode_key, recording_key};
use crate::doubles::ONCE;
use crate::leftover::Kind;
use crate::{App, Noted, Result, refuse, said};
use base::Time;
use data::{Cut, Episode, LiveSession, Podcast, WordsHunt};
use film::short::Word;
use memchr::memmem::Finder;
use serde::{Deserialize, Serialize};
use std::collections::{HashMap, HashSet};
use std::path::Path;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};
use tokio::sync::Notify;
use tokio::time::sleep;
use unicode_normalization::UnicodeNormalization;
use unicode_normalization::char::is_combining_mark;

const MAGIC: &[u8; 4] = b"orw2";
/// Before the sentences: the mark of this kind of file, which words they are of, how many sentences and how long they are without signs.
const HEAD: usize = 20;
/// Bytes for each sentence: from and to in milliseconds, music, where it ends without signs and as it was said.
const ROW: usize = 5 * 4;
/// Seconds: the words of a question can be in sentences that follow each other.
const NEAR: f64 = 20.0;
/// Words in a question.
const MOST: usize = 12;

pub(crate) fn ideogram(c: char) -> bool {
    matches!(c, '\u{3040}'..='\u{30ff}' | '\u{3400}'..='\u{9fff}')
}

/// Those that keep their sign when the accents are taken off.
fn plain_letter(c: char) -> Option<&'static str> {
    Some(match c {
        'ß' => "ss",
        'æ' => "ae",
        'œ' => "oe",
        'ø' => "o",
        'ł' => "l",
        'đ' => "d",
        'ı' => "i",
        _ => return None,
    })
}

/// Adds a text without accents, signs and capitals, with a space around each word. Where words have no spaces between them, each character
/// is a word.
fn bare_to(to: &mut String, s: &str) {
    if !to.ends_with(' ') {
        to.push(' ');
    }
    let mut gap = true;
    for c in s.nfd().flat_map(char::to_lowercase) {
        if is_combining_mark(c) {
            continue;
        }
        let word = ideogram(c);
        if (word || !c.is_alphabetic() && !c.is_numeric()) && !gap {
            to.push(' ');
            gap = true;
        }
        if word {
            to.push(c);
            to.push(' ');
        } else if c.is_alphabetic() || c.is_numeric() {
            match plain_letter(c) {
                Some(p) => to.push_str(p),
                None => to.push(c),
            }
            gap = false;
        }
    }
    if !gap {
        to.push(' ');
    }
}

pub(crate) fn bare(s: &str) -> String {
    let mut out = String::with_capacity(s.len() + 2);
    bare_to(&mut out, s);
    out
}

// ---------------------------------------------------------------- the question

/// A word of a question, or some words between quotation marks.
#[derive(Clone, Debug)]
struct Wanted {
    /// As it was written.
    said: String,
    words: Vec<String>,
    quoted: bool,
    /// Longer words that begin like this one will do.
    open: bool,
}

impl Wanted {
    fn needle(&self) -> String {
        format!(" {}{}", self.words.join(" "), if self.open { "" } else { " " })
    }

    fn is(&self, k: usize, word: &str) -> bool {
        let x = &*self.words[k];
        word == x || self.open && k == self.words.len() - 1 && word.starts_with(x)
    }
}

/// Splits what somebody is looking for. Between quotation marks the words have to be those, one after the other.
fn question(q: &str) -> Vec<Wanted> {
    let mut out: Vec<Wanted> = vec![];
    for (i, part) in q.split(['"', '“', '”', '„', '«', '»']).enumerate() {
        let quoted = i % 2 == 1;
        let list: Vec<&str> = if quoted { vec![part.trim()] } else { part.split_whitespace().collect() };
        for s in list {
            let words: Vec<String> = bare(s).split(' ').filter(|w| !w.is_empty()).map(Into::into).collect();
            let Some(last) = words.last() else { continue };
            let open = !quoted && last.chars().count() > 3;
            if out.iter().any(|x| x.words == words) {
                continue;
            }
            out.push(Wanted { said: s.into(), words, quoted, open });
            if out.len() == MOST {
                return out;
            }
        }
    }
    out
}

/// Splits a sentence where the words of the question are: the odd pieces are those.
fn marked(text: &str, want: &[Wanted]) -> Vec<String> {
    let mut all: Vec<(usize, usize, String)> = vec![];
    let mut from = None;
    let mut end = |from: &mut Option<usize>, at: usize| {
        if let Some(a) = from.take() {
            let b = bare(&text[a..at]);
            if !b.trim().is_empty() {
                all.push((a, at, b.trim().into()));
            }
        }
    };
    for (i, c) in text.char_indices() {
        if ideogram(c) {
            end(&mut from, i);
            from = Some(i);
            end(&mut from, i + c.len_utf8());
        } else if is_combining_mark(c) && from.is_some() {
        } else if !is_combining_mark(c) && (c.is_alphabetic() || c.is_numeric()) {
            from.get_or_insert(i);
        } else {
            end(&mut from, i);
        }
    }
    end(&mut from, text.len());
    let mut hit = vec![false; all.len() + 1];
    let mut joined = hit.clone(); // with the one before: a sentence between quotation marks is one piece
    for w in want {
        for (i, near) in all.windows(w.words.len()).enumerate() {
            if near.iter().enumerate().all(|(k, x)| w.is(k, &x.2)) {
                hit[i..i + near.len()].fill(true);
                joined[i + 1..i + near.len()].fill(true);
            }
        }
    }
    let (mut out, mut last, mut i) = (vec![], 0, 0);
    while i < all.len() {
        let a = i;
        while hit[a] && joined[i + 1] {
            i += 1;
        }
        if hit[a] {
            out.push(text[last..all[a].0].into());
            out.push(text[all[a].0..all[i].1].into());
            last = all[i].1;
        }
        i += 1;
    }
    out.push(text[last..].into());
    out
}

// ---------------------------------------------------------------- the sentences on the disk

/// The sentences of a recording, as a search reads them.
#[derive(Default)]
struct Sentences {
    all: Vec<u8>,
    n: usize,
    /// Where the text as it was said begins.
    text: usize,
}

impl Sentences {
    fn at(&self, i: usize, field: usize) -> u32 {
        let p = HEAD + i * ROW + field * 4;
        u32::from_le_bytes(self.all[p..p + 4].try_into().unwrap())
    }
    fn from(&self, i: usize) -> f64 {
        f64::from(self.at(i, 0)) / 1000.0
    }
    fn plain(&self) -> &[u8] {
        &self.all[HEAD + self.n * ROW..self.text]
    }
    fn said(&self, i: usize) -> String {
        let from = if i == 0 { 0 } else { self.at(i - 1, 4) };
        String::from_utf8_lossy(&self.all[self.text + from as usize..self.text + self.at(i, 4) as usize]).into()
    }

    /// Reads those of something, and writes them first if its words are newer. The room is the one of those that were here.
    fn read(&mut self, dir: &Path, key: &str) -> Result<()> {
        let whole = dir.join(format!("{key}.json"));
        let m = std::fs::metadata(&whole)?;
        let at = m.modified()?.duration_since(std::time::UNIX_EPOCH).unwrap_or_default().as_nanos() as u64 ^ m.len();
        // The backups leave out what begins with a dot: this can be made again.
        let name = dir.join(format!(".{key}"));
        self.all.clear();
        self.n = 0;
        if let Ok(mut f) = std::fs::File::open(&name)
            && std::io::Read::read_to_end(&mut f, &mut self.all).is_ok()
            && self.all.len() >= HEAD
            && self.all.starts_with(MAGIC)
            && self.all[4..12] == at.to_le_bytes()
        {
            let count = |p: usize| u32::from_le_bytes(self.all[p..p + 4].try_into().unwrap()) as usize;
            let (n, text) = (count(12), HEAD + count(12) * ROW + count(16));
            let whole = n == 0 || self.all.len() >= text && self.all.len() == text + count(HEAD + n * ROW - 4);
            if whole {
                (self.n, self.text) = (n, text);
                return Ok(());
            }
        }
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct Line {
            from: f64,
            to: f64,
            text: String,
            music: bool,
        }
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct Lines {
            phrases: Vec<Line>,
        }
        let t: Lines = serde_json::from_slice(&std::fs::read(&whole)?)?;
        let (mut rows, mut plain, mut text) = (vec![], String::new(), String::new());
        for p in &t.phrases {
            bare_to(&mut plain, &p.text);
            text += &p.text;
            for v in [(p.from.max(0.0) * 1000.0) as u32, (p.to.max(0.0) * 1000.0) as u32, p.music.into(), plain.len() as u32, text.len() as u32] {
                rows.extend(v.to_le_bytes());
            }
        }
        (self.n, self.text) = (t.phrases.len(), HEAD + rows.len() + plain.len());
        self.all.clear();
        self.all.extend(MAGIC);
        self.all.extend(at.to_le_bytes());
        self.all.extend((self.n as u32).to_le_bytes());
        self.all.extend((plain.len() as u32).to_le_bytes());
        self.all.extend(rows);
        self.all.extend(plain.as_bytes());
        self.all.extend(text.as_bytes());
        let tmp = dir.join(format!(".{key}.part"));
        if std::fs::write(&tmp, &self.all).is_ok() {
            let _ = std::fs::rename(&tmp, &name); // on a full disk the search works all the same
        }
        Ok(())
    }

    /// Which of the words each sentence has, one bit for each. It adds up in how many sentences each word is. Nothing when there are none.
    fn find(&self, needles: &[Finder], count: &mut [usize]) -> Vec<u16> {
        let (mut has, plain) = (vec![], self.plain());
        for (w, needle) in needles.iter().enumerate() {
            let (mut row, mut at) = (0, 0);
            while let Some(i) = needle.find(&plain[at..]) {
                at += i + 1; // from the first letter: the space before it can be the end of another sentence
                while self.at(row, 3) as usize <= at {
                    row += 1;
                }
                has.resize(self.n, 0);
                if has[row] & 1 << w == 0 {
                    has[row] |= 1 << w;
                    count[w] += 1;
                }
            }
        }
        has
    }

    /// The sentences to show: where all the words are, in one sentence or in some that follow each other. Of those, the one that says most:
    /// each word has its weight.
    fn answers(&self, has: &[u16], need: u16, weight: &[f64]) -> Vec<usize> {
        let says = |row: usize| -> f64 { weight.iter().enumerate().filter(|(w, _)| has[row] & need & 1 << w != 0).map(|(_, x)| x).sum() };
        let (mut out, mut i) = (vec![], 0);
        while i < has.len() {
            if has[i] & need != 0 {
                let (mut k, mut all, mut best) = (i, 0, i);
                while k < has.len() && all != need && self.from(k) <= self.from(i) + NEAR {
                    all |= has[k] & need;
                    if says(k) > says(best) {
                        best = k;
                    }
                    k += 1;
                }
                if all == need {
                    out.push(best);
                    i = k - 1;
                }
            }
            i += 1;
        }
        out
    }
}

// ---------------------------------------------------------------- what to look through

/// A recording or an episode whose words are written, or could be.
#[derive(Clone, Debug, Default, Serialize)]
pub struct Spoken {
    /// recording, episode.
    pub kind: &'static str,
    pub id: i64,
    pub title: String,
    pub date: Time,
    #[serde(skip_serializing_if = "none")]
    pub podcast: i64,
    /// Its sound is there.
    pub here: bool,
    /// A recording with a better copy.
    pub clean: bool,
    /// The one made from this recording.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub episode: Option<SpokenEpisode>,
    #[serde(skip)]
    key: String,
    /// Seconds.
    #[serde(skip)]
    long: f64,
    #[serde(skip)]
    file: String,
    #[serde(skip)]
    cuts: Vec<Cut>,
}

fn none(n: &i64) -> bool {
    *n == 0
}

#[derive(Clone, Debug, Default, Serialize)]
pub struct SpokenEpisode {
    pub id: i64,
    pub podcast: i64,
    pub title: String,
    /// Where the same words are in there: nowhere, if they were taken out.
    pub at: Option<f64>,
}

/// A sentence that answers.
#[derive(Clone, Debug, Serialize)]
pub struct SpokenHit {
    #[serde(flatten)]
    pub of: Spoken,
    pub from: f64,
    pub music: bool,
    /// In pieces: the odd ones are the words that were asked for.
    pub text: Vec<String>,
    pub before: Vec<String>,
    pub after: Vec<String>,
}

/// What a search gives.
#[derive(Clone, Debug, Default, Serialize)]
pub struct WordsFound {
    pub total: usize,
    /// Recordings and episodes.
    pub r#in: usize,
    /// Words of a long question that are everywhere, so they say nothing.
    pub common: Vec<String>,
    /// Words that had to be left out to find something.
    pub left: Vec<String>,
    pub hits: Vec<SpokenHit>,
}

/// Looks for some words in all that is written in a folder, in the order of the list.
fn find_in(dir: &Path, list: &[Spoken], q: &str, offset: usize, limit: usize, stop: &AtomicBool) -> Result<WordsFound> {
    let (mut out, want) = (WordsFound::default(), question(q));
    if want.is_empty() {
        return Ok(out);
    }
    let gone = || if stop.load(Ordering::Relaxed) { Err(crate::Error::Gone) } else { Ok(()) };
    let needles: Vec<String> = want.iter().map(Wanted::needle).collect();
    let finders: Vec<Finder> = needles.iter().map(Finder::new).collect();
    let (mut s, mut rows, mut count, mut has) = (Sentences::default(), 0, vec![0; want.len()], vec![]);
    for x in list {
        gone()?;
        has.push(match s.read(dir, &x.key) {
            Ok(()) => {
                rows += s.n;
                s.find(&finders, &mut count)
            }
            Err(e) => {
                tracing::warn!(of = x.key, err = %e, "words not read");
                vec![]
            }
        });
    }
    let mut need = ((1u32 << want.len()) - 1) as u16;
    // A rare word says more than a common one, and a long one more than a short one.
    let weight: Vec<f64> = needles.iter().zip(&count).map(|(n, c)| n.len() as f64 / (c + 1) as f64).collect();
    // When no place has them all, a word at a time is left out: those nobody ever said, then the most common ones.
    if want.iter().zip(&count).any(|(w, c)| w.quoted && *c == 0) {
        return Ok(out);
    }
    let mut order: Vec<usize> = (0..want.len()).filter(|i| !want[*i].quoted).collect();
    // Of a whole question, like "when did we talk about the festival", only the rare words count: the others are everywhere.
    if order.len() > 3
        && let Some(rare) = order.iter().filter(|i| want[**i].open && count[**i] > 0).map(|i| count[*i]).min()
    {
        order.retain(|i| {
            let common = !want[*i].open || count[*i] > (2 * rare).max(rows / 500);
            if common {
                need &= !(1 << i);
                out.common.push(want[*i].said.clone());
            }
            !common
        });
    }
    order.sort_by_key(|i| (count[*i] > 0, std::cmp::Reverse(count[*i])));
    let mut all: Vec<(usize, usize)> = vec![];
    loop {
        if order.iter().all(|i| count[*i] > 0) {
            for (i, has) in has.iter().enumerate().filter(|(_, h)| h.iter().any(|m| m & need != 0)) {
                gone()?;
                if s.read(dir, &list[i].key).is_err() || s.n != has.len() {
                    continue; // written again right now
                }
                let rows = s.answers(has, need, &weight);
                out.r#in += rows.len().min(1);
                all.extend(rows.into_iter().map(|r| (i, r)));
            }
        }
        if !all.is_empty() || order.is_empty() || need.count_ones() == 1 {
            break;
        }
        let first = order.remove(0);
        out.left.push(want[first].said.clone());
        need &= !(1 << first);
    }
    if all.is_empty() {
        out.left.clear();
        return Ok(out);
    }
    out.total = all.len();
    let used: Vec<Wanted> = want.into_iter().enumerate().filter(|(i, _)| need & 1 << i != 0).map(|(_, w)| w).collect();
    let mut was = None;
    for (of, row) in all.into_iter().skip(offset).take(limit) {
        if was != Some(of) {
            was = None;
            if s.read(dir, &list[of].key).is_err() || s.n != has[of].len() {
                continue;
            }
            was = Some(of);
        }
        let near = |a: usize, b: usize| b < s.n && s.from(b) - s.from(a) < NEAR;
        let mut h = SpokenHit {
            from: word_at(dir, &list[of].key, &s, row, &used),
            music: s.at(row, 2) == 1,
            text: marked(&s.said(row), &used),
            before: if row > 0 && near(row - 1, row) { marked(&s.said(row - 1), &used) } else { vec![] },
            after: if near(row, row + 1) { marked(&s.said(row + 1), &used) } else { vec![] },
            of: list[of].clone(),
        };
        if let Some(e) = &mut h.of.episode {
            e.at = after_cuts(h.from, &h.of.cuts).ok();
        }
        out.hits.push(h);
    }
    Ok(out)
}

fn read(dir: &Path, key: &str) -> Option<Transcript> {
    serde_json::from_slice(&std::fs::read(dir.join(format!("{key}.json"))).ok()?).ok()
}

/// The second to start from: where the sentence begins or, if it is a long one, just before the words.
fn word_at(dir: &Path, key: &str, s: &Sentences, row: usize, want: &[Wanted]) -> f64 {
    let from = s.from(row);
    if f64::from(s.at(row, 1)) / 1000.0 - from < 8.0 {
        return from;
    }
    let Some(p) = read(dir, key).and_then(|mut t| (row < t.phrases.len()).then(|| t.phrases.swap_remove(row))) else { return from };
    let asked = |w: &&Word| bare(&w.text).split(' ').any(|b| !b.is_empty() && want.iter().any(|x| x.is(0, b)));
    p.words.iter().find(asked).map_or(from, |w| from.max(w.from - 2.0))
}

/// Where a moment of a recording is in a copy without some pieces. If it is not there any more, where the piece it was in would begin.
pub(crate) fn after_cuts(at: f64, cuts: &[Cut]) -> Result<f64, f64> {
    let mut gone = 0.0;
    for c in cuts {
        if at >= c[1] {
            gone += c[1] - c[0];
        } else if at >= c[0] {
            return Err(c[0] - gone);
        }
    }
    Ok(at - gone)
}

fn moved(at: f64, cuts: &[Cut]) -> f64 {
    after_cuts(at, cuts).unwrap_or_else(|x| x)
}

impl Transcript {
    /// What is left to say in a copy of the recording without some pieces.
    pub(crate) fn without(self, cuts: &[Cut]) -> Transcript {
        if cuts.is_empty() {
            return self;
        }
        let mut out = Transcript { language: self.language, length: moved(self.length, cuts), ..Default::default() };
        for mut p in self.phrases {
            p.words.retain(|w| after_cuts((w.from + w.to) / 2.0, cuts).is_ok());
            p.words.iter_mut().for_each(|w| (w.from, w.to) = (moved(w.from, cuts), moved(w.to, cuts)));
            if let (Some(a), Some(b)) = (p.words.first(), p.words.last()) {
                (p.from, p.to) = (a.from, b.to);
                p.text = p.words.iter().map(|w| &*w.text).collect::<Vec<_>>().join(" ");
                out.phrases.push(p);
            }
        }
        out.best = best_moments(&out.phrases);
        out
    }
}

/// Tells who is still looking that nobody waits for the answer.
struct Left(Arc<AtomicBool>);

impl Drop for Left {
    fn drop(&mut self) {
        self.0.store(true, Ordering::Relaxed);
    }
}

impl App {
    /// The recordings and the episodes of a station, the newest first: those whose words are written, and those without. An episode made
    /// from a recording that is still there is not listed: its words are the same.
    async fn spoken_in(&self, station: i64) -> Result<(Vec<Spoken>, Vec<Spoken>)> {
        let mut have = HashSet::new();
        if let Ok(mut l) = tokio::fs::read_dir(self.path("transcripts")).await {
            while let Some(f) = l.next_entry().await? {
                have.extend(f.file_name().to_string_lossy().strip_suffix(".json").map(String::from));
            }
        }
        let sql = "SELECT l.id, coalesce(nullif(s.display_name, ''), s.username, l.host, ''), l.started_at, extract(epoch FROM l.ended_at - l.started_at)::float8,
                coalesce(l.recording_path, ''), CASE WHEN l.clean_used AND l.clean_path <> '' THEN l.clean_path ELSE coalesce(l.recording_path, '') END
            FROM live_sessions l LEFT JOIN streamers s ON s.id = l.streamer_id WHERE l.station_id = $1 AND l.ended_at IS NOT NULL ORDER BY l.id";
        let shows = self.db.rows(sql, &[&station]).await?;
        let sql = "SELECT e.id, coalesce(e.title, ''), e.created_at, e.publish_at, e.podcast_id, e.recording_id, e.cuts, coalesce(e.length, 0)::float8,
                coalesce(e.media_path, '') <> '' OR e.media_id IS NOT NULL
            FROM episodes e WHERE e.podcast_id IN (SELECT id FROM podcasts WHERE station_id = $1) ORDER BY e.id";
        let episodes = self.db.rows(sql, &[&station]).await?;
        let made: HashMap<i64, &data::Row> = episodes.iter().filter_map(|r| Some((r.get::<_, Option<i64>>(5)?, r))).collect();
        let (mut all, mut known) = (vec![], HashSet::new());
        for r in &shows {
            let (id, whole, file): (i64, String, String) = (r.get(0), r.get(4), r.get(5));
            let mut s = Spoken { kind: "recording", id, title: r.get(1), date: r.get(2), long: r.get(3), key: recording_key(id), ..Default::default() };
            (s.here, s.clean, s.file) = (!whole.is_empty(), file != whole, file);
            if let Some(e) = made.get(&id) {
                s.episode = Some(SpokenEpisode { id: e.get(0), podcast: e.get(4), title: e.get(1), at: None });
                s.cuts = e.get::<_, Option<serde_json::Value>>(6).and_then(|v| serde_json::from_value(v).ok()).unwrap_or_default();
            }
            if s.here || have.contains(&s.key) {
                known.insert(id);
            }
            all.push(s);
        }
        for r in &episodes {
            if r.get::<_, Option<i64>>(5).is_some_and(|id| known.contains(&id)) {
                continue;
            }
            let id = r.get(0);
            // The year 9999 is how a draft is written.
            let date = r.get::<_, Option<Time>>(3).filter(|t| t.utc().year() < 9999).unwrap_or(r.get(2));
            let (podcast, long, here) = (r.get(4), r.get(7), r.get(8));
            all.push(Spoken { kind: "episode", id, title: r.get(1), date, podcast, long, here, key: episode_key(id), ..Default::default() });
        }
        all.sort_by_key(|s| std::cmp::Reverse(s.date));
        let (written, mut blank): (Vec<_>, Vec<_>) = all.into_iter().partition(|s| have.contains(&s.key));
        blank.retain(|s| s.here);
        Ok((written, blank))
    }

    /// Looks for some words in all that was said, the newest first.
    pub async fn find_words(&self, station: i64, q: &str, offset: usize, limit: usize) -> Result<WordsFound> {
        static LOOKING: tokio::sync::Mutex<()> = tokio::sync::Mutex::const_new(());
        let (list, _) = self.spoken_in(station).await?;
        let turn = LOOKING.lock().await; // one search at a time
        let (dir, q, stop) = (self.path("transcripts"), q.to_string(), Arc::new(AtomicBool::new(false)));
        let _left = Left(stop.clone());
        let look = tokio::task::spawn_blocking(move || {
            let _turn = turn;
            find_in(&dir, &list, &q, offset, limit, &stop)
        });
        look.await.map_err(crate::other)?
    }

    // ------------------------------------------------------------ the words of the episodes

    /// The recording an episode was made from, if its sound or its words are still there.
    async fn recording_of(&self, e: &Episode) -> Result<Option<LiveSession>> {
        let Some(id) = e.recording_id else { return Ok(None) };
        let l = self.db.get::<LiveSession>(id).await?;
        Ok(l.filter(|l| !l.recording_path.is_empty() || self.transcript_path(&recording_key(l.id)).exists()))
    }

    /// The words of an episode are those of the recording it was made from, without what was taken out of it, or its own.
    pub async fn episode_words(&self, e: &Episode) -> Result<(Option<Transcript>, Listening)> {
        if let Some(l) = self.recording_of(e).await? {
            let (t, now) = self.transcript_of(l.id).await;
            return Ok((t.map(|t| t.without(&e.cuts)), now));
        }
        Ok(self.transcript(&episode_key(e.id)).await)
    }

    /// Starts to write down what is said in an episode.
    pub async fn listen_to_episode(&self, p: &Podcast, e: &Episode, precise: bool) -> Result<()> {
        if let Some(l) = self.recording_of(e).await? {
            return self.listen_to(&l, precise);
        }
        let Some(s) = self.episode_sound(p, e).await? else { refuse!("this_episode_has_no_sound_yet") };
        self.ask_words(&episode_key(e.id), precise, move |a| async move { a.near_file(s.storage, &s.path).await })
    }

    pub(crate) async fn discard_words(&self, key: &str) {
        self.discard_local(&self.transcript_path(key)).await;
        let _ = tokio::fs::remove_file(self.path("transcripts").join(format!(".{key}"))).await;
    }

    /// For an episode that goes away, or that has another sound.
    pub async fn forget_words(&self, episode: i64) {
        self.discard_words(&episode_key(episode)).await;
    }

    pub async fn forget_podcast_words(&self, podcast: i64) -> Result<()> {
        for id in self.db.list::<i64>("SELECT id FROM episodes WHERE podcast_id = $1", &[&podcast]).await? {
            self.forget_words(id).await;
        }
        Ok(())
    }

    /// Takes the words of a recording away with it. The episodes made from it keep them.
    pub(crate) async fn leave_words(&self, recording: i64) -> Result<()> {
        if let Some(t) = self.transcript_of(recording).await.0 {
            for e in self.db.all::<Episode>("WHERE recording_id = $1", &[&recording]).await? {
                self.keep_words(&episode_key(e.id), &t.clone().without(&e.cuts)).await.noted("the episode loses its words");
            }
        }
        self.discard_words(&recording_key(recording)).await;
        Ok(())
    }
}

// ---------------------------------------------------------------- all in one go

/// How the writing of all the words of a station is going.
#[derive(Clone, Debug, Default, Serialize)]
pub struct WordsWork {
    #[serde(flatten)]
    pub hunt: WordsHunt,
    pub done: usize,
    pub left: usize,
    /// Seconds of sound that are left.
    pub long: f64,
    /// And about how long they will take, once the server has written something.
    pub time: f64,
    /// That cannot be read.
    pub failed: usize,
    /// What it is listening to.
    pub now: String,
    /// As in Listening, or paused when the server has something better to do.
    pub state: &'static str,
    pub part: f64,
    /// What keeps it from going on: it tries again in some minutes.
    pub error: String,
}

/// Who writes down all the words of the stations.
#[derive(Default)]
pub(crate) struct Desk(Mutex<Work>);

#[derive(Default)]
struct Work {
    /// The stations being done, with how to stop each one.
    stop: HashMap<i64, Arc<Notify>>,
    now: HashMap<i64, Spoken>,
    failed: HashSet<String>,
    error: String,
    /// Seconds of work for a second of sound.
    pace: f64,
}

/// A station being done.
struct Busy<'a>(&'a Desk, i64);

impl Drop for Busy<'_> {
    fn drop(&mut self) {
        let mut d = self.0.0.lock().unwrap();
        d.stop.remove(&self.1);
        d.now.remove(&self.1);
    }
}

impl App {
    async fn words_hunt(&self, station: i64) -> Result<WordsHunt> {
        let v = self.db.list::<serde_json::Value>("SELECT words FROM stations WHERE id = $1", &[&station]).await?.pop();
        Ok(v.and_then(|v| serde_json::from_value(v).ok()).unwrap_or_default())
    }

    pub async fn words_work(&self, station: i64) -> Result<WordsWork> {
        let ((done, left), hunt) = (self.spoken_in(station).await?, self.words_hunt(station).await?);
        let mut w = WordsWork { hunt, done: done.len(), left: left.len(), ..Default::default() };
        let d = self.clips.desk.0.lock().unwrap();
        for s in &left {
            if d.failed.contains(&s.key) { w.failed += 1 } else { w.long += s.long }
        }
        w.time = w.long * d.pace;
        if !w.hunt.mode.is_empty() {
            w.error = d.error.clone();
        }
        if let Some(s) = d.now.get(&station) {
            (w.now, w.state) = (s.title.clone(), "waiting");
            if let Some(x) = self.clips.listened.lock().unwrap().get(&s.key) {
                (w.state, w.part) = (x.status, x.progress);
            }
        } else if !w.hunt.mode.is_empty() && w.left > w.failed {
            w.state = "paused";
        }
        Ok(w)
    }

    /// Turns the writing of all the words on or off. It returns at once.
    pub async fn write_words(&self, station: i64, h: WordsHunt) -> Result<()> {
        let on = !h.mode.is_empty();
        self.db.run("UPDATE stations SET words = $2 WHERE id = $1", &[&station, &serde_json::to_value(h)?]).await?;
        self.engine(station).reload().await?;
        {
            let mut d = self.clips.desk.0.lock().unwrap();
            if on {
                // Who starts it again wants them tried again.
                d.failed.clear();
                d.error.clear();
            } else if let Some(n) = d.stop.get(&station) {
                n.notify_one();
            }
        }
        if on {
            let me = self.arc();
            tokio::spawn(async move { me.write_all(station).await });
        }
        Ok(())
    }

    pub(crate) async fn resume_words(&self) -> Result<()> {
        for id in self.db.list::<i64>("SELECT id FROM stations WHERE words->>'mode' <> '' ORDER BY id", &[]).await? {
            let me = self.arc();
            tokio::spawn(async move { me.write_all(id).await });
        }
        Ok(())
    }

    /// Goes through what has no words yet, the newest first, while nobody is live and the processor has room.
    async fn write_all(&self, station: i64) {
        if !self.hears().able {
            return;
        }
        let stop = Arc::new(Notify::new());
        {
            let mut d = self.clips.desk.0.lock().unwrap();
            if d.stop.contains_key(&station) {
                return;
            }
            d.stop.insert(station, stop.clone());
        }
        let _busy = Busy(&self.clips.desk, station);
        loop {
            tokio::select! {
                r = self.write_each(station) => {
                    r.noted("the words of the recordings");
                    return;
                }
                _ = stop.notified() => {}
            }
            // It may have been started again in the meantime.
            self.clips.desk.0.lock().unwrap().now.remove(&station);
            if self.words_hunt(station).await.is_ok_and(|h| h.mode.is_empty()) {
                return;
            }
        }
    }

    async fn write_each(&self, station: i64) -> Result<()> {
        loop {
            let hunt = self.words_hunt(station).await?;
            if hunt.mode.is_empty() {
                return Ok(());
            }
            let (_, left) = self.spoken_in(station).await?;
            let next = {
                let d = self.clips.desk.0.lock().unwrap();
                left.into_iter().find(|s| !d.failed.contains(&s.key) && !(s.kind == "recording" && self.waits(s.id, Kind::Recording)))
            };
            let Some(next) = next else {
                let sql = r#"UPDATE stations SET words = words || '{"mode": ""}' WHERE id = $1 AND words->>'mode' = $2"#;
                if self.db.run(sql, &[&station, &ONCE]).await? > 0 {
                    self.engine(station).reload().await?;
                }
                return Ok(());
            };
            if self.spare()
                && let Ok(_turn) = self.clips.turn.try_lock()
            {
                if !self.write_one(station, hunt.precise, next).await {
                    return Ok(());
                }
                continue;
            }
            sleep(Duration::from_secs(10)).await;
        }
    }

    /// Writes the words of one thing, for who holds the turn. When somebody asks for something it leaves the turn to them, and begins again
    /// later. It says whether it makes sense to go on with the others.
    async fn write_one(&self, station: i64, precise: bool, s: Spoken) -> bool {
        let Some(h) = self.hearing(&s.key) else {
            sleep(Duration::from_secs(2)).await; // somebody has just asked for it
            return true;
        };
        let desk = &self.clips.desk.0;
        desk.lock().unwrap().now.insert(station, s.clone());
        let begun = Instant::now();
        let asked = async {
            while self.clips.asked.load(Ordering::Relaxed) == 0 {
                sleep(Duration::from_secs(1)).await;
            }
        };
        // Without the file that recognizes speech the others would fail too.
        let ears = async { self.ear(precise, &|what, n| h.tell(what, n)).await };
        let (mut able, free) = (true, || self.spare() || self.clips.wanted(&s.key));
        let work = async {
            if let Err(e) = ears.await {
                able = false;
                return Err(e);
            }
            let file = match s.kind {
                "recording" => self.near_file(self.engine(station).st().recordings_storage_id, &s.file).await?,
                _ => {
                    let e = self.db.get::<Episode>(s.id).await?.ok_or(crate::Error::Missing)?;
                    let p = self.db.get::<Podcast>(e.podcast_id).await?.ok_or(crate::Error::Missing)?;
                    let x = self.episode_sound(&p, &e).await?.ok_or_else(|| said!("this_episode_has_no_sound_yet"))?;
                    self.near_file(x.storage, &x.path).await?
                }
            };
            let t = self.words(&file.path, precise, &|what, n| h.tell(what, n), Some(&free)).await?;
            self.keep_words(&s.key, &t).await
        };
        let done = tokio::select! {
            r = tokio::time::timeout(Duration::from_secs(86400), work) => r.ok(),
            _ = asked => None,
        };
        let mut d = desk.lock().unwrap();
        d.now.remove(&station);
        match done {
            None => return true, // what was stopped did not go wrong
            Some(Ok(())) => {
                d.error.clear();
                if s.long > 0.0 {
                    d.pace = begun.elapsed().as_secs_f64() / s.long;
                }
                h.end(Ok(()));
            }
            Some(Err(e)) if able => {
                d.failed.insert(s.key.clone());
                h.end(Err(e));
            }
            Some(Err(e)) => {
                d.error = e.pack();
                h.end(Err(e));
            }
        }
        able
    }
}

/// Where the words are, for the tests.
#[cfg(test)]
fn file_of(dir: &Path, key: &str) -> std::path::PathBuf {
    dir.join(format!("{key}.json"))
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::clips::Phrase;

    #[test]
    fn letters_and_nothing_else() {
        for (s, want) in [
            ("Perché l’estate è già finita?", " perche l estate e gia finita "),
            ("  Straße, ŁÓDŹ & Øre 3,5  ", " strasse lodz ore 3 5 "),
            ("今日は festival です", " 今 日 は festival て す "),
            ("?!", " "),
            ("Cafe\u{301} con i Måneskin… davvero", " cafe con i maneskin davvero "),
        ] {
            assert_eq!(bare(s), want, "{s}");
        }
    }

    #[test]
    fn what_is_asked() {
        let show = |q: &str| question(q).iter().map(Wanted::needle).collect::<Vec<_>>();
        assert_eq!(show(r#"Festival  "Lo stadio di" festival io «Bari»"#), [" festival", " lo stadio di ", " io ", " bari "]);
        assert!(show(r#" ?! "" "#).is_empty());
        assert_eq!(show(&"uno due tre quattro cinque sei sette otto nove dieci undici dodici tredici ".repeat(3)).len(), MOST);
    }

    #[test]
    fn where_the_words_are_in_a_sentence() {
        for (text, q, want) in [
            ("L’anno scorso, al Festival dell’Estate, c’erano tutti.", "estate festival", "L’anno scorso, al [Festival] dell’[Estate], c’erano tutti."),
            ("Il festival, l'estate. Festivaliero!", r#""festival l'estate" festival"#, "Il [festival, l'estate]. [Festivaliero]!"),
            ("音楽の話をします", "音楽", "[音楽]の話をします"),
            ("Nothing here", "festival", "Nothing here"),
            ("Però però", "pero", "[Però] [però]"),
            ("Pero\u{300} ecco", "pero", "[Pero\u{300}] ecco"),
        ] {
            let got: String = marked(text, &question(q)).iter().enumerate().map(|(i, p)| if i % 2 == 1 { format!("[{p}]") } else { p.clone() }).collect();
            assert_eq!(got, want, "{q}");
        }
    }

    /// The words of a recording: sentences of some seconds, one after the other.
    fn say(dir: &Path, id: i64, lines: &[&str]) -> Spoken {
        let mut t = Transcript { language: "it".into(), ..Default::default() };
        for (i, l) in lines.iter().enumerate() {
            let from = i as f64 * 8.0;
            let word = |(k, w): (usize, &str)| Word { from: from + k as f64 * 0.4, to: from + k as f64 * 0.4 + 0.3, text: w.into() };
            let words = l.split_whitespace().enumerate().map(word).collect();
            t.phrases.push(Phrase { from, to: from + 6.0, text: l.to_string(), words, music: false });
            t.length = from + 8.0;
        }
        std::fs::write(file_of(dir, &id.to_string()), serde_json::to_vec(&t).unwrap()).unwrap();
        Spoken { kind: "recording", id, key: id.to_string(), ..Default::default() }
    }

    fn look(dir: &Path, list: &[Spoken], q: &str, offset: usize, limit: usize) -> WordsFound {
        find_in(dir, list, q, offset, limit, &AtomicBool::new(false)).unwrap()
    }

    #[test]
    fn a_search_in_the_words() {
        let tmp = tempfile::tempdir().unwrap();
        let dir = tmp.path();
        let list = [
            say(dir, 1, &["Buongiorno a tutti.", "Oggi parliamo del festival.", "Quello dell’estate, in città.", "E poi la musica."]),
            say(dir, 2, &["Il festival dell’estate è finito.", "Ieri sera", "pioveva forte.", "Che peccato per il festival."]),
            say(dir, 3, &["Una canzone d’amore.", "La città dorme.", "Arriva", "l’inverno."]),
        ];
        for (q, want, left) in [
            ("festival", "1:8 2:0 2:24", ""),
            ("Festival Estate", "1:16 2:0", ""), // in two sentences that follow each other, or in one
            (r#""festival dell'estate""#, "2:0", ""),
            (r#""ieri sera pioveva""#, "2:8", ""),                             // over the end of a sentence
            ("citta", "1:16 3:8", ""),                                         // without the accent
            ("canzon", "3:0", ""),                                             // the beginning is enough
            ("canz", "3:0", ""),                                               // four letters
            ("can", "", ""),                                                   // three are a word
            ("quando avete parlato del festival?", "1:8 2:0 2:24", "parlato"), // without what nobody said, and what is everywhere
            ("inverno festival", "3:24", "festival"),                          // never together: without the most common one
            (r#""festival" "inverno""#, "", ""),                               // these were asked for
            ("trombone", "", ""),                                              // never said
            ("", "", ""),                                                      // nothing asked
            ("peccato festival trombone", "2:24", "trombone"),
            ("festival parliamo estate citta", "1:8", ""), // all near
        ] {
            let r = look(dir, &list, q, 0, 50);
            let got: Vec<String> = r.hits.iter().map(|h| format!("{}:{}", h.of.id, h.from)).collect();
            assert_eq!(got.join(" "), want, "{q}");
            assert!(if left.is_empty() { r.left.is_empty() } else { r.left.iter().any(|w| w == left) }, "{q}: {:?}", r.left);
            assert_eq!(r.total, r.hits.len(), "{q}");
        }
        let r = look(dir, &list, "buongiorno musica", 0, 50); // 24 seconds away: too far, so one of the two goes
        assert_eq!((r.left.len(), r.total), (1, 1));
        let r = look(dir, &list, "festival", 1, 1);
        assert_eq!((r.total, r.r#in, r.hits.len(), r.hits[0].of.id), (3, 2, 1, 2));
        assert!(r.hits[0].after.concat() == "Ieri sera" && r.hits[0].before.is_empty(), "{r:?}");
        std::thread::sleep(Duration::from_millis(10));
        say(dir, 2, &["Adesso si parla di trombone."]); // written again: what was read before no longer counts
        let r = look(dir, &list, "trombone", 0, 9);
        assert!(r.total == 1 && r.hits[0].of.id == 2, "{r:?}");
        // A file cut short is made again.
        let b = std::fs::read(dir.join(".2")).unwrap();
        std::fs::write(dir.join(".2"), &b[..b.len() - 5]).unwrap();
        assert_eq!(look(dir, &list, "trombone", 0, 9).hits[0].text.concat(), "Adesso si parla di trombone.");
        assert!(find_in(dir, &list, "festival", 0, 9, &AtomicBool::new(true)).is_err());
    }

    #[test]
    fn what_is_left_after_a_cut() {
        let tmp = tempfile::tempdir().unwrap();
        say(tmp.path(), 1, &["uno due tre", "quattro cinque sei", "sette otto nove"]);
        let x = read(tmp.path(), "1").unwrap().without(&[[0.35, 0.75], [8.0, 14.0]]); // "due", and all of the second sentence
        let said: Vec<&str> = x.phrases.iter().map(|p| &*p.text).collect();
        assert_eq!(said, ["uno tre", "sette otto nove"]);
        assert!((x.phrases[1].from - 9.6).abs() < 0.01 && (x.length - 17.6).abs() < 0.01, "{x:?}");
        assert_eq!(after_cuts(10.0, &[[8.0, 14.0]]), Err(8.0));
    }

    /// A station with 500 hours of words: how long a search takes.
    #[test]
    #[ignore]
    fn time_of_a_search_in_500_hours() {
        let tmp = tempfile::tempdir().unwrap();
        let dir = tmp.path();
        let mut seed = 1u64;
        let mut any = |n: usize| {
            seed = seed.wrapping_mul(6364136223846793005).wrapping_add(1442695040888963407);
            ((seed >> 33) as usize) % n
        };
        let mut word = || (0..2 + any(3)).flat_map(|_| [b"bcdfglmnprstvz"[any(14)] as char, b"aeiou"[any(5)] as char]).collect::<String>();
        let vocabulary: Vec<String> = (0..30_000).map(|_| word()).collect();
        let mut seed = 7u64;
        // A few words make most of what is said.
        let mut often = || {
            seed = seed.wrapping_mul(6364136223846793005).wrapping_add(1442695040888963407);
            let u = ((seed >> 11) as f64 + 1.0) / (1u64 << 53) as f64;
            ((u.powf(-5.0) * 4.0) as usize).min(vocabulary.len()) - 4
        };
        let mut list = vec![];
        for id in 0..500 {
            let (mut t, mut at) = (Transcript { length: 3600.0, ..Default::default() }, 0.0);
            while at < 3600.0 {
                let mut p = Phrase { from: at, ..Default::default() };
                for _ in 0..12 {
                    let text = vocabulary[often()].clone();
                    p.text += &format!("{text} ");
                    p.words.push(Word { from: at, to: at + 0.3, text });
                    at += 0.4;
                }
                p.to = at;
                t.phrases.push(p);
            }
            if id == 250 {
                t.phrases[100].text = "E adesso il festival dell’estate.".into();
            }
            std::fs::write(file_of(dir, &id.to_string()), serde_json::to_vec(&t).unwrap()).unwrap();
            list.push(Spoken { id, key: id.to_string(), ..Default::default() });
        }
        let (long, two) = (format!("quando {} {} parlato del festival", vocabulary[0], vocabulary[40]), format!("{} {}", vocabulary[0], vocabulary[1]));
        for (what, q) in [
            ("the first, that reads the transcripts", "festival"),
            ("one word", "festival"),
            ("a phrase", r#""il festival dell'estate""#),
            ("a question", &long),
            ("common words", &two),
        ] {
            let begun = Instant::now();
            let r = look(dir, &list, q, 0, 30);
            println!("{what}: {:.0} ms, {} found", begun.elapsed().as_secs_f64() * 1000.0, r.total);
            assert!(r.total > 0);
        }
        let size = |dot: bool| -> u64 {
            let l = std::fs::read_dir(dir).unwrap().flatten().filter(|f| f.file_name().to_string_lossy().starts_with('.') == dot);
            l.map(|f| f.metadata().unwrap().len()).sum::<u64>() >> 20
        };
        println!("transcripts {} MB, next to them {} MB", size(false), size(true));
    }
}
