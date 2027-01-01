//! Writes words in the files of an Android app, which are not plain text: the strings have their length in front, and so has whatever
//! holds them.

use crate::Result;

/// The version in the templates.
const VERSION: u32 = 1_999_999_999;

fn u16_at(b: &[u8], i: usize) -> Result<usize> {
    b.get(i..i + 2).map(|x| u16::from_le_bytes([x[0], x[1]]) as usize).ok_or("a file of the template is cut".into())
}

fn u32_at(b: &[u8], i: usize) -> Result<usize> {
    b.get(i..i + 4).map(|x| u32::from_le_bytes([x[0], x[1], x[2], x[3]]) as usize).ok_or("a file of the template is cut".into())
}

/// The manifest of an APK: a header, the strings, and the rest, which speaks of them by number.
pub fn manifest(b: &[u8], words: &[(&str, String)], version: i64) -> Result<Vec<u8>> {
    let pool = u16_at(b, 2)?;
    if u16_at(b, 0)? != 3 || u16_at(b, pool)? != 1 || u32_at(b, pool + 16)? & 0x100 != 0 {
        return Err("the manifest is not as expected".into());
    }
    let (head, size, count) = (u16_at(b, pool + 2)?, u32_at(b, pool + 4)?, u32_at(b, pool + 8)?);
    let texts = pool + u32_at(b, pool + 20)?;
    let (mut offsets, mut all) = (vec![], vec![]);
    for i in 0..count {
        let at = texts + u32_at(b, pool + head + i * 4)?;
        let n = u16_at(b, at)?;
        let l: Vec<u16> = (0..n).map(|k| u16_at(b, at + 2 + k * 2).map(|x| x as u16)).collect::<Result<_>>()?;
        let old = String::from_utf16_lossy(&l);
        let new: Vec<u16> = words.iter().find(|w| w.0 == old).map_or(l, |w| w.1.encode_utf16().collect());
        offsets.extend((all.len() as u32).to_le_bytes());
        all.extend((new.len() as u16).to_le_bytes());
        new.iter().chain(&[0]).for_each(|c| all.extend(c.to_le_bytes()));
    }
    all.resize(all.len().next_multiple_of(4), 0);
    let mut strings = b[pool..pool + head].to_vec();
    strings[4..8].copy_from_slice(&((head + offsets.len() + all.len()) as u32).to_le_bytes());
    strings[20..24].copy_from_slice(&((head + offsets.len()) as u32).to_le_bytes());
    let mut out = [&b[..pool], &strings, &offsets, &all, &b[pool + size..]].concat();
    let whole = (out.len() as u32).to_le_bytes();
    out[4..8].copy_from_slice(&whole);
    let number = |n: u32| [&[8, 0, 0, 0x10][..], &n.to_le_bytes()].concat(); // a whole number in decimals
    let at = out.windows(8).position(|w| w == number(VERSION)).ok_or("the version is not there")?;
    out[at..at + 8].copy_from_slice(&number(version as u32));
    Ok(out)
}

/// The resources of an APK: the name of the app has 128 places of its own.
pub fn resources(b: &mut [u8], id: &str) -> Result<()> {
    let wide = |s: &str| -> Vec<u8> {
        let mut l: Vec<u8> = s.encode_utf16().flat_map(u16::to_le_bytes).collect();
        l.resize(256, 0);
        l
    };
    let old = wide("app.openregia.PACKAGE");
    let at = b.windows(256).position(|w| w == old).ok_or("the resources are not as expected")?;
    b[at..at + 256].copy_from_slice(&wide(id));
    Ok(())
}

/// The files of an AAB are messages of Protocol Buffers, one inside the other.
pub fn message(b: &[u8], words: &[(&str, String)], version: i64) -> Result<Vec<u8>> {
    let word = |s: &[u8]| match std::str::from_utf8(s) {
        Ok(s) if s == VERSION.to_string() => Some(version.to_string()),
        Ok(s) => words.iter().find(|w| w.0 == s).map(|w| w.1.clone()),
        Err(_) => None,
    };
    rewrite(b, &word, version as u64).ok_or("nothing to fill in".into())
}

/// None: it is not a message, or nothing in it changes.
fn rewrite(b: &[u8], word: &dyn Fn(&[u8]) -> Option<String>, version: u64) -> Option<Vec<u8>> {
    let (mut i, mut out, mut changed) = (0, vec![], false);
    while i < b.len() {
        let from = i;
        let tag = take(b, &mut i)?;
        if tag >> 3 == 0 {
            return None;
        }
        match tag & 7 {
            0 => {
                let n = take(b, &mut i)?;
                if n == VERSION as u64 {
                    put(&mut out, tag);
                    put(&mut out, version);
                    changed = true;
                    continue;
                }
            }
            1 => i += 8,
            5 => i += 4,
            2 => {
                let n = take(b, &mut i)? as usize;
                let inside = b.get(i..i.checked_add(n)?)?;
                i += n;
                if let Some(new) = word(inside).map(String::into_bytes).or_else(|| rewrite(inside, word, version)) {
                    put(&mut out, tag);
                    put(&mut out, new.len() as u64);
                    out.extend(new);
                    changed = true;
                    continue;
                }
            }
            _ => return None,
        }
        out.extend(b.get(from..i)?);
    }
    changed.then_some(out)
}

fn take(b: &[u8], i: &mut usize) -> Option<u64> {
    let mut n = 0;
    for shift in (0..64).step_by(7) {
        let x = *b.get(*i)?;
        *i += 1;
        n |= ((x & 0x7f) as u64) << shift;
        if x < 0x80 {
            return Some(n);
        }
    }
    None
}

fn put(out: &mut Vec<u8>, mut n: u64) {
    while n >= 0x80 {
        out.push(n as u8 | 0x80);
        n >>= 7;
    }
    out.push(n as u8);
}
