//! Mixing like a DJ: the next track has a similar tempo and a key that goes well, and starts on the beat of the one before. Nothing is
//! stretched: the sound stays the one of the files.

use super::*;
use data::Media;

/// Two tracks whose tempo differs by more are not put together.
const SAME_TEMPO: f64 = 0.04;
/// Seconds that the beats may move apart by the end of the overlap.
const MAX_DRIFT: f64 = 0.05;

/// How different two tempos are. Twice as fast is the same beat.
pub fn tempo_gap(a: f64, b: f64) -> f64 {
    if a <= 0.0 || b <= 0.0 {
        return 1.0;
    }
    [0.5, 1.0, 2.0].iter().map(|k| (a * k - b).abs() / b).fold(1.0, f64::min)
}

pub(super) fn said(it: &Track) -> String {
    note("goes_well_after_the_track_before", &[("bpm", &((it.bpm + 0.5) as i64)), ("key", &it.key)])
}

impl Planner {
    /// The track that goes best after the last one, among the first of the list that may play now.
    pub(super) fn goes_with<'a>(&self, list: &'a [Track], good: &dyn Fn(&Track) -> bool) -> Option<&'a Track> {
        let last = self.recent.iter().find(|h| !h.jingle).filter(|h| h.bpm != 0.0)?;
        let mut best: Option<(&Track, f64)> = None;
        for (seen, it) in list.iter().filter(|it| it.bpm != 0.0 && good(it)).take(60).enumerate() {
            let gap = tempo_gap(last.bpm, it.bpm);
            // The order still counts: it keeps things varied.
            let mut cost = gap * 100.0 + [0.0, 0.3, 2.0][files::near_keys(&last.key, &it.key)] + (seen + 1) as f64 * 0.03;
            if gap > SAME_TEMPO {
                cost += 20.0;
            }
            if best.is_none_or(|b| cost < b.1) {
                best = Some((it, cost));
            }
        }
        best.map(|b| b.0)
    }
}

/// How a track leaves room for another.
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct Mix {
    /// The track that follows.
    pub next: i64,
    /// Where the first one ends.
    pub out: f64,
    /// How long they play together.
    pub long: f64,
    /// Where the second one starts.
    pub start: f64,
    /// On the beat.
    pub beat: bool,
}

/// Puts the beginning of a track on a beat of the one before. None: their beats do not go together.
pub fn plan_mix(a: &Media, b: &Media, (a_in, a_out): (f64, f64), (b_in, b_out): (f64, f64)) -> Option<Mix> {
    let (x, y) = (&a.beats, &b.beats);
    if !x.steady || !y.steady || x.out_period <= 0.0 || y.in_period <= 0.0 || tempo_gap(1.0 / x.out_period, 1.0 / y.in_period) > SAME_TEMPO {
        return None;
    }
    let mut p = y.in_period;
    while p < x.out_period / 1.4 {
        p *= 2.0;
    }
    while p > x.out_period * 1.4 {
        p /= 2.0;
    }
    let end = a_out.min(x.out_end);
    let drift = (p - x.out_period).abs();
    [32.0, 16.0, 8.0, 4.0].into_iter().find_map(|n| {
        let long = n * x.out_period;
        if !(1.5..=15.0).contains(&long) || n * drift > MAX_DRIFT || long > (a_out - a_in) / 4.0 || long > (b_out - b_in) / 4.0 {
            return None;
        }
        let at = x.out + ((end - long - x.out) / x.out_period).floor() * x.out_period;
        (at > a_in && at + long <= a_out + 0.05 && y.r#in >= b_in - 0.05).then_some(Mix { next: b.id, out: at + long, long, start: y.r#in, beat: true })
    })
}
