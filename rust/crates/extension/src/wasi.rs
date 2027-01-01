//! The part of WASI (preview 1) that a program without files and without network needs. Everything else answers "not here".

use crate::{Fault, Host, Running};
use std::io::Read;
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};
use wasmi::{Caller, Error, ExternType, Linker, Memory, Module, Val, ValType};

pub const NAME: &str = "wasi_snapshot_preview1";
const OK: i32 = 0;
const BAD_FILE: i32 = 8;
const INVALID: i32 = 28;
const NOT_HERE: i32 = 52;
const NOT_A_FILE: i32 = 70; // where one could go back and forth

type At<'a, H> = Caller<'a, Running<H>>;

fn memory<H>(c: &At<'_, H>) -> Result<Memory, Error> {
    c.get_export("memory").and_then(|m| m.into_memory()).ok_or_else(|| Error::new("no memory"))
}

/// Some bytes of the program. None: they are not all inside its memory.
fn bytes<'a, H>(c: &'a At<'_, H>, m: Memory, at: u32, n: u32) -> Option<&'a [u8]> {
    m.data(c).get(at as usize..(at as usize).checked_add(n as usize)?)
}

fn number<H>(c: &At<'_, H>, m: Memory, at: u32) -> Option<u32> {
    Some(u32::from_le_bytes(bytes(c, m, at, 4)?.try_into().ok()?))
}

fn put<H>(c: &mut At<'_, H>, at: u32, b: &[u8]) -> Result<i32, Error> {
    let m = memory(c)?;
    let to = m.data_mut(c).get_mut(at as usize..(at as usize).saturating_add(b.len()));
    Ok(to.map_or(INVALID, |to| {
        to.copy_from_slice(b);
        OK
    }))
}

/// The pieces of memory of a read or of a write.
fn pieces<H>(c: &At<'_, H>, at: u32, n: u32) -> Result<Option<Vec<(u32, u32)>>, Error> {
    let m = memory(c)?;
    Ok((0..n.min(1024)).map(|i| Some((number(c, m, at.checked_add(i * 8)?)?, number(c, m, at.checked_add(i * 8 + 4)?)?))).collect())
}

/// Ends the program, and remembers why.
fn end<H>(c: &mut At<'_, H>, f: Fault) -> Error {
    c.data_mut().fault = Some(f);
    Error::new("ended")
}

fn now(which: u32, since: Instant) -> u64 {
    if which == 0 { SystemTime::now().duration_since(UNIX_EPOCH).unwrap_or_default().as_nanos() as u64 } else { since.elapsed().as_nanos() as u64 }
}

