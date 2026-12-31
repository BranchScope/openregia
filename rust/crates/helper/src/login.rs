//! Starting together with the computer, and becoming a newer version.

use crate::door::{Door, ITSELF};
use std::io::{Error, ErrorKind, Result};
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};

fn env(name: &str) -> Option<PathBuf> {
    std::env::var_os(name).filter(|v| !v.is_empty()).map(PathBuf::from)
}

/// Where programs keep their settings.
pub fn settings() -> PathBuf {
    let d = if cfg!(windows) {
        env("APPDATA")
    } else if cfg!(target_os = "macos") {
        env("HOME").map(|h| h.join("Library/Application Support"))
    } else {
        env("XDG_CONFIG_HOME").or_else(|| env("HOME").map(|h| h.join(".config")))
    };
    d.unwrap_or_else(|| ".".into()).join(ITSELF)
}

/// The file that starts the program, and what is in it.
fn starter() -> Option<(PathBuf, &'static str)> {
    if cfg!(windows) {
        let at = env("APPDATA")?.join("Microsoft/Windows/Start Menu/Programs/Startup/openregia-video.cmd");
        return Some((at, "@start \"OpenRegia\" /min \"PROGRAM\"\r\n"));
    }
    let home = env("HOME")?;
    if cfg!(target_os = "macos") {
        let text = r#"<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict><key>Label</key><string>org.openregia.video</string><key>ProgramArguments</key><array><string>PROGRAM</string></array><key>RunAtLoad</key><true/></dict></plist>
"#;
        return Some((home.join("Library/LaunchAgents/org.openregia.video.plist"), text));
    }
    let text = "[Unit]\nDescription=OpenRegia live video\n\n[Service]\nExecStart=\"PROGRAM\"\nRestart=always\nRestartSec=5\n\n[Install]\nWantedBy=default.target\n";
    Some((home.join(".config/systemd/user/openregia-video.service"), text))
}

/// Puts the program among those that start with the computer, or takes it away.
pub fn at_login(home: &Path, yes: bool) -> Result<()> {
    let (at, text) = starter().ok_or_else(|| Error::other("this computer does not say where the settings go"))?;
    let system = |what: &str| Command::new("systemctl").args(["--user", what, ITSELF]).stdout(Stdio::null()).stderr(Stdio::null()).status();
    if !yes {
        if cfg!(target_os = "linux") {
            let _ = system("disable");
        }
        return match std::fs::remove_file(&at) {
            Err(e) if e.kind() != ErrorKind::NotFound => Err(e),
            _ => Ok(()),
        };
    }
    // A copy that can stay: people empty the folder of the downloads.
    let (me, to) = (std::env::current_exe()?, home.join(if cfg!(windows) { "openregia-video.exe" } else { ITSELF }));
    if me != to {
        std::fs::copy(&me, &to)?;
    }
    if let Some(d) = at.parent() {
        std::fs::create_dir_all(d)?;
    }
    std::fs::write(&at, text.replace("PROGRAM", &to.to_string_lossy()))?;
    if cfg!(target_os = "linux") && !system("enable")?.success() {
        return Err(Error::other("systemctl --user enable openregia-video"));
    }
    Ok(())
}

const SYSTEM: &str = if cfg!(windows) {
    "windows"
} else if cfg!(target_os = "macos") {
    "darwin"
} else {
    "linux"
};
const MACHINE: &str = if cfg!(target_arch = "aarch64") { "arm64" } else { "amd64" };

/// Puts the version of the server in place of this program, and starts it. It comes back only if it did not work.
pub async fn update(door: &mut Door) -> Result<()> {
    let me = std::fs::canonicalize(std::env::current_exe()?)?;
    let (fresh, old) = (me.with_added_extension(if cfg!(windows) { "new.exe" } else { "new" }), me.with_added_extension("old"));
    door.get(&format!("/program/{SYSTEM}-{MACHINE}"), &fresh).await?;
    #[cfg(unix)]
    std::fs::set_permissions(&fresh, std::os::unix::fs::PermissionsExt::from_mode(0o755))?;
    // It has to run, and to be another one.
    let v = Command::new(&fresh).arg("-version").stdin(Stdio::null()).output();
    let v = v.map(|o| String::from_utf8_lossy(&o.stdout).trim().to_string());
    match &v {
        Ok(v) if !v.is_empty() && v != crate::VERSION => crate::say(&format!("The server has version {v} of this program. I get it and start again.")),
        _ => {
            let _ = std::fs::remove_file(&fresh);
            return Err(v.err().unwrap_or_else(|| Error::other("it is not another version")));
        }
    }
    let _ = std::fs::remove_file(&old);
    std::fs::rename(&me, &old)?; // Windows does not overwrite a program that runs, but lets it change its name
    if let Err(e) = std::fs::rename(&fresh, &me) {
        std::fs::rename(&old, &me)?;
        return Err(e);
    }
    door.close().await;
    let mut c = Command::new(&me);
    c.args(std::env::args_os().skip(1));
    #[cfg(unix)]
    return Err(std::os::unix::process::CommandExt::exec(&mut c)); // in the place of this one
    #[cfg(not(unix))]
    {
        c.spawn()?; // in the same window
        std::process::exit(0)
    }
}

/// Removes what an update left.
pub fn clean_up() {
    if let Ok(me) = std::env::current_exe() {
        let _ = std::fs::remove_file(me.with_added_extension("old"));
    }
}
