use super::*;

#[record("listeners")]
pub struct Listener {
    pub id: i64,
    pub station_id: i64,
    pub mount: String,
    /// stream, hls
    pub kind: String,
    pub ip: String,
    pub hash: String,
    pub user_agent: String,
    pub client: String,
    pub os: String,
    /// desktop, mobile, bot, other
    pub device: String,
    pub country: String,
    pub region: String,
    pub city: String,
    pub lat: f64,
    pub lon: f64,
    pub started_at: Time,
    pub ended_at: Option<Time>,
    pub bytes: i64,
    #[col(none)]
    pub seconds: f64,
}

#[record("analytics")]
pub struct Analytics {
    #[serde(skip)]
    pub id: i64,
    /// 0: all of them.
    pub station_id: i64,
    /// hour, day
    pub period: String,
    pub moment: Time,
    pub min: i64,
    pub max: i64,
    pub avg: f64,
    #[col(name = "unique_listeners")]
    pub unique: i64,
    #[serde(skip)]
    pub samples: i64,
}
