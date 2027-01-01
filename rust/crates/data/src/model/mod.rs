//! Every entity saved in the database, with the names that 1.x gave to tables, columns and fields.

mod air;
mod app;
mod audience;
mod books;
mod extensions;
mod games;
mod library;
mod listeners;
mod media;
mod month;
mod people;
mod playlist;
mod shows;
mod station;
mod streams;
mod team;
mod tv;
mod video;

pub use air::*;
pub use app::*;
pub use audience::*;
pub use books::*;
pub use extensions::*;
pub use games::*;
pub use library::*;
pub use listeners::*;
pub use media::*;
pub use month::*;
pub use people::*;
pub use playlist::*;
pub use shows::*;
pub use station::*;
pub use streams::*;
pub use team::*;
pub use tv::*;
pub use video::*;

use crate::{Column, Record};
use base::Time;
use record::{record, shape};
use std::collections::BTreeMap;

fn is_none<T>(v: &Option<T>) -> bool {
    v.is_none()
}

fn is_zero(v: &i64) -> bool {
    *v == 0
}

/// The columns of every table.
pub fn tables() -> Vec<(&'static str, &'static [Column])> {
    macro_rules! all {
        ($($t:ident)*) => { vec![$(($t::TABLE, $t::COLUMNS)),*] };
    }
    all![
        User Role RolePermission Session ApiKey Passkey SignIn Identity LoginToken SettingRow AuditLog
        StorageLocation Station Mount HlsStream Relay
        Media TrackLyrics MediaSound MediaPair MediaSinging MediaXray MediaDetail MediaEnergy RotationDate Passage UnprocessableMedia CustomField Playlist PlaylistMedia PlaylistFolder
        Clock Rundown Goal Gift GiftDoor Computer Streamer Feed PhoneLine ScheduleItem LiveSession QueueItem SongHistory PastCredit SongRequest
        SongVote Campaign Announcement StudioMessage Pad Shift DjChat Automation Alarm
        Listener Analytics Webhook LiveVideo ViewerSample ChartWeek GivenShow TakenShow Quiz QuizAnswer BotAccount BotCall SftpUser
        Podcast Episode Show Clip PushSub TelegramChat Vital MusicSource Fetch Extension ExtensionProgram ExtensionNote
        HeartList Heart RoomPerson RoomMessage Event EventGoing BoardItem Practice GuestConsent SponsorDoor SponsorAsk
        TvChannel TvVideo TvList TvAiring StationApp MonthPost MonthSponsor MonthPage MonthSent
        Jingle Audition AuditionVote
    ]
}
