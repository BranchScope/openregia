//! What is done to a text before a natural voice reads it: numbers in words, *emphasis*, and [it: words] of another language.

use crate::count::count;
use fancy_regex::{Captures, Regex};
use std::sync::LazyLock;

pub const LANGS: [&str; 31] = [
    "ar", "bg", "cs", "da", "de", "el", "en", "es", "et", "fi", "fr", "hi", "hr", "hu", "id", "it", "ja", "ko", "lt", "lv", "nl", "pl", "pt", "ro", "ru", "sk", "sl",
    "sv", "tr", "uk", "vi",
];

/// A pattern that is always the same.
macro_rules! re {
    ($p:expr) => {{
        static R: LazyLock<Regex> = LazyLock::new(|| Regex::new($p).unwrap());
        &*R
    }};
}

fn swap(r: &Regex, t: &str, to: impl FnMut(&Captures) -> String) -> String {
    r.replace_all(t, to).into_owned()
}

fn is(r: &Regex, t: &str) -> bool {
    r.is_match(t).unwrap_or(false)
}

fn wordy(t: &str) -> bool {
    t.contains(|c: char| c.is_alphanumeric() || c == '_')
}

/// Some words of a text that are not to be read as the others.
#[derive(Clone, Debug, PartialEq)]
pub struct Mark {
    /// Where they begin, in bytes of the text without marks.
    pub at: usize,
    pub words: String,
    pub lang: Option<String>,
    pub strong: bool,
}

/// The text without its marks, and what they said.
pub fn marks(text: &str) -> (String, Vec<Mark>) {
    fn plain(piece: &str, strong: bool, out: &mut String, found: &mut Vec<Mark>) {
        let words = piece.trim();
        if strong && wordy(words) {
            found.push(Mark { at: out.len() + piece.find(words).unwrap_or(0), words: words.into(), lang: None, strong: true });
        }
        out.push_str(piece);
    }
    fn other(piece: &str, strong: bool, out: &mut String, found: &mut Vec<Mark>) {
        let mut last = 0;
        for m in re!(r"\[([a-z]{2}): ?([^\[\]]{1,120})\]").captures_iter(piece).flatten() {
            let (all, words) = (m.get(0).unwrap(), &m[2]);
            plain(&piece[last..all.start()], strong, out, found);
            if wordy(words) {
                found.push(Mark { at: out.len(), words: words.into(), lang: Some(m[1].into()), strong });
            }
            out.push_str(words);
            last = all.end();
        }
        plain(&piece[last..], strong, out, found);
    }
    let (mut out, mut found, mut last) = (String::new(), vec![], 0);
    for m in re!(r"\*(\S(?:[^*\n]{0,80}\S)?)\*").captures_iter(text).flatten() {
        let all = m.get(0).unwrap();
        other(&text[last..all.start()], false, &mut out, &mut found);
        other(&m[1], true, &mut out, &mut found);
        last = all.end();
    }
    other(&text[last..], false, &mut out, &mut found);
    (out, found)
}

// ---------------------------------------------------------------- numbers and abbreviations

fn percent(lang: &str) -> Option<&'static str> {
    Some(match lang {
        "it" => "per cento",
        "en" | "sk" => "percent",
        "de" => "Prozent",
        "fr" => "pour cent",
        "es" => "por ciento",
        "pt" => "por cento",
        "nl" | "pl" | "sv" | "da" | "cs" => "procent",
        "ro" => "la sută",
        "ru" => "процентов",
        "uk" => "відсотків",
        "ja" => "パーセント",
        "hu" => "százalék",
        "fi" => "prosenttia",
        _ => return None,
    })
}

fn minus(lang: &str) -> Option<&'static str> {
    Some(match lang {
        "it" => "meno",
        "en" | "de" | "pl" | "ro" | "sv" | "da" | "cs" => "minus",
        "fr" => "moins",
        "es" | "pt" => "menos",
        "nl" => "min",
        "ru" => "минус",
        "uk" => "мінус",
        "tr" => "eksi",
        "ja" => "マイナス",
        "sk" => "mínus",
        "hu" => "mínusz",
        "fi" => "miinus",
        _ => return None,
    })
}

