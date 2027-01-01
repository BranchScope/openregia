use super::*;
use base::Piece;

#[record("stations")]
pub struct Station {
    pub id: i64,
    /// In the addresses of the control panel.
    #[col(uuid, auto)]
    pub uuid: String,
    pub name: String,
    pub short_name: String,
    pub description: String,
    pub genre: String,
    pub url: String,
    #[col(auto)]
    pub timezone: String,
    pub is_enabled: bool,
    pub created_at: Time,

    pub enable_public_page: bool,
    pub enable_requests: bool,
    /// Minutes before it airs.
    pub request_delay: i64,
    /// Minimum minutes since the last play.
    pub request_threshold: i64,
    pub enable_streamers: bool,
    /// Seconds of block after being kicked out.
    pub disconnect_ban: i64,
    pub enable_on_demand: bool,
    pub enable_on_demand_download: bool,
    /// How far back people can go while listening. 0: they cannot.
    pub back_minutes: i64,
    pub enable_hls: bool,
    pub enable_votes: bool,
    /// Listeners keep the tracks they like in a list of their own.
    pub enable_hearts: bool,
    /// The words of those who request a track, once approved, are for everybody.
    pub dedications: bool,
    /// No page with what went on air day by day.
    pub hide_days: bool,
    pub enable_messages: bool,
    /// Listeners can record what they want to say,
    pub enable_voice_messages: bool,
    /// and the server writes it down.
    pub transcribe_messages: bool,
    pub history_items: i64,
    pub max_listeners: i64,

    #[col(json)]
    pub broadcast: BroadcastConfig,
    #[col(json)]
    pub branding: Branding,
    #[col(json)]
    pub access: AccessRules,
    #[col(json)]
    pub recommend: Recommend,
    #[col(json)]
    pub video: VideoConfig,
    #[col(json)]
    pub next_vote: NextVote,
    #[col(json)]
    pub host: HostConfig,
    #[col(json)]
    pub chart: ChartConfig,
    #[col(json)]
    pub audition: AuditionConfig,
    /// These two have pages of their own.
    #[serde(skip)]
    #[col(json)]
    pub rotation: Rotation,
    #[serde(skip)]
    #[col(json)]
    pub energy: EnergyCurve,
    #[serde(skip)]
    #[col(json)]
    pub room: RoomConfig,
    #[serde(skip)]
    #[col(json)]
    pub words: WordsHunt,
    #[serde(skip)]
    #[col(json)]
    pub consent: Consent,
    #[col(json)]
    pub pronunciations: Vec<Pronunciation>,
    /// What it may take, decided by whoever manages the stations.
    #[col(json)]
    pub limits: StationLimits,
    /// A domain of its own, where its page is the first one.
    pub domain: String,
    /// Some ads change with the place.
    #[serde(skip)]
    pub local_ads: bool,
    /// It has a page of its own.
    #[serde(skip)]
    #[col(json)]
    pub alexa: Alexa,

    pub media_storage_id: i64,
    pub recordings_storage_id: i64,
    pub podcasts_storage_id: i64,

    pub fallback_path: String,
    /// Up to 1.x, what Liquidsoap used to talk to OpenRegia. Whoever goes back to 1.x needs them.
    #[serde(skip)]
    #[col(secret)]
    pub api_secret: String,
    #[serde(skip)]
    #[col(secret)]
    pub harbor_pass: String,

    #[col(none)]
    pub needs_restart: bool,
    #[col(none)]
    pub is_running: bool,
    /// There may be answers of the guests to look at.
    #[col(none)]
    pub asks_guests: bool,
}

/// The skill of a station, which its owner publishes with their own account at Amazon.
#[shape]
pub struct Alexa {
    pub enabled: bool,
    /// Given by Amazon: who calls has to say it.
    pub skill_id: String,
    /// What people say to open it.
    pub name: String,
    /// Of OpenRegia, such as "it".
    pub locale: String,
}

