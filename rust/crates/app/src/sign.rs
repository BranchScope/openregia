//! The signatures of Android. Every phone keeps the one an app came with, and takes updates only from who has the same key.

use crate::der::{self, list, piece};
use crate::{Result, told};
use aws_lc_rs::digest::{SHA256, digest};
use aws_lc_rs::{rand::SystemRandom, rsa, signature::RSA_PKCS1_SHA256};
use base64::{Engine as _, engine::general_purpose::STANDARD as B64};
use rcgen::{CertificateParams, DnType, KeyPair, PKCS_RSA_SHA256, PublicKeyData as _, RsaKeySize, date_time_ymd};

/// The key of an app. Who loses it can no longer update the app.
pub struct Key {
    pair: rsa::KeyPair,
    /// PKCS #8, in base64.
    pub private: String,
    /// X.509, in base64.
    pub certificate: String,
    cert: Vec<u8>,
}

impl Key {
    pub fn new(name: &str) -> Result<Key> {
        let k = KeyPair::generate_rsa_for(&PKCS_RSA_SHA256, RsaKeySize::_2048).map_err(told)?;
        let mut p = CertificateParams::default();
        p.distinguished_name.push(DnType::CommonName, if name.is_ascii() && !name.is_empty() { name } else { "OpenRegia" });
        (p.not_before, p.not_after) = (date_time_ymd(2026, 1, 1), date_time_ymd(2076, 1, 1)); // the stores want many years
        debug_assert!(!k.der_bytes().is_empty());
        let cert = p.self_signed(&k).map_err(told)?;
        Key::read(&B64.encode(k.serialize_der()), &B64.encode(cert.der()))
    }

    pub fn read(private: &str, certificate: &str) -> Result<Key> {
        let pair = rsa::KeyPair::from_pkcs8(&B64.decode(private).map_err(told)?).map_err(told)?;
        Ok(Key { pair, private: private.into(), certificate: certificate.into(), cert: B64.decode(certificate).map_err(told)? })
    }

    /// What Google asks for to know whose the app is: the SHA-256 of the certificate.
    pub fn fingerprint(&self) -> String {
        sha(&[&self.cert]).iter().map(|b| format!("{b:02X}")).collect::<Vec<_>>().join(":")
    }

    fn sign(&self, b: &[u8]) -> Result<Vec<u8>> {
        let mut out = vec![0; self.pair.public_modulus_len()];
        self.pair.sign(&RSA_PKCS1_SHA256, &SystemRandom::new(), b, &mut out).map_err(told)?;
        Ok(out)
    }

    fn parts(&self) -> Result<[&[u8]; 3]> {
        der::certificate(&self.cert).ok_or("the certificate of the app cannot be read".into())
    }
}

fn sha(parts: &[&[u8]]) -> Vec<u8> {
    digest(&SHA256, &parts.concat()).as_ref().to_vec()
}

/// A piece with its length in front, as Android wants them.
fn long(parts: &[&[u8]]) -> Vec<u8> {
    let b = parts.concat();
    [&(b.len() as u32).to_le_bytes()[..], &b].concat()
}

/// RSA with SHA-256.
const HOW: [u8; 4] = 0x0103u32.to_le_bytes();

