//! Numbers in words, in any of the languages of the voices, with the rules that Unicode keeps for each (numbers.txt).
//! How they are written: https://unicode-org.github.io/icu/userguide/format_parse/numbers/rbnf.html

use std::collections::HashMap;
use std::sync::LazyLock;

struct Rule {
    base: u128,
    /// What the number is divided by: `<<` is how many times, `>>` is what is left.
    by: u128,
    text: &'static str,
}

#[derive(Default)]
struct Set {
    rules: Vec<Rule>,
    /// For what is not a plain number: "-x", "x.x", "x,x", "0.x".
    odd: HashMap<&'static str, &'static str>,
}

type Tongue = HashMap<&'static str, Set>;

static TONGUES: LazyLock<HashMap<&'static str, Tongue>> = LazyLock::new(|| {
    let (mut all, mut lang, mut set): (HashMap<_, Tongue>, _, _) = (HashMap::new(), "", "");
    for l in include_str!("numbers.txt").lines().filter(|l| !l.starts_with('#')) {
        if let Some(l) = l.strip_prefix('@') {
            lang = l;
        } else if let Some(name) = l.strip_suffix(':').filter(|l| l.starts_with('%')) {
            set = name;
        } else if let Some((head, text)) = l.split_once(':') {
            let set = all.entry(lang).or_default().entry(set).or_default();
            let text = text.trim_start();
            let text = text.strip_prefix('\'').unwrap_or(text); // it keeps the spaces that follow
            let (base, radix) = head.split_once('/').unwrap_or((head, "10"));
            match (base.parse::<u128>(), radix.parse::<u128>()) {
                (Ok(base), Ok(radix)) => set.rules.push(Rule { base, by: radix.pow(if base > 0 { base.ilog(radix) } else { 0 }), text }),
                _ => drop(set.odd.insert(head, text)),
            }
        }
    }
    all
});

/// "one", "few"… as the grammar of each language wants after a number.
fn plural(lang: &str, n: u128) -> &'static str {
    let (ten, hundred) = (n % 10, n % 100);
    let teens = (11..=19).contains(&hundred);
    match lang {
        "ja" | "ko" | "vi" | "id" => "other",
        "fr" | "pt" | "hi" if n < 2 => "one",
        "ru" | "uk" | "hr" if ten == 1 && hundred != 11 => "one",
        "ru" | "uk" | "hr" if (2..5).contains(&ten) && !teens => "few",
        "ru" | "uk" | "hr" => "other",
        "lt" if ten == 1 && !teens => "one",
        "lt" if ten > 1 && !teens => "few",
        "lv" if ten == 0 || teens => "zero",
        "lv" if ten == 1 => "one",
        "sl" => ["other", "one", "two", "few", "few"].get(hundred as usize).unwrap_or(&"other"),
        "lt" | "lv" => "other",
        _ if n == 1 => "one",
        "cs" | "sk" if (2..5).contains(&n) => "few",
        "pl" if (2..5).contains(&ten) && !teens => "few",
        "ro" if n == 0 || (1..20).contains(&hundred) => "few",
        "ar" if n == 2 => "two",
        "ar" if (3..11).contains(&hundred) => "few",
        _ => "other",
    }
}

#[derive(Clone, Copy)]
struct Number<'a> {
    less: bool,
    whole: u128,
    /// The digits after the point.
    parts: &'a str,
}

/// The number that a rule is about, and how the rule takes it to pieces.
#[derive(Clone, Copy)]
enum Cut<'a> {
    /// 1234, by 1000: once, and 234 is left. The place of the rule in its set.
    Rest(u128, usize),
    /// 12.5
    Point,
    /// -12
    Less,
    /// 0.05 as five hundredths: the digits, and their value.
    Parts(&'a str, u128),
}

struct Speaker {
    lang: &'static str,
    sets: &'static Tongue,
}

