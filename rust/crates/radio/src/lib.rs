//! What a radio does: its stations, what goes on air and when, who listens, and everything around them.

#![allow(dead_code, unused_imports)] // while it is being written

mod agent;
mod artists;
mod auth;
mod bus;
mod config;
mod engine;
mod error;
mod kept;
mod keys;
mod plan;
mod settings;
mod text;

pub use agent::{Agent, agent};
pub use auth::*;
pub use bus::{Bus, News};
pub use config::{Config, env};
pub use engine::Engine;
pub use error::{Error, Network, Noted, Result, other};
pub use kept::Kept;
pub use keys::{KeyState, LockedSecret};
pub use settings::Settings;
pub use text::*;

use arc_swap::ArcSwap;
use data::Db;
use std::collections::BTreeMap;
use std::sync::{Arc, RwLock};
use tokio::sync::watch;

pub const VERSION: &str = env!("CARGO_PKG_VERSION");

pub struct App {
    pub cfg: Config,
    pub db: Db,
    pub store: store::Stores,
    pub bus: Bus,
    settings: ArcSwap<Settings>,
    writing: tokio::sync::Mutex<()>, // the settings, one change at a time
    keys: keys::Keys,
    secrets_new: watch::Sender<u64>,
    engines: RwLock<BTreeMap<i64, Arc<Engine>>>,
}

impl App {
    /// The stations of this server, in order.
    pub fn engines(&self) -> Vec<Arc<Engine>> {
        self.engines.read().unwrap().values().cloned().collect()
    }
}
