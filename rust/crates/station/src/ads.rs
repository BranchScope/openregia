//! An ad that is not the same everywhere: who listens from some areas hears another recording in its place.
//!
//! Everybody's recording and the others begin and end with silence, and there each listener goes from one to the other, between two frames.
//! The frames of the others were encoded beforehand, once and for all: however many they are, they cost nothing.

use crate::frame::{Frame, frame};
use base::area::{Area, Spot, area_of};
use sound::RATE;
use sound::encode::Codec;
use std::collections::HashMap;
use std::sync::Arc;
use std::sync::atomic::{AtomicI64, Ordering};

/// The loudest that a sample of silence can be: -60 dB.
const SILENT: u16 = 33;
/// How much silence there must be before the others begin: more than any encoder holds back.
const QUIET: i64 = RATE as i64 / 5;
/// Without it after this long, everybody hears the same.
const LATEST: i64 = RATE as i64;
/// How far into the silence after it everybody is together again.
const TAIL: i64 = RATE as i64 / 8;

/// The frames of a recording, one after the other.
struct Frames {
    data: Vec<u8>,
    /// Where each begins, and the end of the last.
    at: Vec<usize>,
}

/// A quality of the ad, for each area. None: that of everybody.
type Sounds = Arc<Vec<Option<Frames>>>;

/// A way of encoding, and which address has a sound of its own. Empty: that of the station.
pub type Encoded = (Codec, u32, String);

pub struct Ad {
    pub id: i64,
    long: i64,
    areas: Vec<Area>,
    sounds: HashMap<Encoded, Sounds>,
    /// The places of the broadcast where the others go on air, and where they end. 0: not known yet.
    from: AtomicI64,
    till: AtomicI64,
}

impl Ad {
    /// Reads the sounds of an ad that will be on air soon.
    pub fn read(w: wire::Ad) -> std::io::Result<Ad> {
        let mut sounds = HashMap::<_, Vec<Option<Frames>>>::new();
        let many = w.versions.len();
        for (i, v) in w.versions.iter().enumerate() {
            for (codec, kbps, own, file) in &v.sounds {
                let f = Frames::new(std::fs::read(file)?, w.long + LATEST + QUIET + TAIL);
                sounds.entry((*codec, *kbps, own.clone())).or_insert_with(|| (0..many).map(|_| None).collect())[i] = f;
            }
        }
        Ok(Ad {
            id: w.id,
            long: w.long,
            areas: w.versions.into_iter().map(|v| v.area).collect(),
            sounds: sounds.into_iter().map(|(k, v)| (k, Arc::new(v))).collect(),
            from: AtomicI64::new(0),
            till: AtomicI64::new(0),
        })
    }

    /// Whether who is in an area hears something else in this place.
    pub fn covers(&self, place: i64) -> bool {
        let (from, till) = (self.from.load(Ordering::Acquire), self.till.load(Ordering::Acquire));
        from > 0 && place >= from && (till == 0 || place < till)
    }

    /// Everybody is together from a place on.
    fn stop(&self, at: i64) {
        let till = self.till.load(Ordering::Acquire);
        if till == 0 || till > at {
            self.till.store(at, Ordering::Release);
        }
    }

    pub fn area(&self, s: &Spot) -> Option<usize> {
        area_of(&self.areas, s)
    }
}

impl Frames {
    /// None: there is no sound in it. At the end it goes on with silence, as long as it takes.
    fn new(mut data: Vec<u8>, long: i64) -> Option<Frames> {
        let (mut at, mut each) = (vec![0], 0);
        while let Frame::Whole(size, samples) = frame(&data[at[at.len() - 1]..]) {
            (each, _) = (samples, at.push(at[at.len() - 1] + size));
        }
        let [.., last, end] = at[..] else { return None };
        data.truncate(end);
        let quiet = data[last..].to_vec();
        while (at.len() as i64 - 1) * each < long {
            data.extend_from_slice(&quiet);
            at.push(data.len());
        }
        Some(Frames { data, at })
    }
}

/// Some frames in a row that are not the same for everybody.
#[derive(Clone)]
pub struct Stretch {
    pub ad: Arc<Ad>,
    sounds: Option<Sounds>,
    first: usize,
    frames: usize,
}

impl Stretch {
    /// The frame that begins in a place.
    pub fn new(ad: Arc<Ad>, how: Encoded, place: i64, samples: i64) -> Stretch {
        let first = ((place - ad.from.load(Ordering::Acquire)).max(0) / samples) as usize;
        Stretch { sounds: ad.sounds.get(&how).cloned(), ad, first, frames: 1 }
    }

    /// One more.
    pub fn grow(&mut self) {
        self.frames += 1;
    }

    /// What an area hears in the place of them. None: the same.
    pub fn of(&self, area: Option<usize>) -> Option<&[u8]> {
        let f = self.sounds.as_ref()?.get(area?)?.as_ref()?;
        let end = (self.first + self.frames).min(f.at.len() - 1);
        Some(&f.data[f.at[end.saturating_sub(self.frames)]..f.at[end]])
    }
}

/// The ad on air, if it changes with the place: where it begins and where it ends come from the sound.
#[derive(Default)]
pub struct Turn {
    ad: Option<Arc<Ad>>,
    /// The track goes on air here.
    begins: i64,
    quiet: i64, // samples of silence, one after the other
}

