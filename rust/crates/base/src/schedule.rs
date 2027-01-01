//! Works out when a time slot is active.
//!
//! Rules: times are in the station's time zone; a slot that ends before it starts crosses midnight and belongs to the day it
//! begins on; start equal to end means "start at that time, just once".

use crate::Time;
use jiff::civil::{Date, date};
use jiff::tz::{AmbiguousOffset, TimeZone};
use jiff::{ToSpan, ZonedDateTime};

/// The margin within which a "single time" slot can start, in seconds.
pub const POINT_WINDOW: f64 = 15.0 * 60.0;

/// What a slot says about when it is on.
pub trait Slot {
    /// HHMM.
    fn start_time(&self) -> i64;
    fn end_time(&self) -> i64;
    /// YYYY-MM-DD, or empty.
    fn start_date(&self) -> &str;
    fn end_date(&self) -> &str;
    /// 1 = Monday … 7 = Sunday. Empty: every day.
    fn days(&self) -> &[i64];
}

#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Occurrence {
    pub start: Time,
    pub end: Time,
    pub point: bool,
}

impl Occurrence {
    pub fn seconds(&self) -> f64 {
        self.end.since(self.start)
    }
}

/// The moment of a time of day. When the clocks change, an hour that is skipped is the moment of the change, and one that happens twice is
/// the first of the two.
pub fn moment(day: Date, hhmm: i64, zone: &TimeZone) -> Time {
    let t = day.at((hhmm / 100).clamp(0, 23) as i8, (hhmm % 100).clamp(0, 59) as i8, 0, 0);
    let t = zone.to_ambiguous_zoned_datetime(t);
    let skipped = matches!(t.offset(), AmbiguousOffset::Gap { .. });
    let Ok(z) = t.compatible() else { return Time::default() };
    match zone.preceding(z.timestamp()).next().filter(|_| skipped) {
        Some(change) => Time::from_millis(change.timestamp().as_millisecond()),
        None => Time::from(&z),
    }
}

/// 1 = Monday … 7 = Sunday.
pub fn weekday(day: Date) -> i64 {
    day.weekday().to_monday_one_offset() as i64
}

pub fn key(day: Date) -> String {
    day.to_string()
}

pub fn parse_day(s: &str) -> Option<Date> {
    s.parse().ok()
}

fn move_day(day: Date, n: i64) -> Date {
    day.checked_add(n.days()).unwrap_or(day)
}

/// The slot that begins on the given day, if any.
pub fn on_day(it: &impl Slot, day: Date, zone: &TimeZone) -> Option<Occurrence> {
    if !it.days().is_empty() && !it.days().contains(&weekday(day)) {
        return None;
    }
    let k = key(day);
    if !it.start_date().is_empty() && k.as_str() < it.start_date() || !it.end_date().is_empty() && k.as_str() > it.end_date() {
        return None;
    }
    let start = moment(day, it.start_time(), zone);
    if it.start_time() == it.end_time() {
        return Some(Occurrence { start, end: start.plus(POINT_WINDOW), point: true });
    }
    let last = if it.end_time() < it.start_time() { move_day(day, 1) } else { day };
    Some(Occurrence { start, end: moment(last, it.end_time(), zone), point: false })
}

/// The slot active at a moment.
pub fn current<'a, S: Slot>(items: &'a [S], now: &ZonedDateTime) -> Option<(&'a S, Occurrence)> {
    let (today, zone, at) = (now.date(), now.time_zone(), Time::from(now));
    items.iter().find_map(|it| [0, -1].into_iter().find_map(|d| on_day(it, move_day(today, d), zone).filter(|o| o.start <= at && at < o.end).map(|o| (it, o))))
}

pub fn active(items: &[impl Slot], now: &ZonedDateTime) -> bool {
    current(items, now).is_some()
}

