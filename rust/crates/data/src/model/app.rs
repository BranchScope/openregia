use super::*;

/// The phone app of a station. There is at most one.
#[record("station_apps")]
pub struct StationApp {
    pub id: i64,
    pub station_id: i64,
    /// People find it in the page of the station.
    pub is_enabled: bool,
    pub name: String,
    /// What tells it from every other app, such as com.example.radio. Another one makes another app.
    pub package: String,
    /// Behind the icon, when its picture does not fill the square. Empty: the color of the station.
    pub color: String,
    /// Where else people can get it.
    pub play_url: String,
    pub apple_url: String,
    /// 1, 2, 3: grows when something in the app changes.
    pub version: i64,
    /// The same for the phones, which only take a bigger one: minutes since 2026.
    pub code: i64,
    /// What the last version was made of.
    #[serde(skip)]
    pub made: String,
    #[serde(skip)]
    #[col(secret)]
    pub private_key: String,
    #[serde(skip)]
    pub certificate: String,
}
