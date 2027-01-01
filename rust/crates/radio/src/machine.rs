//! How busy this computer is.

use serde::Serialize;
use std::collections::HashMap;
use std::path::Path;
use std::sync::Mutex;
use std::time::Instant;

#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct Load {
    /// Percent of the whole processor.
    pub cpu: f64,
    pub cores: i64,
    pub memory: u64,
    pub total: u64,
    /// Bytes a second.
    #[serde(rename = "in")]
    pub came: f64,
    pub out: f64,
}

#[derive(Default)]
struct Was {
    at: Option<Instant>,
    busy: (u64, u64), // working, in all
    net: (u64, u64),
    last: Load,
}

/// Works it out from one time to the next.
#[derive(Default)]
pub struct Machine(Mutex<Was>);

pub(crate) fn proc(name: &str) -> String {
    std::fs::read_to_string(Path::new("/proc").join(name)).unwrap_or_default()
}

fn numbers(l: &str) -> Vec<u64> {
    l.split_whitespace().filter_map(|w| w.parse().ok()).collect()
}

/// How long the processors have worked, and how long there has been in all.
pub fn processor(stat: &str) -> (u64, u64) {
    let n = numbers(stat.lines().next().unwrap_or_default());
    let all = n.iter().take(8).sum(); // the rest is already counted
    let idle = n.iter().skip(3).take(2).sum::<u64>();
    (all - idle, all)
}

/// Bytes that came in and went out, of every connection that leaves this computer.
pub fn network(dev: &str) -> (u64, u64) {
    let each = dev.lines().filter_map(|l| l.split_once(':')).filter(|(n, _)| n.trim() != "lo").map(|(_, l)| numbers(l));
    each.filter(|n| n.len() > 8).fold((0, 0), |(a, b), n| (a + n[0], b + n[8]))
}

/// Bytes, by name: MemTotal, MemAvailable, SwapTotal...
pub fn memory() -> HashMap<String, u64> {
    proc("meminfo").lines().filter_map(|l| l.split_once(':')).filter_map(|(k, v)| Some((k.to_string(), numbers(v).first()? * 1024))).collect()
}

/// Of the last 1, 5 and 15 minutes.
pub fn waiting() -> [f64; 3] {
    let l = proc("loadavg");
    let mut n = l.split_whitespace().filter_map(|w| w.parse().ok());
    std::array::from_fn(|_| n.next().unwrap_or(0.0))
}

pub fn cores() -> i64 {
    std::thread::available_parallelism().map_or(1, |n| n.get() as i64)
}

/// Bytes free for us, and in all.
pub fn disk(p: &Path) -> Option<(u64, u64, u64)> {
    let s = rustix::fs::statvfs(p).ok()?;
    Some((s.f_bavail * s.f_frsize, s.f_blocks * s.f_frsize, s.f_blocks.saturating_sub(s.f_bfree) * s.f_frsize))
}

impl Machine {
    /// Since the last time, at least a second ago.
    pub fn load(&self) -> Load {
        let mut w = self.0.lock().unwrap();
        let dt = w.at.map_or(f64::MAX, |t| t.elapsed().as_secs_f64());
        if dt < 0.9 {
            return w.last.clone();
        }
        let fresh = dt > 30.0; // too long ago to say anything about now
        let (busy, net, mem) = (processor(&proc("stat")), network(&proc("net/dev")), memory());
        let of = |k: &str| mem.get(k).copied().unwrap_or(0);
        let mut l = Load { cores: cores(), total: of("MemTotal"), memory: of("MemTotal").saturating_sub(of("MemAvailable")), ..w.last.clone() };
        if !fresh {
            let all = busy.1.saturating_sub(w.busy.1);
            if all > 0 {
                l.cpu = 100.0 * busy.0.saturating_sub(w.busy.0) as f64 / all as f64;
            }
            (l.came, l.out) = (net.0.saturating_sub(w.net.0) as f64 / dt, net.1.saturating_sub(w.net.1) as f64 / dt);
        }
        *w = Was { at: Some(Instant::now()), busy, net, last: l.clone() };
        l
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn what_the_system_says() {
        assert_eq!(processor("cpu  100 0 50 800 40 0 10 0 0 0\ncpu0 1 2 3"), (160, 1000));
        let dev = "Inter-|   Receive\n face |bytes\n    lo: 5 1 0 0 0 0 0 0 5 1 0 0 0 0 0 0\n  eth0: 100 1 0 0 0 0 0 0 70 1 0 0 0 0 0 0\n  eth1:1 1 0 0 0 0 0 0 2 1 0 0 0 0 0 0";
        assert_eq!(network(dev), (101, 72));
        assert!(memory()["MemTotal"] > 1 << 20 && cores() > 0 && disk(Path::new("/")).unwrap().1 > 0);
    }
}
