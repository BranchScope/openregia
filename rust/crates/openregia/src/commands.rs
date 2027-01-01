//! What is done from a terminal.

use crate::Result;
use crate::serve::wait;
use data::Time;
use data::{Role, User};
use radio::{App, Asker, Config, hash_password, valid_password};
use rustix::termios::{LocalModes, OptionalActions, isatty, tcgetattr, tcsetattr};
use std::io::{BufRead, Read, Write};
use std::net::{TcpStream, ToSocketAddrs};
use std::path::PathBuf;
use std::time::Duration;

pub fn run(command: &str, args: &[&str]) -> Option<Result> {
    Some(match command {
        "create-admin" | "reset-password" => account(command, args),
        "backup" => backup(args == ["--media"]),
        "restore" => match args {
            [what] => restore(what),
            _ => Err("specify the backup file".into()),
        },
        "recovery-code" => recovery_code(),
        "unlock" => unlock(String::new()),
        // OpenRegia starts these by itself.
        "test-backup" => aside(|| async { Ok(radio::try_backup(Config::from_env()).await?) }),
        "crowd" => aside(|| async { Ok(radio::pretend().await?) }),
        "clean" => aside(|| async { Ok(clean::aside(std::io::stdin().lock(), std::io::stdout())?) }),
        "ad" => aside(|| async { Ok(sound::ad::make(&serde_json::from_reader(std::io::stdin().lock())?)?) }),
        "decrypt" => match args {
            [from, to] => decrypt(from, to),
            _ => Err("specify the backup file and the file to write".into()),
        },
        _ => return None,
    })
}

/// A job that the server gave to another copy of itself: it ends with it.
fn aside<F: Future<Output = Result>>(work: impl FnOnce() -> F) -> Result {
    let _ = rustix::process::set_parent_process_death_signal(Some(rustix::process::Signal::KILL));
    wait(work())?
}

/// Asks the server whether it is well. It is run often: it does as little as possible.
pub fn healthcheck() -> Result {
    let port = Config::port(&Config::from_env().http);
    let to = ("127.0.0.1", port).to_socket_addrs()?.next().ok_or("no address")?;
    let mut c = TcpStream::connect_timeout(&to, Duration::from_secs(5))?;
    c.set_read_timeout(Some(Duration::from_secs(5)))?;
    c.write_all(b"GET /healthz HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n")?;
    let mut head = [0; 12];
    c.read_exact(&mut head)?;
    let said = String::from_utf8_lossy(&head);
    if said.ends_with(" 200") { Ok(()) } else { Err(format!("the server says: {said}").into()) }
}

fn account(command: &str, args: &[&str]) -> Result {
    let (email, name) = args.split_first().ok_or("specify the email address")?;
    let email = email.trim().to_lowercase();
    print!("New password: "); // from the keyboard: it stays out of the history of the commands
    std::io::stdout().flush()?;
    let mut word = String::new();
    std::io::stdin().lock().read_line(&mut word)?;
    let word = word.trim_end_matches(['\r', '\n']);
    base::i18n::load(&Config::from_env().locales);
    valid_password(word)?;
    wait(async {
        let app = App::attach(Config::from_env()).await?;
        let (db, hash) = (&app.db, hash_password(word).await);
        if command == "reset-password" {
            let mut u = db.one::<User>("WHERE email = $1", &[&email]).await?.ok_or("no user with this email address")?;
            (u.password_hash, u.totp_secret) = (hash, String::new());
            db.update(&mut u, &["password_hash", "totp_secret"]).await?;
            db.run("DELETE FROM sessions WHERE user_id = $1", &[&u.id]).await?;
            println!("\nPassword changed.");
            return Ok(());
        }
        data::upgrade(db).await?;
        let role = match db.one::<Role>("WHERE is_super", &[]).await? {
            Some(r) => r,
            None => {
                let mut r = Role { name: base::note("administrator", &[]), is_super: true, ..Default::default() };
                db.insert(&mut r).await?;
                r
            }
        };
        let mut u = User { email, name: name.join(" "), password_hash: hash, theme: "system".into(), ..Default::default() };
        db.insert(&mut u).await.map_err(|_| "a user with this email address already exists")?;
        db.run("INSERT INTO user_roles (user_id, role_id) VALUES ($1, $2)", &[&u.id, &role.id]).await?;
        println!("\nAdministrator created.");
        Ok(())
    })?
}

