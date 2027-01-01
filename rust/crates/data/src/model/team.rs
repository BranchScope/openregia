//! What the people around a station do together: the board, the practice studio, the consent of the guests, the page of the sponsors.

use super::*;

/// What they write to each other: something to do, something for the next shift, or something to remember. It can be about a track or an
/// episode, and it goes away with them.
#[record("board_items")]
pub struct BoardItem {
    pub id: i64,
    pub station_id: i64,
    /// todo, shift, note.
    pub kind: String,
    pub text: String,
    /// By when, YYYY-MM-DD. Empty: no hurry.
    pub day: String,
    /// Who has to act.
    pub user_id: Option<i64>,
    /// The same, for a DJ without an account.
    #[serde(rename = "dj_id")]
    pub streamer_id: Option<i64>,
    pub media_id: Option<i64>,
    pub episode_id: Option<i64>,
    /// 0: a DJ without an account.
    pub by_id: i64,
    pub by_name: String,
    pub done_at: Option<Time>,
    pub done_by: String,
    /// The day they were reminded of.
    #[serde(skip)]
    pub reminded: String,
    pub created_at: Time,
}

/// A show that nobody heard. It is only of who made it, and of who teaches.
#[record("practices")]
pub struct Practice {
    pub id: i64,
    pub station_id: i64,
    pub user_id: i64,
    /// Of who made it.
    pub name: String,
    /// measuring, ready or failed.
    pub state: String,
    pub length: f64,
    #[col(json)]
    pub tracks: Vec<PracticeTrack>,
    #[col(json)]
    pub report: Option<PracticeReport>,
    /// From who teaches.
    pub note: String,
    pub note_by: String,
    pub created_at: Time,
}

/// A track that could be heard, in seconds of the practice.
#[shape]
pub struct PracticeTrack {
    /// 0: a file of the computer of the DJ.
    pub media_id: i64,
    pub title: String,
    pub artist: String,
    pub from: f64,
    pub to: f64,
    /// Where the track was when it began to be heard.
    pub at: f64,
}

/// What was found in the sound.
#[shape]
pub struct PracticeReport {
    /// Seconds.
    pub talk: f64,
    /// How loud it was, in dBFS. 0 without a voice.
    pub voice: f64,
    /// How loud the voice was, and the rest, from 0 to 100: for the picture.
    pub voices: Vec<i64>,
    pub music: Vec<i64>,
    /// Tracks nobody knows where the singing starts in.
    pub unknown: i64,
    pub points: Vec<PracticePoint>,
}

/// Something to listen to again.
#[shape]
pub struct PracticePoint {
    /// low, loud, covered (by the music), sung (over the singing), silence; and just, when the voice ended right before the singing.
    pub kind: String,
    pub at: f64,
    pub r#for: f64,
    pub db: f64,
    pub title: String,
}

/// What the guests are asked before they come in a live show. Coming in means going live: that is not a question.
#[shape]
pub struct Consent {
    pub on: bool,
    /// Asked one by one: replay, podcast, clips.
    pub uses: Vec<String>,
    /// The words of the station, by language. Without, there is a usual text.
    pub texts: BTreeMap<String, String>,
    /// When it was first turned on: before that there are no answers to look for.
    pub since: Option<Time>,
}

/// What a guest answered, with the text they had before them.
#[record("guest_consents")]
pub struct GuestConsent {
    pub id: i64,
    #[serde(skip)]
    pub station_id: i64,
    pub created_at: Time,
    /// Not yet, for who calls on the phone: the host asks them.
    pub answered_at: Option<Time>,
    pub name: String,
    /// page, phone, voice.
    pub way: String,
    pub lang: String,
    pub text: String,
    #[col(json)]
    pub asked: Vec<String>,
    #[col(json)]
    pub agreed: Vec<String>,
    #[col(json)]
    pub withdrawn: BTreeMap<String, Time>,
    /// The live shows they were in.
    #[col(json)]
    pub sessions: Vec<i64>,
    /// The hash of what opens their own page.
    #[serde(skip)]
    pub code: String,
}

/// The page of a sponsor: an address with a key, where they send recordings, ask for days and hours and read how it goes.
#[record("sponsor_doors")]
pub struct SponsorDoor {
    pub id: i64,
    pub campaign_id: i64,
    pub station_id: i64,
    /// Where the answers go. Empty: only on the page.
    pub mail: String,
    /// Of who used the page last.
    pub locale: String,
    #[col(secret)]
    pub key: String,
    /// Of the key, to find it.
    pub hash: String,
    /// When somebody opened it last.
    pub seen_at: Option<Time>,
}

/// When a sponsor goes on air.
#[shape]
pub struct SponsorPlan {
    pub start_date: String,
    pub end_date: String,
    pub days: Vec<i64>,
    pub start_time: i64,
    pub end_time: i64,
    pub per_day: i64,
}

/// What a sponsor asks for: a recording to put on air, or other days and hours. Nothing changes without a yes.
#[record("sponsor_asks")]
pub struct SponsorAsk {
    pub id: i64,
    pub campaign_id: i64,
    #[serde(skip)]
    pub station_id: i64,
    /// draft, waiting, yes, no.
    pub state: String,
    /// Of the recording. Empty: it is about the days and the hours.
    pub name: String,
    pub length: f64,
    /// Of the recordings that play now, or together with them.
    pub instead: bool,
    #[col(json)]
    pub plan: Option<SponsorPlan>,
    pub note: String,
    pub answer: String,
    pub answered_at: Option<Time>,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub answered_by: String,
    pub created_at: Time,
}

/// Whether the server writes down by itself what is said in the recordings.
#[shape]
pub struct WordsHunt {
    /// Empty: no. once: those there are now. always: the new ones too.
    pub mode: String,
    pub precise: bool,
}
