//! What the control process and a station say to each other.

use base::area::{Area, Spot};
use serde::{Deserialize, Serialize};
use sound::ear::Tone;
use sound::encode::{Codec, Names};
use sound::mixer::Status;
use sound::{Settings, Track};

/// Everything a station needs to know to run. It can be sent again at any moment: what has not changed is left alone.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Config {
    pub station: i64,
    pub name: String,
    pub genre: String,
    pub sound: Settings,
    pub mounts: Vec<Mount>,
    pub hls: Option<Hls>,
    pub relays: Vec<Relay>,
    pub remotes: Vec<Remote>,
    pub past: Option<Past>,
    /// Seconds of reserve that whoever connects receives, as the station chose.
    pub reserve: f64,
    /// Seconds of reserve before a show goes on air.
    pub live_reserve: f64,
    /// What the listeners may take together, in kbps. 0: no limit.
    pub bandwidth: u64,
    /// How many processors it may use, and how many MB. 0: no limit of its own.
    pub cores: usize,
    pub memory: u64,
    pub agent: String,
}

/// An address that people listen to.
#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub struct Mount {
    pub name: String,
    pub codec: Codec,
    pub kbps: u32,
    /// Its encoder runs only while somebody listens.
    pub sleeps: bool,
    /// It carries the stream of somebody else, as it is.
    pub from: Option<String>,
    /// Its number, and how it sounds.
    #[serde(default)]
    pub own: String,
    #[serde(default)]
    pub tone: Tone,
}

/// The name of the sound of the automatic quality, among those of the addresses.
pub const AUTO: &str = "auto";

/// The automatic quality.
#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub struct Hls {
    /// Of a piece.
    pub seconds: f64,
    pub list: usize,
    /// Each piece is given out in bits as they are ready: who listens is about three seconds behind.
    pub low: bool,
    pub sleeps: bool,
    pub qualities: Vec<(String, u32)>,
    #[serde(default)]
    pub tone: Tone,
}

/// Another server that receives the station.
#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub struct Relay {
    pub id: i64,
    /// icecast, shoutcast1, shoutcast2
    pub kind: String,
    pub host: String,
    pub port: u16,
    pub user: String,
    pub password: String,
    pub mount: String,
    pub codec: Codec,
    pub kbps: u32,
    pub public: bool,
}

/// A stream that goes on air when the schedule says so.
#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub struct Remote {
    pub id: i64,
    pub url: String,
    pub reserve: f64,
}

/// The last minutes of an address, for whoever goes back.
#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub struct Past {
    pub mount: String,
    pub seconds: f64,
    pub folder: String,
}

/// A listener who was let in. Their open connection comes with it, and the bytes of the letter are the beginning of the answer.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Visitor {
    pub id: u64,
    pub mount: String,
    pub ip: String,
    pub agent: String,
    pub tag: String,
    /// Titles go inside the sound.
    pub icy: bool,
    /// Seconds of recent sound that they receive at once.
    pub burst: f64,
    /// A file to hear first.
    pub intro: String,
    /// The moment of the broadcast to start from, in milliseconds. 0: now.
    pub from: i64,
    /// All they receive is a part of the broadcast: see `Order::Part`.
    pub part: String,
    /// Seconds they may stay. 0: as long as they want.
    pub most: f64,
    /// Nobody is there: the server is being tried. They do not count as listeners.
    pub pretend: bool,
    /// Where they are, as far as it is known.
    pub spot: Spot,
    /// They were listening to the OpenRegia before this one.
    pub back: Option<Box<Returning>>,
}

/// Somebody who was listening to the OpenRegia before this one.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Returning {
    /// They have the sound up to this place of the broadcast. 0: they waited in silence.
    pub after: i64,
    pub titled: bool,
    pub titles: porter::Titles,
    /// In milliseconds.
    pub since: i64,
    pub heard: i64,
    pub bytes: u64,
    pub record: i64,
}

/// What a station has made ready before OpenRegia is replaced.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Ready {
    /// The places of the first sample of the file, of the first that was not on air yet, and of the last.
    pub opens: i64,
    pub start: i64,
    pub end: i64,
    /// When the first one was on air, in milliseconds.
    pub at: i64,
    /// Each with the place where it begins. The first one was on already.
    pub songs: Vec<(i64, i64)>,
    /// When the sound can change hands: where, in which song, and at what second of its file.
    pub turns: Vec<(i64, usize, f64)>,
}

