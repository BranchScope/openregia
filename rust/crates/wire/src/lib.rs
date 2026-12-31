//! How the processes of OpenRegia talk to each other: messages over a Unix socket, with open files attached.

mod link;
mod messages;

pub use link::{Inbox, Kind, Letter, Outbox, link, socket_pair};
pub use messages::*;