/// Scheme 2: the signature of the whole file, between the files and their list.
/// https://source.android.com/docs/security/features/apksigning/v2
pub fn apk(zip: &[u8], key: &Key) -> Result<Vec<u8>> {
    let end = zip.len() - 22; // nobody writes comments here
    let at = u32::from_le_bytes(zip[end + 16..end + 20].try_into().unwrap()) as usize;
    let mut parts = vec![];
    for part in [&zip[..at], &zip[at..end], &zip[end..]] {
        for c in part.chunks(1 << 20) {
            parts.push(sha(&[&[0xa5], &(c.len() as u32).to_le_bytes(), c]));
        }
    }
    let whole = sha(&[&[0x5a], &(parts.len() as u32).to_le_bytes(), &parts.concat()]);
    let data = [long(&[&long(&[&HOW, &long(&[&whole])])]), long(&[&long(&[&key.cert])]), long(&[])].concat();
    let signature = key.sign(&data)?;
    let signer = [long(&[&data]), long(&[&long(&[&HOW, &long(&[&signature])])]), long(&[key.parts()?[2]])].concat();
    let block = long(&[&long(&[&signer])]);
    let pair = [&(block.len() as u64 + 4).to_le_bytes()[..], &0x7109_871au32.to_le_bytes(), &block].concat();
    let size = (pair.len() as u64 + 24).to_le_bytes();
    let block = [&size[..], &pair, &size, b"APK Sig Block 42"].concat();
    let mut tail = zip[end..].to_vec();
    tail[16..20].copy_from_slice(&((at + block.len()) as u32).to_le_bytes());
    Ok([&zip[..at], &block, &zip[at..end], &tail].concat())
}

/// The signature of an AAB is the one of Java: a list with the fingerprint of each file, and the signature of the list.
pub fn aab(files: &mut Vec<(String, Vec<u8>)>, key: &Key) -> Result<()> {
    let (mut all, mut each) = (String::from("Manifest-Version: 1.0\r\nCreated-By: OpenRegia\r\n\r\n"), String::new());
    let head = all.clone();
    for (name, b) in files.iter() {
        let one = format!("{}SHA-256-Digest: {}\r\n\r\n", lines(&format!("Name: {name}")), B64.encode(sha(&[b])));
        each += &format!("{}SHA-256-Digest: {}\r\n\r\n", lines(&format!("Name: {name}")), B64.encode(sha(&[one.as_bytes()])));
        all += &one;
    }
    let said = format!(
        "Signature-Version: 1.0\r\nSHA-256-Digest-Manifest-Main-Attributes: {}\r\nSHA-256-Digest-Manifest: {}\r\nCreated-By: OpenRegia\r\n\r\n{each}",
        B64.encode(sha(&[head.as_bytes()])),
        B64.encode(sha(&[all.as_bytes()]))
    );
    const SHA: &[u8] = &[0x06, 9, 0x60, 0x86, 0x48, 1, 0x65, 3, 4, 2, 1];
    const RSA: &[u8] = &[0x06, 9, 0x2a, 0x86, 0x48, 0x86, 0xf7, 0x0d, 1, 1, 1];
    const DATA: &[u8] = &[0x06, 9, 0x2a, 0x86, 0x48, 0x86, 0xf7, 0x0d, 1, 7, 1];
    const SIGNED: &[u8] = &[0x06, 9, 0x2a, 0x86, 0x48, 0x86, 0xf7, 0x0d, 1, 7, 2];
    const ONE: &[u8] = &[2, 1, 1];
    const NOTHING: &[u8] = &[5, 0];
    let [number, by, _] = key.parts()?;
    let signature = piece(4, &[&key.sign(said.as_bytes())?]);
    let signer = list(&[ONE, &list(&[by, number]), &list(&[SHA, NOTHING]), &list(&[RSA, NOTHING]), &signature]);
    let signed = list(&[ONE, &piece(0x31, &[&list(&[SHA, NOTHING])]), &list(&[DATA]), &piece(0xa0, &[&key.cert]), &piece(0x31, &[&signer])]);
    let block = list(&[SIGNED, &piece(0xa0, &[&signed])]);
    let new = [("MANIFEST.MF", all.into_bytes()), ("STATION.SF", said.into_bytes()), ("STATION.RSA", block)];
    files.splice(0..0, new.map(|(n, b)| (format!("META-INF/{n}"), b)));
    Ok(())
}

/// No line of these lists is longer than 72 bytes: what is left goes on the next one, after a space.
fn lines(s: &str) -> String {
    let mut out = String::new();
    let (mut rest, mut room) = (s, 70);
    while rest.len() > room {
        let (a, b) = rest.split_at(rest.floor_char_boundary(room));
        out += &format!("{a}\r\n ");
        (rest, room) = (b, 69);
    }
    out + rest + "\r\n"
}
