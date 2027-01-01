//! The other end of a line: ffmpeg sends the video, without touching it.

use base::flv::Codec;
use bytes::Bytes;
use film::program::{Said, Stop, thread};
use std::io::{BufRead, BufReader, Write};
use std::process::{Command, Stdio};
use std::sync::mpsc::{RecvTimeoutError, Sender, SyncSender, sync_channel};
use std::time::Duration;

/// Pieces waiting for the platform: 20 seconds.
const QUEUE: usize = 1536;

pub enum News {
    OnAir,
    /// With what it said.
    Ended(String),
}

pub trait Platform: Send {
    /// False when it cannot keep up.
    fn write(&mut self, b: Bytes) -> bool;
    /// Says goodbye. What it said at the end has not been told yet.
    fn close(&mut self, wait: Duration) -> String;
}

struct Program {
    lane: Option<SyncSender<Bytes>>,
    over: std::sync::mpsc::Receiver<String>,
    stop: Stop,
}

/// Reads the progress of ffmpeg: calls `on_air` after four seconds of video.
pub(crate) fn follow(progress: impl std::io::Read, mut on_air: impl FnMut()) {
    let mut on = false;
    for l in BufReader::new(progress).lines().map_while(Result::ok) {
        if let Some(("out_time_us", v)) = l.split_once('=')
            && !on
            && v.trim().parse::<i64>().is_ok_and(|n| n > 4_000_000)
        {
            on = true;
            on_air();
        }
    }
}

/// `news` receives what happens, unless `close` was called first.
pub fn connect(to: &str, codec: Codec, news: Sender<News>) -> std::io::Result<Box<dyn Platform>> {
    let (stop, said) = (Stop::default(), Said::default());
    let mut c = Command::new("ffmpeg");
    c.args("-hide_banner -loglevel error -nostats -progress pipe:1 -stats_period 1 -f flv -probesize 4M -analyzeduration 3M -i pipe:0".split(' '));
    c.args("-map 0:v:0 -map 0:a:0 -c copy -rw_timeout 20000000 -flvflags no_duration_filesize".split(' '));
    if let Some(code) = codec.code() {
        c.args(["-rtmp_enhanced_codecs", code]); // some platforms want to know before it arrives
    }
    c.args(["-f", "flv", to]);
    let mut pipes = stop.start(c.stdin(Stdio::piped()).stdout(Stdio::piped()), &said)?;
    let (mut input, progress) = (pipes.input.take().unwrap(), pipes.output.take().unwrap());
    let (lane, pieces) = sync_channel::<Bytes>(QUEUE);
    thread("carry-out", move || {
        // The end of the input makes ffmpeg tell the platform that the stream is over. Killing it does not.
        for b in &pieces {
            if input.write_all(&b).is_err() {
                break;
            }
        }
        drop(input);
        pieces.iter().for_each(drop);
    });
    let (tx, over) = sync_channel(1);
    let it = stop.clone();
    thread("carry-progress", move || {
        follow(progress, || drop(news.send(News::OnAir)));
        let end = it.wait();
        let mut why = said.text();
        if why.is_empty()
            && let Ok(s) = end
            && !s.success()
        {
            why = format!("ffmpeg: {s}");
        }
        let _ = tx.send(why.clone());
        let _ = news.send(News::Ended(why));
    });
    Ok(Box::new(Program { lane: Some(lane), over, stop }))
}

impl Platform for Program {
    fn write(&mut self, b: Bytes) -> bool {
        self.lane.as_ref().is_some_and(|l| l.try_send(b).is_ok())
    }

    fn close(&mut self, wait: Duration) -> String {
        self.lane = None;
        match self.over.recv_timeout(wait) {
            Err(RecvTimeoutError::Timeout) => {
                self.stop.stop();
                self.over.recv().unwrap_or_default()
            }
            r => r.unwrap_or_default(),
        }
    }
}