impl Speaker {
    fn say(&self, name: &str, n: Number, out: &mut String) -> Option<()> {
        let (name, set) = self.sets.get_key_value(name)?;
        if n.less {
            return self.text(set.odd.get("-x").unwrap_or(&"- >>"), name, n, Cut::Less, out);
        }
        if !n.parts.is_empty() {
            let odd = |k| set.odd.get(k);
            if let Some(t) = odd("0.x").filter(|_| n.whole == 0).or_else(|| odd("x,x")).or_else(|| odd("x.x")) {
                return self.text(t, name, n, Cut::Point, out);
            }
        }
        let mut i = set.rules.iter().rposition(|r| r.base <= n.whole)?;
        let r = &set.rules[i];
        // 2000 is "two thousand", and not "twenty hundred": what would leave nothing behind goes to the rule before.
        if i > 0 && r.text.contains('>') && n.whole.is_multiple_of(r.by) && !r.base.is_multiple_of(r.by) {
            i -= 1;
        }
        let r = &set.rules[i];
        self.text(r.text, name, n, Cut::Rest(r.by, i), out)
    }

    /// Digits after the point as a fraction: "five hundredths".
    fn fraction(&self, name: &str, digits: &str, out: &mut String) -> Option<()> {
        let (name, set) = self.sets.get_key_value(name)?;
        let digits = &digits[..digits.len().min(10)];
        let (all, value) = (10u128.pow(digits.len() as u32), digits.parse().ok()?);
        let r = set.rules.iter().rfind(|r| r.base <= all)?;
        self.text(r.text, name, Number { less: false, whole: 0, parts: digits }, Cut::Parts(digits, value), out)
    }

    fn whole(&self, name: &str, whole: u128, out: &mut String) -> Option<()> {
        if name.starts_with('%') { self.say(name, Number { less: false, whole, parts: "" }, out) } else { Some(out.push_str(&whole.to_string())) }
    }

    fn text(&self, mut t: &str, own: &'static str, n: Number, cut: Cut, out: &mut String) -> Option<()> {
        let times = match cut {
            Cut::Rest(by, _) => n.whole / by,
            Cut::Parts(_, v) => v,
            Cut::Point | Cut::Less => n.whole,
        };
        while let Some(c) = t.chars().next() {
            t = &t[c.len_utf8()..];
            match c {
                '[' => {
                    let (inside, rest) = t.split_once(']')?;
                    let (some, none) = inside.split_once('|').unwrap_or((inside, ""));
                    let left = match cut {
                        Cut::Rest(by, _) => !n.whole.is_multiple_of(by),
                        _ => n.whole != 0,
                    };
                    self.text(if left { some } else { none }, own, n, cut, out)?;
                    t = rest;
                }
                '$' => {
                    let (inside, rest) = t.strip_prefix("(cardinal,")?.split_once(")$")?;
                    let of = |k: &str| inside.split_once(&format!("{k}{{")).and_then(|x| x.1.split_once('}')).map(|x| x.0);
                    out.push_str(of(plural(self.lang, times)).or_else(|| of("other"))?);
                    t = rest;
                }
                '=' | '<' | '>' => {
                    let (inside, rest) = t.split_once(c)?;
                    t = rest;
                    let more = c != '=' && t.starts_with(c) && inside.len() != 1;
                    if more {
                        t = &t[1..];
                    }
                    let name = if inside.is_empty() { own } else { inside };
                    match (c, cut) {
                        ('=', _) if inside.starts_with('%') => self.say(inside, n, out)?,
                        ('=', _) => out.push_str(&if n.parts.is_empty() { n.whole.to_string() } else { format!("{}.{}", n.whole, n.parts) }),
                        ('<', Cut::Parts(digits, v)) => {
                            for _ in 0..if more { digits.len() - v.to_string().len() } else { 0 } {
                                self.whole(name, 0, out)?;
                                out.push(' ');
                            }
                            self.whole(name, v, out)?;
                        }
                        ('<', _) => self.whole(name, times, out)?,
                        (_, Cut::Less) => self.say(name, Number { less: false, ..n }, out)?,
                        (_, Cut::Point) if name == own => {
                            for (i, d) in n.parts.bytes().enumerate() {
                                if i > 0 && !more {
                                    out.push(' ');
                                }
                                self.whole(own, (d - b'0').into(), out)?;
                            }
                        }
                        (_, Cut::Point | Cut::Parts(..)) => self.fraction(name, n.parts, out)?,
                        (_, Cut::Rest(by, i)) if more && i > 0 => {
                            let r = &self.sets[own].rules[i - 1];
                            self.text(r.text, own, Number { whole: n.whole % by, ..n }, Cut::Rest(r.by, i - 1), out)?;
                        }
                        (_, Cut::Rest(by, _)) => self.whole(name, n.whole % by, out)?,
                    }
                }
                c => out.push(c),
            }
        }
        Some(())
    }
}

