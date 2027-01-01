//! What is found out about the music, and how it is asked to play: the X-ray of the files, the missing details, the singing, the rotation of
//! a big station, the energy of the day, the joints that somebody fixed, the jingles that are made here and the listening test.

use super::*;

/// Something wrong in a file. The times are in seconds.
#[shape]
pub struct Fault {
    /// See `files::xray`.
    pub kind: String,
    pub at: f64,
    pub to: f64,
    pub value: f64,
    /// The other places.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub more: Vec<f64>,
}

/// What was found inside a file. A track without faults is here too: it was looked at.
#[record("media_xrays")]
pub struct MediaXray {
    #[serde(skip)]
    #[col(key)]
    pub media_id: i64,
    #[col(json)]
    pub faults: Vec<Fault>,
    /// Place of the worst one in `files::xray::KINDS`, from 1. 0: nothing.
    #[serde(skip)]
    pub worst: i64,
    /// Somebody decided to leave it as it is.
    pub as_is: bool,
    pub codec: String,
    pub kbps: i64,
    pub lossless: bool,
    pub looked_at: Time,
}

/// What an open encyclopedia knows about a track and its file does not say. It changes nothing until somebody agrees.
#[record("media_details")]
pub struct MediaDetail {
    #[serde(skip)]
    #[col(key)]
    pub media_id: i64,
    /// waiting: somebody asked to look for it; open, accepted, refused, none: nothing was found.
    pub state: String,
    /// Recognized from its sound, its code or its name.
    pub how: String,
    /// The length and the names agree.
    pub sure: bool,
    /// What it was recognized as.
    pub heard: String,
    /// Its number in MusicBrainz.
    pub recording: String,
    #[col(json)]
    pub fields: BTreeMap<String, String>,
    /// There is one to propose: see `App::proposed_art`.
    pub cover: bool,
    pub looked_at: Time,
}

/// Where somebody was heard to begin to sing in a track. Negative: nobody was.
#[record("media_singings")]
pub struct MediaSinging {
    #[col(key)]
    pub media_id: i64,
    pub at: f64,
}

/// How charged a track sounds, from 0 to 100. Below zero nobody could tell.
#[record("media_energies")]
pub struct MediaEnergy {
    #[col(key)]
    pub media_id: i64,
    pub energy: f64,
}

/// Who wrote and who recorded a track that was on air and is not in the library any more.
#[record("past_credits")]
pub struct PastCredit {
    #[col(key)]
    pub media_id: i64,
    pub composer: String,
    pub label: String,
    pub isrc: String,
}

/// How often music plays while it gets older: in each group so many times a day, for so many weeks. Whoever has been through them all is a
/// classic, and takes its turn with the other classics.
#[shape]
pub struct Rotation {
    pub enabled: bool,
    /// Which of the ready ones it is, empty when somebody changed the numbers.
    pub style: String,
    /// From the newest. The classics are not here: they have no numbers.
    pub groups: Vec<RotationGroup>,
    /// What was in the library before is a classic. None: each track counts from the day it arrived.
    pub from: Option<Time>,
}

#[shape]
pub struct RotationGroup {
    /// Empty: see `radio::groups::name_of`.
    pub name: String,
    pub weeks: i64,
    pub per_day: i64,
}

/// For the tracks that somebody put in another group: the day they count from.
#[record("rotation_dates")]
pub struct RotationDate {
    pub id: i64,
    pub station_id: i64,
    pub media_id: i64,
    pub since: Time,
}

/// How charged the music has to be, hour by hour: from 0, the calmest tracks of the library, to 100.
#[shape]
pub struct EnergyCurve {
    pub enabled: bool,
    /// Seven, from Monday, of 24 hours.
    pub days: Vec<Vec<i64>>,
}

/// How somebody wants a track to go into another one. The times are in seconds of their files.
#[record("passages")]
pub struct Passage {
    pub id: i64,
    pub station_id: i64,
    pub from_id: i64,
    pub to_id: i64,
    /// Where the first one ends.
    pub out: f64,
    /// Where the second one starts.
    pub r#in: f64,
    /// How long they play together. 0: one after the other.
    pub long: f64,
    pub created_at: Time,
}

