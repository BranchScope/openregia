//! A moment, as PostgreSQL keeps it: microseconds. Written in JSON the way Go does, so the pages see no difference.

use bytes::{BufMut, BytesMut};
use jiff::{Timestamp, ZonedDateTime, tz::TimeZone};
use postgres_types::{FromSql, IsNull, ToSql, Type};
use serde::{Deserialize, Deserializer, Serialize, Serializer};
use std::fmt;
use std::ops::{Add, Sub};
use std::time::{Duration, SystemTime, UNIX_EPOCH};

/// Microseconds since 1970, in UTC.
#[derive(Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub struct Time(pub i64);

/// Seconds since 1970.
pub fn unix() -> i64 {
    Time::now().0.div_euclid(1_000_000)
}

pub fn seconds(s: f64) -> Duration {
    Duration::from_secs_f64(s.max(0.0))
}

impl Time {
    /// No moment at all: the year 1, as Go writes it.
    pub const ZERO: Time = Time(-62_135_596_800_000_000);
    const Y2000: i64 = 946_684_800_000_000;

    pub fn now() -> Time {
        let d = SystemTime::now().duration_since(UNIX_EPOCH).unwrap_or_default();
        Time(d.as_micros() as i64)
    }

    pub fn is_zero(self) -> bool {
        self == Time::ZERO
    }

    pub fn from_unix(s: i64) -> Time {
        Time(s * 1_000_000)
    }

    pub fn from_millis(ms: i64) -> Time {
        Time(ms * 1000)
    }

    pub fn unix(self) -> i64 {
        self.0.div_euclid(1_000_000)
    }

    pub fn millis(self) -> i64 {
        self.0.div_euclid(1000)
    }

    /// Seconds from another moment to this one: negative if it comes first.
    pub fn since(self, before: Time) -> f64 {
        (self.0 - before.0) as f64 / 1e6
    }

    /// Seconds from this moment to now.
    pub fn ago(self) -> f64 {
        Time::now().since(self)
    }

    /// Moved by some seconds, backwards if negative.
    /// Since 1970.
    pub fn micros(self) -> i64 {
        self.0
    }

    pub fn plus(self, seconds: f64) -> Time {
        Time(self.0 + (seconds * 1e6).round() as i64)
    }

    pub fn days(self, n: i64) -> Time {
        Time(self.0 + n * 86_400_000_000)
    }

    pub fn stamp(self) -> Timestamp {
        Timestamp::from_microsecond(self.0).unwrap_or(Timestamp::UNIX_EPOCH)
    }

    pub fn at(self, zone: &TimeZone) -> ZonedDateTime {
        self.stamp().to_zoned_datetime(zone.clone())
    }

    pub fn utc(self) -> ZonedDateTime {
        self.at(&TimeZone::UTC)
    }

    pub fn parse(s: &str) -> Option<Time> {
        s.parse::<Timestamp>().ok().map(Time::from)
    }

    /// Reads a date written by a web server.
    pub fn from_http(s: &str) -> Option<Time> {
        jiff::fmt::rfc2822::DateTimeParser::new().relaxed_weekday(true).parse_timestamp(s).ok().map(Time::from)
    }

    /// The way web servers write a date.
    pub fn http(self) -> String {
        self.utc().strftime("%a, %d %b %Y %H:%M:%S GMT").to_string()
    }
}

impl Default for Time {
    fn default() -> Self {
        Time::ZERO
    }
}

impl From<Timestamp> for Time {
    fn from(t: Timestamp) -> Self {
        Time(t.as_microsecond())
    }
}

impl From<&ZonedDateTime> for Time {
    fn from(t: &ZonedDateTime) -> Self {
        Time(t.timestamp().as_microsecond())
    }
}

impl From<SystemTime> for Time {
    fn from(t: SystemTime) -> Self {
        Time(t.duration_since(UNIX_EPOCH).unwrap_or_default().as_micros() as i64)
    }
}