fn money(sign: char, lang: &str) -> Option<&'static str> {
    Some(match (sign, lang) {
        ('€', _) => "euro",
        ('$', "it") => "dollari",
        ('$', "en" | "fr") => "dollars",
        ('$', "es" | "pt") => "dólares",
        ('$', "de") => "Dollar",
        ('$', "nl") => "dollar",
        ('$', "ro") => "dolari",
        ('$', "pl") => "dolarów",
        ('£', "it") => "sterline",
        ('£', "en") => "pounds",
        ('£', "es" | "pt") => "libras",
        ('£', "fr") => "livres",
        ('£', "de") => "Pfund",
        ('£', "nl") => "pond",
        ('£', "ro") => "lire",
        ('£', "pl") => "funtów",
        _ => return None,
    })
}

/// radio.example.com and people@example.com, the way they are said.
pub fn addresses(t: &str, lang: &str) -> String {
    let dot = match lang {
        "it" | "es" => "punto",
        "de" => "Punkt",
        "fr" => "point",
        "pt" => "ponto",
        "nl" => "punt",
        "pl" => "kropka",
        "ro" => "punct",
        "tr" => "nokta",
        "ru" => "точка",
        "uk" => "крапка",
        "ja" => "ドット",
        _ => "dot",
    };
    let at = match lang {
        "it" => "chiocciola",
        "de" => "ät",
        "fr" => "arobase",
        "es" | "pt" => "arroba",
        "nl" => "apenstaartje",
        "pl" => "małpa",
        "ro" => "arond",
        "ru" | "uk" => "собака",
        _ => "at",
    };
    let t = swap(re!(r"\bhttps?://(\S+?)/?(?=[\s,;]|[.!?]*(?:\s|$))"), t, |m| m[1].into());
    swap(re!(r"(?<![\w.])(?:www\.)?((?:[\w-]+@)?(?:[\w-]+\.)+[a-z]{2,10})\b(?!\()"), &t, |m| m[1].replace('.', &format!(" {dot} ")).replace('@', &format!(" {at} ")))
}

