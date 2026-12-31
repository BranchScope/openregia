//! What is done from a terminal.

use crate::Result;
use crate::serve::wait;
use data::{Role, User};
use radio::{App, Config, hash_password, valid_password};
use std::io::{BufRead, Read, Write};
use std::net::{TcpStream, ToSocketAddrs};
use std::time::Duration;

pub fn run(command: &str, args: &[&str]) -> Option<Result> {
    Some(match command {
        "create-admin" | "reset-password" => account(command, args),
        _ => return None,
    })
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
