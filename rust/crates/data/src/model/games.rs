use super::*;

/// About the weekly chart: what the listeners liked most, and when it goes on air.
#[shape]
pub struct ChartConfig {
    pub enabled: bool,
    /// Broadcast it as a show, from the last place to the first. Otherwise it is only on the page.
    pub air: bool,
    pub size: i64,
    /// 1 Monday, 7 Sunday.
    pub day: i64,
    /// HHMM.
    pub time: i64,
    /// How much each of the three counts, from 0 to 10.
    pub votes: i64,
    pub requests: i64,
    pub plays: i64,
    /// Who presents it. Empty: only the tracks.
    pub voice: String,
    pub speed: f64,
    /// When these settings started: nothing is made up for the time before.
    pub since: Time,
}

/// A chart that was closed.
#[record("chart_weeks")]
pub struct ChartWeek {
    pub id: i64,
    pub station_id: i64,
    pub made_at: Time,
    pub aired_at: Option<Time>,
    #[col(json)]
    pub rows: Vec<ChartRow>,
}

#[shape]
pub struct ChartRow {
    pub place: i64,
    /// The place of the week before. 0: it was not there.
    pub was: i64,
    /// One after the other, this one included.
    pub weeks: i64,
    pub media_id: i64,
    pub song_id: String,
    pub title: String,
    pub artist: String,
    pub score: i64,
    pub votes: i64,
    pub requests: i64,
    pub plays: i64,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub art: String,
}

/// A question for the listeners.
#[record("quizzes")]
pub struct Quiz {
    pub id: i64,
    pub station_id: i64,
    pub question: String,
    /// To pick from. None: they write it.
    #[col(json)]
    pub choices: Vec<String>,
    /// The right ones. None: every answer takes part in the draw.
    #[col(json)]
    pub answers: Vec<String>,
    pub prize: String,
    /// first: the first right answer wins. draw: one is drawn among the right ones
    pub mode: String,
    /// It closes by itself. 0: by hand.
    pub minutes: i64,
    /// Ask how to reach them.
    pub contact: bool,
    /// The comments of the lives count too.
    pub chat: bool,
    /// Show it in the video.
    pub video: bool,
    pub status: String,
    pub opened_at: Option<Time>,
    pub closes_at: Option<Time>,
    pub closed_at: Option<Time>,
    pub winner_id: Option<i64>,
    /// Who won and did not answer.
    #[serde(skip)]
    #[col(json)]
    pub passed: Vec<i64>,
    pub created_at: Time,
    #[col(none)]
    pub total: i64,
    #[col(none)]
    pub right: i64,
    #[col(none)]
    pub winner: Option<QuizAnswer>,
}

#[record("quiz_answers")]
pub struct QuizAnswer {
    pub id: i64,
    pub quiz_id: i64,
    /// One answer each.
    #[serde(skip)]
    pub who: String,
    pub name: String,
    pub contact: String,
    pub text: String,
    pub right: bool,
    /// page, or the platform of the live
    pub place: String,
    pub created_at: Time,
}

/// Something the station needs money for. OpenRegia never touches the money: it counts what the services say has arrived, or what somebody
/// writes by hand.
#[record("goals")]
pub struct Goal {
    pub id: i64,
    pub station_id: i64,
    pub title: String,
    /// Cents. 0: no sum to reach, only thanks.
    pub target: i64,
    pub currency: String,
    /// What there was already.
    pub before: i64,
    /// Where to give.
    pub link: String,
    pub page: bool,
    /// always, sometimes. Empty: never.
    pub video: String,
    pub thanks: bool,
    /// Say how much each one gave.
    pub amounts: bool,
    /// Names wait for somebody of the station.
    pub ask: bool,
    pub is_enabled: bool,
    pub created_at: Time,
    #[col(none)]
    pub got: i64,
    #[col(none)]
    pub gifts: i64,
    /// Gifts in another currency, that somebody has to count.
    #[col(none)]
    pub others: i64,
}

/// What somebody gave.
#[record("gifts")]
pub struct Gift {
    pub id: i64,
    #[serde(skip)]
    pub station_id: i64,
    pub goal_id: i64,
    /// hand, or one of `gifts::SERVICES`
    pub service: String,
    /// The same gift is told twice at times.
    #[serde(skip)]
    pub r#ref: String,
    /// Empty: they want to stay unknown.
    pub name: String,
    /// Only for the station.
    pub text: String,
    /// Cents.
    pub amount: i64,
    pub currency: String,
    /// In the currency of the goal.
    pub counts: i64,
    /// The name may be read by everybody.
    pub shown: bool,
    pub created_at: Time,
}

/// Where the services knock, with what they sign their messages with.
#[record("gift_doors")]
pub struct GiftDoor {
    #[serde(skip)]
    pub id: i64,
    #[serde(skip)]
    pub station_id: i64,
    #[serde(skip)]
    pub key_hash: String,
    #[col(secret)]
    pub key: String,
    #[col(secret)]
    pub kofi: String,
    #[col(secret)]
    pub stripe: String,
    #[col(secret)]
    pub coffee: String,
}