/// The sound changes hands now.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Cut {
    /// The short name of the station.
    pub station: String,
    /// What answers who arrives at each address, without the titles and with them.
    pub heads: Vec<(String, String, String)>,
    /// What OpenRegia writes to itself.
    pub note: serde_json::Value,
    /// A file with the sound of the live videos, one piece of AAC after the other from `start`, with how many samples a second each has.
    pub lives: String,
    pub rates: Vec<(String, i64)>,
}

/// A station goes on from where the one before it was.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Return {
    /// The sound that people are hearing, and the place and the moment of its first sample.
    pub file: String,
    pub opens: i64,
    pub at: i64,
    /// What plays in it, and from where.
    pub songs: Vec<Song>,
    /// Where this station takes over. 0: as soon as it can.
    pub turn: i64,
    /// What it plays from there, and for how many seconds of it nobody hears it.
    pub track: Option<Track>,
    pub lead: f64,
    /// Where the next piece of each address begins.
    pub edges: Vec<(String, i64)>,
    /// A file with the rest: the pieces of the automatic quality, and what the address with the last minutes has sent.
    pub rest: String,
    pub began: i64,
    pub station: String,
}

#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Song {
    pub begin: i64,
    pub id: i64,
    /// It is already known that it is on.
    pub told: bool,
    pub tags: Vec<(String, String)>,
}

/// A listener who is there.
#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub struct Present {
    pub visitor: Visitor,
    /// When they arrived, in milliseconds.
    pub since: i64,
    pub bytes: u64,
    /// The moment of the broadcast that their first second belongs to, in milliseconds.
    pub heard: i64,
    pub record: i64,
}

/// Somebody who goes live. Their open connection comes with it, and the bytes of the letter are what they already sent.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Show {
    pub id: i64,
    pub kind: String,
    /// Seconds without a byte before they count as gone.
    pub patience: f64,
    /// Where to keep what arrives, as it arrives. Empty: nowhere.
    pub record: String,
    /// It was on air already, with this many bytes, when the process of the station died: it goes on from there.
    #[serde(default)]
    pub again: Option<u64>,
    /// Whatever the control process wants back if it starts again.
    pub note: serde_json::Value,
}

/// An ad that is not the same everywhere: who listens from some areas hears another recording in its place.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Ad {
    /// Of its track.
    pub id: i64,
    /// Samples of everybody's recording, without the silence around it.
    pub long: i64,
    pub versions: Vec<Version>,
}

#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Version {
    pub area: Area,
    /// The files with its frames, for each way of encoding them and each address with a sound of its own.
    pub sounds: Vec<(Codec, u32, String, String)>,
}

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub enum Tap {
    /// Samples of 16 bits, before any encoder.
    Samples,
    /// Opus at its best, a packet for each page: for the calls.
    Calls,
    Mount(String),
}

#[derive(Clone, Debug, Serialize, Deserialize)]
pub enum Order {
    Config(Box<Config>),
    /// On air, or off. Whoever is listening stays for a while.
    Air(bool),
    /// On air, from where the OpenRegia before this one left the station.
    Return(Box<Return>),
    /// Somebody does not want to wait for the end of what the one before left.
    Hurry,
    /// The answer to `News::Want`. None: nothing to play, ask again in a moment.
    Track {
        turn: u64,
        track: Option<Track>,
    },
    /// Before the track it belongs to.
    Ad(Ad),
    Skip,
    /// The next track was chosen again.
    Refresh,
    Resume(bool),
    Leave,
    /// With the open connection.
    Listen(Visitor),
    Send(Vec<u64>),
    Recorded {
        id: u64,
        record: i64,
    },
    /// From when to when a part goes, in milliseconds. A beginning of 0: it is over. An end of 0: it is not known yet.
    Part {
        key: String,
        from: i64,
        to: i64,
    },
    /// With the open connection.
    Live(Show),
    LiveOver,
    LiveTitle(Names),
    /// The show of another radio starts to arrive. None: not any more.
    Shared(Option<String>),
    SharedOnAir(bool),
    RemoteOnAir {
        id: i64,
        on: bool,
    },
    /// With the end of a connection where the sound goes.
    Tap {
        what: Tap,
        /// Seconds of the past to start from.
        past: f64,
    },
    /// The process ends.
    Bye,
}

