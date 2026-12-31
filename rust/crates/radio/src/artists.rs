//! Who plays a track is kept twice: as people read it, "Mina feat. Adriano Celentano", and as single artists, so that charts, searches
//! and the distance between two tracks of the same artist recognize each of them. The guests are often written in the title only:
//! "Acqua (feat. Mina, Celentano)".

use crate::{App, Result};
use data::Media;
use regex::Regex;
use std::collections::HashMap;
use std::sync::LazyLock;

macro_rules! patterns {
    ($($name:ident = $r:expr;)*) => { $(static $name: LazyLock<Regex> = LazyLock::new(|| Regex::new($r).unwrap());)* };
}

patterns! {
    BETWEEN = r"\s*[;\x00]\s*|\s+/\s+"; // always two artists. AC/DC has no spaces
    COMMA = r"\s*,\s*";
    AND = r"\s+(?:&|\+|/|(?i:and)|x|e|y|et|und)\s+";
    GUEST = r"(?i)(^|\s|[(\[])\s*(feat|ft|featuring)(\.\s*|\s+)";
    ALONG = r"([(\[])(?:with|con)\s+(\p{Lu})"; // "(with Mina)", but not "(With You)" nor "(con te)"
    NOT_NO = r"^(?i:of|to|for|in|the)\b";
    NOT_ME = r"^(?:I|Me|You|Us|Te|Voi|Noi)\b";
    COUNT = r"(?i)(?:\d|\b(?:one|two|three|four|five|six|seven|eight|nine|ten))$"; // Six Ft. Under
    OVER = r"\s+[(\[]|\s+[-–—|]\s+|\s+//"; // where the names are over: "ft. Mina - Radio Edit"
    // What makes one name with what comes before: Sammy Davis, Jr. or Beatles, The, and after an "and", Kool & The Gang.
    TAIL = r"(?i)^(?:(?:jr|sr)\b\.?|(?:ii|iii|iv|the)\s*(?:$|[,;&)\]]))";
    GROUP = r"(?i)^(?:the|his|her|le|la|gli|i|las|los|il|sons|friends|co|company|orchestra)\b";
    ALONE = r"(?i)^the (?:weeknd|chainsmokers|kid laroi|game|notorious|script|killers|roots|kolors)\b";
}

/// Names that have a separator inside. An "and" may be written "&" too.
const WHOLE_NAMES: &str = "Tyler, The Creator|Earth, Wind & Fire|Crosby, Stills, Nash & Young|Crosby, Stills & Nash|Emerson, Lake & Palmer|Emerson, Lake & Powell|Peter, Paul & Mary|\
    Blood, Sweat & Tears|Black Country, New Road|Dave Dee, Dozy, Beaky, Mick & Tich|Simon & Garfunkel|Hall & Oates|Above & Beyond|Chase & Status|Iron & Wine|Years & Years|Sam & Dave|\
    Sonny & Cher|Brooks & Dunn|Big & Rich|Matt & Kim|Tegan & Sara|Belle & Sebastian|Angus & Julia Stone|Ike & Tina Turner|Aly & Fila|Dan + Shay|Wisin & Yandel|Zion & Lennox|\
    Chino & Nacho|Dan & Shay|Ricchi & Poveri|Paola & Chiara|Benji & Fede|Luca & Paolo";

static WHOLE: LazyLock<Regex> = LazyLock::new(|| {
    let l: Vec<String> = WHOLE_NAMES.split('|').map(|n| format!(r"\b{}\b", regex::escape(n).replace(r" \& ", " (?:&|and|e|y) "))).collect();
    Regex::new(&format!("(?i)(?:{})", l.join("|"))).unwrap()
});

/// Splits where the separator divides two names, and leaves alone those that have one inside.
fn cut(s: &str, by: &Regex, one: impl Fn(&str, &str) -> bool) -> Vec<String> {
    let names: Vec<_> = WHOLE.find_iter(s).map(|m| m.range()).collect();
    let (mut out, mut from) = (vec![], 0);
    for m in by.find_iter(s) {
        let inside = names.iter().any(|n| m.start() >= n.start && m.end() <= n.end);
        if !inside && !one(&s[..m.end()], &s[m.end()..]) {
            out.push(s[from..m.start()].to_string());
            from = m.end();
        }
    }
    out.push(s[from..].to_string());
    out
}

/// Splits "Mina, Celentano". 10,000 Maniacs are one.
fn at_commas(s: &str) -> Vec<String> {
    cut(s, &COMMA, |before, rest| TAIL.is_match(rest) || rest.starts_with(|c: char| c.is_ascii_digit()) && before.ends_with(','))
}

