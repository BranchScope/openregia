//! The numbers that can be called, one for each station that has it, and the voices of a show kept one by one.

use crate::leftover::{Kind, Leftover};
use crate::text::{clip, one_line, safe_name};
use crate::{App, Engine, Noted, Result, other, outside, said};
use base::Time;
use data::{LiveSession, PhoneLine, Streamer};
use futures_util::FutureExt;
use futures_util::future::{BoxFuture, join_all};
use std::collections::HashMap;
use std::io;
use std::net::{IpAddr, Ipv4Addr};
use std::path::{Path, PathBuf};
use std::sync::atomic::Ordering;
use std::sync::{Arc, Mutex, OnceLock, Weak};
use std::time::Duration;
use talk::phone::{Account, Call, Desk, Line, State};
use tokio::time::Instant;

/// Who answers, once a call may come in.
pub trait Studio: Send + Sync + 'static {
    /// Gives a place in the studio to who calls, and says whether there is one.
    fn ring(&self, station: i64, c: Arc<Call>) -> BoxFuture<'static, bool>;
    /// A line began to work, or stopped.
    fn tell(&self, station: i64);
    /// A DJ goes live: the guests who are already in their studio are in the show.
    fn live(&self, dj: i64);
}

#[derive(Default)]
pub struct Phones {
    pub(crate) studio: OnceLock<Arc<dyn Studio>>,
    open: Mutex<HashMap<i64, Open>>,
    tending: tokio::sync::Mutex<()>,
}

struct Open {
    set: Account,
    line: Arc<Line>,
}

struct Number {
    app: Weak<App>,
    station: i64,
}

impl Desk for Number {
    fn allow(&self, ip: IpAddr) -> std::result::Result<(), String> {
        if outside::off_limits(ip) { Err(said!("this_address_leads_inside_the_server").pack()) } else { Ok(()) }
    }

    fn ring(&self, c: Arc<Call>) -> BoxFuture<'static, bool> {
        let (app, station) = (self.app.clone(), self.station);
        async move {
            let Some(a) = app.upgrade() else { return false };
            let Some(studio) = a.phones.studio.get() else { return false };
            let Ok(Some(x)) = a.db.one::<PhoneLine>("WHERE station_id = $1 AND is_enabled", &[&station]).await else { return false };
            let refused = if c.number.is_empty() { x.refuse_anon } else { x.blocked.contains(&digits(&c.number)) };
            !refused && studio.ring(station, c).await
        }
        .boxed()
    }

    fn tell(&self, _: State) {
        if let Some(s) = self.app.upgrade().and_then(|a| a.phones.studio.get().cloned()) {
            s.tell(self.station);
        }
    }
}

impl App {
    /// Says who receives those who call.
    pub fn studio_is(&self, s: Arc<dyn Studio>) {
        let _ = self.phones.studio.set(s);
    }

    /// Opens the lines that should be open, and closes the others.
    pub async fn tend_phones(&self) {
        let _one = self.phones.tending.lock().await;
        let mut want: HashMap<i64, Account> = HashMap::new();
        if !self.passive() && self.may_leave().is_ok() {
            let Some(l) = self.db.all::<PhoneLine>("WHERE is_enabled", &[]).await.noted("the phone lines") else { return };
            for x in l {
                want.insert(x.station_id, Account { server: x.server, transport: x.transport, user: x.user, login: x.login, password: x.password });
            }
        }
        let close: Vec<Arc<Line>> = {
            let mut open = self.phones.open.lock().unwrap();
            let gone: Vec<i64> = open.iter().filter(|(id, o)| want.get(id) != Some(&o.set)).map(|(id, _)| *id).collect();
            gone.iter().filter_map(|id| open.remove(id)).map(|o| o.line).collect()
        };
        join_all(close.iter().map(|l| l.close())).await;
        let mut open = self.phones.open.lock().unwrap();
        for (station, set) in want {
            open.entry(station).or_insert_with(|| {
                let line = Arc::new(Line::open(set.clone(), Arc::new(Number { app: self.me.clone(), station })));
                Open { set, line }
            });
        }
    }