/// What asks for the words that open the secrets. Without a person at the keyboard there is no answer.
fn ask(why: &'static str) -> Option<Box<dyn Fn() -> String>> {
    let keys = std::io::stdin();
    if !isatty(&keys) {
        return None;
    }
    Some(Box::new(move || {
        println!("{why}");
        print!("Recovery code or backup password (Enter to go on without): ");
        let _ = std::io::stdout().flush();
        let before = tcgetattr(&keys);
        if let Ok(mut t) = before.clone() {
            t.local_modes.remove(LocalModes::ECHO);
            let _ = tcsetattr(&keys, OptionalActions::Now, &t);
        }
        let mut word = String::new();
        let _ = keys.lock().read_line(&mut word);
        if let Ok(t) = before {
            let _ = tcsetattr(&keys, OptionalActions::Now, &t);
        }
        println!();
        word.trim().into()
    }))
}

/// Opens a backup of another server, with the code in RECOVERY_CODE or asking for it.
fn opener() -> (Config, Asker) {
    let cfg = Config::from_env();
    base::i18n::load(&cfg.locales);
    let typed = std::env::var("RECOVERY_CODE").unwrap_or_default();
    (cfg, Asker { typed, ask: ask("The key of this server doesn't open the backup.") })
}

fn backup(media: bool) -> Result {
    wait(async {
        let app = App::attach(Config::from_env()).await?;
        println!("Backup created: {}", app.backup_here(media).await?);
        if !app.recoverable().await {
            eprintln!("The keys and passwords in it open only on this server: make a recovery code in System > Backups, or with the command recovery-code.");
        }
        Ok(())
    })?
}

fn restore(what: &str) -> Result {
    let (cfg, mut who) = opener();
    let zone = jiff::tz::TimeZone::system();
    let moment = jiff::civil::DateTime::strptime("%Y-%m-%d %H:%M", what).and_then(|t| t.to_zoned_datetime(zone.clone()));
    if let Ok(at) = moment {
        // A moment of the continuous backup: up to the end of that minute.
        let at = Time::from_unix(at.timestamp().as_second()).plus(59.0);
        let got = wait(async { radio::restore_moment(&*App::attach(cfg).await?, at, &mut who).await })??;
        println!("Everything is as it was on {}", got.at(&zone).strftime("%Y-%m-%d %H:%M:%S"));
    } else {
        let mut file = PathBuf::from(what);
        if !file.exists() {
            file = cfg.data.join("backups").join(file.file_name().unwrap_or_default());
        }
        radio::restore(&cfg, &file, &mut who)?;
    }
    unlock(who.typed)?;
    println!("Restore complete: now start OpenRegia.");
    Ok(())
}

fn recovery_code() -> Result {
    let code = wait(async { App::attach(Config::from_env()).await?.new_recovery_code().await })??;
    println!(
        "\n    {code}\n\nWrite it down and keep it away from this server: with it, and a backup, everything can be opened again.\nIt takes the place of the one before, and nobody can show it again."
    );
    Ok(())
}

/// Opens the secrets that another key sealed, as after a restore on a new server.
fn unlock(mut typed: String) -> Result {
    wait(async {
        let app = App::attach(Config::from_env()).await?;
        if !app.sealed().await {
            return Ok(()); // a backup from before 1.8, or nothing to open
        }
        let again = ask("Some keys and passwords of this radio are sealed with a key that is not on this server.");
        loop {
            if typed.is_empty() {
                let Some(again) = &again else {
                    println!("Some keys and passwords are still locked: open them in System > Backups, or with: openregia unlock");
                    return Ok(());
                };
                typed = again();
                if typed.is_empty() {
                    return Ok(());
                }
            }
            match app.unlock(&typed).await {
                Ok(()) => {
                    println!("The secrets are open.");
                    return Ok(());
                }
                Err(e) => println!("{e}"),
            }
            typed.clear();
        }
    })?
}

fn decrypt(from: &str, to: &str) -> Result {
    let (cfg, mut who) = opener();
    let mut from = radio::open_backup(&cfg, from.as_ref(), &mut who)?;
    use std::os::unix::fs::OpenOptionsExt;
    let mut out = std::fs::File::options().write(true).create_new(true).mode(0o600).open(to)?;
    if let Err(e) = std::io::copy(&mut from, &mut out).and_then(|_| out.sync_all()) {
        let _ = std::fs::remove_file(to); // a piece of a backup is worse than none
        return Err(e.into());
    }
    Ok(())
}
