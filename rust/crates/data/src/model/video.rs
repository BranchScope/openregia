use super::*;

/// A platform where the station goes live with a video: YouTube, Twitch, Instagram...
#[record("live_videos")]
pub struct LiveVideo {
    pub id: i64,
    pub station_id: i64,
    pub name: String,
    pub platform: String,
    /// What goes there: tv, or the video of the radio when empty.
    pub source: String,
    /// Only when the platform gives a different one to everybody.
    #[col(secret)]
    pub address: String,
    #[col(secret)]
    pub key: String,
    /// horizontal, vertical
    pub shape: String,
    /// 2160 to 360
    pub quality: String,
    /// Pictures a second: 50, 60, auto. Empty: 30.
    pub frames: String,
    /// hevc, av1: a computer makes them. Empty: H.264.
    pub codec: String,
    /// With the station's one video for several platforms: yes, no. Empty: as usual for the platform.
    pub together: String,
    pub is_enabled: bool,
    /// What it takes to ask the platform how many people are watching. Optional.
    pub channel: String,
    pub app_id: String,
    #[col(secret)]
    pub app_secret: String,
    /// off, connecting, on_air, error
    #[col(none)]
    pub status: String,
    #[col(none)]
    pub error: String,
    #[col(none)]
    pub since: Option<Time>,
    /// Why H.264 goes out in place of that codec: see `video::State`.
    #[col(none)]
    pub instead: String,
    #[col(none)]
    pub viewers: Option<i64>,
    /// Why the viewers are not known.
    #[col(none)]
    pub uncounted: String,
}

/// How many people followed the station on another platform, during five minutes.
#[record("viewer_samples")]
pub struct ViewerSample {
    pub id: i64,
    pub station_id: i64,
    /// live, call, all (everybody, listeners of the station included)
    pub kind: String,
    pub ref_id: i64,
    pub moment: Time,
    pub platform: String,
    /// It stays readable after the live or the call has been deleted.
    pub name: String,
    pub max: i64,
    pub avg: f64,
    /// One a minute.
    pub samples: i64,
}

/// A short video for social media, cut from the recording of a show.
#[record("clips")]
pub struct Clip {
    pub id: i64,
    pub station_id: i64,
    pub session_id: i64,
    pub title: String,
    /// Seconds of the recording.
    #[col(name = "from_sec")]
    pub from: f64,
    #[col(name = "to_sec")]
    pub to: f64,
    /// tall, wide
    pub shape: String,
    /// waiting, working, ready, error
    pub status: String,
    pub progress: f64,
    pub error: String,
    pub size: i64,
    pub created_at: Time,
}

/// One that makes the live videos of the station in place of the server.
#[record("computers")]
pub struct Computer {
    pub id: i64,
    pub station_id: i64,
    pub name: String,
    /// Mbit/s its line can send. 0: all it needs.
    pub upload: i64,
    pub is_enabled: bool,
    #[serde(skip)]
    pub key_hash: String,
    #[serde(skip)]
    #[col(secret)]
    pub key: String,
    pub system: String,
    /// The graphics card, as it calls itself.
    pub card: String,
    /// What it encodes with.
    pub codec: String,
    pub seen_at: Option<Time>,
    pub created_at: Time,
    #[col(none)]
    pub online: bool,
    /// Videos it is making right now.
    #[col(none)]
    pub works: i64,
    /// kbps that arrive from it, and that go there.
    #[col(none)]
    pub up: i64,
    #[col(none)]
    pub down: i64,
    /// 1080p60 and the like.
    #[col(none)]
    pub makes: Vec<String>,
    /// hevc, av1: what it can make besides H.264.
    #[col(none)]
    pub newer: Vec<String>,
}
