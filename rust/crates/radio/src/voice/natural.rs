//! The natural voices are ten people who all speak every language, and share the same files (Supertonic 3, by Supertone:
//! `bots/natural.py`). They understand *words to stress* and [en: words of another language].
//!
//! The key of a voice says everything: st3-it-F1 is the first woman in Italian, st3-it-F1-lively the same one in high spirits.

use super::tongue::tongue;
use crate::outside::Sum;
use crate::{App, Engine, Error, Noted, Result, base_name, refuse, said};
use data::{Pronunciation, Station};
use regex::{Captures, Regex};
use serde::{Deserialize, Serialize};
use std::path::PathBuf;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{LazyLock, Mutex};
use std::time::Duration;
use tokio::sync::watch;
use tokio::time::Instant;

#[derive(Deserialize)]
struct Piece {
    path: String,
    size: u64,
    sum: String,
}

#[derive(Deserialize)]
struct Files {
    sources: Vec<String>,
    files: Vec<Piece>,
}

static FILES: LazyLock<Files> = LazyLock::new(|| serde_json::from_str(include_str!("natural.json")).unwrap());
pub(super) static SIZE: LazyLock<u64> = LazyLock::new(|| FILES.files.iter().map(|p| p.size).sum());

pub(super) const LICENSE: &str = "OpenRAIL-M";
/// The languages of OpenRegia that these voices speak: in the others they would say the time in English.
pub const NATURAL_LANGS: [&str; 13] = ["de", "en", "es", "fr", "it", "ja", "nl", "pl", "pt", "ro", "ru", "tr", "uk"];

static KEY: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"^st3-([a-z]{2})-([FM][1-5])(?:-(calm|lively))?$").unwrap());

pub struct Person<'a> {
    pub lang: &'a str,
    pub name: &'a str,
    pub tone: &'a str,
}

/// Who speaks, when this is the key of a natural voice.
pub fn natural(key: &str) -> Option<Person<'_>> {
    let m = KEY.captures(key)?;
    let lang = m.get(1)?.as_str();
    NATURAL_LANGS.contains(&lang).then(|| Person { lang, name: m.get(2).unwrap().as_str(), tone: m.get(3).map_or("", |t| t.as_str()) })
}

/// What the control panel has to know about them.
#[derive(Serialize)]
pub struct Natural {
    pub langs: [&'static str; 13],
    pub size: u64,
    pub license: &'static str,
    pub ready: bool,
    /// From 0 to 1, while they are being downloaded.
    pub progress: Option<f64>,
    /// The server has the memory for them.
    pub fits: bool,
}

#[derive(Default)]
pub(super) struct Arriving {
    /// The end of the download, while there is one.
    done: Mutex<Option<watch::Receiver<Option<Option<Error>>>>>,
    got: AtomicU64,
}

/// How much memory the computer has. 0: unknown.
pub fn total_memory() -> u64 {
    let i = rustix::system::sysinfo();
    i.totalram as u64 * i.mem_unit as u64
}

impl App {
    fn natural_path(&self, p: &Piece) -> PathBuf {
        self.path("voices/st3").join(base_name(&p.path))
    }

    fn natural_here(&self, p: &Piece) -> bool {
        std::fs::metadata(self.natural_path(p)).is_ok_and(|m| m.len() == p.size)
    }

    pub(super) fn natural_ready(&self) -> bool {
        FILES.files.iter().all(|p| self.natural_here(p))
    }

    pub fn natural_voices(&self) -> Natural {
        let n = &self.speech.natural;
        let (ready, all) = (self.natural_ready(), total_memory());
        let progress = (!ready && n.done.lock().unwrap().is_some()).then(|| n.got.load(Ordering::Relaxed) as f64 / *SIZE as f64);
        Natural { langs: NATURAL_LANGS, size: *SIZE, license: LICENSE, ready, progress, fits: all == 0 || all > 2500 << 20 }
    }

    /// Downloads them, unless they are here. The download goes on also when nobody waits for it any more.
    pub(super) async fn prepare_natural(&self, until: Instant) -> Result<()> {
        if self.natural_ready() {
            return Ok(());
        }
        let n = &self.speech.natural;
        let mut end = {
            let mut done = n.done.lock().unwrap();
            match &*done {
                Some(d) => d.clone(),
                None => {
                    let (tx, rx) = watch::channel(None);
                    *done = Some(rx.clone());
                    n.got.store(0, Ordering::Relaxed);
                    let me = self.arc();
                    tokio::spawn(async move {
                        let e = me.download_natural().await.inspect_err(|e| tracing::warn!(err = %e, "the natural voices")).err();
                        *me.speech.natural.done.lock().unwrap() = None;
                        let _ = tx.send(Some(e));
                    });
                    rx
                }
            }
        };
        match tokio::time::timeout_at(until, end.wait_for(Option::is_some)).await {
            Ok(Ok(e)) => match &*e {
                Some(Some(e)) => Err(said!("the_voice_could_not_be_downloaded", "error" = e.pack())),
                _ => Ok(()),
            },
            Ok(Err(_)) => refuse!("the_voice_did_not_answer"),
            Err(_) => refuse!("the_voices_are_still_arriving", "percent" = n.got.load(Ordering::Relaxed) * 100 / *SIZE),
        }
    }