fn at_ands(s: &str) -> Vec<String> {
    cut(s, &AND, |_, rest| GROUP.is_match(rest) && !ALONE.is_match(rest))
}

/// Splits the names after a "feat.": there, an "&" divides two of them.
fn guests(s: &str) -> Vec<String> {
    let mut out: Vec<String> = BETWEEN.split(s).flat_map(at_commas).flat_map(|p| at_ands(&p)).collect();
    for a in &mut out {
        // "A, B, and C"
        if let Some((l, r)) = a.split_once(' ')
            && (l.eq_ignore_ascii_case("and") || l == "&")
        {
            *a = r.into();
        }
    }
    out
}

/// Finds the single artists in a line. An "&" alone doesn't split it, because it's often part of a name: it does at the end of a list,
/// "Mina, Celentano & Battisti".
pub fn split_artists(line: &str) -> Vec<String> {
    let mut out = vec![];
    for p in BETWEEN.split(line) {
        let (mut main, mut more) = (p, "");
        if let Some(m) = GUEST.captures(p) {
            let all = m.get(0).unwrap();
            if all.start() > 0 && !p[all.end()..].trim().is_empty() {
                (main, more) = (&p[..all.start()], &p[all.end()..]);
                if matches!(&m[1], "(" | "[") || main.ends_with(['(', '[']) {
                    main = main.trim_end_matches(['(', '[', ' ']);
                }
                if !more.contains(['(', '[']) {
                    more = more.trim_end_matches([')', ']', ' ']); // what is left of "(feat. Somebody)"
                }
            }
        }
        let mut l = at_commas(main);
        if l.len() > 1 {
            let last = l.pop().unwrap();
            l.extend(at_ands(&last));
        }
        out.extend(l);
        if !more.is_empty() {
            out.extend(GUEST.split(more).flat_map(guests));
        }
    }
    tidy(out)
}

/// Finds the artists that a title names: "(feat. Mina, Celentano)", "ft. Mina - Radio Edit", "(with Mina)".
pub fn title_guests(title: &str) -> Vec<String> {
    let take = |from: usize, open: bool| {
        let mut s = &title[from..];
        if open {
            let mut deep = 1;
            let end = s.find(|c| {
                deep += match c {
                    '(' | '[' => 1,
                    ')' | ']' => -1,
                    _ => 0,
                };
                deep == 0
            });
            s = &s[..end.unwrap_or(s.len())];
        }
        if let Some(m) = OVER.find(s) {
            s = &s[..m.start()];
        }
        if let Some(m) = GUEST.find(s) {
            s = &s[..m.start()]; // the next one is found by itself
        }
        if !open && !s.contains(['(', '[']) {
            s = s.trim_end_matches([')', ']', ' ']);
        }
        guests(s)
    };
    let mut out = vec![];
    for m in GUEST.captures_iter(title) {
        let (before, word, dot) = (title[..m.get(1).unwrap().start()].trim(), &m[2], m[3].contains('.'));
        let mut open = !m[1].trim().is_empty();
        let end = m.get(0).unwrap().end();
        let part_of_the_title = before.is_empty()
            || !word.eq_ignore_ascii_case("featuring") && (COUNT.is_match(before) || !dot && word.eq_ignore_ascii_case("feat") && NOT_NO.is_match(&title[end..]));
        if !open && part_of_the_title {
            continue; // "Six Ft. Under", "No Small Feat of Mine"
        }
        open |= before.rfind(['(', '[']) > before.rfind([')', ']']); // "(Remix ft. Mina)"
        out.extend(take(end, open));
    }
    for m in ALONG.captures_iter(title) {
        let from = m.get(2).unwrap().start();
        if !NOT_ME.is_match(&title[from..]) {
            out.extend(take(from, true));
        }
    }
    tidy(out)
}

fn same_name(a: &str, b: &str) -> bool {
    a == b || a.to_lowercase() == b.to_lowercase()
}

pub fn tidy(list: impl IntoIterator<Item = impl AsRef<str>>) -> Vec<String> {
    let mut out: Vec<String> = vec![];
    for a in list {
        let a = a.as_ref().trim();
        if !a.is_empty() && !out.iter().any(|b| same_name(a, b)) {
            out.push(a.into());
        }
    }
    out
}

