//! ONNX Runtime, which does the sums of the voices: loaded only when somebody needs it.

use ort::environment::Environment;
use ort::session::{Session, SessionInputValue};
use ort::value::TensorRef;
use std::borrow::Cow;
use std::path::PathBuf;
use std::sync::OnceLock;

pub type Wrong = Box<dyn std::error::Error + Send + Sync>;

/// Where its library, the one of the pronunciation and its data are.
pub fn place() -> PathBuf {
    std::env::var_os("VOICES_LIB").map_or_else(|| "/opt/voices".into(), Into::into)
}

fn begin() -> Result<&'static Environment, Wrong> {
    static DONE: OnceLock<Result<Environment, String>> = OnceLock::new();
    let begin = || {
        let b = ort::init_from(place().join("libonnxruntime.so")).map_err(said)?;
        b.with_telemetry(false).build().map_err(said) // nobody has to know how it is used
    };
    Ok(DONE.get_or_init(begin).as_ref().map_err(Clone::clone)?)
}

fn said(e: impl ToString) -> String {
    e.to_string()
}

pub struct Model(Session);

pub enum From<'a> {
    File(PathBuf),
    /// And the memory goes back between one sentence and the other.
    Bytes(&'a [u8]),
}

impl Model {
    pub fn load(from: From) -> Result<Self, Wrong> {
        let b = Session::builder(begin()?)?.with_intra_threads(2).map_err(said)?.with_inter_threads(1).map_err(said)?;
        let mut b = b.with_config_entry("session.intra_op.allow_spinning", "0").map_err(said)?;
        Ok(Self(match from {
            From::File(f) => b.commit_from_file(f)?,
            From::Bytes(d) => {
                let cpu = ort::ep::CPU::default().with_arena_allocator(false).build();
                b.with_memory_pattern(false).map_err(said)?.with_execution_providers([cpu]).map_err(said)?.commit_from_memory(d)?
            }
        }))
    }

    /// The first thing it answers, which is always numbers.
    pub fn run(&mut self, inputs: Vec<(Cow<'_, str>, SessionInputValue<'_>)>) -> Result<Vec<f32>, Wrong> {
        let out = self.0.run(inputs)?;
        Ok(out[0].try_extract_tensor::<f32>()?.1.to_vec())
    }
}

pub fn floats<'a>(name: &'static str, shape: &[usize], data: &'a [f32]) -> Result<(Cow<'static, str>, SessionInputValue<'a>), Wrong> {
    Ok((name.into(), TensorRef::from_array_view((shape.to_vec(), data))?.into()))
}

pub fn whole<'a>(name: &'static str, shape: &[usize], data: &'a [i64]) -> Result<(Cow<'static, str>, SessionInputValue<'a>), Wrong> {
    Ok((name.into(), TensorRef::from_array_view((shape.to_vec(), data))?.into()))
}

/// A file with this sound, in one channel.
pub fn wav(x: &[f32], rate: u32) -> Vec<u8> {
    let size = (x.len() * 2) as u32;
    let mut w = Vec::with_capacity(44 + x.len() * 2);
    w.extend_from_slice(b"RIFF");
    w.extend_from_slice(&(36 + size).to_le_bytes());
    w.extend_from_slice(b"WAVEfmt ");
    for (n, long) in [(16, 4), (1, 2), (1, 2), (rate, 4), (rate * 2, 4), (2, 2), (16, 2)] {
        w.extend_from_slice(&n.to_le_bytes()[..long]);
    }
    w.extend_from_slice(b"data");
    w.extend_from_slice(&size.to_le_bytes());
    x.iter().for_each(|v| w.extend_from_slice(&((v.clamp(-1.0, 1.0) * 32767.0) as i16).to_le_bytes()));
    w
}
