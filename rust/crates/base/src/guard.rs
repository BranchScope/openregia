//! Keeps the mistake made for one visitor away from everybody else, where one loop serves them all. A task of its own needs none of this.

use std::any::Any;
use std::panic::{AssertUnwindSafe, catch_unwind};

/// Does this, and if something unexpected happens writes it down and goes on without it.
pub fn keep<T>(place: &str, f: impl FnOnce() -> T) -> Option<T> {
    catch_unwind(AssertUnwindSafe(f)).inspect_err(|e| tracing::error!(place, why = said(&**e), "internal error")).ok()
}

/// What an unexpected error says of itself.
pub fn said(e: &(dyn Any + Send)) -> &str {
    e.downcast_ref::<String>().map(String::as_str).or_else(|| e.downcast_ref::<&str>().copied()).unwrap_or("?")
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn who_comes_after_is_served() {
        let served: Vec<_> = [1usize, 0, 2].iter().map(|n| keep("here", || 10 / n)).collect();
        assert_eq!(served, [Some(10), None, Some(5)]);
        assert_eq!(said(&*catch_unwind(|| panic!("so {}", 1)).unwrap_err()), "so 1");
    }
}