/// The fence around a station. 0: no limit. The listeners are in `max_listeners`, which 1.x has too.
#[shape]
pub struct StationLimits {
    pub space_gb: f64,
    /// Mbit/s to all its listeners together.
    pub bandwidth: i64,
    /// kbit/s of each address.
    pub bitrate: i64,
    /// Addresses and steps of the automatic quality.
    pub mounts: i64,
    /// Processors.
    pub cores: i64,
    /// MB for its process.
    pub memory: i64,
    pub no_lives: bool,
    /// It cannot have a TV.
    pub no_tv: bool,
}

/// How the synthetic voices say a word that they get wrong.
#[shape]
pub struct Pronunciation {
    pub word: String,
    pub say: String,
}

/// Lets the listeners choose the next track among some.
#[shape]
pub struct NextVote {
    pub enabled: bool,
    /// Where the choices come from. 0: all the tracks that can be requested.
    pub playlist_id: i64,
    /// Tracks between a vote and the next.
    pub every: i64,
    /// 2 to 4.
    pub choices: i64,
    /// Votes also arrive as comments of the live videos: 1, 2, 3.
    pub chat: bool,
    /// The live video shows it.
    pub video: bool,
}

/// The synthetic voice that talks between the tracks.
#[shape]
pub struct HostConfig {
    pub enabled: bool,
    pub voice: String,
    pub speed: f64,
    /// Tracks between a break and the next.
    pub every: i64,
    pub days: Vec<i64>,
    /// HHMM. The same as the end: all day.
    pub start_time: i64,
    pub end_time: i64,
    /// What has just played, what comes next, who asked for the track and why, the name of the station, the time.
    pub before: bool,
    pub after: bool,
    pub requests: bool,
    pub station: bool,
    pub clock: bool,
    /// Sentences of the station: one at each break, in turn.
    pub lines: Vec<String>,
    /// Seconds of its last words that go over the beginning of the next track.
    pub over: f64,
    /// Where somebody sings, its last word comes just before.
    pub vocals: bool,
}

/// How the live video of the station looks, and whether people can watch it on the public page.
#[shape]
pub struct VideoConfig {
    /// Without the bars that move with the music.
    pub still: bool,
    /// Do not show the video of the tracks that have one.
    pub no_clips: bool,
    pub hide_next: bool,
    /// Do not write the address of the station at the top.
    pub hide_address: bool,
    /// On the public page too.
    pub page: bool,
    /// Scrolling lyrics, for the tracks that have them.
    pub lyrics: bool,
    /// Look for the missing ones on LRCLIB.
    pub lyrics_online: bool,
    pub page_quality: String,
    /// Pictures a second, as in `LiveVideo`.
    pub page_frames: String,
    /// Where the pieces go: wide, tall, wide_lyrics and tall_lyrics, only those that were changed.
    pub layouts: BTreeMap<String, Vec<Piece>>,
    /// The server sends the video of the public page, instead of letting each device draw it.
    pub page_server: bool,
    /// The video of the live shows stays next to their recording.
    pub keep_shows: bool,
    pub show_quality: String,
    pub show_frames: String,
    /// The platforms get the same video, encoded once.
    pub one_video: bool,
}

impl VideoConfig {
    /// Where the video of the public page comes from. Both false: it is off.
    pub fn on_device(&self) -> bool {
        self.page && !self.page_server
    }

    pub fn from_server(&self) -> bool {
        self.page && self.page_server
    }
}

