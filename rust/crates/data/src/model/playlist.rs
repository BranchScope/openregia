use super::*;

/// The kinds of playlist, where their music comes from, and in which order.
pub mod kind {
    pub const DEFAULT: &str = "default";
    pub const PER_SONGS: &str = "per_songs";
    pub const PER_MINUTES: &str = "per_minutes";
    pub const PER_HOUR: &str = "per_hour";
    pub const ADVANCED: &str = "advanced";
    pub const SONGS: &str = "songs";
    pub const REMOTE: &str = "remote";
    pub const GROUP: &str = "group";
    pub const SHUFFLE: &str = "shuffle";
    pub const RANDOM: &str = "random";
    pub const SEQUENTIAL: &str = "sequential";
}

#[record("playlists")]
pub struct Playlist {
    pub id: i64,
    pub station_id: i64,
    pub name: String,
    pub description: String,
    pub color: String,
    pub is_enabled: bool,
    pub r#type: String,
    pub source: String,
    #[col(name = "play_order")]
    pub order: String,
    pub weight: i64,
    pub per_songs: i64,
    pub per_minutes: i64,
    pub per_hour_minute: i64,
    pub is_jingle: bool,
    pub avoid_duplicates: bool,
    pub interrupt: bool,
    #[serde(rename = "include_in_requests")]
    pub in_requests: bool,
    #[serde(rename = "include_in_on_demand")]
    pub in_on_demand: bool,

    pub remote_url: String,
    /// stream, playlist
    pub remote_type: String,
    pub remote_buffer: f64,

    #[col(json)]
    pub members: Vec<GroupMember>,
    /// Tracks follow each other by tempo and key, on the beat.
    pub mix: bool,
    /// It fills by itself.
    #[col(json)]
    pub smart: SmartRules,

    #[serde(skip)]
    pub queue_reset_at: Time,
    pub created_at: Time,

    #[col(none)]
    pub schedule: Vec<ScheduleItem>,
    #[col(none)]
    pub folders: Vec<PlaylistFolder>,
    #[col(none)]
    pub num_songs: i64,
    #[col(none)]
    pub total_length: f64,
}

/// Choose the tracks of a playlist by what they are.
#[shape]
pub struct SmartRules {
    pub enabled: bool,
    /// One rule is enough. Otherwise all of them.
    pub any: bool,
    pub rules: Vec<SmartRule>,
    /// How many at most. 0: all.
    pub limit: i64,
    /// Which ones first, when there is a limit.
    pub sort: String,
}

#[shape]
pub struct SmartRule {
    pub field: String,
    pub op: String,
    pub value: String,
}

/// A slot of the lineup: "take `count` tracks from playlist X".
#[shape]
pub struct GroupMember {
    pub playlist_id: i64,
    pub count: i64,
}

#[record("playlist_media")]
pub struct PlaylistMedia {
    pub id: i64,
    pub playlist_id: i64,
    pub media_id: i64,
    /// Order chosen by the user.
    pub position: i64,
    /// Order of the current shuffled round.
    #[serde(skip)]
    pub shuffle_pos: i64,
    /// Still to be played in this round.
    pub pending: bool,
    /// Added by a linked folder.
    pub from_folder: bool,
    /// Added by the rules of the playlist.
    pub from_rules: bool,
    #[serde(skip_serializing_if = "is_none")]
    #[col(none)]
    pub media: Option<Media>,
}

#[record("playlist_folders")]
pub struct PlaylistFolder {
    pub id: i64,
    pub playlist_id: i64,
    pub path: String,
}

#[record("schedule_items")]
pub struct ScheduleItem {
    pub id: i64,
    #[serde(skip_serializing_if = "is_none")]
    pub playlist_id: Option<i64>,
    #[serde(skip_serializing_if = "is_none")]
    pub streamer_id: Option<i64>,
    /// HHMM.
    pub start_time: i64,
    pub end_time: i64,
    /// YYYY-MM-DD or empty.
    pub start_date: String,
    pub end_date: String,
    /// 1 Monday … 7 Sunday.
    #[col(json)]
    pub days: Vec<i64>,
    pub loop_once: bool,
}

/// An advertiser: its recordings play a number of times a day, spread over the hours it chose.
#[record("campaigns")]
pub struct Campaign {
    pub id: i64,
    pub station_id: i64,
    pub name: String,
    /// Two campaigns of the same sector keep their distance.
    pub sector: String,
    /// YYYY-MM-DD or empty.
    pub start_date: String,
    pub end_date: String,
    /// 1 Monday … 7 Sunday. Empty: every day.
    #[col(json)]
    pub days: Vec<i64>,
    /// HHMM. The same as the end: all day.
    pub start_time: i64,
    pub end_time: i64,
    pub per_day: i64,
    /// Media, one after the other.
    #[col(json)]
    pub spots: Vec<i64>,
    /// What who listens from some places hears in its place.
    #[col(json)]
    pub versions: Vec<CampaignVersion>,
    pub notes: String,
    pub is_enabled: bool,
    pub created_at: Time,
    /// Plays.
    #[col(none)]
    pub today: i64,
    #[col(none)]
    pub total: i64,
    #[col(none)]
    pub files: Vec<CampaignSpot>,
}