/// Lists every slot that touches the interval from a moment to another, in order.
pub fn between<'a, S: Slot>(items: &'a [S], from: &ZonedDateTime, to: &ZonedDateTime) -> Vec<(&'a S, Occurrence)> {
    let zone = from.time_zone();
    let (a, b) = (Time::from(from), Time::from(to));
    let (mut day, last) = (move_day(from.date(), -1), move_day(to.date(), 1));
    let mut out = Vec::new();
    while day <= last && day < date(9999, 1, 1) {
        for it in items {
            if let Some(o) = on_day(it, day, zone).filter(|o| o.end > a && o.start < b) {
                out.push((it, o));
            }
        }
        day = move_day(day, 1);
    }
    out.sort_by_key(|(_, o)| o.start);
    out
}

#[cfg(test)]
mod tests {
    use super::*;
    use jiff::civil::DateTime;

    #[derive(Default)]
    struct It(i64, i64, &'static str, &'static str, &'static [i64]);
    impl Slot for It {
        fn start_time(&self) -> i64 {
            self.0
        }
        fn end_time(&self) -> i64 {
            self.1
        }
        fn start_date(&self) -> &str {
            self.2
        }
        fn end_date(&self) -> &str {
            self.3
        }
        fn days(&self) -> &[i64] {
            self.4
        }
    }

    fn rome(s: &str) -> ZonedDateTime {
        s.parse::<DateTime>().unwrap().in_tz("Europe/Rome").unwrap()
    }

    #[test]
    fn is_active() {
        let night = [It(2200, 200, "", "", &[5])]; // Friday night
        let day = [It(900, 1200, "", "", &[])];
        let point = [It(1800, 1800, "", "", &[])];
        let dated = [It(2300, 100, "2026-12-31", "2026-12-31", &[])];
        for (name, items, at, want) in [
            ("friday evening", &night, "2026-12-25 23:00", true),
            ("after midnight it is still friday's slot", &night, "2026-12-26 01:30", true),
            ("the night before is not friday", &night, "2026-12-25 01:30", false),
            ("over", &night, "2026-12-26 02:00", false),
            ("start included", &day, "2026-12-29 09:00", true),
            ("end excluded", &day, "2026-12-29 12:00", false),
            ("single time", &point, "2026-12-29 18:05", true),
            ("single time already past", &point, "2026-12-29 18:20", false),
            ("across New Year's Eve", &dated, "2027-01-01 00:30", true),
            ("New Year's Eve over", &dated, "2027-01-01 23:30", false),
        ] {
            assert_eq!(active(items, &rome(at)), want, "{name}");
        }
    }

    #[test]
    fn daylight_saving() {
        // March 28, 2027: at 2:00 the clock moves to 3:00. A 1-4 slot lasts two real hours.
        let zone = TimeZone::get("Europe/Rome").unwrap();
        let o = on_day(&It(100, 400, "", "", &[]), date(2027, 3, 28), &zone).unwrap();
        assert_eq!(o.seconds(), 7200.0);
        // A show of the hour that is skipped begins when the clocks jump, one of the hour that happens twice begins the first time.
        for (y, m, d, start, end, from, to) in [
            (2026, 3, 29, 215, 400, "01:00", "02:00"),
            (2026, 3, 29, 100, 230, "00:00", "01:00"),
            (2026, 3, 29, 200, 300, "01:00", "01:00"),
            (2026, 3, 29, 300, 500, "01:00", "03:00"),
            (2026, 10, 25, 200, 300, "00:00", "02:00"),
            (2026, 10, 25, 230, 400, "00:30", "03:00"),
            (2026, 10, 25, 100, 200, "23:00", "00:00"),
            (2026, 10, 25, 300, 400, "02:00", "03:00"),
            (2026, 6, 1, 200, 300, "00:00", "01:00"),
        ] {
            let o = on_day(&It(start, end, "", "", &[]), date(y, m, d), &zone).unwrap();
            let at = |t: Time| t.at(&TimeZone::UTC).strftime("%H:%M").to_string();
            assert_eq!((&*at(o.start), &*at(o.end)), (from, to), "{y}-{m}-{d} from {start} to {end}");
        }
    }

    #[test]
    fn touching_a_day() {
        let items = [It(2200, 200, "", "", &[])];
        assert_eq!(between(&items, &rome("2026-12-29 00:00"), &rome("2026-12-30 00:00")).len(), 2, "the one started the evening before and the evening's one");
    }
}
