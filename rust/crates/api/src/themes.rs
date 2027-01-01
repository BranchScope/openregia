//! How the public page of a station looks.

use crate::{Fault, bad};
use data::Branding;
use regex::Regex;
use serde_json::{Value, json};
use std::collections::HashSet;
use std::sync::LazyLock;

const LOOKS: [&str; 6] = ["classic", "dial", "poster", "cassette", "sky", "sleeve"];
const FONTS: [&str; 7] = ["", "archivo", "saira", "anybody", "shantell", "forum", "hanken"];
const CORNERS: [&str; 4] = ["", "square", "soft", "round"];
const BLOCKS: [&str; 14] =
    ["schedule", "about", "history", "requests", "chart", "messages", "podcasts", "shows", "events", "ondemand", "others", "text", "picture", "link"];

fn id(s: &str) -> bool {
    (4..=24).contains(&s.len()) && s.bytes().all(|b| b.is_ascii_lowercase() || b.is_ascii_digit())
}

pub fn picture_id(s: &str) -> bool {
    (8..=64).contains(&s.len()) && s.bytes().all(|b| b.is_ascii_alphanumeric() || b == b'_' || b == b'-')
}

pub fn color(s: &str) -> bool {
    static HEX: LazyLock<Regex> = LazyLock::new(|| Regex::new("^#[0-9a-fA-F]{6}$").unwrap());
    HEX.is_match(s)
}

/// Accepts only addresses that open something: never code.
pub fn safe_link(s: &str) -> bool {
    s.is_empty()
        || s.len() <= 1000
            && url::Url::parse(s).is_ok_and(|u| match u.scheme() {
                "http" | "https" => u.has_host(),
                "mailto" | "tel" => u.cannot_be_a_base() && !u.path().is_empty(),
                _ => false,
            })
}

pub fn check(b: &mut Branding) -> Result<(), Fault> {
    if b.themes.len() > 30 {
        return Err(bad("too_many_themes"));
    }
    let mut seen = HashSet::new();
    for t in &mut b.themes {
        t.name = t.name.trim().into();
        let good =
            id(&t.id) && !LOOKS.contains(&&*t.id) && LOOKS.contains(&&*t.look) && FONTS.contains(&&*t.font) && CORNERS.contains(&&*t.corners) && t.blocks.len() <= 40;
        if !good || !seen.insert(t.id.clone()) {
            return Err(bad("the_theme_isnt_valid"));
        }
        if t.name.is_empty() || t.name.chars().count() > 60 {
            return Err(bad("give_the_theme_a_name"));
        }
        if !t.accent.is_empty() && !color(&t.accent) || !t.page.is_empty() && !color(&t.page) {
            return Err(bad("the_color_must"));
        }
        let mut ids = HashSet::new();
        for x in &mut t.blocks {
            let good = id(&x.id)
                && BLOCKS.contains(&&*x.kind)
                && (x.image.is_empty() || picture_id(&x.image))
                && x.title.chars().count() <= 200
                && x.text.chars().count() <= 5000;
            if !good || !ids.insert(x.id.clone()) {
                return Err(bad("the_theme_isnt_valid"));
            }
            x.link = x.link.trim().into();
            if !safe_link(&x.link) {
                return Err(bad("a_link_must_start_with_https"));
            }
        }
    }
    if !b.theme.is_empty() && !LOOKS.contains(&&*b.theme) && !seen.contains(&b.theme) {
        b.theme.clear(); // its theme was deleted
    }
    Ok(())
}

/// What the public page needs: the name of an official theme, or a whole one of the station.
pub fn public(b: &Branding) -> Value {
    match b.themes.iter().find(|t| t.id == b.theme) {
        Some(t) => serde_json::to_value(t).unwrap_or_default(),
        None if b.theme.is_empty() => json!("classic"),
        None => json!(b.theme),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn links_that_open_something() {
        for (s, want) in [
            ("", true),
            ("https://radio.example/x", true),
            ("http://radio.example", true),
            ("mailto:me@radio.example", true),
            ("tel:+390000", true),
            ("javascript:alert(1)", false),
            ("data:text/html,x", false),
            ("/inside", false),
            ("https://", false),
            ("ftp://radio.example", false),
        ] {
            assert_eq!(safe_link(s), want, "{s}");
        }
    }
}
