//! What the public does on the page of a station: hearts, the room, the events. Nobody signs up: each browser has a key of its own, and
//! only its hash is here.

use super::*;

/// The tracks somebody wants to find again. There is no name on it: whoever has its key opens it.
#[record("heart_lists")]
pub struct HeartList {
    pub id: i64,
    pub station_id: i64,
    pub key_hash: String,
    pub created_at: Time,
    pub opened_at: Time,
}

/// A track in a list. Title and artist are here because the track may leave the library, and never was in it when a DJ played it.
#[record("hearts")]
pub struct Heart {
    #[col(key)]
    pub list_id: i64,
    pub song_id: String,
    pub station_id: i64,
    pub title: String,
    pub artist: String,
    pub created_at: Time,
}

/// The listeners' room: a chat next to the player.
#[shape]
pub struct RoomConfig {
    pub enabled: bool,
    /// Messages appear without waiting for a yes.
    pub free: bool,
    /// They can hold addresses.
    pub links: bool,
    /// Only who keeps order writes.
    pub paused: bool,
    /// Seconds between two messages of the same person.
    pub slow: i64,
    /// Hours, then a message is deleted. 0: nobody has ever turned the room on.
    pub keep: i64,
    /// Never accepted.
    pub words: Vec<String>,
    pub welcome: String,
}

/// Somebody who writes in the room: a nickname and a key that only their browser knows.
#[record("room_people")]
pub struct RoomPerson {
    pub id: i64,
    pub station_id: i64,
    /// The nickname without what makes two of them only look different.
    pub plain: String,
    pub nick: String,
    pub key_hash: String,
    /// A hash of where they connect from, to recognize who was banned.
    pub net: String,
    pub muted_until: Option<Time>,
    pub banned_until: Option<Time>,
    pub seen_at: Time,
}

/// A message of the room. Without a person it was written by who keeps order.
#[record("room_messages")]
pub struct RoomMessage {
    pub id: i64,
    pub station_id: i64,
    pub person_id: Option<i64>,
    pub nick: String,
    pub text: String,
    /// None: it waits for a yes.
    pub shown_at: Option<Time>,
    pub created_at: Time,
}

/// A night, a concert or a special show, with a page of its own.
#[record("events")]
pub struct Event {
    pub id: i64,
    pub station_id: i64,
    pub title: String,
    pub text: String,
    pub starts_at: Time,
    pub ends_at: Time,
    pub place: String,
    pub address: String,
    /// Where they are sold: no money goes through here.
    pub tickets: String,
    /// The schedule shows it.
    pub on_air: bool,
    /// Who is live: it becomes one of their times.
    pub streamer_id: Option<i64>,
    /// People can say that they will be there.
    pub counted: bool,
    /// Minutes before the start, for who asks. 0: no reminder.
    pub remind: i64,
    pub canceled: bool,
    pub is_enabled: bool,
    #[serde(rename = "art_updated_at")]
    pub art_at: i64,
    pub created_at: Time,
    #[serde(skip)]
    pub reminded_at: Option<Time>,
    /// How many had said so, once it is over and who they were is forgotten.
    #[serde(skip)]
    pub went: i64,
    #[col(none)]
    pub art: String,
    #[col(none)]
    pub going: i64,
    /// Who asked for the reminder.
    #[col(none)]
    pub followers: i64,
}

impl Event {
    pub fn remind_at(&self) -> Time {
        self.starts_at.plus(self.remind as f64 * -60.0)
    }

    /// There is still time to ask for the reminder.
    pub fn can_remind(&self, now: Time) -> bool {
        self.remind > 0 && !self.canceled && self.reminded_at.is_none() && self.remind_at() > now
    }
}

/// Somebody who will be there: a key that only their browser knows, and nothing else.
#[record("event_goings")]
pub struct EventGoing {
    #[col(key)]
    pub event_id: i64,
    pub key_hash: String,
    pub created_at: Time,
}
