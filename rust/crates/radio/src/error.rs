//! What can go wrong, and how it is said to people.

use base::Message;
use base::i18n::t;
use std::fmt;
use store::Fail;

pub type Result<T, E = Error> = std::result::Result<T, E>;

#[derive(Clone, Debug, PartialEq)]
pub enum Error {
    /// Written for people, in their language.
    Said(Message),
    /// There is no such thing.
    Missing,
    /// Whoever was at the other end does not want to hear from us any more.
    Gone,
    /// The database does not want two of these.
    Taken,
    Store(Fail),
    Network(Network),
    /// It may go away by itself: the service is busy, or the line is not good.
    Busy(String),
    /// The database turned a value down: too big a number, letters that do not exist, something that is not there.
    Refused(String),
    Other(String),
}

/// The errors of the network that people can do something about.
#[derive(Clone, Debug, PartialEq)]
pub enum Network {
    Name(String),
    Refused,
    Unreachable,
    Certificate,
    Password,
    Late,
}

impl Network {
    fn id(&self) -> &'static str {
        match self {
            Network::Name(_) => "cant_find_the_server_name_check",
            Network::Refused => "the_server_is_there_but_doesnt",
            Network::Unreachable => "the_server_cant_be_reached",
            Network::Certificate => "the_servers_security_certificate_isnt_valid",
            Network::Password => "the_server_doesnt_accept_this_username",
            Network::Late => "the_server_didnt_answer_in_time",
        }
    }
}

impl Error {
    /// In a language.
    pub fn say(&self, lang: &str) -> String {
        match self {
            Error::Said(m) => m.say(lang),
            Error::Store(f) => f.say(lang),
            Error::Network(n) => t(lang, n.id(), &[("name", if let Network::Name(s) = n { s.clone() } else { String::new() })]),
            e => e.to_string(),
        }
    }

    /// To be kept, and said later in the language of whoever reads it.
    pub fn pack(&self) -> String {
        match self {
            Error::Said(m) => m.pack(),
            Error::Store(Fail::Said(m)) => m.pack(),
            Error::Network(Network::Name(n)) => base::note("cant_find_the_server_name_check", &[("name", n)]),
            Error::Network(n) => base::note(n.id(), &[]),
            Error::Store(f) => f.say("en"),
            e => e.to_string(),
        }
    }

    pub fn is_missing(&self) -> bool {
        matches!(self, Error::Missing | Error::Store(Fail::Missing))
    }

    /// Finds what is behind an error of the network, or leaves it as it is.
    pub fn from_net(e: &(dyn std::error::Error + 'static), name: &str) -> Error {
        use std::io::ErrorKind::*;
        let mut at = Some(e);
        let mut last = e.to_string();
        while let Some(x) = at {
            last = x.to_string();
            if let Some(m) = x.downcast_ref::<Message>() {
                return Error::Said(m.clone());
            }
            if let Some(io) = x.downcast_ref::<std::io::Error>() {
                if let Some(m) = io.get_ref().and_then(|i| i.downcast_ref::<Message>()) {
                    return Error::Said(m.clone());
                }
                match io.kind() {
                    ConnectionRefused => return Error::Network(Network::Refused),
                    HostUnreachable | NetworkUnreachable => return Error::Network(Network::Unreachable),
                    TimedOut => return Error::Network(Network::Late),
                    _ => {}
                }
            }
            if x.downcast_ref::<rustls::Error>().is_some_and(|e| matches!(e, rustls::Error::InvalidCertificate(_))) {
                return Error::Network(Network::Certificate);
            }
            at = x.source().or_else(|| x.downcast_ref::<std::io::Error>().and_then(|e| e.get_ref()).map(|e| e as _));
        }
        if last.contains("lookup address") || last.contains("dns error") {
            return Error::Network(Network::Name(name.into()));
        }
        if last.contains("invalid peer certificate") {
            return Error::Network(Network::Certificate);
        }
        if last.contains("unable to authenticate") {
            return Error::Network(Network::Password);
        }
        Error::Other(last)
    }
}

impl fmt::Display for Error {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Error::Said(m) => write!(f, "{}", m.say("en")),
            Error::Missing => write!(f, "record not found"),
            Error::Gone => write!(f, "the chat was closed"),
            Error::Taken => write!(f, "duplicated key not allowed"),
            Error::Store(e) => write!(f, "{}", e.say("en")),
            Error::Network(_) => write!(f, "{}", self.say("en")),
            Error::Refused(s) | Error::Busy(s) | Error::Other(s) => write!(f, "{s}"),
        }
    }
}

impl std::error::Error for Error {}

impl From<Message> for Error {
    fn from(m: Message) -> Error {
        Error::Said(m)
    }
}

impl From<data::Error> for Error {
    fn from(e: data::Error) -> Error {
        match e {
            data::Error::Taken(_) => Error::Taken,
            data::Error::Db(d) if d.code().is_some_and(|c| c.code().starts_with("22") || c.code().starts_with("23")) => Error::Refused(data::Error::Db(d).to_string()),
            e => Error::Other(e.to_string()),
        }
    }
}

impl From<files::Fail> for Error {
    fn from(f: files::Fail) -> Error {
        match f {
            files::Fail::Said(m) => Error::Said(m),
            files::Fail::Other(s) => Error::Other(s),
        }
    }
}

impl From<Fail> for Error {
    fn from(f: Fail) -> Error {
        match f {
            Fail::Said(m) => Error::Said(m),
            f => Error::Store(f),
        }
    }
}

impl From<reqwest::Error> for Error {
    fn from(e: reqwest::Error) -> Error {
        if e.is_timeout() {
            return Error::Network(Network::Late);
        }
        let name = e.url().and_then(|u| u.host_str()).unwrap_or_default().to_string();
        Error::from_net(&e.without_url(), &name)
    }
}

impl From<std::io::Error> for Error {
    fn from(e: std::io::Error) -> Error {
        Error::from_net(&e, "")
    }
}

impl From<serde_json::Error> for Error {
    fn from(e: serde_json::Error) -> Error {
        Error::Other(e.to_string())
    }
}

impl From<vault::Wrong> for Error {
    fn from(e: vault::Wrong) -> Error {
        Error::Other(e.to_string())
    }
}

/// An error without a translation: for what only a program or a log will read.
pub fn other(e: impl fmt::Display) -> Error {
    Error::Other(e.to_string())
}

/// An error for people: `said!("id")`, `said!("id", "name" = value)`.
#[macro_export]
macro_rules! said {
    ($id:expr $(, $k:literal = $v:expr)*) => { $crate::Error::Said(base::err($id, &[$(($k, &$v)),*])) };
}

/// Leaves with an error for people.
#[macro_export]
macro_rules! refuse {
    ($($x:tt)*) => { return Err($crate::said!($($x)*)) };
}

/// Writes down an error that must not stop anything.
pub trait Noted<T> {
    fn noted(self, what: &str) -> Option<T>;
}

impl<T, E: fmt::Display> Noted<T> for std::result::Result<T, E> {
    fn noted(self, what: &str) -> Option<T> {
        self.inspect_err(|e| tracing::error!(err = %e, "{what}")).ok()
    }
}