/// The ad of an area.
#[shape]
pub struct CampaignVersion {
    /// The area, or who pays for it.
    pub name: String,
    pub places: Vec<Place>,
    /// Around each place.
    pub km: i64,
    pub countries: Vec<String>,
    pub spots: Vec<i64>,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub files: Vec<CampaignSpot>,
}

/// Where somebody listens from, as far as it is known.
#[derive(Debug, Default, Clone, PartialEq)]
pub struct Spot {
    pub country: String,
    pub lat: f64,
    pub lon: f64,
}

impl Campaign {
    /// The version for who listens from a place: the nearest of those around a city, or else the one of the country.
    pub fn version_for(&self, s: &Spot) -> Option<usize> {
        let mut best = None;
        let mut far = f64::INFINITY;
        if s.lat != 0.0 || s.lon != 0.0 {
            for (i, v) in self.versions.iter().enumerate() {
                for p in &v.places {
                    let d = p.distance(s.lat, s.lon);
                    if d <= v.km as f64 && d < far {
                        (best, far) = (Some(i), d);
                    }
                }
            }
        }
        if best.is_none() && !s.country.is_empty() {
            best = self.versions.iter().position(|v| v.countries.contains(&s.country));
        }
        best
    }
}

#[shape]
pub struct CampaignSpot {
    pub id: i64,
    pub title: String,
    pub length: f64,
}

/// Something a synthetic voice says at a minute of the hour, such as the time and the weather.
#[record("announcements")]
pub struct Announcement {
    pub id: i64,
    pub station_id: i64,
    pub name: String,
    pub minute: i64,
    #[col(json)]
    pub days: Vec<i64>,
    /// HHMM. The same as the end: all day.
    pub start_time: i64,
    pub end_time: i64,
    pub voice: String,
    pub speed: f64,
    /// What to say, with {time}, {weather}, {station}.
    pub text: String,
    /// The first of `cities`, the only one up to 1.6.0.
    pub city: String,
    pub lat: f64,
    pub lon: f64,
    /// The weather of each, one after the other: see `places`.
    #[col(json)]
    pub cities: Vec<Place>,
    pub is_enabled: bool,
    /// Where {news} comes from: RSS or Atom.
    #[col(json)]
    pub feeds: Vec<String>,
    /// Headlines.
    pub news_count: i64,
    /// The first lines of each too, not only the title.
    pub news_more: bool,
    /// A jingle before the voice.
    pub intro_id: Option<i64>,
    /// Music under the voice.
    pub bed_id: Option<i64>,
}

#[shape]
pub struct Place {
    pub name: String,
    pub full: String,
    pub lat: f64,
    pub lon: f64,
}

impl Place {
    /// In kilometers, as the crow flies.
    pub fn distance(&self, lat: f64, lon: f64) -> f64 {
        let (a, b) = ((lat - self.lat).to_radians() / 2.0, (lon - self.lon).to_radians() / 2.0);
        let x = a.sin().powi(2) + self.lat.to_radians().cos() * lat.to_radians().cos() * b.sin().powi(2);
        2.0 * 6371.0 * x.sqrt().min(1.0).asin()
    }
}

impl Announcement {
    /// Fills `cities` for an announcement written by 1.6.0 or before.
    pub fn filled(mut self) -> Self {
        if self.cities.is_empty() && !self.city.is_empty() {
            self.cities = vec![Place { name: self.city.clone(), lat: self.lat, lon: self.lon, ..Default::default() }];
        }
        self
    }
}

/// A typical hour of the radio: what plays at which minute. It holds for the hours of the week it is given.
#[record("clocks")]
pub struct Clock {
    pub id: i64,
    pub station_id: i64,
    pub name: String,
    pub color: String,
    #[col(json)]
    pub slots: Vec<ClockSlot>,
    /// From 0, Monday at midnight, to 167, Sunday at 23.
    #[col(json)]
    pub hours: Vec<i64>,
    pub is_enabled: bool,
    pub created_at: Time,
}

#[shape]
pub struct ClockSlot {
    /// The minute.
    pub at: i64,
    /// playlist, announcement, or rotation: back to the playlists that always play
    pub r#do: String,
    pub playlist_id: i64,
    pub announce_id: i64,
    /// How many tracks. 0: until the next slot that goes on like this one.
    pub count: i64,
    /// On the dot, even in the middle of a track.
    pub sharp: bool,
}

impl base::schedule::Slot for ScheduleItem {
    fn start_time(&self) -> i64 {
        self.start_time
    }
    fn end_time(&self) -> i64 {
        self.end_time
    }
    fn start_date(&self) -> &str {
        &self.start_date
    }
    fn end_date(&self) -> &str {
        &self.end_date
    }
    fn days(&self) -> &[i64] {
        &self.days
    }
}
