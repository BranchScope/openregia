//! Reads texts aloud with Supertonic 3: the same voice speaks 31 languages, and words of another one in the middle of a sentence.
//! The way the model is run comes from https://github.com/supertone-inc/supertonic (MIT).

use crate::onnx::{From, Model, Wrong, floats, whole};
use crate::shape::{RATE, find, level, put, stress, trim};
use crate::text::{LANGS, marks, ready};
use rand::{Rng, SeedableRng, rngs::StdRng};
use serde_json::Value;
use std::collections::HashMap;
use unicode_normalization::UnicodeNormalization;

/// How much of what makes the voice its own, and how fast.
fn tone(t: &str) -> (f32, f32) {
    match t {
        "calm" => (0.75, 0.95),
        "lively" => (1.6, 1.09),
        _ => (1.0, 1.05),
    }
}

#[derive(Clone, Default)]
struct Table {
    shape: Vec<usize>,
    data: Vec<f32>,
}

#[derive(Clone, Default)]
struct Style {
    look: Table,
    pace: Table,
}

/// A text the way the voice wants it.
struct Line {
    ids: Vec<i64>,
    mask: Vec<f32>,
    seconds: f32,
}

pub struct Natural<G> {
    /// Gives the content of one of the files of the voice.
    get: G,
    length: Model,
    text: Model,
    paint: Model,
    sound: Model,
    ids: Vec<i64>,
    step: usize,
    size: usize,
    styles: HashMap<String, Style>,
}

impl<G: Fn(&str) -> Result<Vec<u8>, Wrong>> Natural<G> {
    pub fn new(get: G) -> Result<Self, Wrong> {
        let model = |n: &str| Model::load(From::Bytes(&get(n)?));
        let (length, text, paint, sound) = (model("duration_predictor.onnx")?, model("text_encoder.onnx")?, model("vector_estimator.onnx")?, model("vocoder.onnx")?);
        let c: Value = serde_json::from_slice(&get("tts.json")?)?;
        let n = |p: &str| c.pointer(p).and_then(Value::as_u64).map(|n| n as usize).ok_or("tts.json is not as it should be");
        let k = n("/ttl/chunk_compress_factor")?;
        let (step, size) = (n("/ae/base_chunk_size")? * k, n("/ttl/latent_dim")? * k);
        let ids = serde_json::from_slice(&get("unicode_indexer.json")?)?;
        Ok(Self { get, length, text, paint, sound, ids, step, size, styles: HashMap::new() })
    }

    fn known(&mut self, name: &str) -> Result<Style, Wrong> {
        fn flat(v: &Value, to: &mut Vec<f32>) {
            match v {
                Value::Array(a) => a.iter().for_each(|v| flat(v, to)),
                v => to.push(v.as_f64().unwrap_or(0.0) as f32),
            }
        }
        if !self.styles.contains_key(name) {
            let s: Value = serde_json::from_slice(&(self.get)(&format!("{name}.json"))?)?;
            let table = |k: &str| {
                let mut data = vec![];
                flat(&s[k]["data"], &mut data);
                let shape: Vec<usize> = serde_json::from_value(s[k]["dims"].clone())?;
                if shape.iter().product::<usize>() == data.len() {
                    Ok::<_, Wrong>(Table { shape, data })
                } else {
                    Err("the file of a voice is not as it should be".into())
                }
            };
            self.styles.insert(name.into(), Style { look: table("style_ttl")?, pace: table("style_dp")? });
        }
        Ok(self.styles[name].clone())
    }

    /// much moves the voice away from the average of the others: more of its own character.
    fn style(&mut self, name: &str, much: f32) -> Result<Style, Wrong> {
        let mut own = self.known(name)?;
        if much != 1.0 {
            let others = ["1", "2", "3", "4", "5"].map(|n| self.known(&format!("{}{n}", name.get(..1).unwrap_or_default())));
            let others = others.into_iter().collect::<Result<Vec<_>, _>>()?;
            for (i, v) in own.look.data.iter_mut().enumerate() {
                let mean = others.iter().map(|o| o.look.data[i]).sum::<f32>() / others.len() as f32;
                *v = mean + much * (*v - mean);
            }
        }
        Ok(own)
    }

    fn clean(&self, t: &str) -> String {
        let mut s = String::new();
        for c in t.chars() {
            match c {
                '–' | '‑' => s.push('-'),
                '—' => s.push_str(", "),
                '“' | '”' | '«' | '»' => s.push('"'),
                '‘' | '’' | '´' | '`' => s.push('\''),
                '_' | '|' | '#' | '→' | '←' | '\\' | '*' | '[' | ']' => s.push(' '),
                '@' => s.push_str(" at "),
                '&' => s.push_str(" & "),
                c => s.push(c),
            }
        }
        let s: String = s.nfkd().filter(|c| self.ids.get(*c as usize).is_some_and(|i| *i >= 0)).collect();
        let mut out = String::new();
        for w in s.split_whitespace() {
            if !out.is_empty() && !w.starts_with([',', '.', '!', '?', ';', ':', '\'']) {
                out.push(' ');
            }
            out.push_str(w);
        }
        out
    }

