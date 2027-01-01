use super::*;

/// The television of a station: its own videos, one after the other. There is at most one.
#[record("tv_channels")]
pub struct TvChannel {
    pub id: i64,
    pub station_id: i64,
    pub is_enabled: bool,
    /// Lines of the picture: 720 or 1080. Every video also gets a small copy for slow connections.
    pub quality: i64,
    /// Pictures a second: 25 or 30.
    pub frames: i64,
    /// A jingle after so many videos. 0: never.
    pub jingle_every: i64,
    /// Ads after so many minutes. 0: never.
    pub ad_every: i64,
    pub ads_in_a_row: i64,
    /// Ads can interrupt a long video too.
    pub break_long: bool,
    /// The public page of the station shows it.
    pub on_page: bool,
}

/// A video, prepared once and then sent as it is.
#[record("tv_videos")]
pub struct TvVideo {
    pub id: i64,
    pub station_id: i64,
    pub title: String,
    /// program, jingle, ad
    pub kind: String,
    /// An ad goes on air from this day to this other one. YYYY-MM-DD or empty.
    pub start_date: String,
    pub end_date: String,
    /// waiting, working, ready, error
    pub status: String,
    pub progress: f64,
    pub error: String,
    /// Nobody can guess it: it is in the addresses of the pieces, and it names the folder.
    #[serde(skip)]
    pub key: String,
    /// Where it comes from: media:1, show:1, or nothing when it was uploaded.
    pub source: String,
    pub length: f64,
    /// Lines and pictures a second it was prepared with.
    pub quality: i64,
    pub frames: i64,
    pub size: i64,
    pub created_at: Time,
    /// Times on air, and the last one.
    #[col(none)]
    pub plays: i64,
    #[col(none)]
    pub last: Option<Time>,
}

/// Videos that go on air together, always or at some hours.
#[record("tv_lists")]
pub struct TvList {
    pub id: i64,
    pub station_id: i64,
    pub name: String,
    pub is_enabled: bool,
    /// in_order: it goes on from where it was. from_start: every time from the first one. shuffle
    pub how: String,
    /// It starts at its hour even in the middle of another video.
    pub on_time: bool,
    #[col(json)]
    pub videos: Vec<i64>,
    /// Without hours: whenever no other list has its own.
    #[col(json)]
    pub schedule: Vec<ScheduleItem>,
}

/// A piece of a video that went on air, or is about to.
#[record("tv_airings")]
pub struct TvAiring {
    pub id: i64,
    pub station_id: i64,
    pub video_id: i64,
    pub list_id: i64,
    pub title: String,
    pub kind: String,
    pub starts_at: Time,
    pub seconds: f64,
    /// The pieces of the video, from which one and how many.
    pub first: i64,
    pub pieces: i64,
    /// The number of its first piece, and how many breaks came before, since the channel began.
    pub seq: i64,
    pub breaks: i64,
    /// Where the plan was afterwards. Kept as long as it can still change.
    #[serde(skip)]
    #[col(json)]
    pub plan: TvPlan,
}

/// What the plan remembers from one video to the next.
#[shape]
pub struct TvPlan {
    /// How many videos each list has given so far.
    pub given: BTreeMap<i64, i64>,
    /// The videos left in the middle, for each list.
    pub open: BTreeMap<i64, TvOpen>,
    /// The turn of the lists without hours, of the jingles and of the ads.
    pub turn: i64,
    pub jingles: i64,
    pub ads: i64,
    /// Videos since the last jingle.
    pub since: i64,
    /// Ads still to come in this break, and when the last one ended.
    pub left: i64,
    pub last_ad: Option<Time>,
    /// The last slot of each list with hours, and how many videos it has given since it began.
    pub slots: BTreeMap<i64, TvSlot>,
}

#[shape]
pub struct TvSlot {
    pub start: Time,
    pub played: i64,
}

#[shape]
pub struct TvOpen {
    pub video: i64,
    pub piece: i64,
}
