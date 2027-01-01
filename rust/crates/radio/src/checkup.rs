//! Tries everything for real, as a listener, a DJ or a platform would. It takes a few seconds.

use crate::health::Check;
use crate::{App, Engine, Error, Result, either, machine, said, token};
use base::note;
use data::{StorageLocation, Time};
use futures_util::future::{BoxFuture, FutureExt, join_all};
use serde::Serialize;
use std::time::{Duration, Instant};
use tokio::io::AsyncReadExt;
use tokio::net::TcpStream;
use tokio::time::timeout;

/// A part of the check-up: the sound, the way in from outside, the platforms, the server.
#[derive(Serialize)]
pub struct Group {
    pub name: String,
    pub checks: Vec<Check>,
}

type Job<'a> = BoxFuture<'a, Vec<Check>>;

fn plain(id: &str) -> String {
    note(id, &[])
}

fn gb(n: u64) -> String {
    format!("{:.1}", n as f64 / 1e9)
}

/// Runs them at the same time and keeps their order.
async fn together(l: Vec<Job<'_>>) -> Vec<Check> {
    join_all(l).await.into_iter().flatten().collect()
}

/// Opens a connection and closes it.
pub(crate) async fn knock(host: &str, port: u16, seconds: u64) -> Result<()> {
    match timeout(Duration::from_secs(seconds), TcpStream::connect((host, port))).await {
        Ok(Ok(_)) => Ok(()),
        Ok(Err(e)) => Err(Error::from_net(&e, host)),
        Err(_) => Err(Error::Network(crate::Network::Late)),
    }
}

impl Engine {
    /// What concerns the whole server is shown only to who looks after it.
    pub async fn check_up(&self, server: bool) -> Result<Vec<Group>> {
        let mut plan = self.health().await?;
        if plan.is_empty() {
            plan.push(Check::ok(plain("music_programming_and_broadcasting_have_no")));
        }
        let most = Duration::from_secs(40);
        let within = async |f: Job<'_>| timeout(most, f).await.unwrap_or_default();
        let machine = async { if server { self.app.check_server().await } else { vec![] } };
        let (sound, outside, platforms, server) =
            tokio::join!(within(self.check_sound().boxed()), within(self.check_outside().boxed()), within(self.check_platforms().boxed()), within(machine.boxed()));
        let all = [("programming", plan), ("sound", sound), ("from_the_outside", outside), ("live_on_the_platforms", platforms), ("server", server)];
        Ok(all.into_iter().filter(|g| !g.1.is_empty()).map(|(name, checks)| Group { name: plain(name), checks }).collect())
    }

    /// Listens to every quality for a few seconds.
    async fn check_sound(&self) -> Vec<Check> {
        let (st, port) = (self.st(), self.app.cfg.stream.rsplit(':').next().unwrap_or_default().to_string());
        if !self.running() {
            return vec![]; // already said among the checks of the programming
        }
        let mounts = self.mounts();
        let each = mounts.iter().map(|m| {
            let u = format!("http://127.0.0.1:{port}/listen/{}/{}", st.short_name, m.name.trim_start_matches('/'));
            hear(u, either(&m.display_name, &m.name).to_string())
        });
        join_all(each).await
    }

    /// Follows the way a visitor and a DJ take.
    async fn check_outside(&self) -> Vec<Check> {
        let (a, cfg) = (&self.app, &self.app.cfg);
        let base = a.settings().base_url.clone();
        let Some((host, scheme)) = url::Url::parse(&base).ok().and_then(|u| Some((u.host_str()?.trim_matches(['[', ']']).to_string(), u.scheme().to_string()))) else {
            return vec![]; // already said
        };
        let door = |name: String, port: String| {
            let host = host.clone();
            async move {
                let open = knock(&host, port.parse().unwrap_or(0), 6).await.is_ok();
                let args: [(&str, &dyn std::fmt::Display); 2] = [("port", &port), ("name", &name)];
                vec![match open {
                    true => Check::ok(note("port_port_is_open", &args)),
                    false => Check::new("warning", note("port_port_is_closed", &args), plain("open_it_where_the_server_is"), "", ""),
                }]
            }
            .boxed()
        };
        let mut l: Vec<Job> = vec![a.check_page(&base, scheme == "https").boxed()];
        if self.st().enable_streamers {
            l.push(door(plain("dj"), cfg.public_stream.clone()));
        }
        l.push(door("SFTP".into(), cfg.public_sftp.clone()));
        together(l).await
    }
}

