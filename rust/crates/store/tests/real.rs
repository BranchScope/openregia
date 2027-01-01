//! With real servers: an OpenSSH started here (as root, in a container), and TEST_S3=http://user:password@host:9000/bucket.

use data::StorageLocation;
use std::path::Path;
use std::process::{Child, Command, Stdio};
use store::{Drive, Fail, Stores};
use tokio::io::AsyncReadExt;

fn file(d: &Path, name: &str, size: usize) -> std::path::PathBuf {
    let p = d.join(name);
    std::fs::write(&p, (0..size).map(|i| (i * 7 % 251) as u8).collect::<Vec<_>>()).unwrap();
    p
}

/// Everything a storage has to do.
async fn all_of_it(s: Drive, d: &Path, big: usize) {
    let (small, big) = (file(d, "small", 1000), file(d, "big", big));
    assert_eq!(s.walk().await.unwrap(), []);
    s.put("Rock/One/a b?.mp3", &small).await.unwrap();
    s.put("Rock/One/c+è.mp3", &big).await.unwrap();
    s.put("Rock/d.mp3", &small).await.unwrap();
    s.put("Rock/d.mp3", &small).await.unwrap();
    s.mkdir("Empty/Inside").await.unwrap();
    let mut all: Vec<_> = s.walk().await.unwrap().into_iter().map(|i| (i.path, i.dir)).collect();
    all.sort();
    let want =
        [("Empty", true), ("Empty/Inside", true), ("Rock", true), ("Rock/One", true), ("Rock/One/a b?.mp3", false), ("Rock/One/c+è.mp3", false), ("Rock/d.mp3", false)];
    assert_eq!(all, want.map(|(p, d)| (p.to_string(), d)));
    let l: Vec<_> = s.list("Rock").await.unwrap().into_iter().map(|i| (i.path, i.dir)).collect();
    assert_eq!(l.len(), 2, "{l:?}");
    let i = s.stat("Rock/One/c+è.mp3").await.unwrap();
    assert_eq!((i.size as u64, i.dir), (std::fs::metadata(&big).unwrap().len(), false));
    assert!((base::time::unix() - i.mtime).abs() < 100, "{i:?}");
    assert!(s.stat("Rock/One").await.unwrap().dir);
    assert_eq!(s.stat("Rock/no.mp3").await, Err(Fail::Missing));
    let mut b = vec![];
    s.open("Rock/One/c+è.mp3", 5000, Some(3000)).await.unwrap().read_to_end(&mut b).await.unwrap();
    assert_eq!(b, std::fs::read(&big).unwrap()[5000..8000]);
    let copy = s.local("Rock/One/c+è.mp3").await.unwrap();
    assert!(std::fs::read(copy).unwrap() == std::fs::read(&big).unwrap(), "the copy is not the same");
    assert!(s.rename("Rock/d.mp3", "Rock/One/a b?.mp3").await.is_err());
    s.rename("Rock/d.mp3", "Jazz/Deep/e.mp3").await.unwrap();
    s.rename("Rock/One", "Pop").await.unwrap();
    assert_eq!(s.stat("Pop/a b?.mp3").await.unwrap().size, 1000);
    assert!(s.stat("Rock/One").await.is_err());
    for p in ["Pop", "Rock", "Jazz", "Empty", "Nothing"] {
        s.delete(p).await.unwrap();
    }
    assert!(s.delete("").await.is_err());
    assert_eq!(s.walk().await.unwrap(), []);
}

#[tokio::test]
async fn s3() {
    let Ok(at) = std::env::var("TEST_S3") else { return };
    let u = url::Url::parse(&at).unwrap();
    let d = tempfile::tempdir().unwrap();
    let l = StorageLocation {
        id: 1,
        adapter: "s3".into(),
        s3_endpoint: format!("http://{}:{}", u.host_str().unwrap(), u.port().unwrap()),
        s3_access_key: u.username().into(),
        s3_secret_key: u.password().unwrap().into(),
        s3_bucket: u.path().trim_matches('/').into(),
        path: format!("radio {}", std::process::id()),
        ..Default::default()
    };
    let s = Stores::new(d.path().join("cache"), None);
    all_of_it(s.get(&l).unwrap(), d.path(), 150 << 20).await;
    let wrong = s.get(&StorageLocation { id: 2, s3_secret_key: "wrong".into(), ..l.clone() }).unwrap();
    let e = wrong.walk().await.unwrap_err().to_string();
    assert!(e.contains("signature"), "{e}");
    let nobody = s.get(&StorageLocation { id: 3, s3_endpoint: "http://127.0.0.1:1".into(), ..l }).unwrap();
    assert!(matches!(nobody.local("x").await, Err(Fail::Down(_))) && nobody.down());
}

/// The storages for rent often have ProFTPD, which knows other ways to agree on the keys.
#[tokio::test]
async fn proftpd() {
    let Ok(at) = std::env::var("TEST_PROFTPD") else { return };
    let (host, port) = at.split_once(':').unwrap();
    let d = tempfile::tempdir().unwrap();
    let mut l = StorageLocation {
        id: 1,
        adapter: "sftp".into(),
        sftp_host: host.into(),
        sftp_port: port.parse().unwrap(),
        sftp_user: "music".into(),
        sftp_password: "music-far".into(),
        path: "music".into(),
        ..Default::default()
    };
    let s = Stores::new(d.path().join("cache"), None);
    let e = s.get(&l).unwrap().walk().await.unwrap_err();
    let Fail::HostKey { fingerprint, changed: false } = e else { panic!("the identity must be confirmed: {e}") };
    l.sftp_host_key = fingerprint;
    all_of_it(s.get(&l).unwrap(), d.path(), 30 << 20).await;
}

