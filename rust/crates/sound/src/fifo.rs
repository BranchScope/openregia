//! Sound that comes in at one end and goes out at the other, always in one piece so it is quick to go through.

use crate::Frame;

#[derive(Default)]
pub struct Fifo {
    data: Vec<Frame>,
    first: usize,
}

impl Fifo {
    pub fn len(&self) -> usize {
        self.data.len() - self.first
    }

    pub fn is_empty(&self) -> bool {
        self.len() == 0
    }

    pub fn push(&mut self, sound: &[Frame]) {
        if self.first > 0 && self.data.len() + sound.len() > self.data.capacity() {
            self.data.drain(..self.first);
            self.first = 0;
        }
        self.data.extend_from_slice(sound);
    }

    pub fn as_slice(&self) -> &[Frame] {
        &self.data[self.first..]
    }

    pub fn drop_first(&mut self, n: usize) {
        self.first += n.min(self.len());
        if self.first == self.data.len() {
            self.clear();
        }
    }

    pub fn clear(&mut self) {
        self.data.clear();
        self.first = 0;
    }

    pub fn truncate(&mut self, n: usize) {
        self.data.truncate(self.first + n);
    }
}
