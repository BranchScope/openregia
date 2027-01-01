//! Long work that nobody is waiting for is done by another copy of this program, which gives way to everything else and can be stopped at
//! any moment: the trial of the backups, and the pretend listeners. One at a time, and never during a live show.

use crate::{App, Error, Result, other, refuse, said};
use std::process::Stdio;
use std::sync::{Arc, Mutex};
use std::time::Duration;
use tokio::io::{AsyncBufReadExt, AsyncRead, AsyncReadExt, BufReader};
use tokio::sync::watch;
use tokio::time::{sleep, timeout};

/// Why it had to stop.
#[derive(Clone, Copy, Debug, PartialEq)]
pub(crate) enum Why {
    Hand,
    Show,
    Late,
    Leaving,
}

impl Why {
    pub fn error(self) -> Error {
        match self {
            Why::Hand => said!("stopped_by_hand"),
            Why::Show => said!("a_live_show_has_begun"),
            Why::Late => said!("it_took_too_long"),
            Why::Leaving => other("the program is leaving"),
        }
    }
}

/// The order to stop, for who is at work.
#[derive(Clone)]
pub(crate) struct Halt(watch::Sender<Option<Why>>);

impl Halt {
    pub fn now(&self) -> Option<Why> {
        *self.0.borrow()
    }

    pub async fn asked(&self) -> Why {
        self.0.subscribe().wait_for(Option::is_some).await.ok().and_then(|w| *w).unwrap_or(Why::Leaving)
    }

    /// The first reason is the one that counts.
    fn stop(&self, why: Why) {
        self.0.send_if_modified(|w| w.is_none() && w.replace(why).is_none());
    }
}

struct Running {
    what: &'static str,
    halt: Halt,
    over: watch::Receiver<()>,
}

#[derive(Default)]
pub(crate) struct Apart(Mutex<Option<Running>>);

/// Whoever holds it is the one at work: the place is free again when it goes.
pub(crate) struct Place {
    app: Arc<App>,
    pub halt: Halt,
    watch: tokio::task::JoinHandle<()>,
    _over: watch::Sender<()>,
}

impl Drop for Place {
    fn drop(&mut self) {
        self.watch.abort();
        *self.app.apart.0.lock().unwrap() = None;
    }
}

impl App {
    /// Whether somebody is live.
    pub(crate) fn on_show(&self) -> bool {
        self.engines().iter().any(|e| e.is_live())
    }

    /// Takes the place, if it is free. The order to stop comes by itself when a show begins.
    pub(crate) fn work_apart(&self, what: &'static str, most: Duration) -> Result<Place> {
        if self.passive() {
            refuse!("the_main_server_takes_care_of_it");
        }
        if self.on_show() {
            refuse!("somebody_is_live_try_later");
        }
        let mut x = self.apart.0.lock().unwrap();
        if x.is_some() {
            refuse!("another_test_is_running");
        }
        let (halt, (over, wait)) = (Halt(watch::Sender::new(None)), watch::channel(()));
        *x = Some(Running { what, halt: halt.clone(), over: wait });
        let (me, h) = (self.arc(), halt.clone());
        let watch = tokio::spawn(async move {
            let show = async {
                while !me.on_show() {
                    sleep(Duration::from_secs(1)).await;
                }
            };
            h.stop(if timeout(most, show).await.is_ok() { Why::Show } else { Why::Late });
        });
        Ok(Place { app: self.arc(), halt, watch, _over: over })
    }

    async fn stop_apart(&self, what: &str, why: Why) {
        let mut over = match &*self.apart.0.lock().unwrap() {
            Some(r) if what.is_empty() || what == r.what => {
                r.halt.stop(why);
                r.over.clone()
            }
            _ => return,
        };
        let _ = timeout(Duration::from_secs(5), over.changed()).await; // the other end goes away
    }

    /// Ends a trial of the backups or a crowd, if it is there.
    pub async fn stop_test(&self, what: &str) {
        self.stop_apart(what, Why::Hand).await;
    }

    /// The program is about to leave.
    pub async fn stop_tests(&self) {
        self.stop_apart("", Why::Leaving).await;
    }
}

/// Runs this program again with a command of its own. It gets its orders from the standard input, where nobody can read them, and answers
/// a line at a time.
pub(crate) async fn run(halt: &Halt, command: &str, mut orders: impl AsyncRead + Unpin, mut line: impl FnMut(&[u8])) -> Result<()> {
    let mut c = tokio::process::Command::new("nice");
    c.args(["-n", "19"]).arg(std::env::current_exe()?).arg(command);
    let mut c = c.stdin(Stdio::piped()).stdout(Stdio::piped()).stderr(Stdio::piped()).kill_on_drop(true).spawn()?;
    let (Some(mut to), Some(out), Some(mut err)) = (c.stdin.take(), c.stdout.take(), c.stderr.take()) else { return Err(other("no pipes")) };
    let mut said = vec![];
    let done = {
        let talk = async {
            let give = async move { tokio::io::copy(&mut orders, &mut to).await }; // if it is gone, it says why
            let hear = async {
                let mut lines = BufReader::new(out).split(b'\n');
                while let Ok(Some(l)) = lines.next_segment().await {
                    line(&l);
                }
            };
            let _ = tokio::join!(give, hear);
        };
        let hear = async {
            let mut b = [0; 2000];
            while let Ok(n @ 1..) = err.read(&mut b).await {
                said.extend_from_slice(&b[..n]);
                said.drain(..said.len().saturating_sub(2000)); // the end is what counts
            }
        };
        let all = async { tokio::join!(talk, hear, c.wait()).2 };
        tokio::select! {
            r = all => Some(r),
            _ = halt.asked() => None,
        }
    };
    let Some(done) = done else {
        if let Some(p) = c.id().and_then(|p| rustix::process::Pid::from_raw(p as i32)) {
            let _ = rustix::process::kill_process(p, rustix::process::Signal::TERM);
        }
        if timeout(Duration::from_secs(3), c.wait()).await.is_err() {
            let _ = c.kill().await;
        }
        return Err(halt.now().unwrap_or(Why::Hand).error());
    };
    let done = done?;
    if !done.success() {
        let said = String::from_utf8_lossy(&said).trim().to_string();
        tracing::error!(command, err = %done, said, "a job on the side stopped");
        return Err(other(if said.is_empty() { done.to_string() } else { said }));
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test]
    async fn the_first_reason_counts() {
        let h = Halt(watch::Sender::new(None));
        assert_eq!(h.now(), None);
        let (a, b) = (h.clone(), h.clone());
        let wait = tokio::spawn(async move { a.asked().await });
        b.stop(Why::Show);
        b.stop(Why::Hand);
        assert_eq!((wait.await.unwrap(), h.now(), h.asked().await), (Why::Show, Some(Why::Show), Why::Show));
    }
}
