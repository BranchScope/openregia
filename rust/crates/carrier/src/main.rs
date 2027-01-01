//! The carrier keeps the connections with the video platforms open while OpenRegia is updated, and keeps the music going for
//! who listens: see `video::carry` and `porter`.
//!
//! Its image has a number of its own, `PROTOCOL`, and is built again only when that changes.

use porter::Porter;
use std::os::unix::fs::PermissionsExt;
use std::os::unix::net::UnixListener;
use std::process::ExitCode;
use std::sync::Arc;
use video::carry::{PROTOCOL, Server, apart, socket};

fn main() -> ExitCode {
    if std::env::args().nth(1).as_deref() == Some("check") {
        return if apart() { ExitCode::SUCCESS } else { ExitCode::FAILURE };
    }
    tracing_subscriber::fmt().with_ansi(false).with_target(false).with_max_level(tracing::Level::INFO).init();
    match run() {
        Ok(()) => ExitCode::SUCCESS,
        Err(e) => {
            tracing::error!(err = %e, "the carrier can't start");
            ExitCode::FAILURE
        }
    }
}

fn run() -> std::io::Result<()> {
    let at = socket();
    let _ = std::fs::remove_file(&at); // of the one that was here before
    let door = UnixListener::bind(&at)?;
    std::fs::set_permissions(&at, std::fs::Permissions::from_mode(0o666))?; // only the containers with this volume can reach it
    let mut end = signal_hook::iterator::Signals::new([signal_hook::consts::SIGTERM, signal_hook::consts::SIGINT])?;
    let porter = Arc::new(Porter::default());
    porter.open();
    let lives = Arc::new(Server::with_porter(porter));
    let them = lives.clone();
    std::thread::spawn(move || {
        if end.forever().next().is_some() {
            them.close();
            std::process::exit(0);
        }
    });
    tracing::info!(protocol = PROTOCOL, "the carrier is ready");
    lives.serve(&door)
}
