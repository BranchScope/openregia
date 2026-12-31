//! Guests of a live show.

/// The rooms where hosts receive their guests.
#[derive(Default)]
pub struct Rooms {}

impl Rooms {
    /// Begins to write each voice on its own, if the station wants it and the room of this DJ is open.
    pub fn on_air(&self, _dj: i64) {}

    pub fn off_air(&self, _dj: i64) {}
}