pub fn offer<H: Host + 'static>(l: &mut Linker<Running<H>>, module: &Module) -> Result<(), Error> {
    let began = Instant::now();
    l.func_wrap(NAME, "fd_write", |mut c: At<'_, H>, fd: u32, at: u32, n: u32, out: u32| -> Result<i32, Error> {
        if fd != 1 && fd != 2 {
            return Ok(BAD_FILE);
        }
        let Some(l) = pieces(&c, at, n)? else { return Ok(INVALID) };
        let m = memory(&c)?;
        let mut all = vec![];
        for (at, n) in l {
            let Some(b) = bytes(&c, m, at, n) else { return Ok(INVALID) };
            all.extend_from_slice(b);
        }
        if let Err(f) = c.data_mut().wrote(fd as usize - 1, &all) {
            return Err(end(&mut c, f));
        }
        put(&mut c, out, &(all.len() as u32).to_le_bytes())
    })?;
    l.func_wrap(NAME, "fd_read", |mut c: At<'_, H>, fd: u32, at: u32, n: u32, out: u32| -> Result<i32, Error> {
        if fd != 0 {
            return Ok(BAD_FILE);
        }
        let Some(l) = pieces(&c, at, n)? else { return Ok(INVALID) };
        let mut read = 0;
        for (at, n) in l {
            let q = &mut c.data_mut().to_read;
            let n = q.len().min(n as usize);
            let b: Vec<u8> = q.drain(..n).collect();
            if put(&mut c, at, &b)? != OK {
                return Ok(INVALID);
            }
            read += n as u32;
        }
        put(&mut c, out, &read.to_le_bytes()) // nothing: there is no more
    })?;
    // No words on its command line but its name, and nothing around it.
    for (what, count) in [("args_sizes_get", 1u32), ("environ_sizes_get", 0)] {
        l.func_wrap(NAME, what, move |mut c: At<'_, H>, n: u32, long: u32| -> Result<i32, Error> {
            put(&mut c, n, &count.to_le_bytes())?;
            put(&mut c, long, &(count * 10).to_le_bytes())
        })?;
    }
    l.func_wrap(NAME, "args_get", |mut c: At<'_, H>, list: u32, text: u32| -> Result<i32, Error> {
        put(&mut c, list, &text.to_le_bytes())?;
        put(&mut c, text, b"extension\0")
    })?;
    l.func_wrap(NAME, "environ_get", |_: At<'_, H>, _: u32, _: u32| OK)?;
    l.func_wrap(NAME, "clock_time_get", move |mut c: At<'_, H>, which: u32, _: u64, out: u32| -> Result<i32, Error> {
        put(&mut c, out, &now(which, began).to_le_bytes())
    })?;
    l.func_wrap(NAME, "clock_res_get", |mut c: At<'_, H>, _: u32, out: u32| -> Result<i32, Error> { put(&mut c, out, &1000u64.to_le_bytes()) })?;
    l.func_wrap(NAME, "random_get", |mut c: At<'_, H>, at: u32, n: u32| -> Result<i32, Error> {
        let mut b = vec![0; n.min(1 << 20) as usize];
        std::fs::File::open("/dev/urandom").and_then(|mut f| f.read_exact(&mut b)).map_err(|e| Error::new(e.to_string()))?;
        put(&mut c, at, &b)
    })?;
    l.func_wrap(NAME, "proc_exit", |_: At<'_, H>, n: i32| -> Result<(), Error> { Err(Error::i32_exit(n)) })?;
    l.func_wrap(NAME, "sched_yield", |_: At<'_, H>| OK)?;
    l.func_wrap(NAME, "fd_close", |_: At<'_, H>, _: u32| OK)?;
    l.func_wrap(NAME, "fd_fdstat_set_flags", |_: At<'_, H>, _: u32, _: u32| OK)?;
    l.func_wrap(NAME, "fd_seek", |_: At<'_, H>, _: u32, _: i64, _: u32, _: u32| NOT_A_FILE)?;
    // The first folder that there would be: there is none.
    l.func_wrap(NAME, "fd_prestat_get", |_: At<'_, H>, _: u32, _: u32| BAD_FILE)?;
    l.func_wrap(NAME, "fd_fdstat_get", |mut c: At<'_, H>, fd: u32, out: u32| -> Result<i32, Error> {
        if fd > 2 {
            return Ok(BAD_FILE);
        }
        let mut b = [0u8; 24];
        b[0] = 2; // something where one writes letter by letter
        b[8..16].copy_from_slice(&(if fd == 0 { 2u64 } else { 64 }).to_le_bytes()); // it can be read, or written
        put(&mut c, out, &b)
    })?;
    l.func_wrap(NAME, "poll_oneoff", move |mut c: At<'_, H>, subs: u32, out: u32, n: u32, count: u32| -> Result<i32, Error> {
        let m = memory(&c)?;
        let Some(all) = bytes(&c, m, subs, n.min(256) * 48).map(<[u8]>::to_vec) else { return Ok(INVALID) };
        let of = |s: &[u8], i: usize| u64::from_le_bytes(s[i..i + 8].try_into().unwrap());
        // How long each one waits. A text that arrives is always there already.
        let wait = |s: &[u8]| match s[8] {
            0 if s[40] & 1 == 1 => of(s, 24).saturating_sub(now(s[16] as u32, began)),
            0 => of(s, 24),
            _ => 0,
        };
        let Some(first) = all.chunks_exact(48).map(wait).min() else { return Ok(INVALID) };
        let left = c.data().until.saturating_duration_since(Instant::now());
        std::thread::sleep(Duration::from_nanos(first).min(left));
        if let Err(f) = c.data().in_time() {
            return Err(end(&mut c, f));
        }
        let mut done = vec![];
        for s in all.chunks_exact(48).filter(|s| wait(s) <= first || s[8] == 0 && s[40] & 1 == 1 && wait(s) == 0) {
            let mut e = [0u8; 32];
            e[..8].copy_from_slice(&s[..8]);
            e[10] = s[8];
            e[16] = 1;
            done.extend_from_slice(&e);
        }
        put(&mut c, out, &done)?;
        put(&mut c, count, &(done.len() as u32 / 32).to_le_bytes())
    })?;
    // The rest has a name, and nothing behind it. What is above stays: a second one with the same name is refused.
    for i in module.imports() {
        if let ExternType::Func(t) = i.ty() {
            let number = matches!(t.results(), [ValType::I32]);
            let _ = l.func_new(i.module(), i.name(), t.clone(), move |_, _, out| {
                if number {
                    out[0] = Val::I32(NOT_HERE);
                }
                Ok(())
            });
        }
    }
    Ok(())
}
