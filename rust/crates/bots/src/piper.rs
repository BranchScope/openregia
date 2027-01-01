//! Reads texts aloud with the simple voices of the Piper project. How a word is pronounced comes from eSpeak NG.

use crate::onnx::{From, Model, Wrong, floats, place, whole};
use libloading::{Library, Symbol};
use serde::Deserialize;
use std::collections::HashMap;
use std::ffi::{CStr, CString, c_char, c_int, c_void};
use std::path::Path;
use std::sync::{LazyLock, Mutex};
use unicode_normalization::UnicodeNormalization;

/// The library keeps the voice in use for itself: one at a time.
static ESPEAK: LazyLock<Result<Mutex<Library>, String>> = LazyLock::new(|| {
    let data = CString::new(place().as_os_str().as_encoded_bytes()).map_err(|e| e.to_string())?;
    // SAFETY: the signatures are those of speak_lib.h.
    unsafe {
        let l = Library::new(place().join("libespeak-ng.so")).map_err(|e| e.to_string())?;
        let begin: Symbol<unsafe extern "C" fn(c_int, c_int, *const c_char, c_int) -> c_int> = l.get(b"espeak_Initialize\0").map_err(|e| e.to_string())?;
        if begin(2, 0, data.as_ptr(), 1 << 15) < 0 {
            return Err("eSpeak NG does not start".into());
        }
        Ok(Mutex::new(l))
    }
});

/// How a text is pronounced, sentence by sentence.
fn sounds(voice: &str, text: &str) -> Result<Vec<String>, Wrong> {
    let espeak = ESPEAK.as_ref().map_err(Clone::clone)?.lock().unwrap_or_else(std::sync::PoisonError::into_inner);
    let (voice, text) = (CString::new(voice)?, CString::new(text.replace('\0', ""))?);
    let (mut all, mut now) = (vec![], String::new());
    // SAFETY: as above. The text lives until the end, and what comes back is copied before the next call.
    unsafe {
        let set: Symbol<unsafe extern "C" fn(*const c_char) -> c_int> = espeak.get(b"espeak_SetVoiceByName\0")?;
        let say: Symbol<unsafe extern "C" fn(*mut *const c_void, c_int, c_int, *mut c_int) -> *const c_char> = espeak.get(b"espeak_TextToPhonemesWithTerminator\0")?;
        if set(voice.as_ptr()) != 0 {
            return Err(format!("no pronunciation for {voice:?}").into());
        }
        let mut at = text.as_ptr().cast::<c_void>();
        while !at.is_null() {
            let mut end = 0;
            let s = say(&mut at, 0, 2, &mut end);
            if !s.is_null() {
                // (en) before the words of another language is not to be read
                let mut deep = 0;
                now.extend(CStr::from_ptr(s).to_string_lossy().chars().filter(|c| {
                    deep += i32::from(*c == '(');
                    let keep = deep == 0;
                    deep -= i32::from(*c == ')' && deep > 0);
                    keep
                }));
            }
            // How the clause ends: CLAUSE_PERIOD and the others of translate.h
            let (sign, sentence) = match end & 0xF_FFFF {
                0x80028 => (".", true),
                0x82028 => ("?", true),
                0x8302d => ("!", true),
                0x41014 => (",", false),
                0x4001e => (":", false),
                0x4101e => (";", false),
                e => ("", e & 0x80000 != 0),
            };
            now.push_str(sign);
            if sentence {
                all.push(std::mem::take(&mut now));
            } else {
                now.push(' ');
            }
        }
    }
    if !now.trim().is_empty() {
        all.push(now);
    }
    Ok(all)
}

#[derive(Deserialize)]
struct Espeak {
    voice: String,
}

#[derive(Deserialize)]
struct Audio {
    sample_rate: u32,
}

#[derive(Deserialize, Default)]
struct Inference {
    noise_scale: Option<f32>,
    noise_w: Option<f32>,
}

#[derive(Deserialize)]
struct Config {
    espeak: Espeak,
    audio: Audio,
    #[serde(default)]
    inference: Inference,
    #[serde(default)]
    num_speakers: u32,
    #[serde(default)]
    default_speaker_id: i64,
    phoneme_id_map: HashMap<String, Vec<i64>>,
}

pub struct Piper {
    model: Model,
    config: Config,
}

impl Piper {
    /// The file of the voice, which has its settings next to it.
    pub fn load(file: &Path) -> Result<Self, Wrong> {
        let mut json = file.as_os_str().to_owned();
        json.push(".json");
        Ok(Self { config: serde_json::from_slice(&std::fs::read(json)?)?, model: Model::load(From::File(file.into()))? })
    }

    fn ids(&self, sentence: &str) -> Vec<i64> {
        let of = |k: &str| self.config.phoneme_id_map.get(k).map_or(&[][..], Vec::as_slice);
        let mut ids = [of("^"), of("_")].concat();
        for c in sentence.nfd() {
            let id = of(c.encode_utf8(&mut [0; 4]));
            if !id.is_empty() {
                ids.extend_from_slice(id);
                ids.extend_from_slice(of("_"));
            }
        }
        ids.extend_from_slice(of("$"));
        ids
    }

    /// The sound, and its samples per second.
    pub fn read(&mut self, text: &str, speed: f32) -> Result<(Vec<f32>, u32), Wrong> {
        let mut all = vec![];
        for s in sounds(&self.config.espeak.voice, text)? {
            let ids = self.ids(&s);
            let (long, i) = ([ids.len() as i64], &self.config.inference);
            let (scales, who) = ([i.noise_scale.unwrap_or(0.667), 1.0 / speed, i.noise_w.unwrap_or(0.8)], [self.config.default_speaker_id]);
            let mut inputs = vec![whole("input", &[1, ids.len()], &ids)?, whole("input_lengths", &[1], &long)?, floats("scales", &[3], &scales)?];
            if self.config.num_speakers > 1 {
                inputs.push(whole("sid", &[1], &who)?);
            }
            let x = self.model.run(inputs)?;
            let most = x.iter().fold(1e-8f32, |m, v| m.max(v.abs()));
            all.extend(x.iter().map(|v| v / most));
        }
        Ok((all, self.config.audio.sample_rate))
    }
}
