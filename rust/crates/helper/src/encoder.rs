//! FFmpeg, and the graphics card.

use crate::net;
use base::flv::Codec;
use film::make::{CODECS, attempt, family, newer};
use film::program::FFMPEG;
use std::collections::BTreeMap;
use std::io::{Error, Result, copy};
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};
use url::Url;

/// The build of FFmpeg for Windows. The project publishes one a month that stays there for two years, and lists it on ffmpeg.org.
const BUILDS: &str = "https://github.com/BtbN/FFmpeg-Builds/releases/download/autobuild-2026-11-30-12-45/";
const SIZE: &str = "200 MB";
const BUILD: Option<(&str, &str)> = if cfg!(all(windows, target_arch = "x86_64")) {
    Some(("ffmpeg-n8.1.3-1018-g945159fc5b-win64-gpl-8.1.zip", "69f58130894c67902d03a475cc3faec8ed621118f803b32a954d430035762264"))
} else if cfg!(all(windows, target_arch = "aarch64")) {
    Some(("ffmpeg-n8.1.3-1018-g945159fc5b-winarm64-gpl-8.1.zip", "2c33782b84f6f6693a6a850a0905cfe570cc49016514c72c4c20b71ae52bfdd8"))
} else {
    None
};

const FFMPEG_NAME: &str = if cfg!(windows) { "ffmpeg.exe" } else { "ffmpeg" };

fn missing(how: &str, why: Option<Error>) -> String {
    let why = why.map(|e| format!("\n{e}")).unwrap_or_default();
    format!("FFmpeg is missing: it is the program that encodes videos. Install it ({how}), then start this one again.{why}")
}

/// Looks for FFmpeg next to this program, among those of the system and in the places where people install it. On Windows it downloads it.
pub async fn find(home: &Path) -> std::result::Result<(), String> {
    let mine = home.join(FFMPEG_NAME);
    let near = std::env::current_exe().ok().map(|p| p.with_file_name(FFMPEG_NAME)).unwrap_or_default();
    let places = [near, mine.clone(), "ffmpeg".into(), "/opt/homebrew/bin/ffmpeg".into(), "/usr/local/bin/ffmpeg".into()];
    let works = |p: &PathBuf| Command::new(p).arg("-version").stdin(Stdio::null()).stdout(Stdio::null()).stderr(Stdio::null()).status().is_ok_and(|s| s.success());
    if let Some(p) = places.into_iter().find(works) {
        let _ = FFMPEG.set(p);
        return Ok(());
    }
    let Some((name, sum)) = BUILD else {
        return Err(missing(if cfg!(target_os = "macos") { "brew install ffmpeg" } else { "sudo apt install ffmpeg" }, None));
    };
    crate::say(&format!("I download FFmpeg ({SIZE}) from github.com/BtbN/FFmpeg-Builds"));
    let all = home.join("ffmpeg.zip");
    let get = async {
        let from = Url::parse(&format!("{BUILDS}{name}")).map_err(Error::other)?;
        net::save(net::get(&from, &[]).await?, &all, Some(sum)).await?;
        unpack(&all, FFMPEG_NAME, &mine)
    };
    let got = get.await;
    let _ = std::fs::remove_file(&all);
    got.map_err(|e| missing("winget install Gyan.FFmpeg", Some(e)))?;
    let _ = FFMPEG.set(mine);
    Ok(())
}

/// Takes one program out of an archive.
fn unpack(all: &Path, name: &str, to: &Path) -> Result<()> {
    let mut z = zip::ZipArchive::new(std::fs::File::open(all)?).map_err(Error::other)?;
    let inside = z.file_names().filter_map(|n| Some(n.ok()?.into_owned())).find(|n| n.ends_with(&format!("/bin/{name}")));
    let inside = inside.ok_or_else(|| Error::other(format!("{name} is not in the archive")))?;
    let part = to.with_added_extension("part");
    let mut out = std::fs::File::create(&part)?;
    copy(&mut z.by_name(&inside).map_err(Error::other)?, &mut out)?;
    out.sync_all()?;
    drop(out);
    std::fs::rename(part, to)
}

/// The encoders that somebody chose, each for its codec.
pub fn named(with: &str) -> BTreeMap<Codec, String> {
    with.split(',').map(str::trim).filter(|c| !c.is_empty() && *c != "auto").map(|c| (family(c), c.to_string())).collect()
}

/// Tries the encoders of the newer codecs: for each of those the first one that works.
pub fn newer_ones(wanted: &BTreeMap<Codec, String>) -> BTreeMap<String, String> {
    let try_one = |codec: Codec| {
        let one = wanted.get(&codec);
        let list: Vec<&str> = one.map_or_else(|| newer(codec).to_vec(), |c| vec![c]);
        list.into_iter()
            .find(|c| {
                let end = attempt(c);
                if let (Err(e), Some(_)) = (&end, one) {
                    println!("          {e}");
                }
                end.is_ok()
            })
            .map(|c| (codec.id().to_string(), c.to_string()))
    };
    std::thread::scope(|s| {
        let all = Codec::NEWER.map(|c| s.spawn(move || try_one(c)));
        all.into_iter().filter_map(|t| t.join().ok().flatten()).collect()
    })
}

/// Tries the encoders, from the best one, until one works: it gives back that one, and the name of the graphics card.
pub fn choose(wanted: &str) -> Option<(&'static str, String)> {
    for c in CODECS.into_iter().filter(|c| wanted.is_empty() || *c == wanted) {
        if let Err(e) = attempt(c) {
            if !wanted.is_empty() {
                println!("          {e}");
            }
            continue;
        }
        let name = match c {
            "h264_nvenc" => return Some((c, nvidia().unwrap_or("NVIDIA".into()))),
            "h264_qsv" => "Intel Quick Sync",
            "h264_amf" => "AMD",
            "h264_videotoolbox" => "Apple",
            "h264_vaapi" => "VA-API",
            _ => "CPU",
        };
        return Some((c, name.into()));
    }
    None
}

fn nvidia() -> Option<String> {
    let out = Command::new("nvidia-smi").args(["--query-gpu=name", "--format=csv,noheader"]).stdin(Stdio::null()).output().ok()?;
    let first = String::from_utf8_lossy(&out.stdout).lines().next()?.trim().to_string();
    Some(first).filter(|n| !n.is_empty() && out.status.success())
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::io::Write;

    #[test]
    fn what_somebody_chose() {
        assert!(named("").is_empty() && named("auto").is_empty());
        let n = named("libx264, libx265,av1_nvenc");
        assert_eq!(n.into_iter().collect::<Vec<_>>(), [(Codec::H264, "libx264".into()), (Codec::Hevc, "libx265".into()), (Codec::Av1, "av1_nvenc".into())]);
    }

    #[test]
    fn one_program_of_an_archive() {
        let d = tempfile::tempdir().unwrap();
        let (all, to) = (d.path().join("a.zip"), d.path().join("ffmpeg.exe"));
        let mut z = zip::ZipWriter::new(std::fs::File::create(&all).unwrap());
        for (name, what) in [("x/doc/ffmpeg.exe", "a page"), ("x/bin/ffmpeg.exe", "the program")] {
            z.start_file(name, zip::write::SimpleFileOptions::default()).unwrap();
            z.write_all(what.as_bytes()).unwrap();
        }
        z.finish().unwrap();
        unpack(&all, "ffmpeg.exe", &to).unwrap();
        assert_eq!(std::fs::read_to_string(&to).unwrap(), "the program");
        assert!(unpack(&all, "ffprobe.exe", &to).is_err());
    }
}
