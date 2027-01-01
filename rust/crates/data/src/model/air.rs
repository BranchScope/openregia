use super::*;

#[record("queue_items")]
pub struct QueueItem {
    pub id: i64,
    pub station_id: i64,
    pub position: i64,
    pub media_id: Option<i64>,
    pub playlist_id: Option<i64>,
    pub request_id: Option<i64>,
    pub campaign_id: Option<i64>,
    pub announce_id: Option<i64>,
    /// The voice of a listener.
    pub message_id: Option<i64>,
    /// The synthetic voice that presents the tracks.
    pub host: bool,
    /// Words for that voice, already written.
    #[col(json)]
    pub says: Option<Spoken>,
    #[serde(skip)]
    pub uri: String,
    pub song_id: String,
    pub title: String,
    pub artist: String,
    pub album: String,
    pub duration: f64,
    /// Chosen by a person: never regenerate it.
    pub manual: bool,
    pub is_jingle: bool,
    /// Already handed to the station.
    pub sent: bool,
    pub play_at: Time,
    pub created_at: Time,
    #[col(none)]
    pub source: String,
    #[col(json)]
    pub log: Vec<String>,
    /// Tracks of the same lineup block: they always stay together.
    pub block: String,
    #[serde(skip)]
    pub sent_at: Option<Time>,
}

/// A text for the synthetic voice, waiting in the queue.
#[shape]
pub struct Spoken {
    pub voice: String,
    pub speed: f64,
    pub text: String,
}

#[record("song_histories")]
pub struct SongHistory {
    pub id: i64,
    pub station_id: i64,
    pub started_at: Time,
    pub ended_at: Option<Time>,
    pub song_id: String,
    pub media_id: Option<i64>,
    pub playlist_id: Option<i64>,
    pub streamer_id: Option<i64>,
    pub request_id: Option<i64>,
    pub campaign_id: Option<i64>,
    pub announce_id: Option<i64>,
    pub host: bool,
    /// The show and the radio it came from, when it is another one.
    pub relayed: String,
    pub title: String,
    pub artist: String,
    pub album: String,
    pub duration: f64,
    pub listeners_start: i64,
    pub listeners_end: i64,
    #[serde(rename = "unique_listeners")]
    #[col(name = "unique_listeners")]
    pub unique: i64,
    pub delta: i64,
    pub visible: bool,
    /// Seconds listened, added up over everyone. None until the track is over.
    #[serde(rename = "listen_seconds")]
    #[col(name = "listen_seconds")]
    pub listened: Option<f64>,
    /// It was on air from a backpack, and not here.
    #[serde(skip)]
    pub away: bool,
    /// How many heard each version of an ad.
    #[serde(skip_serializing_if = "Option::is_none")]
    #[col(json)]
    pub areas: Option<std::collections::BTreeMap<String, i64>>,
}

#[record("song_requests")]
pub struct SongRequest {
    pub id: i64,
    pub station_id: i64,
    pub media_id: i64,
    #[serde(skip)]
    pub ip_hash: String,
    pub name: String,
    pub message: String,
    /// Everybody can read the message. None: nobody decided yet.
    pub approved: Option<bool>,
    /// Somebody of the station said yes: only then it joins the queue.
    pub accepted: bool,
    pub created_at: Time,
    pub played_at: Option<Time>,
    #[col(none)]
    pub media: Option<Media>,
}

#[record("song_votes")]
pub struct SongVote {
    pub id: i64,
    pub station_id: i64,
    pub song_id: String,
    #[serde(skip)]
    pub ip_hash: String,
    pub value: i64,
    pub title: String,
    pub artist: String,
    pub created_at: Time,
}

/// A button of the studio that plays a jingle or an effect over everything else.
#[record("pads")]
pub struct Pad {
    pub id: i64,
    pub station_id: i64,
    pub media_id: i64,
    /// Empty: the title of the track.
    pub label: String,
    pub color: String,
    /// once, loop (until it is pressed again) or hold (while it is pressed)
    pub mode: String,
    pub volume: f64,
    /// Lowers the music while it plays.
    pub duck: bool,
    /// Of a controller: 1 to 128 its keys, then its other buttons. 0 without.
    pub midi: i64,
    pub position: i64,
}

#[record("studio_messages")]
pub struct StudioMessage {
    pub id: i64,
    pub station_id: i64,
    pub name: String,
    pub text: String,
    pub is_read: bool,
    #[serde(skip)]
    pub ip_hash: String,
    pub created_at: Time,
    /// Seconds, when it is a recorded voice.
    pub length: f64,
    /// The server is writing down what it says.
    pub writing: bool,
    pub aired_at: Option<Time>,
}

#[record("streamers")]
pub struct Streamer {
    pub id: i64,
    pub station_id: i64,
    pub username: String,
    #[serde(skip)]
    pub password_hash: String,
    pub display_name: String,
    pub comments: String,
    pub is_active: bool,
    pub enforce_schedule: bool,
    pub blocked_until: Option<Time>,
    #[serde(rename = "art_updated_at")]
    pub art_at: i64,
    /// Before a shift, on Telegram. 0: never.
    pub remind_minutes: i64,
    /// The start of the last shift they were reminded of.
    #[serde(skip)]
    pub reminded_at: Option<Time>,
    #[col(none)]
    pub schedule: Vec<ScheduleItem>,
    #[serde(skip_serializing_if = "String::is_empty")]
    #[col(none)]
    pub password: String,
}