struct Sshd(Child);

impl Drop for Sshd {
    fn drop(&mut self) {
        let _ = self.0.kill();
    }
}

fn run(c: &str) {
    assert!(Command::new("sh").args(["-c", c]).stdout(Stdio::null()).status().unwrap().success(), "{c}");
}

#[tokio::test]
async fn sftp() {
    if !Path::new("/usr/sbin/sshd").exists() || !Path::new("/.dockerenv").exists() {
        return;
    }
    let d = tempfile::tempdir().unwrap();
    let at = d.path().display().to_string();
    for k in ["ed25519", "ecdsa", "rsa"] {
        run(&format!("ssh-keygen -q -t {k} -N '' -f {at}/host_{k}"));
    }
    run(&format!(
        "ssh-keygen -q -t ed25519 -N '' -f {at}/me && mkdir -p /run/sshd && chmod 700 {at} && useradd -m -p \"$(openssl passwd -6 omega)\" omega 2>/dev/null; mkdir -p /home/omega/music && chown omega /home/omega/music"
    ));
    std::fs::write(
        d.path().join("conf"),
        format!("Port 2299\nHostKey {at}/host_ed25519\nHostKey {at}/host_ecdsa\nHostKey {at}/host_rsa\nAuthorizedKeysFile {at}/me.pub\nPermitRootLogin yes\nStrictModes no\nPasswordAuthentication yes\nSubsystem sftp internal-sftp\nPidFile none\nPerSourcePenalties no\n"),
    )
    .unwrap();
    let _s = Sshd(Command::new("/usr/sbin/sshd").args(["-D", "-f", &format!("{at}/conf")]).stderr(Stdio::null()).spawn().unwrap());
    tokio::time::sleep(std::time::Duration::from_millis(500)).await;
    let mut l = StorageLocation {
        id: 1,
        adapter: "sftp".into(),
        sftp_host: "127.0.0.1".into(),
        sftp_port: 2299,
        sftp_user: "omega".into(),
        sftp_password: "omega".into(),
        path: "music".into(),
        ..Default::default()
    };
    let s = Stores::new(d.path().join("cache"), None);
    let Err(Fail::HostKey { fingerprint, changed: false }) = s.get(&l).unwrap().walk().await else { panic!("the identity must be confirmed") };
    assert!(fingerprint.starts_with("SHA256:"), "{fingerprint}");
    // Whichever of the identities was confirmed is good.
    for k in ["ed25519", "ecdsa", "rsa"] {
        let o = Command::new("ssh-keygen").args(["-l", "-f", &format!("{at}/host_{k}.pub")]).output().unwrap();
        l.sftp_host_key = String::from_utf8(o.stdout).unwrap().split(' ').nth(1).unwrap().into();
        assert_eq!(s.get(&l).unwrap().walk().await.unwrap(), [], "{k}");
    }
    all_of_it(s.get(&l).unwrap(), d.path(), 30 << 20).await;
    let wrong = StorageLocation { id: 2, sftp_password: "no".into(), ..l.clone() };
    assert!(s.get(&wrong).unwrap().walk().await.unwrap_err().to_string().contains("authenticate"));
    let key = StorageLocation {
        id: 3,
        sftp_user: "root".into(),
        sftp_password: "".into(),
        sftp_key: std::fs::read_to_string(d.path().join("me")).unwrap(),
        path: at.clone(),
        ..l.clone()
    };
    assert!(s.get(&key).unwrap().list("").await.unwrap().len() > 5);
    let other = StorageLocation { id: 4, sftp_host_key: "SHA256:something".into(), ..l.clone() };
    assert!(matches!(s.get(&other).unwrap().walk().await, Err(Fail::HostKey { changed: true, .. })));
    // Two storages of the same account share a connection, and one that drops is opened again.
    let second = s.get(&StorageLocation { id: 5, path: "/home/omega".into(), ..l.clone() }).unwrap();
    assert_eq!(second.list("").await.unwrap().len(), 1);
    let count = || {
        String::from_utf8(
            Command::new("sh")
                .args(["-c", "ls /proc | grep '^[0-9]' | while read p; do tr '\\0' ' ' < /proc/$p/cmdline 2>/dev/null; echo; done | grep -c '^sshd.*: omega \\[priv'"])
                .output()
                .unwrap()
                .stdout,
        )
        .unwrap()
    };
    tokio::time::sleep(std::time::Duration::from_millis(300)).await;
    assert_eq!(count().trim(), "1");
    run("for p in $(ls /proc | grep '^[0-9]'); do grep -qa '[s]shd.*: omega' /proc/$p/cmdline 2>/dev/null && kill -9 $p; done; true");
    tokio::time::sleep(std::time::Duration::from_millis(300)).await;
    let _ = second.list("").await;
    assert_eq!(second.list("").await.unwrap().len(), 1);
}
