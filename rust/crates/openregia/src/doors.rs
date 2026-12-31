//! The ports. They are opened once, and handed on to whoever answers at them: while that one starts again, who arrives waits.

use crate::Result;
use radio::Config;
use rustix::io::{FdFlags, fcntl_setfd};
use std::net::{SocketAddr, TcpListener};
use std::os::fd::{AsRawFd, FromRawFd, OwnedFd, RawFd};

const NAME: &str = "OPENREGIA_DOORS";

/// Opens an address such as ":8080", for both kinds of addresses when the computer has them.
fn open(address: &str) -> std::io::Result<TcpListener> {
    let all = |ip: &str| TcpListener::bind(format!("{ip}{address}"));
    if address.starts_with(':') { all("[::]").or_else(|_| all("0.0.0.0")) } else { TcpListener::bind(address) }
}

/// Opens them all. It gives back how to call them for the one that comes next.
pub fn open_all(cfg: &Config) -> Result<(Vec<TcpListener>, (&'static str, String))> {
    let (mut all, mut names) = (vec![], vec![]);
    // Without the first and the third there is no radio. The others can be missing.
    for (name, address, needed) in
        [("web", &cfg.http, true), ("https", &cfg.https, false), ("streaming", &cfg.stream, true), ("shoutcast", &cfg.shoutcast, false), ("sftp", &cfg.sftp, false)]
    {
        match open(address) {
            Ok(l) => {
                fcntl_setfd(&l, FdFlags::empty())?; // the next program finds it open
                names.push(format!("{name}={}", l.as_raw_fd()));
                all.push(l);
            }
            Err(e) if needed => return Err(format!("{name}: {address}: {e}").into()),
            Err(e) => eprintln!("{name} is not available: {address}: {e}"),
        }
    }
    Ok((all, (NAME, names.join(","))))
}

/// Takes one that is open already. If there is none, somebody started this program by itself.
pub fn take(name: &str, address: &str) -> std::io::Result<TcpListener> {
    let all = std::env::var(NAME).unwrap_or_default();
    let number = all.split(',').filter_map(|p| p.split_once('=')).find(|p| p.0 == name).and_then(|p| p.1.parse::<RawFd>().ok());
    let l = match number {
        // SAFETY: the supervisor left this number open for us, and nobody else takes it.
        #[allow(unsafe_code)]
        Some(n) => TcpListener::from(unsafe { OwnedFd::from_raw_fd(n) }),
        None if all.is_empty() => open(address)?,
        None => return Err(std::io::ErrorKind::NotConnected.into()),
    };
    fcntl_setfd(&l, FdFlags::CLOEXEC)?;
    l.set_nonblocking(true)?;
    Ok(l)
}

pub fn port(a: &TcpListener) -> Option<SocketAddr> {
    a.local_addr().ok()
}
