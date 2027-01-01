use super::*;

#[record("media")]
pub struct Media {
    pub id: i64,
    pub storage_id: i64,
    pub unique_id: String,
    pub song_id: String,
    pub path: String,
    pub title: String,
    /// As people read it.
    pub artist: String,
    /// One by one: see `core::credits`.
    #[col(json)]
    pub artists: Vec<String>,
    pub album: String,
    pub genre: String,
    pub lyrics: String,
    pub isrc: String,
    pub year: String,
    pub label: String,
    pub composer: String,
    pub length: f64,
    pub size: i64,
    pub mtime: i64,
    pub uploaded_at: Time,
    #[serde(rename = "art_updated_at")]
    pub art_at: i64,
    pub has_video: bool,

    pub amplify: Option<f64>,
    pub cue_in: Option<f64>,
    pub cue_out: Option<f64>,
    pub fade_in: Option<f64>,
    pub fade_out: Option<f64>,
    /// The second where the next track starts.
    pub start_next: Option<f64>,
    /// Where the singing starts, put by hand. Negative: nobody sings.
    pub vocals: Option<f64>,

    pub loudness: Option<f64>,
    pub true_peak: Option<f64>,
    pub auto_cue_in: Option<f64>,
    pub auto_cue_out: Option<f64>,
    pub analyzed: bool,
    /// For those who mix or choose by tempo: measured only when a playlist needs it.
    pub bpm: f64,
    #[col(name = "music_key")]
    pub key: String,
    #[serde(skip)]
    #[col(json)]
    pub beats: MediaBeats,
    #[serde(skip)]
    pub measured: bool,

    #[serde(rename = "custom_fields")]
    #[col(json)]
    pub custom: BTreeMap<String, String>,
    #[col(none)]
    pub playlists: Vec<PlaylistRef>,
    /// Kinds of what is wrong in the file.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    #[col(none)]
    pub faults: Vec<String>,
}

/// Where the beats of a track are at its two ends.
#[shape]
pub struct MediaBeats {
    pub r#in: f64,
    pub in_period: f64,
    pub out: f64,
    pub out_period: f64,
    pub out_end: f64,
    pub steady: bool,
}

#[shape]
pub struct PlaylistRef {
    pub id: i64,
    pub name: String,
}

#[record("unprocessable_media")]
pub struct UnprocessableMedia {
    pub id: i64,
    pub storage_id: i64,
    pub path: String,
    pub mtime: i64,
    pub error: String,
    pub created_at: Time,
}

#[record("custom_fields")]
pub struct CustomField {
    pub id: i64,
    pub name: String,
    pub short_name: String,
    /// File tag to take the value from.
    pub auto_tag: String,
}

/// The lyrics found for a track, with their times. Empty text: looked for, not found.
#[record("track_lyrics")]
pub struct TrackLyrics {
    #[col(key)]
    pub media_id: i64,
    pub song_id: String,
    pub text: String,
    pub checked_at: Time,
}

/// A place where the stations look for music they do not have yet.
#[record("music_sources")]
pub struct MusicSource {
    pub id: i64,
    /// youtube, jamendo, subsonic
    pub kind: String,
    pub name: String,
    pub address: String,
    #[col(name = "username")]
    pub user: String,
    /// Or the key.
    #[col(secret)]
    pub password: String,
    pub is_enabled: bool,
    /// Another computer takes the songs and sends them here.
    pub away: bool,
    /// When that computer last asked for work.
    #[col(none)]
    pub seen: Option<Time>,
}

/// A song that was chosen outside, until it is in the library.
#[record("fetches")]
pub struct Fetch {
    pub id: i64,
    pub station_id: i64,
    pub source_id: i64,
    /// What the source calls it.
    pub r#ref: String,
    pub title: String,
    #[col(json)]
    pub artists: Vec<String>,
    pub album: String,
    pub cover: String,
    pub seconds: f64,
    pub folder: String,
    pub playlist_id: Option<i64>,
    /// 320 kbit/s, instead of the file as it is.
    pub mp3: bool,
    /// waiting, taking, ready, error
    pub status: String,
    pub error: String,
    pub media_id: Option<i64>,
    pub created_at: Time,
    /// When somebody started to work on it.
    #[serde(skip)]
    pub taken_at: Option<Time>,
}
