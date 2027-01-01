//! The time and the weather: what an announcement says.

use super::*;
use crate::engine::Engine;
use crate::queue::announce_item;
use base::i18n::t;
use base::note;
use data::{Announcement, Place, Time};
use jiff::ZonedDateTime;
use regex::Regex;
use serde_json::Value;
use std::collections::HashMap;
use std::time::{Duration, Instant};

/// In one announcement.
pub const MAX_CITIES: usize = 5;
/// Between the headlines of the news.
const PART: char = '\0';
static SENTENCE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"[^.!?。！？]+[.!?。！？]*\s*").unwrap());
const DAYS: [&str; 7] = ["monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"];

#[derive(Clone)]
struct Weather {
    degrees: i64,
    sky: &'static str,
    at: Time,
}

#[derive(Default)]
pub(super) struct Skies(tokio::sync::Mutex<(HashMap<String, Weather>, Time)>); // and when the service last took too long

impl Engine {
    /// Prepares what an announcement says if it goes on air at that moment.
    pub async fn prepare_announcement(&self, n: &Announcement, at: Time, limit: Duration) -> Result<(String, PathBuf)> {
        let parts = self.parts(n, at).await;
        let text = parts.join(" ");
        let file = if n.text.contains("{news}") { self.bulletin(n, &parts, limit).await? } else { self.speak(&n.voice, &text, n.speed, limit).await? };
        Ok((text, file))
    }

    /// Has an announcement read out of its time. The voice is ready before anything changes on air.
    pub async fn play_announcement(&self, n: &Announcement, now: bool, limit: Duration) -> Result<()> {
        if !self.running() {
            refuse!("the_station_isnt_on_air");
        }
        self.prepare_announcement(n, Time::now(), limit).await?;
        let why = if now { "chosen_by_hand_right_away" } else { "chosen_by_hand_next_track" };
        let q = QueueItem { log: vec![note(why, &[])], ..announce_item(n) };
        self.play_first(vec![q], now && !self.is_live()).await
    }

    /// Fills in the text of an announcement. The sentences about a city are said for each of them, and left out for those without a
    /// forecast.
    pub async fn words(&self, n: &Announcement, at: Time) -> String {
        self.parts(n, at).await.join(" ")
    }

    /// Does the same, with every headline of the news on its own.
    async fn parts(&self, n: &Announcement, at: Time) -> Vec<String> {
        let lang = voice_lang(&n.voice);
        let at = at.at(&self.zone());
        let day = t(&lang, DAYS[at.weekday().to_monday_zero_offset() as usize], &[]);
        let one = [Place { name: n.city.clone(), lat: n.lat, lon: n.lon, ..Default::default() }];
        let cities = if n.cities.is_empty() && !n.city.is_empty() { &one[..] } else { &n.cities[..] };
        // First of all: "It's 3:05 PM." is a sentence of its own.
        let mut text = n.text.replace("{station}", &self.st().name).replace("{time}", &spoken_time(&lang, &at)).replace("{day}", &day);
        if text.contains("{news}") {
            let news = self.app.news(n).await;
            if news.is_empty() {
                return vec![]; // a news bulletin without news is not worth the listeners' time
            }
            text = text.replace("{news}", &format!("{PART}{}{PART}", news.join(&PART.to_string())));
        }
        let forecast = n.text.contains("{degrees}") || n.text.contains("{sky}");
        let mut each: Vec<Vec<(&str, String)>> = vec![];
        for p in cities.iter().take(MAX_CITIES) {
            let mut r = vec![("{city}", p.name.clone())];
            if forecast {
                let Ok(w) = self.app.weather(p.lat, p.lon).await else { continue };
                r.extend([("{degrees}", w.degrees.to_string()), ("{sky}", t(&lang, w.sky, &[]))]);
            }
            each.push(r);
        }
        let mut out = String::new();
        let mut about = String::new(); // sentences on a city, one after the other
        let flush = |out: &mut String, about: &mut String| {
            if !about.is_empty() {
                for r in &each {
                    let said = r.iter().fold(about.clone(), |s, (k, v)| s.replace(k, v));
                    *out = format!("{} {said}", out.trim());
                }
                about.clear();
            }
        };
        for s in SENTENCE.find_iter(&text) {
            let s = s.as_str();
            if ["{degrees}", "{sky}", "{city}"].iter().any(|k| s.contains(k)) {
                about += s;
            } else {
                flush(&mut out, &mut about);
                out += s;
            }
        }
        flush(&mut out, &mut about);
        out.split(PART).map(|s| s.trim().to_string()).filter(|s| !s.is_empty()).collect()
    }
}

