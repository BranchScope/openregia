//! What somebody does with one request, as a whole: everything that it writes can be put back together. The database itself keeps the
//! rows of before and after (see `undo` in the program): here every transaction only says which change it belongs to. Outside a request
//! nothing is different, and it costs nothing.

use crate::Time;
use std::future::Future;
use std::sync::atomic::{AtomicBool, AtomicI64, Ordering::Relaxed};
use std::sync::{Arc, Mutex};

tokio::task_local! {
    static NOW: Arc<Change>;
}

static LAST: AtomicI64 = AtomicI64::new(0);

/// What a request leaves running belongs to it, for a moment.
const TAIL: f64 = 30.0;

#[derive(Debug, Default)]
pub struct Change {
    /// The microsecond when it began.
    pub id: i64,
    access: Mutex<String>,
    /// Something, maybe nothing that can be put back.
    pub wrote: AtomicBool,
    /// It is in the activity log.
    pub said: AtomicBool,
    /// The name of what it was done to.
    pub about: Mutex<String>,
    /// How many files went to the bin.
    pub files: AtomicI64,
    until: AtomicI64,
}

impl Change {
    pub fn new(access: &str) -> Arc<Change> {
        let now = Time::now().micros();
        let was = LAST.try_update(Relaxed, Relaxed, |l| Some(now.max(l + 1))).unwrap_or_default();
        Arc::new(Change { id: now.max(was + 1), access: Mutex::new(access.into()), ..Default::default() })
    }

    /// The permission that it took.
    pub fn access(&self) -> String {
        self.access.lock().unwrap().clone()
    }

    /// It takes another one.
    pub fn takes(&self, access: &str) {
        *self.access.lock().unwrap() = access.into();
    }

    /// The request is over.
    pub fn end(&self) {
        self.until.store(Time::now().plus(TAIL).micros(), Relaxed);
    }

    fn over(&self) -> bool {
        let until = self.until.load(Relaxed);
        until != 0 && Time::now().micros() > until
    }
}

/// What is written in there is part of it.
pub async fn within<F: Future>(c: Arc<Change>, f: F) -> F::Output {
    NOW.scope(c, f).await
}

/// The change that is going on here.
pub fn now() -> Option<Arc<Change>> {
    NOW.try_with(Arc::clone).ok().filter(|c| !c.over())
}

/// Whether a statement writes, and somebody must be told that it is part of a change.
pub(crate) fn writes(sql: &str) -> bool {
    let verb = sql.trim_start().split(|c: char| !c.is_ascii_alphabetic()).next().unwrap_or_default();
    ["insert", "update", "delete", "with"].iter().any(|v| verb.eq_ignore_ascii_case(v)) && now().is_some()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test]
    async fn only_inside_a_request() {
        assert!(!writes("UPDATE x SET y = 1"));
        let c = Change::new("user");
        let d = Change::new("user");
        assert!(d.id > c.id);
        within(c.clone(), async {
            assert!(writes(" insert INTO x VALUES (1)") && writes("WITH a AS (SELECT 1) DELETE FROM b") && !writes("SELECT 1") && !writes(""));
            assert_eq!(now().map(|c| c.id), Some(c.id));
            c.until.store(1, Relaxed);
            assert!(now().is_none());
        })
        .await;
    }
}