/// Adds the artists named in the title that are not in the list yet.
pub fn with_guests(mut list: Vec<String>, title: &str) -> Vec<String> {
    for g in title_guests(title) {
        // "Mina & Celentano" has Mina already.
        if !list.iter().any(|a| same_name(a, &g) || AND.split(a).any(|p| same_name(p.trim(), &g))) {
            list.push(g);
        }
    }
    list
}

/// Tidies up two forms that somebody chose together.
pub fn clean_credit(m: &mut Media) {
    m.artist = m.artist.trim().into();
    m.artists = tidy(&m.artists);
}

/// Keeps the two forms in step after a change: whoever writes only one of them gets the other. Guests written in a new title join the
/// list, unless the list was changed too.
pub fn credit(old: &Media, m: &mut Media) {
    clean_credit(m);
    let (line, list) = (m.artist != old.artist, m.artists != old.artists);
    if list && (!line || m.artist.is_empty()) {
        m.artist = m.artists.join(", ");
    } else if line && !list || m.artists.is_empty() {
        m.artists = with_guests(split_artists(&m.artist), &m.title);
    }
    if m.title != old.title && !list {
        m.artists = with_guests(std::mem::take(&mut m.artists), &m.title);
    }
}

/// The first of these tags that says something.
pub fn first_tag<'a>(t: &'a HashMap<String, String>, names: &[&str]) -> &'a str {
    names.iter().filter_map(|n| t.get(*n)).map(|v| v.trim()).find(|v| !v.is_empty()).unwrap_or_default()
}

/// Reads who plays from the tags of a file. ARTISTS is the list some programs, like Picard, write next to the line people read: when
/// it's there, it counts more than what the line seems to say. The title is the new one.
pub fn credit_tags(t: &HashMap<String, String>, title: &str, m: &mut Media) {
    let mut line = first_tag(t, &["artist", "album_artist", "albumartist"]).to_string();
    let named = t.get("artists").map_or("", |s| s);
    let mut found = split_artists(&line);
    let more = tidy(BETWEEN.split(named));
    if more.len() > 1 && more.len() >= BETWEEN.split(&line).count() || more.len() == 1 && more[0] == line.trim() {
        found = more;
    }
    if line.contains([';', '\0']) {
        line = tidy(BETWEEN.split(&line)).join(", ");
    }
    let mut same = false;
    if line == m.artist && !m.artists.is_empty() && (m.artists.len() > found.len() || named.is_empty() || m.artists == found) {
        // Some files cannot keep the list: the one written here stays.
        (found, same) = (m.artists.clone(), title == m.title);
    }
    if !same {
        found = with_guests(found, title);
    }
    (m.artist, m.artists) = (line, found);
}

/// Remembers that the music was read again after OpenRegia learned to find the guests in the titles.
const CREDITS: &str = "credits_read";

impl App {
    /// Finds the single artists of the music that was there before OpenRegia told them apart, or before it looked for them in the titles
    /// too.
    pub(crate) async fn fill_artists(&self) -> Result<()> {
        if self.db.setting::<bool>(CREDITS).await?.is_some() {
            return Ok(());
        }
        let fix = "UPDATE media SET artists = CASE WHEN trim(artist) = '' THEN '[]'::jsonb ELSE jsonb_build_array(trim(artist)) END WHERE artists IS NULL OR jsonb_typeof(artists) <> 'array'";
        self.db.run(fix, &[]).await?;
        let sql = r"SELECT id, title, artist, artists FROM media WHERE id > $1 AND (artist ~* '[;/,]|\y(feat|ft|featuring)\y' OR title ~* '\y(feat|ft|featuring)\y|[[(](with|con) ') ORDER BY id LIMIT 500";
        let mut last = 0i64;
        loop {
            let rows = self.db.rows(sql, &[&last]).await?;
            let Some(r) = rows.last() else { break };
            last = r.get(0);
            for r in rows {
                let had: Vec<String> = serde_json::from_value(r.get(3)).unwrap_or_default();
                // With two of them, somebody chose the list by hand.
                let list = if had.len() < 2 { split_artists(r.get(2)) } else { had.clone() };
                let list = with_guests(list, r.get(1));
                if list != had {
                    self.db.run("UPDATE media SET artists = $1 WHERE id = $2", &[&serde_json::to_value(list)?, &r.get::<_, i64>(0)]).await?;
                }
            }
        }
        Ok(self.db.put_setting(CREDITS, &true).await?)
    }