impl Add<Duration> for Time {
    type Output = Time;
    fn add(self, d: Duration) -> Time {
        Time(self.0 + d.as_micros() as i64)
    }
}

impl Sub<Duration> for Time {
    type Output = Time;
    fn sub(self, d: Duration) -> Time {
        Time(self.0 - d.as_micros() as i64)
    }
}

impl fmt::Display for Time {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        if self.is_zero() {
            return f.write_str("0001-01-01T00:00:00Z");
        }
        let z = self.utc();
        write!(f, "{}", z.strftime("%Y-%m-%dT%H:%M:%S"))?;
        let us = self.0.rem_euclid(1_000_000);
        if us != 0 {
            let s = format!("{us:06}");
            write!(f, ".{}", s.trim_end_matches('0'))?;
        }
        f.write_str("Z")
    }
}

impl fmt::Debug for Time {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        fmt::Display::fmt(self, f)
    }
}

/// A moment told with the time of a place, as a clock on the wall there shows it.
#[derive(Clone, Debug)]
pub struct OnWall(pub Time, pub TimeZone);

impl Default for OnWall {
    fn default() -> OnWall {
        OnWall(Time::ZERO, TimeZone::UTC)
    }
}

impl std::ops::Deref for OnWall {
    type Target = Time;
    fn deref(&self) -> &Time {
        &self.0
    }
}

impl Serialize for OnWall {
    fn serialize<S: Serializer>(&self, s: S) -> Result<S::Ok, S::Error> {
        let z = self.0.at(&self.1);
        if z.offset().seconds() == 0 { self.0.serialize(s) } else { s.collect_str(&z.strftime("%Y-%m-%dT%H:%M:%S%:z")) }
    }
}

impl Serialize for Time {
    fn serialize<S: Serializer>(&self, s: S) -> Result<S::Ok, S::Error> {
        s.collect_str(self)
    }
}

impl<'de> Deserialize<'de> for Time {
    fn deserialize<D: Deserializer<'de>>(d: D) -> Result<Self, D::Error> {
        let s = std::borrow::Cow::<str>::deserialize(d)?;
        if s.starts_with("0001-01-01T00:00:00") {
            return Ok(Time::ZERO);
        }
        Time::parse(&s).ok_or_else(|| serde::de::Error::custom("not a moment"))
    }
}

impl<'a> FromSql<'a> for Time {
    fn from_sql(_: &Type, raw: &'a [u8]) -> Result<Self, Box<dyn std::error::Error + Sync + Send>> {
        Ok(Time(i64::from_be_bytes(raw.try_into()?).saturating_add(Time::Y2000)))
    }
    fn accepts(ty: &Type) -> bool {
        matches!(*ty, Type::TIMESTAMPTZ | Type::TIMESTAMP)
    }
}

impl ToSql for Time {
    fn to_sql(&self, _: &Type, out: &mut BytesMut) -> Result<IsNull, Box<dyn std::error::Error + Sync + Send>> {
        out.put_i64(self.0 - Time::Y2000);
        Ok(IsNull::No)
    }
    fn accepts(ty: &Type) -> bool {
        matches!(*ty, Type::TIMESTAMPTZ | Type::TIMESTAMP)
    }
    postgres_types::to_sql_checked!();
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn as_go_writes_it() {
        for (us, want) in [
            (Time::ZERO.0, "0001-01-01T00:00:00Z"),
            (0, "1970-01-01T00:00:00Z"),
            (1_798_740_123_450_000, "2026-12-31T18:02:03.45Z"),
            (1_798_740_123_000_001, "2026-12-31T18:02:03.000001Z"),
        ] {
            assert_eq!(Time(us).to_string(), want);
            assert_eq!(serde_json::from_str::<Time>(&format!("{want:?}")).unwrap(), Time(us));
        }
        assert_eq!(Time::parse("2026-12-31T19:02:03+01:00"), Some(Time(1_798_740_123_000_000)));
        assert_eq!(Time(1_798_740_123_000_000).http(), "Thu, 31 Dec 2026 18:02:03 GMT");
    }
}
