//! Runs a file through one of the ways to treat the sound: `process soft|radio|voice IN OUT.f32`. It is for comparing it with other programs.
use std::io::Write;

fn main() {
    let a: Vec<String> = std::env::args().collect();
    let how = match a[1].as_str() {
        "soft" => sound::dynamics::Processing::Soft,
        "radio" => sound::dynamics::Processing::Radio,
        "voice" => sound::dynamics::Processing::Voice,
        _ => sound::dynamics::Processing::None,
    };
    let (mut from, mut chain) = (sound::decode::open(&a[2], 0.0).unwrap(), sound::dynamics::Chain::new(&how));
    let mut out = std::io::BufWriter::new(std::fs::File::create(&a[3]).unwrap());
    let (mut held, mut more) = (vec![], true);
    while more || !held.is_empty() {
        while more && held.len() < 882 {
            more = from.more(&mut held).unwrap();
        }
        let n = held.len().min(882); // as the mixer does
        chain.apply(&mut held[..n]);
        held.drain(..n).flatten().for_each(|v| out.write_all(&v.to_le_bytes()).unwrap());
    }
}