#[record("live_sessions")]
pub struct LiveSession {
    pub id: i64,
    pub station_id: i64,
    /// 0: the radio in the backpack.
    #[col(link)]
    pub streamer_id: i64,
    pub started_at: Time,
    pub ended_at: Option<Time>,
    pub recording_path: String,
    pub recording_size: i64,
    /// The copy without the pieces taken out.
    pub edited_path: String,
    pub edited_size: i64,
    pub edited_length: f64,
    #[serde(skip)]
    #[col(json)]
    pub cuts: Vec<Cut>,
    pub video_path: String,
    pub video_size: i64,
    /// Each person on their own, in one archive.
    pub voices_path: String,
    pub voices_size: i64,
    pub client: String,
    /// The name of a DJ who was deleted: the recordings can stay.
    pub host: String,
    /// The episode made out of the recording.
    pub episode_id: Option<i64>,
    #[serde(skip_serializing_if = "is_zero")]
    #[col(none)]
    pub podcast_id: i64,
    /// The copy with a better sound.
    pub clean_path: String,
    pub clean_size: i64,
    /// voices: made from each voice on its own. mix: from the recording alone
    pub clean_way: String,
    /// waiting, working, error
    pub clean_state: String,
    #[serde(skip)]
    pub clean_error: String,
    /// It stands in for the recording, wherever this is used.
    pub clean_used: bool,
    /// The podcasts and the automations wait for it.
    #[serde(skip)]
    pub clean_first: bool,
    #[serde(skip_serializing_if = "is_none")]
    #[col(none)]
    pub streamer: Option<Streamer>,
}

impl LiveSession {
    /// Who was live.
    pub fn who(&self) -> &str {
        self.streamer.as_ref().map_or(&self.host, |s| if s.display_name.is_empty() { &s.username } else { &s.display_name })
    }

    /// The file to use for a show: the recording or its cleaned copy, as the station wants.
    pub fn sound(&self) -> &str {
        if self.clean_used && !self.clean_path.is_empty() { &self.clean_path } else { &self.recording_path }
    }
}

/// A piece of a recording that is taken out: from which second to which.
pub type Cut = [f64; 2];

/// A turn of a DJ that somebody else has to take, or took. The usual times of the week stay as they are.
#[record("shifts")]
pub struct Shift {
    pub id: i64,
    pub station_id: i64,
    /// Who cannot make it.
    pub streamer_id: i64,
    pub start: Time,
    #[col(name = "until")]
    pub end: Time,
    pub note: String,
    pub taken_by: Option<i64>,
    pub created_at: Time,
}

/// A DJ who gets reminders on Telegram.
#[record("dj_chats")]
pub struct DjChat {
    pub id: i64,
    pub station_id: i64,
    pub streamer_id: i64,
    pub chat_id: i64,
    pub locale: String,
    pub created_at: Time,
}

/// Lets a video program, such as OBS, go live as a DJ with its own sound and pictures.
#[record("feeds")]
pub struct Feed {
    #[serde(skip)]
    pub id: i64,
    #[serde(skip)]
    pub station_id: i64,
    #[serde(skip)]
    pub streamer_id: i64,
    #[col(secret)]
    pub key: String,
    #[serde(skip)]
    pub key_hash: String,
    /// The picture goes on as it comes, without the name of who is on air.
    pub bare: bool,
}

/// The VoIP number of a station: whoever calls it ends up among the guests of the live show.
#[record("phone_lines")]
pub struct PhoneLine {
    #[serde(skip)]
    pub id: i64,
    #[serde(skip)]
    pub station_id: i64,
    pub is_enabled: bool,
    /// The one to say on air.
    pub number: String,
    pub server: String,
    /// udp, tcp, tls
    pub transport: String,
    #[col(name = "username")]
    pub user: String,
    /// Only if the provider wants another name for the password.
    pub login: String,
    #[col(secret)]
    pub password: String,
    #[col(json)]
    pub blocked: Vec<String>,
    /// Who hides their number.
    pub refuse_anon: bool,
}

/// Does something by itself when something happens.
#[record("automations")]
pub struct Automation {
    pub id: i64,
    pub station_id: i64,
    pub name: String,
    pub is_enabled: bool,
    #[col(name = "trigger")]
    pub when: String,
    /// For "listeners": this many, or more.
    pub listeners: i64,
    /// For "clock": HHMM.
    pub clock: i64,
    #[col(json)]
    pub days: Vec<i64>,
    /// Minutes that must pass before it runs again.
    pub pause: i64,
    #[col(json)]
    pub then: Vec<AutoStep>,
    pub last_run: Option<Time>,
    pub last_error: String,
}

/// One of the things an automation does, in order.
#[shape]
pub struct AutoStep {
    pub r#do: String,
    /// Of what it acts on.
    pub id: i64,
    /// To write.
    pub text: String,
    /// After the track, not over it.
    pub next: bool,
    /// Seconds, for "wait".
    pub wait: i64,
}

/// Wakes a listener up with the radio.
#[record("alarms")]
pub struct Alarm {
    pub id: i64,
    pub station_id: i64,
    pub endpoint: String,
    pub key: String,
    pub auth: String,
    pub locale: String,
    /// HHMM.
    pub clock: i64,
    /// Empty: once.
    #[col(json)]
    pub days: Vec<i64>,
    pub timezone: String,
    pub rang: Option<Time>,
    pub created_at: Time,
}
