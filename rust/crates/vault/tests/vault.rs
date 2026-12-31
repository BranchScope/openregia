use std::io::{Read, Write};
use std::path::Path;
use vault::*;

fn open(d: &Path) -> Vault {
    Vault::open(d).unwrap().0
}

#[test]
fn a_secret_opens_only_in_its_place() {
    let d = tempfile::tempdir().unwrap();
    let v = open(d.path());
    let s = v.seal("live_videos.key", "abc-def");
    assert!(locked(&s) && !s.contains("abc") && key_of(&s) == Some(&v.current().id));
    assert_ne!(s, v.seal("live_videos.key", "abc-def"));
    assert_eq!(v.open_text("live_videos.key", &s).unwrap(), "abc-def");
    assert_eq!(v.open_text("relays.source_password", &s), Err(Wrong));
    assert_eq!(v.read("relays.source_password", &s), s);
    assert_eq!((v.seal("x.y", ""), v.open_text("x.y", "never sealed").unwrap()), (String::new(), "never sealed".into()));
    // After a restart the key is the same.
    let (again, made) = Vault::open(d.path()).unwrap();
    assert!(!made);
    assert_eq!(again.open_text("live_videos.key", &s).unwrap(), "abc-def");
}

#[test]
fn what_is_locked_goes_back_as_it_was() {
    let (a, b) = (tempfile::tempdir().unwrap(), tempfile::tempdir().unwrap());
    let (a, b) = (open(a.path()), open(b.path()));
    let s = a.seal("x.y", "hello");
    assert_eq!(b.open_text("x.y", &s).unwrap(), s);
    assert_eq!(b.seal("x.y", &s), s);
    b.add(Key::parse(a.current().text()).unwrap()).unwrap();
    assert_eq!(b.open_text("x.y", &s).unwrap(), "hello");
}

#[test]
fn a_new_key_and_the_ones_before() {
    let d = tempfile::tempdir().unwrap();
    let v = open(d.path());
    let old = v.seal("x.y", "hello");
    v.use_key(Key::new()).unwrap();
    assert_ne!(key_of(&v.seal("x.y", "hello")), key_of(&old));
    for v in [&v, &open(d.path())] {
        assert_eq!((v.open_text("x.y", &old).unwrap(), v.keys().len()), ("hello".into(), 2));
    }
}

#[test]
fn the_keys_move_to_another_folder() {
    let d = tempfile::tempdir().unwrap();
    let (from, to) = (d.path().join("data/secret"), d.path().join("keys"));
    let old = open(&from);
    let first = old.seal("x.y", "one");
    old.use_key(Key::new()).unwrap();
    let second = old.seal("x.y", "two");
    let new = open(&to);
    assert!(new.bring(&from).unwrap() && !from.exists());
    assert_eq!((new.current().id.clone(), new.keys().len()), (old.current().id.clone(), 2));
    assert_eq!((new.open_text("x.y", &first).unwrap(), new.open_text("x.y", &second).unwrap()), ("one".into(), "two".into()));
    assert!(!new.bring(&from).unwrap());
}

#[test]
fn a_damaged_key_is_kept() {
    let d = tempfile::tempdir().unwrap();
    std::fs::write(d.path().join("openregia.key"), "AGE-SECRET-KEY-PQ-1DAMAGED").unwrap();
    assert!(Vault::open(d.path()).unwrap().1);
    let kept = std::fs::read_dir(d.path()).unwrap().flatten().any(|e| e.file_name().to_string_lossy().starts_with("damaged-"));
    assert!(kept);
}

#[test]
fn the_ways_back() {
    let code = new_code();
    assert_eq!(code.len(), 34);
    let as_written = code.to_lowercase().replace('-', " ").replace('0', "o").replace('1', "l");
    assert_eq!(clean_code(&as_written), clean_code(&code));
    let mut wrong = code.clone().into_bytes();
    wrong[0] = if wrong[0] == b'7' { b'8' } else { b'7' };
    assert_eq!(clean_code(&String::from_utf8(wrong).unwrap()), None);
    let k = Key::new();
    for (kind, secret) in [(CODE, code.as_str()), (PASSWORD, "a long password")] {
        let (b, opener) = k.lend(kind, secret).unwrap();
        let b: Box = serde_json::from_str(&serde_json::to_string(&b).unwrap()).unwrap();
        assert_eq!(b.give(kind, &k.id, secret).unwrap().text(), k.text());
        assert!(b.give(kind, &k.id, "wrong").is_err() && b.give(kind, "000000000000", secret).is_err());
        let next = Key::new();
        assert_eq!(next.relend(kind, &b, &opener).unwrap().give(kind, &next.id, secret).unwrap().id, next.id);
    }
    assert!(k.lend(CODE, "not a code").is_none());
    assert_eq!(k.hand("a shared secret").take("a shared secret").unwrap().id, k.id);
    assert!(k.hand("a shared secret").take("another").is_err());
}

#[test]
fn a_backup_opens_in_three_ways() {
    let d = tempfile::tempdir().unwrap();
    let v = open(d.path());
    let code = new_code();
    let ways: Vec<Way> = [(CODE, code.as_str()), (PASSWORD, "a long password")]
        .iter()
        .map(|(kind, s)| {
            let (copy, opener) = v.current().lend(kind, s).unwrap();
            Way { kind: kind.to_string(), copy, opener }
        })
        .collect();
    let text: Vec<u8> = (0..200_000u32).flat_map(|n| n.to_le_bytes()).collect();
    let mut file = vec![];
    let mut w = v.encrypt(&mut file, &ways).unwrap();
    w.write_all(&text).unwrap();
    w.finish().unwrap();
    assert!(encrypted(&file) && !encrypted(&text));
    let read = |keys, typed: &str, file: &[u8]| -> std::io::Result<Vec<u8>> {
        let mut out = vec![];
        Opener::new(keys, typed).open(file)?.read_to_end(&mut out)?;
        Ok(out)
    };
    assert_eq!(read(v.keys(), "", &file).unwrap(), text);
    for typed in [code.as_str(), "a long password", v.current().text()] {
        assert_eq!(read(vec![], typed, &file).unwrap(), text);
    }
    assert!(read(vec![], "", &file).is_err() && read(vec![], "wrong", &file).is_err());
    assert!(read(v.keys(), "", &file[..file.len() - 1]).is_err(), "a cut backup does not open");
}