    async fn download_natural(&self) -> Result<()> {
        let n = &self.speech.natural;
        let mut before = 0;
        for p in &FILES.files {
            if !self.natural_here(p) {
                let mut wrong = None;
                // The second source is there for the day when the first is not.
                for from in &FILES.sources {
                    let told = |got| n.got.store(before + got, Ordering::Relaxed);
                    let (from, to) = (format!("{from}{}", p.path), self.natural_path(p));
                    let get = self.download(&from, &to, Sum::Sha256(&p.sum), p.size + 1, &told);
                    wrong = tokio::time::timeout(Duration::from_secs(3600), get).await.unwrap_or_else(|_| Err(said!("the_voice_did_not_answer"))).err();
                    if wrong.is_none() {
                        break;
                    }
                }
                if let Some(e) = wrong {
                    return Err(e);
                }
            }
            before += p.size;
            n.got.store(before, Ordering::Relaxed);
        }
        Ok(())
    }

    /// Where one of their files is, by its name.
    pub(super) fn natural_file(&self, name: &str) -> Option<PathBuf> {
        FILES.files.iter().find(|p| base_name(&p.path) == name).map(|p| self.natural_path(p))
    }
}

// ---------------------------------------------------------------- how a text is written for them

static OTHER: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"\[([a-z]{2}): ?([^\[\]]{1,120})\]").unwrap());
static STRESS: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"\*(\S(?:[^*\n]{0,80}\S)?)\*").unwrap());

/// A text without the marks for the voice: the way it is shown, and read by the voices that do not know them.
pub fn plain(s: &str) -> String {
    STRESS.replace_all(&OTHER.replace_all(s, "$2"), "$1").into_owned()
}

/// Writes the title of a track or the name of an artist so that a voice reads it in its own language, and stresses it if asked.
pub fn named(voice: &str, s: &str, stress: bool) -> String {
    let Some(p) = natural(voice) else { return s.into() };
    let s = s.replace('*', " ").replace('[', "(").replace(']', ")");
    let mut s = s.trim().to_string();
    if s.is_empty() || s.chars().count() > 80 {
        return s;
    }
    let l = tongue(&s, p.lang);
    if l != p.lang && NATURAL_LANGS.contains(&l) {
        s = format!("[{l}: {s}]");
    }
    if stress && p.tone != "calm" { format!("*{s}*") } else { s }
}

/// Writes some words the way the station wants them to be said.
pub fn pronounce(text: &str, l: &[Pronunciation]) -> String {
    let mut text = text.to_string();
    for p in l.iter().filter(|p| !p.word.is_empty() && !p.say.is_empty()) {
        let Ok(word) = Regex::new(&format!(r"(?i)(^|[^\pL\pN]){}($|[^\pL\pN])", regex::escape(&p.word))) else { continue };
        let once = |s: &str| word.replace_all(s, |c: &Captures| format!("{}{}{}", &c[1], p.say, &c[2])).into_owned();
        // Two of them in a row share the space between them: the second time finds the others. "Rai" said as "Rai Uno": once is enough.
        let put = |s: &str| if word.is_match(&p.say) { once(s) } else { once(&once(s)) };
        let (mut out, mut at) = (String::new(), 0);
        for m in OTHER.captures_iter(&text) {
            let (all, inside) = (m.get(0).unwrap(), m.get(2).unwrap());
            out += &put(&text[at..all.start()]);
            if inside.as_str().to_lowercase() == p.word.to_lowercase() {
                out += &p.say;
            } else if plain(&p.say) == p.say {
                out += &format!("{}{}]", &text[all.start()..inside.start()], put(inside.as_str()));
            } else {
                out += all.as_str(); // marks do not fit inside other marks
            }
            at = all.end();
        }
        text = (out + &put(&text[at..])).replace("**", "*");
    }
    text
}