    pub(crate) async fn close_phones(&self) {
        let all: Vec<Arc<Line>> = self.phones.open.lock().unwrap().drain().map(|(_, o)| o.line).collect();
        join_all(all.iter().map(|l| l.close())).await;
    }

    /// How the line of a station is doing. None when it is off.
    pub fn phone_state(&self, station: i64) -> Option<State> {
        self.phones.open.lock().unwrap().get(&station).map(|o| o.line.state())
    }

    /// Refuses a number from now on.
    pub async fn block_number(&self, station: i64, n: &str) -> Result<()> {
        let Some(mut x) = self.db.one::<PhoneLine>("WHERE station_id = $1", &[&station]).await? else { return Err(crate::Error::Missing) };
        x.blocked.push(n.into());
        x.blocked = numbers(&x.blocked);
        Ok(self.db.update(&mut x, &["blocked"]).await?)
    }

    /// Gives a line that has just been changed the time to say whether it works.
    pub async fn wait_phone(&self, station: i64) {
        let end = Instant::now() + Duration::from_secs(6);
        while Instant::now() < end && self.phone_state(station).is_some_and(|s| s.since.is_none()) {
            tokio::time::sleep(Duration::from_millis(50)).await;
        }
    }

    /// Opens the UDP side of the port of the DJs, for WebRTC and for SRT.
    pub async fn open_door(self: &Arc<Self>) -> io::Result<()> {
        let a = &self.cfg.stream;
        let udp = match a.starts_with(':') {
            true => match tokio::net::UdpSocket::bind(format!("[::]{a}")).await {
                Ok(s) => s,
                Err(_) => tokio::net::UdpSocket::bind(format!("0.0.0.0{a}")).await?,
            },
            false => tokio::net::UdpSocket::bind(a).await?,
        };
        let _ = (rustix::net::sockopt::set_socket_recv_buffer_size(&udp, 4 << 20), rustix::net::sockopt::set_socket_send_buffer_size(&udp, 4 << 20));
        let port = self.cfg.public_stream.parse().map_err(|_| io::Error::other("PUBLIC_STREAM_PORT is not a port"))?;
        let r = talk::rtc::Server::new(udp, port, &self.cfg.public_ip);
        self.open_srt(&r);
        let _ = self.rtc.set(r);
        Ok(())
    }

    /// Who comes to that port by TCP, because UDP does not pass where they are.
    pub async fn rtc_line(&self, c: tokio::net::TcpStream, peer: std::net::SocketAddr) {
        if let Some(r) = self.rtc.get() {
            r.call(c, peer).await;
        }
    }

    /// The addresses at which a browser that opened this page can reach the server.
    pub async fn here(&self, host: &str) -> Vec<Ipv4Addr> {
        match self.rtc.get() {
            Some(r) => r.places(host, self.settings().stun()).await,
            None => vec![],
        }
    }
}

/// Leaves of a number what makes it that one.
fn digits(n: &str) -> String {
    n.to_lowercase().chars().filter(|c| !" -./()".contains(*c)).collect()
}

/// Cleans a list of phone numbers.
pub fn numbers(l: &[String]) -> Vec<String> {
    let mut out: Vec<String> = vec![];
    for n in l {
        let n = clip(&digits(&one_line(n)), 40).to_string();
        if !n.is_empty() && !out.contains(&n) {
            out.push(n);
        }
    }
    out.split_off(out.len().saturating_sub(500))
}

impl Engine {
    /// Stores what each person said during a show, one file each, in a single archive. The folder where they were written goes away.
    pub async fn keep_voices(&self, session: i64) {
        if self.app.going.load(Ordering::Relaxed) || !self.app.leaving.filing(session, Kind::Voices) {
            return; // the show may go on after the restart
        }
        self.put_voices(session).await;
        self.app.leaving.filed(session, Kind::Voices);
    }

