use super::*;

#[record("mounts")]
pub struct Mount {
    pub id: i64,
    pub station_id: i64,
    /// Such as radio.mp3.
    pub name: String,
    pub display_name: String,
    pub is_default: bool,
    pub is_visible: bool,
    /// mp3, aac, aacplus, ogg, opus, flac
    pub format: String,
    pub bitrate: i64,
    pub relay_url: String,
    pub custom_url: String,
    pub intro_path: String,
    pub max_listener_hours: i64,
    /// Empty as the station, plain nothing changes the music, ear its own.
    pub sound: String,
    #[col(json)]
    pub ear: Ear,
}

#[record("hls_streams")]
pub struct HlsStream {
    pub id: i64,
    pub station_id: i64,
    pub name: String,
    /// aac, aacplus
    pub format: String,
    pub bitrate: i64,
}

#[record("relays")]
pub struct Relay {
    pub id: i64,
    pub station_id: i64,
    pub display_name: String,
    /// icecast, shoutcast1, shoutcast2
    pub r#type: String,
    pub url: String,
    pub mount: String,
    pub admin_user: String,
    #[col(secret)]
    pub admin_password: String,
    pub is_visible: bool,
    pub enable_autodj: bool,
    pub source_host: String,
    pub source_port: i64,
    pub source_mount: String,
    pub source_user: String,
    #[col(secret)]
    pub source_password: String,
    pub format: String,
    pub bitrate: i64,
    pub is_public: bool,
    #[col(none)]
    pub listeners_total: i64,
    #[col(none)]
    pub listeners_unique: i64,
    #[col(none)]
    pub last_error: String,
}

#[record("storage_locations")]
pub struct StorageLocation {
    pub id: i64,
    /// media, recordings, podcasts, backup
    pub r#type: String,
    pub name: String,
    /// local, s3, sftp
    #[col(auto)]
    pub adapter: String,
    pub path: String,
    pub quota_bytes: i64,
    pub used_bytes: i64,
    /// What was deleted, and can still be put back.
    #[col(none)]
    pub bin_bytes: i64,
    /// Look for the same recordings: once, always. Empty: no.
    #[serde(skip)]
    pub doubles: String,
    /// Look for the files with something wrong: the same.
    #[serde(skip)]
    pub xray: String,
    /// Look for the missing details: the same.
    #[serde(skip)]
    pub details: String,
    /// Key of who wants the tracks recognized by their sound.
    #[serde(skip)]
    #[col(secret, name = "acoust_id")]
    pub acoust_id: String,
    /// Listen for where the singing starts: once, always. Empty: no.
    #[serde(skip)]
    pub singing: String,

    pub s3_endpoint: String,
    pub s3_region: String,
    pub s3_bucket: String,
    pub s3_access_key: String,
    #[serde(skip)]
    #[col(secret)]
    pub s3_secret_key: String,
    pub s3_path_style: bool,

    pub sftp_host: String,
    pub sftp_port: i64,
    pub sftp_user: String,
    #[serde(skip)]
    #[col(secret)]
    pub sftp_password: String,
    #[serde(skip)]
    #[col(secret)]
    pub sftp_key: String,
    pub sftp_host_key: String,

    /// Only written, never shown.
    #[serde(skip_serializing_if = "String::is_empty")]
    #[col(none)]
    pub secret_key: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    #[col(none)]
    pub password: String,
    #[col(none)]
    pub stations: i64,

    /// Everything is being moved to this storage.
    pub move_to: i64,
    /// Second copy, used when this storage does not respond.
    pub mirror_id: i64,
    pub mirror_at: Option<Time>,
    pub mirror_error: String,
    /// Progress of a copy under way.
    #[serde(skip_serializing_if = "is_none")]
    #[col(none)]
    pub transfer: Option<serde_json::Value>,
}
pub const STORE_MEDIA: &str = "media";
pub const STORE_RECORDINGS: &str = "recordings";
pub const STORE_PODCASTS: &str = "podcasts";
pub const STORE_BACKUP: &str = "backup";

#[record("webhooks")]
pub struct Webhook {
    pub id: i64,
    pub station_id: i64,
    pub name: String,
    pub r#type: String,
    pub is_enabled: bool,
    #[col(json)]
    pub triggers: Vec<String>,
    #[col(json, secret)]
    pub config: BTreeMap<String, String>,
    pub last_sent: Option<Time>,
    pub last_error: String,
}

#[record("sftp_users")]
pub struct SftpUser {
    pub id: i64,
    pub station_id: i64,
    pub username: String,
    #[serde(skip)]
    pub password_hash: String,
    pub public_keys: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    #[col(none)]
    pub password: String,
}

/// How the server did during five minutes.
#[record("vitals")]
pub struct Vital {
    #[col(key)]
    pub moment: Time,
    #[serde(skip)]
    pub samples: i64,
    /// Percent of the whole processor, on average.
    pub cpu: f64,
    /// The busiest ten seconds.
    pub cpu_max: f64,
    /// Percent of the processor that the provider gave to somebody else while it was needed here.
    pub stolen: f64,
    /// Percent.
    pub memory: f64,
    /// Frames of the video that were skipped.
    pub late: i64,
    /// Times the sound of a station stopped for a second or more, and for how many seconds.
    pub holes: i64,
    pub silent: f64,
    /// Listeners whose connection could not keep up.
    pub dropped: i64,
}
