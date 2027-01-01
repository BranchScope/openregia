//! Work that goes on by itself over the music of a storage, for hours: one at a time for each, and whoever looks can tell how far it is.

use std::collections::HashMap;
use std::sync::Mutex;

pub(crate) struct Going<T>(Mutex<HashMap<i64, (bool, T)>>);

impl<T> Default for Going<T> {
    fn default() -> Going<T> {
        Going(Default::default())
    }
}

impl<T: Default> Going<T> {
    /// None: somebody is at it already.
    pub fn begin(&self, id: i64) -> Option<Turn<'_, T>> {
        let mut all = self.0.lock().unwrap();
        if all.get(&id).is_some_and(|x| x.0) {
            return None;
        }
        all.insert(id, (true, T::default()));
        Some(Turn { all: self, id, stays: false })
    }

    /// How it is going. None: it is not.
    pub fn look<R>(&self, id: i64, f: impl FnOnce(&T) -> R) -> Option<R> {
        self.0.lock().unwrap().get(&id).map(|x| f(&x.1))
    }
}

pub(crate) struct Turn<'a, T> {
    all: &'a Going<T>,
    id: i64,
    stays: bool,
}

impl<T> Turn<'_, T> {
    pub fn set<R>(&self, f: impl FnOnce(&mut T) -> R) -> Option<R> {
        self.all.0.lock().unwrap().get_mut(&self.id).map(|x| f(&mut x.1))
    }

    /// It is over, but what it says can still be read.
    pub fn stay(mut self) {
        self.stays = true;
    }
}

impl<T> Drop for Turn<'_, T> {
    fn drop(&mut self) {
        let mut all = self.all.0.lock().unwrap();
        match all.get_mut(&self.id) {
            Some(x) if self.stays => x.0 = false,
            _ => drop(all.remove(&self.id)),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn one_at_a_time() {
        let g = Going::<i32>::default();
        let t = g.begin(1).unwrap();
        t.set(|n| *n = 7);
        assert!(g.begin(1).is_none() && g.begin(2).is_some());
        assert_eq!((g.look(1, |n| *n), g.look(2, |n| *n)), (Some(7), None));
        t.stay();
        assert_eq!(g.look(1, |n| *n), Some(7), "what went wrong can still be read");
        drop(g.begin(1).unwrap());
        assert_eq!(g.look(1, |n| *n), None);
    }
}