    pub(crate) async fn put_voices(&self, session: i64) {
        let dirs = self.app.left_of(session, Kind::Voices);
        match self.pack_voices(session, &dirs).await {
            Ok(()) => dirs.iter().for_each(|d| crate::rescue::remove(d)),
            Err(e) => tracing::error!(station = self.id, err = %e, "voices of the show not saved"),
        }
    }

    /// There is more than one folder if the program ended and began again during the show.
    async fn pack_voices(&self, session: i64, dirs: &[PathBuf]) -> Result<()> {
        let app = &self.app;
        let l: Vec<talk::tape::Voice> = dirs.iter().flat_map(|d| talk::tape::found(d)).collect();
        let Some(s) = app.db.get::<LiveSession>(session).await? else { return Ok(()) };
        if l.is_empty() || s.started_at.ago() < 10.0 {
            return Ok(());
        }
        let who = app.db.get::<Streamer>(s.streamer_id).await?.map_or("show".into(), |d| safe_name(&d.username));
        let base = s.started_at.at(&self.zone()).strftime("%Y-%m-%d_%H-%M-%S").to_string();
        let (tmp, name) = (dirs[0].join("voices.zip"), base.clone());
        let file = tmp.clone();
        tokio::task::spawn_blocking(move || pack(&file, &name, &l)).await.map_err(other)??;
        app.keep(Leftover { station: self.id, session, kind: Kind::Voices, to: format!("{who}/{base}_voices.zip") }, &tmp).await
    }
}

/// The sound is compressed already.
fn pack(to: &Path, base: &str, l: &[talk::tape::Voice]) -> io::Result<()> {
    let t = Time::now().at(&jiff::tz::TimeZone::UTC);
    let now = zip::DateTime::from_date_and_time(t.year() as u16, t.month() as u8, t.day() as u8, t.hour() as u8, t.minute() as u8, t.second() as u8);
    let form = zip::write::SimpleFileOptions::default().compression_method(zip::CompressionMethod::Stored).large_file(true).last_modified_time(now.unwrap_or_default());
    let mut z = zip::ZipWriter::new(io::BufWriter::new(std::fs::File::create(to)?));
    for (i, v) in l.iter().enumerate() {
        let name = safe_name(&v.name);
        let kind = v.path.extension().unwrap_or_default().to_string_lossy();
        z.start_file(format!("{base}_{}_{name}.{kind}", i + 1), form)?;
        io::copy(&mut std::fs::File::open(&v.path)?, &mut z)?;
    }
    io::Write::flush(&mut z.finish()?)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn numbers_are_cleaned() {
        let l = ["+39 02 (123)-45.6", "", " +3902123456", "ANNA@x"].map(String::from);
        assert_eq!(numbers(&l), ["+3902123456", "anna@x"]);
        assert_eq!(numbers(&(0..600).map(|n| n.to_string()).collect::<Vec<_>>()).first().unwrap(), "100");
    }

    #[test]
    fn voices_in_one_file() {
        let d = tempfile::tempdir().unwrap();
        let v = |n: &str, f: &str| {
            std::fs::write(d.path().join(f), f).unwrap();
            talk::tape::Voice { name: n.into(), path: d.path().join(f) }
        };
        let to = d.path().join("v.zip");
        pack(&to, "2026", &[v("Anna / Bea", "0.ogg"), v("", "1.wav")]).unwrap();
        let mut z = zip::ZipArchive::new(std::fs::File::open(&to).unwrap()).unwrap();
        let names: Vec<String> = z.file_names().map(|n| n.unwrap().into_owned()).collect();
        assert_eq!(names.len(), 2);
        assert_eq!(std::io::read_to_string(z.by_name("2026_2_untitled.wav").unwrap()).unwrap(), "1.wav");
    }
}
