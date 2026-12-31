use crate::Result;
use std::future::Future;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::{Duration, Instant};
use tokio::sync::Mutex;

/// Holds for a while what was read from the database. What runs all the time reads from here: a station that does nothing asks
/// nothing, and one on air goes on when the database is busy or being restarted.
pub struct Kept<T> {
    value: Mutex<(Option<Instant>, T)>,
    old: AtomicBool,
}

impl<T: Default> Default for Kept<T> {
    fn default() -> Self {
        Kept { value: Mutex::new((None, T::default())), old: AtomicBool::new(false) }
    }
}

impl<T: Clone> Kept<T> {
    /// The value, read again when it is older than `age` or somebody said that it changed. After an error it is the last one that is
    /// known, and the next call tries again.
    pub async fn get<F>(&self, age: Duration, read: impl FnOnce() -> F) -> T
    where
        F: Future<Output = Result<T>>,
    {
        let mut v = self.value.lock().await;
        let changed = self.old.swap(false, Ordering::Relaxed);
        if changed || v.0.is_none_or(|at| at.elapsed() > age) {
            match read().await {
                Ok(new) => *v = (Some(Instant::now()), new),
                Err(e) => {
                    tracing::warn!(err = %e, "the database does not answer: what was read before stays");
                    self.old.store(true, Ordering::Relaxed);
                }
            }
        }
        v.1.clone()
    }

    /// Says that the value has changed. It never waits.
    pub fn forget(&self) {
        self.old.store(true, Ordering::Relaxed);
    }
}
