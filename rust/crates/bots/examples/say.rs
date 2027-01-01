//! Reads a text from the input and writes a WAV, to compare with the program of 1.x:
//!   say piper VOICE.onnx SPEED      say natural FOLDER LANG NAME SPEED MOOD
use std::io::{Read, Write};

fn main() {
    let a: Vec<String> = std::env::args().skip(1).collect();
    let mut text = String::new();
    std::io::stdin().read_to_string(&mut text).unwrap();
    let (x, rate) = if a[0] == "piper" {
        bots::piper::Piper::load(a[1].as_ref()).unwrap().read(&text, a[2].parse().unwrap()).unwrap()
    } else {
        let d = std::path::PathBuf::from(&a[1]);
        let mut n = bots::natural::Natural::new(move |f: &str| Ok(std::fs::read(d.join(f))?)).unwrap();
        (n.read(&text, &a[2], &a[3], a[4].parse().unwrap(), a.get(5).map_or("", String::as_str)).unwrap(), bots::shape::RATE as u32)
    };
    std::io::stdout().write_all(&bots::onnx::wav(&x, rate)).unwrap();
}
