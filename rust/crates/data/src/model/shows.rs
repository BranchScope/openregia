use super::*;

/// What people know as one program, whatever it is made of.
#[record("shows")]
pub struct Show {
    pub id: i64,
    pub station_id: i64,
    pub name: String,
    pub text: String,
    #[col(json)]
    pub hosts: Vec<String>,
    /// Its times are those of these playlists,
    #[col(json)]
    pub playlists: Vec<i64>,
    /// and of these DJs.
    #[col(json)]
    pub streamers: Vec<i64>,
    pub podcast_id: Option<i64>,
    /// Every new recording becomes an episode by itself.
    pub auto_publish: bool,
    /// People can ask to know when it starts.
    pub alerts: bool,
    pub is_enabled: bool,
    #[serde(rename = "art_updated_at")]
    pub art_at: i64,
    pub created_at: Time,
    #[serde(skip)]
    pub alerted_at: Option<Time>,
    /// Minutes before the start when the integrations announce it: 0 the usual 30, -1 never.
    pub announce: i64,
    /// The start already announced.
    #[serde(skip)]
    pub announced_for: Option<Time>,
    #[col(none)]
    pub art: String,
    /// In the next seven days.
    #[col(none)]
    pub times: i64,
    #[col(none)]
    pub next: Option<Time>,
    #[col(none)]
    pub followers: i64,
}

/// A browser that wants to know when some shows start. Nothing says whose it is.
#[record("push_subs")]
pub struct PushSub {
    pub id: i64,
    pub station_id: i64,
    pub endpoint: String,
    pub key: String,
    pub auth: String,
    #[col(json)]
    pub shows: Vec<i64>,
    /// The ones to be reminded of.
    #[col(json)]
    pub events: Vec<i64>,
    pub locale: String,
    pub created_at: Time,
}

/// A show that another radio may broadcast too.
#[record("given_shows")]
pub struct GivenShow {
    pub id: i64,
    pub station_id: i64,
    pub show_id: i64,
    #[serde(skip)]
    #[col(secret)]
    pub key: String,
    /// Of the key, to find it.
    #[serde(skip)]
    pub hash: String,
    /// The radio that takes it, as it says of itself.
    pub partner: String,
    pub page: String,
    pub listeners: i64,
    /// Over there, the last time it asked.
    pub on_air: bool,
    pub seen_at: Option<Time>,
    pub created_at: Time,
    #[col(none)]
    pub name: String,
    #[col(none)]
    pub link: String,
}

impl GivenShow {
    /// Marks the player of the radio that takes it, among those who listen.
    pub fn tag(&self) -> String {
        format!("shared-{}", self.id)
    }
}

/// A show of another radio that this one broadcasts, at the times decided over there.
#[record("taken_shows")]
pub struct TakenShow {
    pub id: i64,
    pub station_id: i64,
    #[serde(skip)]
    #[col(secret)]
    pub link: String,
    pub name: String,
    pub text: String,
    /// The other radio.
    pub from: String,
    pub page: String,
    #[serde(skip)]
    #[col(secret)]
    pub stream: String,
    #[col(json)]
    pub times: Vec<SharedTime>,
    pub is_enabled: bool,
    pub error: String,
    pub checked_at: Option<Time>,
    pub aired_at: Option<Time>,
    pub created_at: Time,
    #[col(none)]
    pub on_air: bool,
}

#[shape]
pub struct SharedTime {
    pub start: Time,
    pub end: Time,
}

#[record("podcasts")]
pub struct Podcast {
    pub id: i64,
    pub station_id: i64,
    pub storage_id: i64,
    pub guid: String,
    pub title: String,
    pub link: String,
    pub description: String,
    pub language: String,
    pub author: String,
    pub email: String,
    #[col(json)]
    pub categories: Vec<String>,
    pub explicit: bool,
    pub is_enabled: bool,
    /// manual, playlist
    pub source: String,
    pub playlist_id: Option<i64>,
    pub auto_publish: bool,
    /// The button on the page. Podcast apps download anyway.
    pub allow_download: bool,
    #[serde(rename = "art_updated_at")]
    pub art_at: i64,
    pub created_at: Time,
    #[col(none)]
    pub episodes: i64,
}

#[record("episodes")]
pub struct Episode {
    pub id: i64,
    pub podcast_id: i64,
    pub guid: String,
    pub title: String,
    pub link: String,
    pub description: String,
    pub season: i64,
    pub number: i64,
    pub explicit: bool,
    pub publish_at: Option<Time>,
    pub created_at: Time,
    pub media_path: String,
    pub media_name: String,
    pub mime: String,
    pub size: i64,
    pub length: f64,
    /// Episode taken from the library.
    pub media_id: Option<i64>,
    #[serde(rename = "art_updated_at")]
    pub art_at: i64,
    #[col(json)]
    pub chapters: Vec<Chapter>,
    /// The recording its sound was made from.
    #[serde(skip)]
    pub recording_id: Option<i64>,
    /// Without these pieces.
    #[serde(skip)]
    #[col(json)]
    pub cuts: Vec<Cut>,
    #[col(none)]
    pub is_published: bool,
}

/// A part of an episode: from a second on, until the next one.
#[shape]
pub struct Chapter {
    pub at: f64,
    pub title: String,
}

/// A show written down before it starts: what comes after what, for how long, and the words to read.
#[record("rundowns")]
pub struct Rundown {
    pub id: i64,
    pub station_id: i64,
    pub name: String,
    pub show_id: Option<i64>,
    pub starts_at: Option<Time>,
    #[col(json)]
    pub items: Vec<RundownItem>,
    /// Opens the prompter without an account.
    pub key: String,
    /// None: it is not on air.
    pub started_at: Option<Time>,
    #[col(name = "item")]
    pub index: i64,
    /// When the item on air began.
    pub since: Option<Time>,
    pub created_at: Time,
    pub updated_at: Time,
}

#[shape]
pub struct RundownItem {
    /// talk, track, guest, jingle, break
    pub kind: String,
    pub title: String,
    /// What the prompter shows.
    pub text: String,
    pub seconds: i64,
    pub media_id: i64,
    /// How long it lasted last time.
    pub took: f64,
}