/// A number written with digits, and with a point if it has one. None: it is not a number, or not one of our languages.
pub fn count(n: &str, lang: &str) -> Option<String> {
    let (lang, sets) = TONGUES.get_key_value(lang)?;
    let (whole, parts) = n.split_once('.').unwrap_or((n, ""));
    if !parts.bytes().all(|b| b.is_ascii_digit()) {
        return None;
    }
    let mut out = String::new();
    let n = Number { less: false, whole: whole.parse().ok()?, parts: parts.trim_end_matches('0') };
    let verbose = "%spellout-numbering-verbose"; // "two hundred and fifty", in English
    Speaker { lang, sets }.say(if sets.contains_key(verbose) { verbose } else { "%spellout-numbering" }, n, &mut out)?;
    Some(out.split_whitespace().collect::<Vec<_>>().join(" "))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn in_every_language() {
        assert_eq!(TONGUES.len(), 31);
        for lang in TONGUES.keys() {
            for n in (0..3000).chain([9999, 10_000, 21_000, 99_999, 100_000, 345_678, 1_000_000, 2_000_000, 5_000_001, 1_234_567_890]) {
                let w = count(&n.to_string(), lang).unwrap_or_else(|| panic!("{lang} {n}"));
                assert!(!w.is_empty() && !w.contains(|c: char| c.is_ascii_digit() || "<>=[]$%{}|#".contains(c)), "{lang} {n}: {w}");
            }
            for n in ["0.5", "12.5", "3.05", "1250.75", "7.125"] {
                let w = count(n, lang).unwrap_or_else(|| panic!("{lang} {n}"));
                assert!(!w.contains(|c: char| c.is_ascii_digit() || "<>=[]$%{}|#".contains(c)), "{lang} {n}: {w}");
            }
        }
    }

    #[test]
    fn some_that_are_easy_to_get_wrong() {
        for (lang, n, want) in [
            ("it", "21", "ventuno"),
            ("it", "1250", "milleduecentocinquanta"),
            ("it", "12.50", "dodici virgola cinque"),
            ("it", "2000000", "due milioni"),
            ("en", "1250", "one thousand two hundred and fifty"),
            ("en", "3.05", "three point zero five"),
            ("fr", "71", "soixante-et-onze"),
            ("fr", "80", "quatre-vingts"),
            ("fr", "81", "quatre-vingt-un"),
            ("fr", "200", "deux cents"),
            ("de", "1234", "eintausendzweihundertvierunddreißig"),
            ("es", "12.5", "doce coma cinco"),
            ("es", "555", "quinientos cincuenta y cinco"),
            ("pl", "2000", "dwa tysiące"),
            ("pl", "5000", "pięć tysięcy"),
            ("pl", "12.05", "dwanaście przecinek zero pięć"),
            ("ru", "22000", "двадцать две тысячи"),
            ("ja", "1234", "千二百三十四"),
            ("ja", "0.5", "零点五"),
            ("pt", "1999", "mil novecentos e noventa e nove"),
            ("ro", "21000", "douăzeci și una de mii"),
        ] {
            assert_eq!(count(n, lang).as_deref(), Some(want), "{lang} {n}");
        }
        assert_eq!((count("1", "xx"), count("x", "it"), count("1.x", "it")), (None, None, None));
    }
}