/// How a jingle is made: what it says, who says it, and what is around the voice. The sound is a track of the library like the others, and it
/// is always the same one: made again, it stays in its playlists and on its buttons.
#[record("jingles")]
pub struct Jingle {
    pub id: i64,
    pub station_id: i64,
    pub name: String,
    /// With {tagline} and {station}.
    pub text: String,
    pub voice: String,
    pub speed: f64,
    /// Music under the voice,
    pub bed_id: Option<i64>,
    /// and the second it starts from.
    pub bed_from: f64,
    /// How the voice sounds: see `files::effects::TONES`.
    pub tone: String,
    /// A sound before or after it: see `files::effects::EFFECTS`.
    pub effect: String,
    /// What it says: different from now when the tagline has changed.
    #[serde(skip)]
    pub said: String,
    /// None when somebody deleted the track.
    pub media_id: Option<i64>,
    /// What it says.
    #[col(none)]
    pub words: String,
    /// What it would say if it was made again: empty when it is the same.
    #[col(none)]
    pub next: String,
    /// It would say something else.
    #[col(none)]
    pub old: bool,
    #[col(none)]
    pub track: Option<JingleTrack>,
}

/// What the page shows of the sound.
#[shape]
pub struct JingleTrack {
    pub title: String,
    pub path: String,
    pub length: f64,
    /// It changes when the jingle is made again.
    pub mtime: i64,
    pub playlists: Vec<PlaylistRef>,
    /// Buttons of the Studio.
    pub pads: i64,
}

/// The listening test: people hear ten seconds of some tracks on the public page, and say whether they like them.
#[shape]
pub struct AuditionConfig {
    pub enabled: bool,
}

/// A track that is being tried.
#[record("auditions")]
pub struct Audition {
    pub id: i64,
    pub station_id: i64,
    pub media_id: i64,
    /// The second the passage starts from.
    pub start: f64,
    /// Name of the passage: another one each time it changes.
    #[serde(skip)]
    pub clip: String,
    /// People can hear it and vote.
    pub open: bool,
    /// What the station decided: in, out. Empty: nothing yet.
    pub choice: String,
    pub yes: i64,
    pub no: i64,
    pub created_at: Time,
    pub closed_at: Option<Time>,
    /// What can be said of these votes: few, yes, no, split.
    #[col(none)]
    pub verdict: String,
    #[col(none)]
    pub track: Option<AuditionTrack>,
}

/// One for each person and track. Who it is from is not known: only that it is not somebody who voted already.
#[record("audition_votes")]
pub struct AuditionVote {
    #[col(key)]
    pub audition_id: i64,
    pub ip_hash: String,
    pub likes: bool,
    pub created_at: Time,
}

/// What the page shows of it.
#[shape]
pub struct AuditionTrack {
    pub title: String,
    pub artist: String,
    pub length: f64,
    pub unique_id: String,
    #[serde(rename = "art_updated_at")]
    pub art_at: i64,
    /// It is in the rotation already.
    pub playlists: Vec<PlaylistRef>,
}

/// A sound that somebody set by ear: an equalizer, a compressor with three bands, and a limiter at the end. All zeros leave the music as it is.
#[shape]
#[derive(Copy)]
pub struct Ear {
    /// dB, from the lowest sounds to the highest: see `sound::ear::HZ`.
    pub eq: [f64; 6],
    /// 0 to 10: how much the loud moments come down, for the bass, the middle and the treble.
    pub squeeze: [f64; 3],
    /// 0 to 10: how soon they do.
    pub speed: f64,
    /// dB, before the limiter.
    pub louder: f64,
    /// What is quiet slowly comes up, and what is loud comes down.
    pub even: bool,
}

impl Ear {
    /// Within what the processor of the sound can do.
    pub fn kept(&mut self) {
        let within = |v: &mut f64, least: f64, most: f64| *v = v.max(least).min(most);
        self.eq.iter_mut().for_each(|v| within(v, -12.0, 12.0));
        self.squeeze.iter_mut().for_each(|v| within(v, 0.0, 10.0));
        within(&mut self.speed, 0.0, 10.0);
        within(&mut self.louder, -6.0, 8.0);
    }
}