#[derive(Clone, Debug, Serialize, Deserialize)]
pub enum Question {
    Status,
    /// OpenRegia is about to be replaced: make the sound of this many seconds ready.
    Ahead(f64),
    /// The sound changes hands. It answers when nobody is listening here any more.
    Cut(Box<Cut>),
    Present,
    Mounts,
    /// Which moment of the broadcast the player with this tag heard first, in milliseconds. 0: it is not there.
    Heard(String),
    /// A playlist or a piece of the automatic quality. The answer is in the bytes; if there are none, there is no such file.
    File {
        name: String,
        /// `_HLS_msn` and `_HLS_part`, when a player asks for what is not there yet.
        piece: Option<i64>,
        part: Option<usize>,
        /// Where who asks for it is.
        spot: Spot,
    },
}

/// The answer to `Question::File`.
#[derive(Clone, Copy, Debug, Default, PartialEq, Serialize, Deserialize)]
pub struct Found {
    pub there: bool,
    /// It is not the same for everybody: nobody in between may keep it for others.
    pub own: bool,
}

#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct MountState {
    pub name: String,
    pub online: bool,
    pub asleep: bool,
    /// Its content type.
    pub kind: String,
    pub title: String,
    /// In milliseconds.
    pub since: i64,
    pub made: base::rate::Reading,
    pub sent: base::rate::Reading,
}

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct State {
    pub mixer: Option<Status>,
    /// How far back one can go, in milliseconds. 0: nowhere.
    pub past: i64,
    /// Times that the sound stopped for a second or more, milliseconds in all, listeners who could not keep up.
    pub holes: i64,
    pub silent: i64,
    pub dropped: i64,
    pub qualities: Vec<(String, i64)>,
    pub hls_asleep: bool,
}

#[derive(Clone, Debug, Serialize, Deserialize)]
pub enum News {
    /// After a `Return`: the station takes over at this place. Not where it was told to, when somebody was in a hurry.
    Resumes {
        at: i64,
        hurried: bool,
    },
    /// The first thing a station says to whoever connects: a control process that starts again finds everything as it was.
    Hello {
        version: String,
        process: u32,
        on: bool,
        /// When it went on air, in milliseconds.
        since: i64,
        present: Vec<Present>,
        mounts: Vec<MountState>,
        show: Option<Show>,
        /// The last `News::OnAir`.
        now: Option<Box<News>>,
        /// The question that waits for an answer.
        want: Option<u64>,
    },
    Want(u64),
    OnAir {
        /// In milliseconds.
        at: i64,
        /// Missing: somebody else's titles, such as those of a DJ.
        id: Option<i64>,
        tags: Vec<(String, String)>,
    },
    Failed {
        id: i64,
        why: String,
    },
    Silence(bool),
    /// What opens the sound of a show, in base64: it is needed again if this process dies.
    LiveHead {
        id: i64,
        head: String,
    },
    /// Something arrives from a show, and there is no sound in it that can be read.
    LiveDeaf {
        id: i64,
        deaf: bool,
    },
    /// The sound of its own of an address is being made, or is not any more.
    Tone {
        of: String,
        on: bool,
    },
    /// This ad changes with the place now. No: everybody hears the same, because there was no silence before it.
    Ad {
        id: i64,
        on: bool,
    },
    /// An address has changed: online or not, kind, title.
    Mount(MountState),
    Gone {
        id: u64,
        record: i64,
        bytes: u64,
        /// Their connection could not keep up.
        slow: bool,
    },
    LiveOver {
        id: i64,
        bytes: u64,
        /// disconnected, silent, sent (somebody here closed it), unreadable
        why: String,
        recorded: bool,
    },
    LiveBytes {
        id: i64,
        bytes: u64,
    },
    /// Another server accepts the station, or does not.
    Relay {
        id: i64,
        on: bool,
        why: String,
    },
}
