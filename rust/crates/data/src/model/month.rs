use super::*;

/// Who receives the page of the month, and how.
#[record("month_posts")]
pub struct MonthPost {
    #[serde(skip)]
    pub id: i64,
    #[serde(skip)]
    pub station_id: i64,
    pub enabled: bool,
    #[col(json)]
    pub mails: Vec<String>,
    pub telegram: bool,
    /// Empty: the one of OpenRegia.
    pub locale: String,
    #[serde(skip)]
    #[col(secret)]
    pub key: String,
    /// Of the key of the private link, to find it.
    #[serde(skip)]
    pub hash: String,
    /// The last month that left by itself, "2026-12".
    #[serde(skip)]
    pub last: String,
}

/// How a sponsor sees their own version.
#[record("month_sponsors")]
pub struct MonthSponsor {
    pub id: i64,
    pub campaign_id: i64,
    pub station_id: i64,
    /// Where it goes. Empty: nowhere.
    pub mail: String,
    #[col(secret)]
    pub key: String,
    pub hash: String,
}

/// A month that is over, as it was counted: who listened is not kept forever.
#[record("month_pages")]
pub struct MonthPage {
    pub id: i64,
    pub station_id: i64,
    /// 0: the whole station.
    pub campaign_id: i64,
    pub month: String,
    #[col(json)]
    pub data: serde_json::Value,
    pub made_at: Time,
}

/// A page on its way to somebody, or arrived.
#[record("month_sents")]
pub struct MonthSent {
    pub id: i64,
    #[serde(skip)]
    pub station_id: i64,
    #[serde(skip)]
    pub month: String,
    pub campaign_id: i64,
    /// An address, or "telegram 5": a chat.
    pub dest: String,
    pub sent_at: Option<Time>,
    pub tries: i64,
    pub tried_at: Option<Time>,
    pub error: String,
}

/// What a track sounds like: the same recording is recognized by it, whatever the names say. The whole fingerprint is a file next to
/// the waveform, here there is what it takes to look for it among all the others.
#[record("media_sounds")]
pub struct MediaSound {
    #[col(key)]
    pub media_id: i64,
    pub marks: Vec<u8>,
    pub codec: String,
    pub kbps: i64,
    pub rate: i64,
    pub channels: i64,
    pub bits: i64,
    pub lossless: bool,
    /// kHz: up to where there is any sound.
    pub top: f64,
    pub compared: bool,
}

/// Two tracks that are the same recording, or two versions of a song. A has the lower number.
#[record("media_pairs")]
pub struct MediaPair {
    #[col(key)]
    pub a_id: i64,
    pub b_id: i64,
    /// The same recording.
    pub same: bool,
    /// Somebody said that they are not.
    pub apart: bool,
    /// Seconds of music that A does not have, at its ends,
    pub lacks: f64,
    /// and B.
    pub more: f64,
    /// Where they begin to differ, in seconds of A.
    pub odd: f64,
}