    /// The tracks played by more than one artist.
    pub(crate) async fn together(&self, ids: &[i64]) -> HashMap<i64, Vec<String>> {
        if ids.is_empty() {
            return HashMap::new();
        }
        let sql = "SELECT id, artists FROM media WHERE id = ANY($1) AND jsonb_array_length(CASE WHEN jsonb_typeof(artists) = 'array' THEN artists ELSE '[]' END) > 1";
        let rows = self.db.rows(sql, &[&ids]).await.unwrap_or_default();
        rows.iter().map(|r| (r.get(0), serde_json::from_value(r.get(1)).unwrap_or_default())).collect()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_artists_in_a_line() {
        let cases: &[(&str, &[&str])] = &[
            ("", &[]),
            ("Mina", &["Mina"]),
            ("Mina;Celentano", &["Mina", "Celentano"]),
            ("Mina feat. Celentano", &["Mina", "Celentano"]),
            ("Mina (feat. Celentano)", &["Mina", "Celentano"]),
            ("Mina Ft Celentano", &["Mina", "Celentano"]),
            ("Mina [featuring Celentano]", &["Mina", "Celentano"]),
            ("Mina / Celentano; mina", &["Mina", "Celentano"]),
            ("AC/DC", &["AC/DC"]),
            ("Earth, Wind & Fire", &["Earth, Wind & Fire"]),
            ("Little Feat", &["Little Feat"]),
            ("Craft Spells", &["Craft Spells"]),
            ("Sunn O)))", &["Sunn O)))"]),
            ("Florence (The Band) feat. Shift", &["Florence (The Band)", "Shift"]),
            ("Mina, Celentano", &["Mina", "Celentano"]),
            ("Mina,Celentano & Battisti", &["Mina", "Celentano", "Battisti"]),
            ("Mina & Celentano", &["Mina & Celentano"]),
            ("Mina feat. A, B & C", &["Mina", "A", "B", "C"]),
            ("Mina feat. A feat. B", &["Mina", "A", "B"]),
            ("Earth, Wind and Fire, Mina", &["Earth, Wind and Fire", "Mina"]),
            ("Tyler, The Creator, Kali Uchis", &["Tyler, The Creator", "Kali Uchis"]),
            ("Drake, The Weeknd", &["Drake", "The Weeknd"]),
            ("Beatles, The", &["Beatles, The"]),
            ("Sammy Davis, Jr., Mina", &["Sammy Davis, Jr.", "Mina"]),
            ("10,000 Maniacs", &["10,000 Maniacs"]),
            ("Mina, Kool & The Gang", &["Mina", "Kool & The Gang"]),
        ];
        for (line, want) in cases {
            assert_eq!(split_artists(line), *want, "{line}");
        }
    }

    #[test]
    fn the_guests_in_a_title() {
        let cases: &[(&str, &[&str])] = &[
            ("Acqua", &[]),
            ("Acqua (feat. Mina)", &["Mina"]),
            ("Acqua (Feat Mina)", &["Mina"]),
            ("Acqua (feat.Mina)", &["Mina"]),
            ("Acqua [ft. Mina, Celentano]", &["Mina", "Celentano"]),
            ("Acqua (feat. Mina, Celentano & Battisti) [Remix]", &["Mina", "Celentano", "Battisti"]),
            ("Acqua (feat. Mina, Celentano, and Battisti)", &["Mina", "Celentano", "Battisti"]),
            ("Acqua feat. Mina - Radio Edit", &["Mina"]),
            ("Acqua ft Mina (Live)", &["Mina"]),
            ("Acqua featuring Mina x Celentano", &["Mina", "Celentano"]),
            ("Acqua (Night Remix) [feat. Mina e Celentano]", &["Mina", "Celentano"]),
            ("Acqua (Night Remix feat. Mina)", &["Mina"]),
            ("Acqua (feat. Tyler, The Creator & Mina)", &["Tyler, The Creator", "Mina"]),
            ("Acqua (feat. Drake & The Weeknd)", &["Drake", "The Weeknd"]),
            ("Acqua (feat. Mina, Florence & The Machine)", &["Mina", "Florence & The Machine"]),
            ("Acqua (feat. Earth, Wind & Fire)", &["Earth, Wind & Fire"]),
            ("Acqua (feat. Earth, Wind & Fire, Mina)", &["Earth, Wind & Fire", "Mina"]),
            ("Acqua (feat. AC/DC / Mina)", &["AC/DC", "Mina"]),
            ("Acqua (feat. Mina) (feat. Celentano)", &["Mina", "Celentano"]),
            ("Acqua (feat. Mina (of the Quays))", &["Mina"]),
            ("Acqua (with Mina)", &["Mina"]),
            ("Acqua (con Mina & Celentano)", &["Mina", "Celentano"]),
            ("Dance (With You)", &[]),
            ("Dance (with Me)", &[]),
            ("Resta (con te)", &[]),
            ("Six Ft. Under", &[]),
            ("20 ft Tall", &[]),
            ("No Small Feat", &[]),
            ("A Feat of Strength", &[]),
            ("Feat", &[]),
            ("Defeat Me", &[]),
            ("Left, Right & Center", &[]),
            ("Acqua (feat. )", &[]),
        ];
        for (title, want) in cases {
            assert_eq!(title_guests(title), *want, "{title}");
        }
    }

    fn list(l: &[&str]) -> Vec<String> {
        l.iter().map(|s| s.to_string()).collect()
    }

    fn by(title: &str, artist: &str, artists: &[&str]) -> Media {
        Media { title: title.into(), artist: artist.into(), artists: list(artists), ..Default::default() }
    }

    #[test]
    fn the_two_forms_stay_in_step() {
        let old = by("", "Mina", &["Mina"]);
        for (what, line, l, want_line, want) in [
            ("nothing changes", "Mina", &["Mina"][..], "Mina", &["Mina"][..]),
            ("one more artist", "Mina", &["Mina", " Celentano "], "Mina, Celentano", &["Mina", "Celentano"]),
            ("only the line", "Mina feat. Celentano", &["Mina"], "Mina feat. Celentano", &["Mina", "Celentano"]),
            ("both", "Mina con Celentano", &["Mina", "Celentano"], "Mina con Celentano", &["Mina", "Celentano"]),
            ("no line", "", &["Mina", "Celentano"], "Mina, Celentano", &["Mina", "Celentano"]),
            ("nobody", "", &[], "", &[]),
        ] {
            let mut m = by("", line, l);
            credit(&old, &mut m);
            assert_eq!((&*m.artist, &m.artists), (want_line, &list(want)), "{what}");
        }
        let old = by("Acqua", "Mina", &["Mina"]);
        let mut m = Media { title: "Acqua (feat. Celentano)".into(), ..old.clone() };
        credit(&old, &mut m);
        assert_eq!((&*m.artist, &m.artists), ("Mina", &list(&["Mina", "Celentano"])), "a guest in the new title");
        let old = m.clone();
        m.artists = list(&["Mina"]); // taken off by hand
        credit(&old, &mut m);
        assert_eq!(m.artists, ["Mina"], "who chooses the list has the last word");
    }

    #[test]
    fn the_artists_in_the_tags() {
        let none = || by("", "", &[]);
        let guest = "Acqua (feat. Celentano)";
        for (line, artists, title, was, want_line, want) in [
            ("Mina;Celentano", "", "", none(), "Mina, Celentano", &["Mina", "Celentano"][..]),
            ("Mina con Celentano", "Mina;Celentano", "", none(), "Mina con Celentano", &["Mina", "Celentano"]),
            ("Mina feat. Celentano", "Mina", "", none(), "Mina feat. Celentano", &["Mina", "Celentano"]),
            ("Mina, Celentano", "", "", by("", "Mina, Celentano", &["Mina", "Celentano"]), "Mina, Celentano", &["Mina", "Celentano"]),
            ("Mina", "", "Acqua (feat. Celentano, Battisti)", none(), "Mina", &["Mina", "Celentano", "Battisti"]),
            ("Mina", "Mina;Celentano", "Acqua (feat. celentano)", none(), "Mina", &["Mina", "Celentano"]),
            ("Mina, Celentano", "Mina, Celentano", "", none(), "Mina, Celentano", &["Mina, Celentano"]),
            ("Mina & Celentano", "", guest, none(), "Mina & Celentano", &["Mina & Celentano"]),
            ("Mina", "", guest, by(guest, "Mina", &["Mina"]), "Mina", &["Mina"]),
            ("Mina", "Mina", guest, by(guest, "Mina", &["Mina"]), "Mina", &["Mina"]),
            ("Mina", "", guest, by("Acqua", "Mina", &["Mina"]), "Mina", &["Mina", "Celentano"]),
        ] {
            let tags: HashMap<String, String> =
                [("artist", line), ("artists", artists)].into_iter().filter(|t| !t.1.is_empty()).map(|(k, v)| (k.to_string(), v.to_string())).collect();
            let mut m = was;
            credit_tags(&tags, title, &mut m);
            assert_eq!((&*m.artist, &m.artists), (want_line, &list(want)), "{tags:?} {title}");
        }
    }
}