pub fn numbers(t: &str, lang: &str) -> String {
    let digits = |s: &str| {
        let one = |c: char| count(&c.to_string(), lang).unwrap_or(c.into());
        let s: Vec<_> = s.chars().map(one).collect();
        s.chunks(3).map(|c| c.join(" ")).collect::<Vec<_>>().join(", ")
    };
    let mut t = t.to_string();
    if ["fr", "ru", "uk", "pl", "cs", "sk", "sv", "fi", "bg", "hu", "lt", "lv", "et"].contains(&lang) {
        t = swap(re!("(?<![\\d.,])\\d{1,3}(?:[ \u{a0}\u{202f}]\\d{3})+(?!\\d)"), &t, |m| m[0].chars().filter(char::is_ascii_digit).collect()); // 1 250
    }
    // Telephones, dates, A4
    t = swap(re!(r"(?<![\d.,:/])\+?\d{2,4}[ /-]\d{5,}\b|(?<![\d.,:/])\+?\d{7,}\b"), &t, |m| {
        m[0].split(|c: char| !c.is_ascii_digit()).filter(|p| !p.is_empty()).map(digits).collect::<Vec<_>>().join(", ")
    });
    t = swap(re!(r"\b(\d{1,2})[/.](\d{1,2})[/.](\d{4})\b"), &t, |m| [1, 2, 3].map(|i| count(&m[i], lang).unwrap_or(m[i].into())).join(", "));
    t = swap(re!(r"\b([A-Z]{1,2})(\d{1,3})\b"), &t, |m| format!("{} {}", &m[1], &m[2]));
    for (sign, before, after) in
        [('€', re!(r"€ ?(\d[\d.,]*\d|\d)"), re!(r"(\d) ?€")), ('$', re!(r"\$ ?(\d[\d.,]*\d|\d)"), re!(r"(\d) ?\$")), ('£', re!(r"£ ?(\d[\d.,]*\d|\d)"), re!(r"(\d) ?£"))]
    {
        if let Some(name) = money(sign, lang) {
            t = swap(before, &t, |m| format!("{} {name}", &m[1]));
            t = swap(after, &t, |m| format!("{} {name}", &m[1]));
        }
    }
    if let Some(p) = percent(lang) {
        t = swap(re!(r"(\d) ?%"), &t, |m| format!("{} {p}", &m[1]));
    }
    if let Some(l) = minus(lang) {
        t = swap(re!(r"(?<![\w.,])-(\d)"), &t, |m| format!("{l} {}", &m[1]));
    }
    // 1,250.5 or 1.250,5
    let (group, dot, grouped) =
        if ["en", "ja", "ko", "hi"].contains(&lang) { (',', ".", re!(r"^\d{1,3}(,\d{3})+(\.\d+)?$")) } else { ('.', ",", re!(r"^\d{1,3}(\.\d{3})+(,\d+)?$")) };
    // Where a small number changes with the word that follows, the voice knows better.
    let changes = ["ru", "uk", "pl", "cs", "sk", "sl", "hr", "bg", "lt", "lv", "ar", "hi", "ko", "el", "et"].contains(&lang);
    swap(re!(r"(?<![\d.,:/])\d[\d.,]*\d(?![\d:/])|(?<![\d.,:/])\d(?![\d.,:/]*\d)(?![:/])"), &t, |m| {
        let s = if is(grouped, &m[0]) { m[0].replace(group, "") } else { m[0].into() }.replace(dot, ".");
        let small = changes && s.parse::<u128>().is_ok_and(|n| n < 1000);
        if small { None } else { count(&s, lang) }.unwrap_or_else(|| m[0].into())
    })
}

/// Whole words in capitals would be spelled: RADIO becomes Radio, RTL stays.
pub fn capitals(t: &str) -> String {
    fn title(w: &str) -> String {
        let mut c = w.chars();
        c.next().map(|f| f.to_uppercase().chain(c.flat_map(char::to_lowercase)).collect()).unwrap_or_default()
    }
    let up = |s: &str| s.chars().any(char::is_uppercase) && !s.chars().any(char::is_lowercase);
    let t =
        swap(re!(r"\b[^\W\d_]{4,}\b"), t, |m| if up(&m[0]) && m[0].contains(|c| "AEIOUYÀÈÉÌÒÙАЕИОУЫЭЮЯІ".contains(c)) { title(&m[0]) } else { m[0].into() });
    swap(re!(r"\b([^\W\d_]{2,3})((?: [^\W\d_]{2,3})+)\b"), &t, |m| {
        if up(&m[0]) && m[1].contains(|c| "AEIOU".contains(c)) { m[0].split(' ').map(title).collect::<Vec<_>>().join(" ") } else { m[0].into() }
    })
}

const MOST: usize = 220;

/// Sentences, the short ones together.
pub fn pieces(t: &str) -> Vec<String> {
    let long = |s: &str| s.chars().count();
    let mut out: Vec<String> = vec![];
    for m in re!("(?s).+?(?:[.!?…。！？]+[\"')\\]]*(?=\\s|$)|$|(?<=[。！？]))").find_iter(t.trim()).flatten() {
        let s = m.as_str().trim();
        match out.last_mut().filter(|o| long(o) + long(m.as_str()) < MOST && long(o) < 60) {
            Some(o) => *o = format!("{o} {s}"),
            None => out.push(s.into()),
        }
    }
    let mut all = vec![];
    for s in out {
        let mut s: Vec<char> = s.chars().collect();
        while s.len() > MOST {
            // A sentence too long is cut where there is a comma, or at least a space.
            let last = |p: &dyn Fn(usize) -> bool| (40..MOST - 1).rev().find(|i| p(*i));
            let i = last(&|i| ",;:".contains(s[i]) && s[i + 1] == ' ').or_else(|| last(&|i| s[i] == ' ')).unwrap_or(MOST - 1);
            let rest = s.split_off(i + 1);
            all.push(s.iter().collect::<String>().trim().to_string());
            s = rest.iter().collect::<String>().trim().chars().collect();
        }
        all.push(s.iter().collect());
    }
    all.retain(|s| !s.is_empty());
    all
}

