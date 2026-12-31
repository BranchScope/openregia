//! Shared programs: a show of this radio goes on air on another one too, or the other way around.

use crate::engine::Engine;
use data::TakenShow;
use std::sync::Arc;

/// The show of another radio that is on now, or about to be.
#[derive(Default)]
pub struct Sharing {
    show: Option<TakenShow>, // the one it is connected to
    called: bool,            // the stream was asked for
    open: bool,              // people hear it
}

impl Engine {
    /// The show of another radio that people are hearing now.
    pub fn shared_on(&self) -> Option<TakenShow> {
        let k = self.sharing.lock().unwrap();
        k.show.clone().filter(|_| k.open)
    }

    /// The same show, from the moment its sound was asked for: its first title comes together with it.
    pub(crate) fn shared_called(&self) -> Option<TakenShow> {
        let k = self.sharing.lock().unwrap();
        k.show.clone().filter(|_| k.called)
    }

    pub(crate) fn shared_reset(&self) {
        *self.sharing.lock().unwrap() = Sharing::default();
    }

    /// Every second.
    pub(crate) async fn share(self: &Arc<Self>) {}
}