#[shape]
pub struct BroadcastConfig {
    /// none, normal, smart
    pub crossfade_type: String,
    pub crossfade_seconds: f64,
    pub queue_length: i64,
    /// Minutes.
    pub duplicate_window: i64,
    /// Seconds of reserve on the DJ's connection.
    pub dj_buffer: f64,
    /// Seconds of reserve sent to whoever connects.
    pub listen_buffer: f64,
    /// The qualities are encoded only while somebody listens.
    pub encode_on_demand: bool,
    /// Seconds without data before closing the live show.
    pub dj_timeout: i64,
    pub record_streams: bool,
    /// The host and each guest also on their own.
    pub record_voices: bool,
    /// A copy with a better sound: empty never, copy, use: in place of the recording.
    pub clean_recordings: String,
    pub live_message: String,
    /// The track that a live show interrupted: empty goes on from where it was, next leaves it there.
    pub after_live: String,
    /// none, soft, radio, voice, ear, stereotool
    pub processing: String,
    pub ear: Ear,
    /// Of the automatic quality, as in `Mount`.
    pub hls_sound: String,
    pub hls_ear: Ear,
    pub stereo_tool_library: String,
    pub stereo_tool_preset: String,
    pub stereo_tool_key: String,
    pub loudness_enabled: bool,
    pub loudness_target: f64,
    pub auto_cue: bool,
    /// 0: the alarm is off.
    pub silence_seconds: f64,
    pub silence_skip: bool,
    pub write_tags: bool,
    pub hls_segment: f64,
    pub hls_segments: i64,
    /// The automatic quality is heard about three seconds after the live moment.
    pub low_delay: bool,
    /// The station's own code for Liquidsoap, the engine of 1.x. It is kept, not run.
    pub custom_top: String,
    pub custom_before_fade: String,
    pub custom_before_live: String,
    pub custom_before_output: String,
    pub custom_bottom: String,
    pub recordings_keep_days: i64,
    /// How much the votes change the rotation, 0 (not at all) to 100.
    pub votes_weight: i64,
    /// Minutes between two sponsors that compete.
    pub ads_gap: i64,
}

impl BroadcastConfig {
    /// What a new station starts with.
    pub fn standard() -> Self {
        BroadcastConfig {
            crossfade_type: "normal".into(),
            crossfade_seconds: 3.0,
            queue_length: 4,
            duplicate_window: 120,
            dj_buffer: 1.0,
            listen_buffer: 2.0,
            dj_timeout: 15,
            record_streams: true,
            live_message: "Live".into(),
            processing: "none".into(),
            loudness_enabled: true,
            loudness_target: -16.0,
            auto_cue: true,
            silence_seconds: 20.0,
            write_tags: true,
            hls_segment: 4.0,
            hls_segments: 6,
            ads_gap: 30,
            ..Default::default()
        }
    }

    pub fn custom_code(&self) -> [&str; 5] {
        [&self.custom_top, &self.custom_before_fade, &self.custom_before_live, &self.custom_before_output, &self.custom_bottom]
    }
}

#[shape]
pub struct AccessRules {
    pub banned_ips: Vec<String>,
    pub allowed_ips: Vec<String>,
    pub banned_countries: Vec<String>,
    pub banned_agents: Vec<String>,
}

#[shape]
pub struct Branding {
    pub accent: String,
    pub default_art: String,
    pub background: String,
    pub logo: String,
    /// The picture of the app. Empty: the logo.
    pub app_icon: String,
    pub public_css: String,
    pub public_js: String,
    pub tagline: String,
    pub contacts: String,
    pub privacy: String,
    pub instagram: String,
    pub facebook: String,
    pub whatsapp: String,
    pub offline_message: String,
    /// An official theme, or the id of one of `themes`. Empty: classic.
    pub theme: String,
    pub themes: Vec<Theme>,
}

/// A look of the public page made by the station, starting from an official one.
#[shape]
pub struct Theme {
    pub id: String,
    pub name: String,
    /// The official theme its player comes from.
    pub look: String,
    /// Empty: the color of the station.
    pub accent: String,
    /// Empty: the colors of the look, light and dark.
    pub page: String,
    /// Empty: the ones of the look.
    pub font: String,
    pub corners: String,
    pub blocks: Vec<Block>,
}

/// A part of the public page below the player.
#[shape]
pub struct Block {
    pub id: String,
    pub kind: String,
    /// Next to another one, where there is room.
    pub half: bool,
    pub title: String,
    pub text: String,
    pub image: String,
    pub link: String,
}

/// The block of the public page that suggests other stations.
#[shape]
pub struct Recommend {
    pub enabled: bool,
    /// Empty: a standard title in the listener's language.
    pub title: String,
    /// bottom, top
    pub place: String,
    /// cards, list, banner
    pub style: String,
    /// Also say what is on air there.
    pub show_song: bool,
    /// A link to the main station at the top of the page.
    pub main_link: bool,
    pub stations: Vec<Recommended>,
}

#[shape]
pub struct Recommended {
    pub station_id: i64,
    pub text: String,
    /// always, on_air, live
    pub when: String,
    /// Empty: at any time.
    pub slots: Vec<ScheduleItem>,
}
