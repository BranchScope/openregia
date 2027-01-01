//! What an encoder hears: the station, or the sound that its address has of its own. That one is made from the same samples before the station
//! changed them, only while the encoder runs: each sample has the same place in the broadcast, and nobody hears when it comes or goes.

use crate::Tell;
use crate::master::{Block, Master};
use sound::ear::{Tone, Toner};
use sound::{Frame, to_16};
use std::sync::Arc;
use std::time::Duration;
use wire::News;

pub struct Ears<'a> {
    pub master: &'a Master,
    tone: Box<dyn Fn() -> Tone + 'a>,
    /// Who is told when a sound begins to be made, and when it is not any more.
    told: Option<(&'a Tell, String)>,
    toner: Option<Toner>,
    began: bool,
    station: Vec<Frame>,
    pcm: Vec<[i16; 2]>,
}

fn floats(pcm: &[[i16; 2]], out: &mut Vec<Frame>) {
    out.clear();
    out.extend(pcm.iter().map(|f| f.map(|v| v as f32 / 32767.0)));
}

impl<'a> Ears<'a> {
    /// The sound of the station.
    pub fn of_station(master: &'a Master) -> Ears<'a> {
        Ears { master, tone: Box::new(|| Tone::Station), told: None, toner: None, began: false, station: vec![], pcm: vec![] }
    }

    /// The sound of an address, which can change at any moment.
    pub fn of_address(master: &'a Master, tell: &'a Tell, own: &str, tone: impl Fn() -> Tone + 'a) -> Ears<'a> {
        let mut e = Ears::of_station(master);
        (e.tone, e.told) = (Box::new(tone), Some((tell, own.to_string())));
        e
    }

    fn tell(&self, on: bool) {
        if let Some((t, of)) = &self.told {
            t.note(News::Tone { of: of.clone(), on });
        }
    }

    /// The samples of a block. Each block is asked for once, one after the other.
    pub fn hear<'b>(&'b mut self, b: &'b Arc<Block>) -> &'b [[i16; 2]] {
        let want = if b.raw.is_some() { (self.tone)() } else { Tone::Station };
        let began = std::mem::replace(&mut self.began, true);
        if want != Tone::Station && self.toner.is_none() {
            let mut t = Toner::new(want);
            // What has just been on air, for the filters and for what sets the volume by itself.
            for x in self.master.read(0, b.from, Duration::ZERO).iter().filter(|x| x.till() <= b.from) {
                if let Some(raw) = &x.raw {
                    t.apply(raw, raw);
                }
            }
            if began {
                t.come();
            }
            self.toner = Some(t);
            self.tell(true);
        }
        let Some(t) = &mut self.toner else { return &b.pcm };
        t.set(want);
        if t.idle() {
            self.toner = None;
            self.tell(false);
            return &b.pcm;
        }
        floats(&b.pcm, &mut self.station);
        self.pcm.clear();
        to_16(t.apply(&self.station, b.raw.as_ref().unwrap_or(&self.station)), &mut self.pcm);
        &self.pcm
    }
}

impl Drop for Ears<'_> {
    fn drop(&mut self) {
        if self.toner.is_some() {
            self.tell(false);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::master::{BLOCK, Shown};
    use std::sync::Mutex;

    #[test]
    fn an_address_has_its_own_sound_at_the_same_place() {
        let (m, tell, tone) = (Master::default(), Tell::default(), Mutex::new(Tone::Plain));
        m.keep(1.0);
        m.set_on_at(true, 1024);
        let shown = Arc::new(Shown::default());
        for i in 0..40 {
            m.push(vec![[i * 100; 2]; BLOCK], Some(vec![[i as f32 / 100.0; 2]; BLOCK]), &shown, None);
        }
        let all = m.read(0, 0, Duration::ZERO);
        let mut e = Ears::of_address(&m, &tell, "7", || *tone.lock().unwrap());
        let at = |i: usize| all[i].from / BLOCK as i64 - 1;
        assert_eq!(e.hear(&all[5])[9], [(at(5) as f32 / 100.0 * 32767.0).round() as i16; 2]);
        *tone.lock().unwrap() = Tone::Station;
        assert_ne!(e.hear(&all[6])[0], all[6].pcm[0]);
        e.hear(&all[7]);
        assert_eq!(e.hear(&all[8]), all[8].pcm);
        assert!(e.toner.is_none());
    }
}