/// Listens to one address for a few seconds.
async fn hear(u: String, name: String) -> Check {
    let heard = files::hear(&u, 6.0).await;
    let (n, nothing) = ([("name", &name as &dyn std::fmt::Display)], plain("no_audio_has_come_out"));
    let Ok(lufs) = heard else { return Check::new("error", note("name_cant_be_heard", &n), nothing, "logs", "see_the_logs") };
    let volume = note("its_volume_is_lufs", &[("lufs", &format!("{lufs:.0}"))]);
    match lufs {
        l if !l.is_finite() || l < -60.0 => Check::new("error", note("name_is_silent", &n), nothing, "queue", "check_the_queue"),
        l if l < -28.0 => Check::new("warning", note("name_is_very_quiet", &n), volume, "audio/sound", "open_the_settings"),
        _ => Check { detail: volume, ..Check::ok(note("name_can_be_heard", &n)) },
    }
}

impl App {
    async fn check_page(&self, base: &str, secure: bool) -> Vec<Check> {
        let settings = "open_the_settings";
        let r = match self.http.near.get(format!("{}/healthz", base.trim_end_matches('/'))).send().await {
            Ok(r) => r,
            Err(e) => return vec![Check::new("error", note("name_doesnt_answer", &[("name", &base)]), Error::from_net(&e, base).pack(), "/system", settings)],
        };
        let who = r.headers().get("x-openregia").and_then(|v| v.to_str().ok()).unwrap_or_default();
        if who != self.who() {
            return vec![Check::new(
                "error",
                note("address_leads_somewhere_else", &[("address", &base)]),
                plain("the_domain_must_point_to_this_server"),
                "/system",
                settings,
            )];
        }
        let mut out = vec![Check::ok(note("address_leads_here", &[("address", &base)]))];
        if let Some(end) = r.extensions().get::<reqwest::tls::TlsInfo>().and_then(|t| crate::https::life(t.peer_certificate()?)).map(|l| l.until) {
            let title = note("certificate_valid_until", &[("date", &end.at(&jiff::tz::TimeZone::system()).strftime("%Y-%m-%d"))]);
            out.push(if -end.ago() < 10.0 * 86400.0 { Check::new("warning", title, String::new(), "/system", settings) } else { Check::ok(title) });
        } else if !secure {
            out.push(Check::new("warning", plain("visitors_arrive_without_https"), plain("browsers_then_block_microphone_and_notifications"), "/system", settings));
        }
        out
    }

    /// The machine: space, memory, processor, database, clock, copies and mail.
    async fn check_server(&self) -> Vec<Check> {
        let database = async {
            let (name, t) = (plain("database"), Instant::now());
            match self.db.value::<i32>("SELECT 1", &[]).await {
                Err(e) => vec![Check::new("error", note("name_doesnt_answer", &[("name", &name)]), Error::from(e).pack(), "", "")],
                Ok(_) if t.elapsed().as_millis() > 300 => {
                    vec![Check::new("warning", note("name_answers_slowly", &[("name", &name), ("ms", &t.elapsed().as_millis())]), String::new(), "", "")]
                }
                Ok(_) => vec![Check::ok(note("name_answers", &[("name", &name)]))],
            }
        };
        let machine = async { self.check_machine() };
        together(vec![
            machine.boxed(),
            database.boxed(),
            self.check_internet().boxed(),
            self.check_stores().boxed(),
            self.check_copies().boxed(),
            self.check_keys().boxed(),
            self.check_mail().boxed(),
        ])
        .await
    }

    fn check_machine(&self) -> Vec<Check> {
        let mut out = vec![];
        let small = || plain("lower_the_quality_of_the_video_or_get_a_bigger_server");
        if let Some((free, total, _)) = machine::disk(&self.cfg.data) {
            let title = note("n_gb_free_on_the_disk", &[("free", &gb(free)), ("total", &gb(total))]);
            let bad = |level| Check::new(level, title.clone(), plain("when_the_disk_is_full_everything_stops"), "/system/status", "server_status");
            out.push(match free {
                n if n < 1_000_000_000 => bad("error"),
                n if n < 4_000_000_000 || n < total / 20 => bad("warning"),
                _ => Check::ok(title),
            });
        }
        let m = machine::memory();
        if let (Some(free), Some(total)) = (m.get("MemAvailable"), m.get("MemTotal")) {
            let title = note("n_gb_free_of_memory", &[("free", &gb(*free)), ("total", &gb(*total))]);
            out.push(if *free < 300_000_000 { Check::new("warning", title, small(), "", "") } else { Check::ok(title) });
        }
        let percent = (machine::waiting()[1] / machine::cores() as f64 * 100.0) as i64;
        let title = note("the_processor_works_at_percent", &[("percent", &percent)]);
        out.push(if percent > 90 { Check::new("warning", title, small(), "", "") } else { Check::ok(title) });
        out
    }