    /// How many seconds a text takes, and the text the way the voice wants it.
    fn lasts(&mut self, text: &str, lang: &str, style: &Style) -> Result<Line, Wrong> {
        let mut t = self.clean(text);
        if !t.ends_with(['.', '!', '?', ';', ':', ',', ')', '…', '。', '」', ']', '"', '\'', '´']) {
            t.push('.');
        }
        let ids: Vec<i64> = format!("<{lang}>{t}</{lang}>").chars().map(|c| self.ids.get(c as usize).copied().unwrap_or(-1)).collect();
        let mask = vec![1f32; ids.len()];
        let n = ids.len();
        let d = self.length.run(vec![
            whole("text_ids", &[1, n], &ids)?,
            floats("style_dp", &style.pace.shape, &style.pace.data)?,
            floats("text_mask", &[1, 1, n], &mask)?,
        ])?;
        Ok(Line { ids, mask, seconds: *d.first().ok_or("no length")? })
    }

    /// One sentence, or a few short ones.
    fn say(&mut self, text: &str, lang: &str, style: &Style, speed: f32) -> Result<Vec<f32>, Wrong> {
        const STEPS: usize = 8;
        if !text.contains(char::is_alphanumeric) {
            return Ok(vec![]);
        }
        let line = self.lasts(text, lang, style)?;
        let (n, look) = (line.ids.len(), &style.look);
        let (dim, ids, mask) = (self.size, whole("text_ids", &[1, n], &line.ids)?, || floats("text_mask", &[1, 1, n], &line.mask));
        let emb = self.text.run(vec![ids, floats("style_ttl", &look.shape, &look.data)?, mask()?])?;
        let long = (line.seconds / speed * RATE as f32) as usize;
        let size = long.div_ceil(self.step);
        let mut noise = StdRng::seed_from_u64(n as u64); // the same words always sound the same
        let mut x: Vec<f32> = (0..dim * size)
            .map(|_| {
                let (a, b): (f32, f32) = (1.0 - noise.random::<f32>(), noise.random());
                (-2.0 * a.ln()).sqrt() * (2.0 * std::f32::consts::PI * b).cos()
            })
            .collect();
        let (room, all) = (vec![1f32; size], [STEPS as f32]);
        for i in 0..STEPS {
            let now = [i as f32];
            x = self.paint.run(vec![
                floats("noisy_latent", &[1, dim, size], &x)?,
                floats("text_emb", &[1, emb.len() / n, n], &emb)?,
                floats("style_ttl", &look.shape, &look.data)?,
                mask()?,
                floats("latent_mask", &[1, 1, size], &room)?,
                floats("current_step", &[1], &now)?,
                floats("total_step", &[1], &all)?,
            ])?;
        }
        let mut out = self.sound.run(vec![floats("latent", &[1, dim, size], &x)?])?;
        out.truncate(long);
        Ok(out)
    }

    /// A sentence with *words to stress* and [en: words of another language].
    fn marked(&mut self, text: &str, lang: &str, style: &Style, speed: f32) -> Result<Vec<f32>, Wrong> {
        let (out, todo) = marks(text);
        let mut x = self.say(&out, lang, style, speed)?;
        let mut found = vec![];
        for m in todo {
            let alone = self.say(&m.words, lang, style, speed)?;
            let mut till = |n: usize| if out[..n].trim().is_empty() { Ok(0.0) } else { self.lasts(&out[..n], lang, style).map(|l| l.seconds) };
            let near = (till(m.at)? + till(m.at + m.words.len())?) / 2.0 / till(out.len())?;
            found.extend(find(&x, trim(&alone), near).map(|(a, b)| (a, b, m)));
        }
        found.sort_by_key(|f| std::cmp::Reverse((f.0, f.1)));
        for (a, mut b, m) in found {
            if let Some(other) = m.lang.filter(|o| o != lang && LANGS.contains(&o.as_str())) {
                let y = self.say(&format!("{},", m.words), &other, style, speed)?;
                let before = x.len();
                x = put(&x, a, b, trim(&y).to_vec());
                b = (b + x.len()).saturating_sub(before);
            }
            if m.strong {
                x = stress(&x, a, b);
            }
        }
        Ok(x)
    }

    pub fn read(&mut self, text: &str, lang: &str, name: &str, speed: f32, mood: &str) -> Result<Vec<f32>, Wrong> {
        let (much, pace) = tone(mood);
        let style = self.style(name, much)?;
        let speed = (speed * pace).clamp(0.5, 2.0);
        let (mut all, mut end) = (vec![], 0);
        for block in ready(text, lang) {
            for s in block {
                let x = self.marked(&s, lang, &style, speed)?;
                if !x.is_empty() {
                    all.extend_from_slice(&x);
                    end = all.len();
                    all.resize(end + (RATE as f32 * 0.22 / speed) as usize, 0.0);
                }
            }
            if !all.is_empty() {
                all.resize(all.len() + RATE * 3 / 10, 0.0);
            }
        }
        all.truncate(end);
        level(&mut all);
        Ok(all)
    }
}