impl Turn {
    /// Another track, or something else, goes on air from a place on.
    pub fn next(&mut self, ad: Option<Arc<Ad>>, at: i64) {
        if let Some(a) = self.ad.take() {
            a.stop(at);
        }
        *self = Turn { ad, begins: at, quiet: 0 };
    }

    pub fn on(&self) -> bool {
        self.ad.is_some()
    }

    /// Listens to some sound before anybody gets it. It answers once: whether the ad changes with the place, or could not.
    pub fn hear(&mut self, pcm: &[[i16; 2]], from: i64) -> Option<(i64, bool)> {
        let a = self.ad.as_ref()?;
        let till = a.till.load(Ordering::Relaxed);
        if till > 0 {
            if from > till + RATE as i64 {
                self.ad = None; // whoever still needs it has it
            }
            return None;
        }
        let began = a.from.load(Ordering::Relaxed) > 0;
        for (at, f) in (from..).zip(pcm).skip_while(|(at, _)| *at < self.begins) {
            let loud = f.iter().any(|v| v.unsigned_abs() > SILENT);
            if began {
                if loud {
                    a.till.store(at + a.long + TAIL, Ordering::Release);
                    return None;
                }
            } else if at > self.begins + LATEST {
                let id = a.id;
                self.ad = None;
                return Some((id, false));
            } else if loud {
                self.quiet = 0;
            } else {
                self.quiet += 1;
                if self.quiet == QUIET {
                    a.from.store(from + pcm.len() as i64, Ordering::Release);
                    return Some((a.id, true));
                }
            }
        }
        None
    }

    /// The one that the next samples may belong to.
    pub fn ad(&self) -> Option<Arc<Ad>> {
        self.ad.clone()
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::master::BLOCK;

    /// Frames of 48 kbps mono AAC at 44100 Hz, each with a letter of its own.
    fn frames(letters: &str) -> Vec<u8> {
        letters.bytes().flat_map(|c| [&[0xFF, 0xF1, 0x50, 0x80, 0x01, 0x3F, 0xFC][..], &[c, c]].concat()).collect()
    }

    fn said(b: &[u8]) -> String {
        b.chunks(9).map(|f| f[8] as char).collect()
    }

    #[test]
    fn each_area_hears_its_own_while_it_lasts() {
        let dir = std::env::temp_dir().join(format!("ads-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let file = dir.join("one");
        std::fs::write(&file, frames("abcdefgh.")).unwrap();
        let area = Area { countries: vec!["FR".into()], ..Default::default() };
        let sounds = vec![(Codec::Aac, 96, String::new(), file.to_string_lossy().into_owned())];
        let long = 10 * BLOCK as i64;
        let ad = Arc::new(Ad::read(wire::Ad { id: 7, long, versions: vec![wire::Version { area, sounds }] }).unwrap());
        let (fr, it) = (Spot { country: "FR".into(), ..Default::default() }, Spot { country: "IT".into(), ..Default::default() });
        assert_eq!((ad.area(&fr), ad.area(&it)), (Some(0), None));

        let (loud, quiet) = (vec![[9000, 9000]; BLOCK], vec![[0, 0]; BLOCK]);
        let mut t = Turn::default();
        let mut at = 1000;
        let mut go = |t: &mut Turn, pcm: &[[i16; 2]]| {
            let said = t.hear(pcm, at);
            at += BLOCK as i64;
            said
        };
        assert_eq!(go(&mut t, &loud), None);
        t.next(Some(ad.clone()), 1000 + BLOCK as i64 + 100);
        let news: Vec<_> = (0..12).filter_map(|_| go(&mut t, &quiet)).collect();
        assert_eq!(news, [(7, true)]);
        let from = ad.from.load(Ordering::Relaxed);
        assert!(from % BLOCK as i64 == 1000 && from - (1000 + BLOCK as i64 + 100) >= QUIET);
        assert!(ad.covers(from) && ad.covers(from + 100_000) && !ad.covers(from - 1));
        for _ in 0..10 {
            go(&mut t, &loud);
        }
        assert_eq!(ad.till.load(Ordering::Relaxed), 1000 + 13 * BLOCK as i64 + long + TAIL);

        let mut s = Stretch::new(ad.clone(), (Codec::Aac, 96, String::new()), from + 2 * 1024 + 10, 1024);
        s.grow();
        s.grow();
        assert_eq!(said(s.of(Some(0)).unwrap()), "cde");
        assert!(s.of(None).is_none());
        assert!(Stretch::new(ad.clone(), (Codec::Mp3, 128, String::new()), from, 1152).of(Some(0)).is_none());
        assert_eq!(said(Stretch::new(ad.clone(), (Codec::Aac, 96, String::new()), from + 30 * 1024, 1024).of(Some(0)).unwrap()), ".");

        t.next(None, from + 5000); // it was skipped
        assert!(ad.covers(from + 4999) && !ad.covers(from + 5000) && !t.on());

        // Something else is still playing over its beginning.
        t.next(Some(ad), 0);
        t.ad.as_ref().unwrap().from.store(0, Ordering::Relaxed);
        t.ad.as_ref().unwrap().till.store(0, Ordering::Relaxed);
        assert_eq!((0..60).filter_map(|i| t.hear(&loud, i * BLOCK as i64)).collect::<Vec<_>>(), [(7, false)]);
        std::fs::remove_dir_all(dir).unwrap();
    }
}