/// Says the time the way people do: "It's 3:05 PM", "Sono le 15 e 5".
pub fn spoken_time(lang: &str, at: &ZonedDateTime) -> String {
    let (h, m) = (at.hour(), at.minute());
    let id = match (h, m) {
        (1, 0) => "it_is_one_oclock",
        (1, _) => "it_is_one_minute",
        (_, 0) => "it_is_hour_oclock",
        _ => "it_is_hour_minute",
    };
    t(lang, id, &[("hour", h.to_string()), ("minute", m.to_string()), ("clock", at.strftime("%-I:%M %p").to_string())])
}

/// Turns the symbol of the forecast, such as "lightrainshowers_day", into the id of a description.
fn sky(s: &str) -> &'static str {
    const ALL: [(&str, &str); 10] = [
        ("thunder", "sky_thunderstorms"),
        ("sleet", "sky_sleet"),
        ("snow", "sky_snow"),
        ("lightrain", "sky_light_rain"),
        ("heavyrain", "sky_heavy_rain"),
        ("rain", "sky_rain"),
        ("fog", "sky_fog"),
        ("partlycloudy", "sky_partly_cloudy"),
        ("cloudy", "sky_cloudy"),
        ("fair", "sky_mostly_clear"),
    ];
    ALL.iter().find(|x| s.contains(x.0)).map_or("sky_clear", |x| x.1)
}

impl App {
    /// The forecast comes from the Norwegian Meteorological Institute: the whole world, free for everybody, no key.
    async fn weather(&self, lat: f64, lon: f64) -> Result<Weather> {
        let key = format!("?lat={lat:.2}&lon={lon:.2}");
        let mut skies = self.speech.skies.0.lock().await;
        let (seen, slow) = &mut *skies;
        if let Some(w) = seen.get(&key).filter(|w| w.at.ago() < 1200.0) {
            return Ok(w.clone());
        }
        if slow.ago() < 60.0 {
            return Err(other("the forecast does not answer")); // the next city would wait as long, and the voice would come too late
        }
        let began = Instant::now();
        let f = self.get_json(&format!("https://api.met.no/weatherapi/locationforecast/2.0/compact{key}"), Duration::from_secs(6)).await.inspect_err(|_| {
            if began.elapsed() >= Duration::from_secs(5) {
                *slow = Time::now();
            }
        })?;
        let l = f["properties"]["timeseries"].as_array().map_or(&[][..], |l| l);
        let time = |v: &Value| v["time"].as_str().and_then(Time::parse).unwrap_or_default();
        // The hour we are in: the last one that has begun.
        let i = l.iter().skip(1).take_while(|v| time(v) < Time::now()).count();
        let now = &l.get(i).ok_or_else(|| other("no forecast"))?["data"];
        let degrees = now["instant"]["details"]["air_temperature"].as_f64().unwrap_or(0.0).round() as i64;
        let w = Weather { degrees, sky: sky(now["next_1_hours"]["summary"]["symbol_code"].as_str().unwrap_or_default()), at: Time::now() };
        seen.insert(key, w.clone());
        Ok(w)
    }

    /// Looks for a city by name, on OpenStreetMap.
    pub async fn places(&self, name: &str, lang: &str) -> Result<Vec<Place>> {
        let q = [("q", name), ("format", "jsonv2"), ("limit", "6"), ("featureType", "settlement"), ("accept-language", lang)];
        let u = url::Url::parse_with_params("https://nominatim.openstreetmap.org/search", q).map_err(other)?;
        let l = self.get_json(u.as_str(), Duration::from_secs(10)).await?;
        let text = |v: &Value, k: &str| v[k].as_str().unwrap_or_default().to_string();
        let number = |v: &Value, k: &str| text(v, k).parse().unwrap_or(0.0);
        Ok(l.as_array()
            .into_iter()
            .flatten()
            .map(|v| Place { name: text(v, "name"), full: text(v, "display_name"), lat: number(v, "lat"), lon: number(v, "lon") })
            .collect())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn skies_and_hours() {
        assert_eq!(
            [sky("lightrainshowers_day"), sky("clearsky_day"), sky("partlycloudy_night"), sky("")],
            ["sky_light_rain", "sky_clear", "sky_partly_cloudy", "sky_clear"]
        );
        let at = |h| jiff::civil::date(2026, 12, 30).at(h, 5, 0, 0).in_tz("UTC").unwrap();
        base::i18n::load(std::path::Path::new(concat!(env!("CARGO_MANIFEST_DIR"), "/../../../locales")));
        assert_eq!([spoken_time("en", &at(1)), spoken_time("en", &at(15))], ["It's 1:05 AM.", "It's 3:05 PM."]);
    }
}
