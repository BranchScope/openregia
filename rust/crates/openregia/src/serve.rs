//! The process that does everything but the sound.

use crate::supervisor::AGAIN;
use crate::{Result, doors, log};
use api::{Door, Server};
use radio::{App, Config};
use rustix::process::{Signal, set_parent_process_death_signal};
use std::time::Duration;
use tokio::net::TcpListener;
use tokio::signal::unix::{SignalKind, signal};

fn runtime() -> std::io::Result<tokio::runtime::Runtime> {
    // Nothing here keeps a processor busy: a few threads are enough, whatever the computer.
    let n = std::thread::available_parallelism().map_or(2, |n| n.get()).clamp(2, 4);
    tokio::runtime::Builder::new_multi_thread().worker_threads(n).max_blocking_threads(64).enable_all().build()
}

pub fn wait<T>(f: impl Future<Output = T>) -> Result<T> {
    Ok(runtime()?.block_on(f))
}

pub fn control() -> Result {
    let cfg = Config::from_env();
    let _ = set_parent_process_death_signal(Some(Signal::TERM));
    log::start(&cfg.data);
    let r = runtime()?;
    let again = r.block_on(serve(cfg)).inspect_err(|e| tracing::error!(err = %e, "the server cannot start"))?;
    r.shutdown_timeout(Duration::from_secs(1));
    if again {
        log::finish();
        std::process::exit(AGAIN);
    }
    Ok(())
}

/// How it ends.
enum End {
    /// Everything stops.
    Whole,
    /// Only this process: the stations go on, and find the next one.
    Alone,
    /// Everything stops and begins again, as after a backup was put back.
    Fresh,
}

async fn serve(cfg: Config) -> Result<bool> {
    let (mut term, mut int, mut usr) = (signal(SignalKind::terminate())?, signal(SignalKind::interrupt())?, signal(SignalKind::user_defined1())?);
    let app = App::open(cfg).await?;
    let s = Server::new(app.clone());
    let c = &app.cfg;
    // Whoever calls while the stations begin waits at the door: nobody finds them half ready.
    let mut open = vec![];
    for (name, address, door) in
        [("web", &c.http, Door::Web), ("https", &c.https, Door::Https), ("streaming", &c.stream, Door::Stream), ("shoutcast", &c.shoutcast, Door::Shoutcast)]
    {
        match doors::take(name, address).and_then(TcpListener::from_std) {
            Ok(l) => {
                tracing::info!(service = name, address = %l.local_addr()?, "listening");
                open.push((l, door));
            }
            Err(e) => tracing::warn!(service = name, err = %e, "not available"),
        }
    }
    app.know().await?;
    if let Err(e) = app.open_door().await {
        tracing::warn!(err = %e, "SRT and WebRTC not available");
    }
    app.start().await?;
    for (l, door) in open {
        tokio::spawn(api::serve(s.clone(), l, door));
    }
    match doors::take("sftp", &c.sftp).and_then(TcpListener::from_std) {
        Ok(l) => {
            tracing::info!(service = "sftp", address = %l.local_addr()?, "listening");
            let s = s.clone();
            tokio::spawn(async move {
                if let Err(e) = api::sftp(s, l).await {
                    tracing::warn!(service = "sftp", err = %e, "not available");
                }
            });
        }
        Err(e) => tracing::warn!(service = "sftp", err = %e, "not available"),
    }
    api::doors(s.clone());
    s.start();
    tracing::info!(version = radio::VERSION, "OpenRegia is ready");
    let end = tokio::select! {
        _ = term.recv() => End::Whole,
        _ = int.recv() => End::Whole,
        _ = usr.recv() => End::Alone,
        _ = app.again() => End::Fresh,
    };
    tracing::info!("shutting down");
    match end {
        End::Alone => {
            let _ = tokio::time::timeout(Duration::from_secs(5), app.leave()).await;
            Ok(true)
        }
        _ => {
            // Who is listening goes on while the next program starts.
            if matches!(end, End::Whole) && tokio::time::timeout(Duration::from_secs(75), app.hand_over()).await.is_err() {
                tracing::warn!("the sound for who listens was not ready in time");
            }
            // Everything is written while it happens: this is only a goodbye.
            if tokio::time::timeout(Duration::from_secs(15), app.stop()).await.is_err() {
                tracing::warn!("something did not stop in time");
            }
            Ok(matches!(end, End::Fresh))
        }
    }
}

/// Ends the stations when the process that looks after them is not there.
pub fn end_stations(cfg: &Config) {
    let _ = wait(radio::end_stations(cfg));
}