/// Everything that is done to the words, block by block.
pub fn ready(text: &str, lang: &str) -> Vec<Vec<String>> {
    text.split('\n').filter(|b| !b.is_empty()).map(|b| pieces(&capitals(&numbers(&addresses(b, lang), lang)))).collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn as_it_is_said() {
        for (lang, text, want) in [
            ("it", "Sono le 15 e 5, 21 gradi.", "Sono le quindici e cinque, ventuno gradi."),
            ("it", "Costa 12,50 € e -3 gradi", "Costa dodici virgola cinque euro e meno tre gradi"),
            ("it", "Il 45% del 1.250", "Il quarantacinque per cento del milleduecentocinquanta"),
            ("it", "Scrivi a ciao@radio.it", "Scrivi a ciao chiocciola radio punto it"),
            ("it", "Il 3/5/2026 chiama lo 080 5551234", "Il tre, cinque, duemilaventisei chiama lo zero otto zero, cinque cinque cinque, uno due tre, quattro"),
            ("it", "Sono le 15:30 del 2/3, sulla A14", "Sono le 15:30 del 2/3, sulla A quattordici"),
            ("en", "It's 3:05 PM, 1,250 people", "It's 3:05 PM, one thousand two hundred and fifty people"),
            ("en", "Visit https://radio.example.com/ now", "Visit radio dot example dot com now"),
            ("fr", "1 250 personnes", "mille deux cent cinquante personnes"),
            ("ru", "5 песен, 2500 минут", "5 песен, две тысячи пятьсот минут"),
            ("it", "RADIO ROMA e RTL", "Radio Roma e RTL"),
        ] {
            assert_eq!(capitals(&numbers(&addresses(text, lang), lang)), want);
        }
    }

    #[test]
    fn sentences() {
        let all = pieces(&("Uno. Due. ".to_string() + &"tre ".repeat(100)));
        assert!(all.len() > 1 && all.iter().all(|p| p.chars().count() <= 221), "{all:?}");
        assert_eq!(pieces("Ciao! Come va? \"Bene.\" Il sig. Rossi 3.5"), ["Ciao! Come va? \"Bene.\" Il sig. Rossi 3.5"]);
        assert_eq!(pieces(&format!("{}. {}.", "a ".repeat(40).trim(), "b ".repeat(20).trim())).len(), 2);
        assert_eq!(pieces("今日は。明日も。"), ["今日は。 明日も。"]);
    }

    #[test]
    fn marked_words() {
        let m = |at, words: &str, lang: Option<&str>, strong| Mark { at, words: words.into(), lang: lang.map(Into::into), strong };
        assert_eq!(
            marks("E ora *[en: Time Signal]*, *di chi* sai [en: The Band]!"),
            (
                "E ora Time Signal, di chi sai The Band!".into(),
                vec![m(6, "Time Signal", Some("en"), true), m(19, "di chi", None, true), m(30, "The Band", Some("en"), false)]
            )
        );
        assert_eq!(marks("niente 2 * 3 * 4"), ("niente 2 * 3 * 4".into(), vec![]));
        assert_eq!(marks("[en: ] *!*"), ("  !".into(), vec![]));
        assert_eq!(marks("*il [en: Best Of] vero*").1, [m(0, "il", None, true), m(3, "Best Of", Some("en"), true), m(11, "vero", None, true)]);
    }
}