    /// And, on the way, the clock: codes that change every 30 seconds and certificates depend on it.
    async fn check_internet(&self) -> Vec<Check> {
        // A page that answers quickly and says what time it is.
        let page = crate::env("CLOCK_URL", "https://github.com/BranchScope/openregia/releases");
        let r = match self.http.near.head(&page).send().await {
            Ok(r) => r,
            Err(e) => return vec![Check::new("warning", plain("the_server_cant_reach_the_internet"), Error::from_net(&e, &page).pack(), "", "")],
        };
        let mut out = vec![Check::ok(plain("the_server_reaches_the_internet"))];
        let date = r.headers().get("date").and_then(|v| v.to_str().ok()).and_then(|v| jiff::fmt::rfc2822::parse(v).ok());
        if let Some(d) = date {
            let off = Time::from(&d).ago().abs();
            if off > 20.0 {
                let title = note("the_servers_clock_is_off_by_n_seconds", &[("n", &(off as i64))]);
                out.push(Check::new("warning", title, plain("programs_start_at_the_wrong_time"), "", ""));
            }
        }
        out
    }

    async fn check_keys(&self) -> Vec<Check> {
        let page = "/system/backups";
        vec![if self.some_locked() {
            Check::new("error", plain("some_keys_and_passwords_are_locked"), String::new(), page, "backups")
        } else if !self.recoverable().await {
            Check::new("warning", plain("there_is_no_recovery_code"), plain("without_one_a_lost_server_loses_its_keys"), page, "backups")
        } else {
            Check::ok(plain("keys_and_passwords_are_sealed"))
        }]
    }

    async fn check_copies(&self) -> Vec<Check> {
        if let Ok(Some(w)) = self.trial_trouble().await {
            return vec![Check::new("error", w.text, w.advice, "/system/backups", "backups")];
        }
        let l = self.backups().await.unwrap_or_default();
        let bad = |title| vec![Check::new("warning", title, plain("without_one_a_broken_disk_loses_everything"), "/system/backups", "backups")];
        let Some(b) = l.first() else { return bad(plain("no_backups_yet")) };
        let last = note("last_backup_when", &[("when", &b.created_at.at(&jiff::tz::TimeZone::system()).strftime("%Y-%m-%d"))]);
        if b.created_at.ago() > 8.0 * 86400.0 { bad(last) } else { vec![Check::ok(last)] }
    }

    async fn check_stores(&self) -> Vec<Check> {
        let mut out = vec![];
        for l in self.db.all::<StorageLocation>("ORDER BY id", &[]).await.unwrap_or_default() {
            if let Err(e) = self.try_store(&l).await {
                out.push(Check::new("error", note("name_cant_be_written", &[("name", &l.name)]), e.pack(), "/system/storage", "see_the_storage"));
            }
        }
        if out.is_empty() {
            out.push(Check::ok(plain("files_can_be_written_and_read")));
        }
        out
    }

    /// Writes a small file, reads it again and deletes it.
    async fn try_store(&self, l: &StorageLocation) -> Result<()> {
        let d = self.store.get(l)?;
        let (tmp, text, name) = (self.tmp(".checkup"), token(12), format!(".openregia-{}", token(6)));
        let done = async {
            tokio::fs::write(&tmp, &text).await?;
            d.put(&name, &tmp).await?;
            let read = async {
                let mut b = Vec::new();
                let mut r = d.open(&name, 0, None).await?.take(100);
                r.read_to_end(&mut b).await?;
                Ok::<_, Error>(b)
            }
            .await;
            let _ = d.delete(&name).await;
            if read? == text.as_bytes() { Ok(()) } else { Err(said!("what_was_read_isnt_what_was_written")) }
        }
        .await;
        let _ = tokio::fs::remove_file(&tmp).await;
        done
    }

    async fn check_mail(&self) -> Vec<Check> {
        let (s, page) = (self.settings(), "open_the_settings");
        if !s.mail_ready() {
            return vec![Check::new("info", plain("no_email_server"), plain("without_it_forgotten_passwords_cant_be_recovered"), "/system", page)];
        }
        vec![match knock(&s.smtp_host, s.smtp_port as u16, 8).await {
            Ok(()) => Check::ok(note("name_answers", &[("name", &s.smtp_host)])),
            Err(e) => Check::new("warning", note("the_email_server_cant_be_reached", &[("error", &e.pack())]), String::new(), "/system", page),
        }]
    }
}