/// Puts the list of a station in order.
pub fn check_pronunciations(l: &[Pronunciation]) -> Vec<Pronunciation> {
    let neat = |s: &str, n| crate::short(&crate::one_line(s), n).trim().to_string();
    l.iter().map(|p| Pronunciation { word: neat(&p.word, 60), say: neat(&p.say, 120) }).filter(|p| !p.word.is_empty() && !p.say.is_empty()).take(200).collect()
}

fn speaks(st: &Station) -> bool {
    st.host.enabled && natural(&st.host.voice).is_some() || st.chart.enabled && st.chart.air && natural(&st.chart.voice).is_some()
}

impl Engine {
    /// Tells whether listeners may hear a natural voice: its license wants them to know that it is not a person.
    pub async fn synthetic(&self) -> bool {
        let sql = "SELECT EXISTS (SELECT 1 FROM announcements WHERE station_id = $1 AND is_enabled AND voice LIKE 'st3-%')";
        speaks(&self.st()) || self.app.db.value(sql, &[&self.id]).await.noted("the announcements").unwrap_or(false)
    }

    /// Tells whether a natural voice is about to speak: it needs a couple of seconds to get ready.
    pub(super) async fn voice_soon(&self) -> bool {
        let host = natural(&self.st().host.voice).is_some();
        let sql = "SELECT EXISTS (SELECT 1 FROM queue_items q LEFT JOIN announcements a ON a.id = q.announce_id
			WHERE q.station_id = $1 AND NOT q.sent AND q.play_at < now() + interval '6 minutes'
			AND (a.voice LIKE 'st3-%' OR q.says->>'voice' LIKE 'st3-%' OR (q.host AND $2)))";
        self.app.db.value(sql, &[&self.id, &host]).await.noted("who speaks next").unwrap_or(false)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::voice::find_voice;

    #[test]
    fn keys() {
        for k in ["st3-it-F1", "st3-en-M5-lively", "st3-ja-F2-calm"] {
            let v = find_voice(k).unwrap();
            assert!(v.lang == k[4..6] && v.size > 300 << 20, "{k}");
        }
        for k in ["st3-xx-F1", "st3-it-F6", "st3-it-F1-loud", "st3-it", "", "../st3-it-F1"] {
            assert!(find_voice(k).is_none(), "{k}");
        }
        assert_eq!((FILES.files.len(), FILES.sources.len()), (16, 2));
    }

    #[test]
    fn names() {
        for (voice, s, want) in [
            ("st3-it-F1", "Time Signal", "*[en: Time Signal]*"),
            ("st3-it-F1-calm", "Time Signal", "[en: Time Signal]"),
            ("st3-it-F1", "Cesare Cremonini", "*Cesare Cremonini*"),
            ("st3-it-F1", "  A*B [x] ", "*A B (x)*"),
            ("it_IT-paola-medium", "Time Signal", "Time Signal"),
            ("st3-en-M1", "Con te partirò", "*[it: Con te partirò]*"),
        ] {
            assert_eq!(named(voice, s, true), want);
        }
        assert_eq!(plain("Say *now* and [en: Time Signal], *[it: ciao]* 5 * 3 * 2"), "Say now and Time Signal, ciao 5 * 3 * 2");
    }

    #[test]
    fn words_said_as_the_station_wants() {
        let p = |word: &str, say: &str| Pronunciation { word: word.into(), say: say.into() };
        let l = [p("Salmo", "Sàlmo"), p("AC/DC", "[en: ay see dee see]"), p("Rai", "Rai Uno"), p("U2", "iu tu"), p("price", "$1"), p("Hey Jude", "[en: hey dʒuːd]")];
        for (from, want) in [
            ("Con Salmo, e salmo. Salmone no", "Con Sàlmo, e Sàlmo. Salmone no"),
            ("Salmo Salmo Salmo", "Sàlmo Sàlmo Sàlmo"),
            ("Ecco gli AC/DC!", "Ecco gli [en: ay see dee see]!"),
            ("La Rai dice", "La Rai Uno dice"),
            ("*[en: U2]* e [en: The U2 live]", "*iu tu* e [en: The iu tu live]"),
            ("the price is", "the $1 is"),
            ("*[en: Hey Jude]* [en: Hey Jude live]", "*[en: hey dʒuːd]* [en: Hey Jude live]"),
            ("niente", "niente"),
        ] {
            assert_eq!(pronounce(from, &l), want);
        }
        let l = check_pronunciations(&[p(" a ", "b\nc"), p("", "x"), p(&"w".repeat(99), "x")]);
        assert!(l.len() == 2 && l[0] == p("a", "b c") && l[1].word.len() == 60, "{l:?}");
    }
}
