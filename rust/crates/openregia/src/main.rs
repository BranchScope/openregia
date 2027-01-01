//! OpenRegia: web radio manager.

mod commands;
mod doors;
mod log;
mod serve;
mod supervisor;

use std::process::ExitCode;

const USAGE: &str = "  openregia serve                         start the server
  openregia create-admin <email> [name]   create an administrator (asks for the password)
  openregia reset-password <email>        change the password and turn off two-step verification
  openregia backup [--media]              create a backup in /var/openregia/backups
  openregia restore <file>                restore a backup (with the server stopped)
  openregia restore \"2026-12-31 09:42\"    go back to a moment of the continuous backup (with the server stopped)
  openregia recovery-code                 make a new code that opens the secrets if the key gets lost
  openregia unlock                        open the secrets with a recovery code, a password or a key
  openregia decrypt <file> <to>           turn an encrypted backup into a normal .tar.gz
  openregia healthcheck                   check that the server responds
";

type Result<T = ()> = std::result::Result<T, Box<dyn std::error::Error>>;

fn main() -> ExitCode {
    station::limits::long_files();
    let args: Vec<String> = std::env::args().skip(1).collect();
    let args: Vec<&str> = args.iter().map(|a| &**a).collect();
    let (command, rest) = args.split_first().map_or(("serve", &[][..]), |(c, r)| (*c, r));
    // The processes are the same program: the name tells them apart in a list.
    if let ("control" | "station", Ok(name)) = (command, std::ffi::CString::new(command)) {
        let _ = rustix::thread::set_name(&name);
    }
    let done = match (command, rest) {
        ("serve", _) => supervisor::run(),
        // These two are started by the program itself.
        ("control", _) => serve::control(),
        ("station", [folder, memory, ..]) => {
            log::station();
            station::run(folder.as_ref(), memory.parse().unwrap_or(0)).map_err(Into::into)
        }
        ("healthcheck", _) => commands::healthcheck(),
        _ => match commands::run(command, rest) {
            Some(done) => done,
            None => {
                print!("OpenRegia {}\n{USAGE}", radio::VERSION);
                Ok(())
            }
        },
    };
    log::finish();
    match done {
        Ok(()) => ExitCode::SUCCESS,
        Err(e) => {
            eprintln!("Error: {e}");
            ExitCode::FAILURE
        }
    }
}
