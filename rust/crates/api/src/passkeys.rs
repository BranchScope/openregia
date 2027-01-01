//! Signing in without a password: https://www.w3.org/TR/webauthn-3/. What is kept has the shape that 1.x gave it.

use crate::{Answer, Ctx, Fault, Table, bad, fault, host, slow};
use aws_lc_rs::digest::{SHA256, digest};
use aws_lc_rs::signature::{self as sig, RsaPublicKeyComponents, UnparsedPublicKey, VerificationAlgorithm};
use base::Time;
use base64::Engine as _;
use base64::prelude::{BASE64_STANDARD, BASE64_URL_SAFE_NO_PAD};
use data::{Passkey, User};
use radio::{hash_token, token};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use std::collections::HashMap;
use std::sync::{LazyLock, Mutex};
use std::time::{Duration, Instant};

pub fn routes(r: &mut Table) {
    r.on("POST", "/api/auth/passkey/begin", "public", "start_signing_in_with_a_passkey", begin_enter);
    r.on("POST", "/api/auth/passkey/finish", "public", "finish_signing_in_with_a_passkey", enter);
    r.on("GET", "/api/me/passkeys", "user", "my_passkeys", list);
    r.on("POST", "/api/me/passkeys/begin", "user", "start_registering_a_passkey", begin_new);
    r.on("POST", "/api/me/passkeys/finish", "user", "finish_registering_a_passkey", new);
    r.on("DELETE", "/api/me/passkeys/{id}", "user", "delete_a_passkey", delete);
}

const FIVE: Duration = Duration::from_secs(300);

/// The questions still waiting for an answer: for whom each one is (0 when nobody has said it yet).
static ASKED: LazyLock<Mutex<HashMap<String, (Vec<u8>, i64, Instant)>>> = LazyLock::new(Default::default);

fn ask(user: i64) -> (String, String) {
    let (id, q) = (token(18), token(32).into_bytes());
    let text = BASE64_URL_SAFE_NO_PAD.encode(&q);
    let mut all = ASKED.lock().unwrap();
    all.retain(|_, (_, _, at)| at.elapsed() < FIVE);
    all.insert(id.clone(), (q, user, Instant::now()));
    (id, text)
}

fn asked(id: &str, user: i64) -> Option<Vec<u8>> {
    ASKED.lock().unwrap().remove(id).filter(|(_, u, at)| *u == user && at.elapsed() < FIVE).map(|(q, ..)| q)
}

/// The address that the browser is really using: with a wrong public address, passkeys would stop working.
struct Here {
    origin: String,
    name: String,
}

impl Ctx {
    fn here(&self) -> Result<Here, Fault> {
        let h = host(&self.head);
        let mut origin = format!("http{}://{h}", if self.secure { "s" } else { "" });
        let theirs = self.header("origin");
        if theirs.split_once("://").is_some_and(|(_, o)| o == h) {
            origin = theirs.into();
        }
        match url::Url::parse(&origin).ok().as_ref().and_then(url::Url::host) {
            Some(url::Host::Domain(name)) if name == "localhost" || name.contains('.') => Ok(Here { origin: origin.clone(), name: name.into() }),
            Some(_) => Err(bad("passkeys_only_work_when_openregia")), // they belong to a whole name, not to an IP address
            None => Err(bad("invalid_address")),
        }
    }
}

/// How the browser calls a person.
fn handle(u: &User) -> Vec<u8> {
    let made = u.created_at.utc().strftime("%Y-%m-%dT%H:%M:%SZ").to_string();
    hash_token(&format!("openregia-user-{}{made}", u.email)).as_bytes()[..32].to_vec()
}

// ---------------------------------------------------------------- what is kept

mod b64 {
    use super::*;
    use serde::{Deserializer, Serializer};

    pub fn serialize<S: Serializer>(b: &[u8], s: S) -> Result<S::Ok, S::Error> {
        s.serialize_str(&BASE64_STANDARD.encode(b))
    }

    pub fn deserialize<'d, D: Deserializer<'d>>(d: D) -> Result<Vec<u8>, D::Error> {
        let s = Option::<String>::deserialize(d)?.unwrap_or_default();
        BASE64_STANDARD.decode(s).map_err(serde::de::Error::custom)
    }
}

/// A key, as it is in the database. What we do not know stays as it is.
#[derive(Debug, Default, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
struct Kept {
    #[serde(with = "b64")]
    id: Vec<u8>,
    #[serde(with = "b64")]
    public_key: Vec<u8>,
    #[serde(skip_serializing_if = "Option::is_none")]
    transport: Option<Vec<String>>,
    flags: Flags,
    authenticator: Device,
    #[serde(flatten)]
    more: serde_json::Map<String, Value>,
}

#[derive(Clone, Copy, Debug, Default, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
struct Flags {
    user_present: bool,
    user_verified: bool,
    backup_eligible: bool,
    backup_state: bool,
}

#[derive(Debug, Default, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
struct Device {
    #[serde(rename = "AAGUID", with = "b64")]
    model: Vec<u8>,
    sign_count: u32,
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    clone_warning: bool,
    #[serde(skip_serializing_if = "String::is_empty")]
    attachment: String,
}

// ---------------------------------------------------------------- what the browser sends

#[derive(Default, Deserialize)]
#[serde(default, rename_all = "camelCase")]
struct Sent {
    raw_id: String,
    authenticator_attachment: Option<String>,
    response: Reply,
}

#[derive(Default, Deserialize)]
#[serde(default, rename_all = "camelCase")]
struct Reply {
    #[serde(rename = "clientDataJSON")]
    client: String,
    attestation_object: String,
    authenticator_data: String,
    signature: String,
    user_handle: Option<String>,
    transports: Option<Vec<String>>,
}

fn raw(s: &str) -> Option<Vec<u8>> {
    BASE64_URL_SAFE_NO_PAD.decode(s.trim_end_matches('=')).ok()
}

/// What the browser saw, which the key has signed: it must be this question, asked on this site.
fn saw(client: &[u8], what: &str, question: &[u8], here: &Here) -> Option<()> {
    #[derive(Default, Deserialize)]
    #[serde(default, rename_all = "camelCase")]
    struct Client {
        r#type: String,
        challenge: String,
        origin: String,
        cross_origin: bool,
    }
    let c: Client = serde_json::from_slice(client).ok()?;
    (c.r#type == what && raw(&c.challenge)? == question && c.origin.eq_ignore_ascii_case(&here.origin) && !c.cross_origin).then_some(())
}

/// What the key says about itself.
struct Seen<'a> {
    flags: Flags,
    count: u32,
    /// Its model, its name, and its public half: only when it is new.
    new: Option<(&'a [u8], &'a [u8], &'a [u8])>,
}

fn look<'a>(b: &'a [u8], here: &Here) -> Option<Seen<'a>> {
    let (site, rest) = b.split_at_checked(32)?;
    if site != digest(&SHA256, here.name.as_bytes()).as_ref() {
        return None;
    }
    let f = *rest.first()?;
    let flags = Flags { user_present: f & 1 != 0, user_verified: f & 4 != 0, backup_eligible: f & 8 != 0, backup_state: f & 16 != 0 };
    if !flags.user_present || flags.backup_state && !flags.backup_eligible {
        return None;
    }
    let count = u32::from_be_bytes(rest.get(1..5)?.try_into().ok()?);
    let mut new = None;
    if f & 0x40 != 0 {
        let model = rest.get(5..21)?;
        let n = u16::from_be_bytes(rest.get(21..23)?.try_into().ok()?) as usize;
        let (id, key) = rest.get(23..)?.split_at_checked(n)?;
        let mut left = key;
        cbor(&mut left, 0)?;
        new = Some((model, id, &key[..key.len() - left.len()]));
    }
    Some(Seen { flags, count, new })
}

// ---------------------------------------------------------------- CBOR and COSE

#[derive(Debug, PartialEq)]
enum Cbor<'a> {
    Int(i64),
    Bytes(&'a [u8]),
    Text(&'a str),
    List(Vec<Cbor<'a>>),
    Map(Vec<(Cbor<'a>, Cbor<'a>)>),
    Other,
}

/// Reads one value (RFC 8949, only what these keys use) and moves on.
fn cbor<'a>(b: &mut &'a [u8], depth: u8) -> Option<Cbor<'a>> {
    if depth > 8 {
        return None;
    }
    let mut take = |n: usize| -> Option<&'a [u8]> {
        let (a, rest) = b.split_at_checked(n)?;
        *b = rest;
        Some(a)
    };
    let first = take(1)?[0];
    let n = match first & 31 {
        n @ 0..=23 => n as u64,
        n @ 24..=27 => take(1 << (n - 24))?.iter().fold(0, |a, x| a << 8 | *x as u64),
        _ => return None,
    };
    let size = || usize::try_from(n).ok();
    Some(match first >> 5 {
        0 => Cbor::Int(i64::try_from(n).ok()?),
        1 => Cbor::Int(-1 - i64::try_from(n).ok()?),
        2 => Cbor::Bytes(take(size()?)?),
        3 => Cbor::Text(std::str::from_utf8(take(size()?)?).ok()?),
        4 => {
            let mut l = vec![];
            for _ in 0..n {
                l.push(cbor(b, depth + 1)?);
            }
            Cbor::List(l)
        }
        5 => {
            let mut l = vec![];
            for _ in 0..n {
                l.push((cbor(b, depth + 1)?, cbor(b, depth + 1)?));
            }
            Cbor::Map(l)
        }
        6 => cbor(b, depth + 1)?,
        _ => Cbor::Other,
    })
}

impl<'a> Cbor<'a> {
    fn at(&self, k: &Cbor) -> Option<&Cbor<'a>> {
        let Cbor::Map(m) = self else { return None };
        m.iter().find(|(x, _)| x == k).map(|(_, v)| v)
    }

    fn int(&self, k: i64) -> Option<i64> {
        if let Cbor::Int(n) = self.at(&Cbor::Int(k))? { Some(*n) } else { None }
    }

    fn bytes(&self, k: i64) -> Option<&'a [u8]> {
        if let Cbor::Bytes(b) = self.at(&Cbor::Int(k))? { Some(b) } else { None }
    }
}

/// The kinds of signature that are good: https://www.iana.org/assignments/cose.
const KINDS: [i64; 10] = [-7, -8, -35, -36, -257, -258, -259, -37, -38, -39];

/// Checks a signature with a public key as the authenticator gave it.
fn signed(key: &[u8], said: &[u8], mark: &[u8]) -> Option<()> {
    let k = cbor(&mut &*key, 0)?;
    let (family, kind) = (k.int(1)?, k.int(3)?);
    let ok = match (family, kind) {
        (1, -8) if k.int(-1)? == 6 => UnparsedPublicKey::new(&sig::ED25519, k.bytes(-2)?).verify(said, mark),
        (2, _) => {
            let (how, curve, n): (&dyn VerificationAlgorithm, _, _) = match kind {
                -7 => (&sig::ECDSA_P256_SHA256_ASN1, 1, 32),
                -35 => (&sig::ECDSA_P384_SHA384_ASN1, 2, 48),
                -36 => (&sig::ECDSA_P521_SHA512_ASN1, 3, 66),
                _ => return None,
            };
            let (x, y) = (k.bytes(-2)?, k.bytes(-3)?);
            if k.int(-1)? != curve || x.len() != n || y.len() != n {
                return None;
            }
            UnparsedPublicKey::new(how, [&[4], x, y].concat()).verify(said, mark)
        }
        (3, _) => {
            let how = match kind {
                -257 => &sig::RSA_PKCS1_2048_8192_SHA256,
                -258 => &sig::RSA_PKCS1_2048_8192_SHA384,
                -259 => &sig::RSA_PKCS1_2048_8192_SHA512,
                -37 => &sig::RSA_PSS_2048_8192_SHA256,
                -38 => &sig::RSA_PSS_2048_8192_SHA384,
                -39 => &sig::RSA_PSS_2048_8192_SHA512,
                _ => return None,
            };
            RsaPublicKeyComponents { n: k.bytes(-1)?, e: k.bytes(-2)? }.verify(how, said, mark)
        }
        _ => return None,
    };
    ok.ok()
}

// ---------------------------------------------------------------- signing in

async fn begin_enter(c: Ctx) -> Answer {
    if !c.s.limit.allow(&format!("pk|{}", c.net()), 30, FIVE * 2) {
        return Err(slow());
    }
    let here = c.here()?;
    let (id, q) = ask(0);
    c.json(&json!({"id": id, "options": {"publicKey": {"challenge": q, "timeout": 300_000, "rpId": here.name, "userVerification": "preferred"}}}))
}

/// Whether this is the answer to our question, with a key that we know. The key then remembers what it said.
fn proves(k: &mut Kept, s: &Sent, question: &[u8], here: &Here) -> Option<()> {
    let (client, about) = (raw(&s.response.client)?, raw(&s.response.authenticator_data)?);
    saw(&client, "webauthn.get", question, here)?;
    let seen = look(&about, here)?;
    // What it calls the account was made out of the email, which can have changed: the key itself says whose it is.
    if k.flags.backup_eligible != seen.flags.backup_eligible {
        return None;
    }
    let said = [&about, digest(&SHA256, &client).as_ref()].concat();
    signed(&k.public_key, &said, &raw(&s.response.signature)?)?;
    let a = &mut k.authenticator;
    if seen.count <= a.sign_count && (seen.count != 0 || a.sign_count != 0) {
        a.clone_warning = true; // somebody may have a copy of it
    } else {
        a.sign_count = seen.count;
    }
    k.flags = Flags { user_verified: k.flags.user_verified, ..seen.flags };
    Some(())
}

async fn enter(c: Ctx) -> Answer {
    let q = asked(&c.q("id"), 0).ok_or_else(|| bad("times_up_try_again"))?;
    let unknown = || fault(401, "passkey_not_recognized");
    let (s, here) = (c.json_in::<Sent>().await?, c.here()?);
    let id = raw(&s.raw_id).filter(|i| !i.is_empty()).ok_or_else(unknown)?;
    let mut pk = c.app.db.one::<Passkey>("WHERE cred_id = $1", &[&id]).await?.ok_or_else(unknown)?;
    let u = c.app.db.get::<User>(pk.user_id).await?.ok_or_else(unknown)?;
    let mut k: Kept = serde_json::from_slice(&pk.data).map_err(|_| unknown())?;
    proves(&mut k, &s, &q, &here).ok_or_else(unknown)?;
    (pk.data, pk.last_used) = (serde_json::to_vec(&k)?, Some(Time::now()));
    c.app.db.update(&mut pk, &["data", "last_used"]).await?;
    c.let_in(&u, true).await?;
    c.ok()
}

// ---------------------------------------------------------------- my keys

async fn list(c: Ctx) -> Answer {
    c.json(&c.app.db.all::<Passkey>("WHERE user_id = $1 ORDER BY id", &[&c.me().id]).await?)
}

async fn begin_new(c: Ctx) -> Answer {
    c.signed_in()?;
    let (here, u) = (c.here()?, c.me());
    let mut known = vec![];
    for p in c.app.db.all::<Passkey>("WHERE user_id = $1", &[&u.id]).await? {
        let how = serde_json::from_slice::<Kept>(&p.data).ok().and_then(|k| k.transport);
        let mut d = json!({"type": "public-key", "id": BASE64_URL_SAFE_NO_PAD.encode(&p.cred_id)});
        if let Some(t) = how {
            d["transports"] = json!(t);
        }
        known.push(d);
    }
    let (id, q) = ask(u.id);
    let kinds: Vec<Value> = KINDS.iter().map(|k| json!({"type": "public-key", "alg": k})).collect();
    let site = c.app.settings().instance_name.clone();
    c.json(&json!({"id": id, "options": {"publicKey": {
        "rp": {"name": site, "id": here.name},
        "user": {"name": u.email, "displayName": if u.name.is_empty() { &u.email } else { &u.name }, "id": BASE64_URL_SAFE_NO_PAD.encode(handle(u))},
        "challenge": q,
        "pubKeyCredParams": kinds,
        "timeout": 300_000,
        "excludeCredentials": known,
        "authenticatorSelection": {"residentKey": "required", "requireResidentKey": true, "userVerification": "preferred"},
        "attestation": "none",
    }}}))
}

/// Reads a new key. Who made the device is not asked, so what it says about that is only kept.
fn learn(s: &Sent, question: &[u8], here: &Here) -> Option<Kept> {
    let (client, object) = (raw(&s.response.client)?, raw(&s.response.attestation_object)?);
    saw(&client, "webauthn.create", question, here)?;
    let o = cbor(&mut &*object, 0)?;
    let Cbor::Bytes(about) = o.at(&Cbor::Text("authData"))? else { return None };
    let Cbor::Text(format) = o.at(&Cbor::Text("fmt"))? else { return None };
    let seen = look(about, here)?;
    let (model, id, key) = seen.new?;
    let kind = cbor(&mut &*key, 0)?.int(3)?;
    if id != raw(&s.raw_id)? || id.is_empty() || id.len() > 1023 || !KINDS.contains(&kind) {
        return None;
    }
    let more = json!({
        "attestationType": "none",
        "attestationFormat": format,
        "attestation": {
            "clientDataJSON": BASE64_STANDARD.encode(&client),
            "clientDataHash": BASE64_STANDARD.encode(digest(&SHA256, &client)),
            "authenticatorData": BASE64_STANDARD.encode(about),
            "publicKeyAlgorithm": kind,
            "object": BASE64_STANDARD.encode(&object),
        },
    });
    let Value::Object(more) = more else { return None };
    Some(Kept {
        id: id.into(),
        public_key: key.into(),
        transport: s.response.transports.clone(),
        flags: seen.flags,
        authenticator: Device { model: model.into(), sign_count: seen.count, clone_warning: false, attachment: s.authenticator_attachment.clone().unwrap_or_default() },
        more,
    })
}

async fn new(c: Ctx) -> Answer {
    c.signed_in()?;
    let q = asked(&c.q("id"), c.me().id).ok_or_else(|| bad("times_up_try_again"))?;
    let k = learn(&c.json_in().await?, &q, &c.here()?).ok_or_else(|| bad("the_passkey_couldnt_be_registered"))?;
    let name = c.q("name");
    let mut p = Passkey {
        user_id: c.me().id,
        name: if name.is_empty() { "Passkey".into() } else { radio::clip(&name, 100).into() },
        cred_id: k.id.clone(),
        data: serde_json::to_vec(&k)?,
        created_at: Time::now(),
        ..Default::default()
    };
    c.app.db.insert(&mut p).await?;
    c.json(&p)
}

async fn delete(c: Ctx) -> Answer {
    c.signed_in()?;
    c.app.db.run("DELETE FROM passkeys WHERE user_id = $1 AND id = $2", &[&c.me().id, &c.id("id")]).await?;
    c.ok()
}

#[cfg(test)]
mod tests {
    use super::*;
    use aws_lc_rs::rand::SystemRandom;
    use aws_lc_rs::signature::{ECDSA_P256_SHA256_ASN1_SIGNING, EcdsaKeyPair, KeyPair};

    fn head(kind: u8, n: usize) -> Vec<u8> {
        if n < 24 { vec![kind << 5 | n as u8] } else { [&[kind << 5 | 25], &(n as u16).to_be_bytes()[..]].concat() }
    }

    fn put(kind: u8, b: &[u8]) -> Vec<u8> {
        [head(kind, b.len()), b.to_vec()].concat()
    }

    struct Key {
        pair: EcdsaKeyPair,
        id: Vec<u8>,
        site: String,
    }

    impl Key {
        fn new(site: &str) -> Key {
            Key { pair: EcdsaKeyPair::generate(&ECDSA_P256_SHA256_ASN1_SIGNING).unwrap(), id: b"a key of the tests".to_vec(), site: site.into() }
        }

        fn about(&self, flags: u8, count: u32) -> Vec<u8> {
            [digest(&SHA256, self.site.as_bytes()).as_ref(), &[flags], &count.to_be_bytes()].concat()
        }

        fn client(what: &str, q: &[u8], origin: &str) -> Vec<u8> {
            json!({"type": what, "challenge": BASE64_URL_SAFE_NO_PAD.encode(q), "origin": origin, "crossOrigin": false}).to_string().into_bytes()
        }

        fn create(&self, q: &[u8], origin: &str) -> Sent {
            let public = self.pair.public_key().as_ref();
            // {1: 2, 3: -7, -1: 1, -2: x, -3: y}
            let cose = [vec![0xa5, 1, 2, 3, 0x26, 0x20, 1, 0x21, 0x58, 32], public[1..33].to_vec(), vec![0x22, 0x58, 32], public[33..].to_vec()].concat();
            let data = [self.about(0x5d, 0), vec![7; 16], (self.id.len() as u16).to_be_bytes().to_vec(), self.id.clone(), cose].concat();
            let object = [head(5, 3), put(3, b"fmt"), put(3, b"none"), put(3, b"attStmt"), head(5, 0), put(3, b"authData"), put(2, &data)].concat();
            let r = Reply {
                client: BASE64_URL_SAFE_NO_PAD.encode(Self::client("webauthn.create", q, origin)),
                attestation_object: BASE64_URL_SAFE_NO_PAD.encode(object),
                transports: Some(vec!["internal".into()]),
                ..Default::default()
            };
            Sent { raw_id: BASE64_URL_SAFE_NO_PAD.encode(&self.id), authenticator_attachment: Some("platform".into()), response: r }
        }

        fn get(&self, q: &[u8], origin: &str, u: &User, count: u32) -> Sent {
            let (about, client) = (self.about(0x1d, count), Self::client("webauthn.get", q, origin));
            let said = [&about, digest(&SHA256, &client).as_ref()].concat();
            let r = Reply {
                client: BASE64_URL_SAFE_NO_PAD.encode(client),
                authenticator_data: BASE64_URL_SAFE_NO_PAD.encode(about),
                signature: BASE64_URL_SAFE_NO_PAD.encode(self.pair.sign(&SystemRandom::new(), &said).unwrap()),
                user_handle: Some(BASE64_URL_SAFE_NO_PAD.encode(handle(u))),
                ..Default::default()
            };
            Sent { raw_id: BASE64_URL_SAFE_NO_PAD.encode(&self.id), authenticator_attachment: None, response: r }
        }
    }

    #[test]
    fn a_key_from_the_beginning() {
        let here = Here { origin: "https://radio.example".into(), name: "radio.example".into() };
        let u = User { email: "a@radio.example".into(), created_at: Time::from_unix(1_700_000_000), ..Default::default() };
        let key = Key::new("radio.example");
        let mut k = learn(&key.create(b"one", &here.origin), b"one", &here).expect("a good key");
        assert_eq!((k.id.clone(), k.authenticator.attachment.as_str(), k.flags.backup_eligible), (key.id.clone(), "platform", true));
        assert!(learn(&key.create(b"one", &here.origin), b"two", &here).is_none(), "another question");
        assert!(learn(&key.create(b"one", "https://radio.example.evil"), b"one", &here).is_none(), "another site");

        k = serde_json::from_slice(&serde_json::to_vec(&k).unwrap()).unwrap();
        assert!(proves(&mut k, &key.get(b"q", &here.origin, &u, 1), b"q", &here).is_some());
        assert_eq!((k.authenticator.sign_count, k.authenticator.clone_warning), (1, false));
        assert!(proves(&mut k, &key.get(b"q", &here.origin, &u, 1), b"other", &here).is_none(), "an old answer");
        assert!(proves(&mut k, &key.get(b"q", "http://radio.example", &u, 2), b"q", &here).is_none());
        let other = User { email: "b@radio.example".into(), ..u.clone() };
        assert!(proves(&mut k, &key.get(b"q", &here.origin, &other, 2), b"q", &here).is_some(), "the email has changed");
        let mut bent = key.get(b"q", &here.origin, &u, 2);
        bent.response.signature = Key::new("radio.example").get(b"q", &here.origin, &u, 2).response.signature;
        assert!(proves(&mut k, &bent, b"q", &here).is_none(), "another key");
        assert!(proves(&mut k, &key.get(b"q", &here.origin, &u, 1), b"q", &here).is_some() && k.authenticator.clone_warning, "the count went back");
    }

    #[test]
    fn a_key_of_1x_stays_as_it_was() {
        let was = r#"{"id":"AQID","publicKey":"pQECAyYgASFYIA==","attestationType":"none","attestationFormat":"none","transport":["internal","hybrid"],"flags":{"userPresent":true,"userVerified":true,"backupEligible":true,"backupState":true},"authenticator":{"AAGUID":"BwcHBwcHBwcHBwcHBwcHBw==","signCount":3,"attachment":"platform"},"attestation":{"clientDataJSON":"e30=","object":"oA=="},"extensions":{"rk":true}}"#;
        let k: Kept = serde_json::from_str(was).unwrap();
        assert_eq!((k.id.as_slice(), k.authenticator.sign_count, k.flags.user_verified), (&[1u8, 2, 3][..], 3, true));
        assert_eq!(serde_json::to_value(&k).unwrap(), serde_json::from_str::<Value>(was).unwrap());
        let k: Kept =
            serde_json::from_str(r#"{"id":"AQID","publicKey":"","transport":null,"flags":{"userPresent":true},"authenticator":{"AAGUID":null},"attestation":{}}"#)
                .unwrap();
        assert!(k.transport.is_none() && k.authenticator.model.is_empty());
    }

    #[test]
    fn broken_values() {
        for b in [&[][..], &[0x5f], &[0x58], &[0x42, 1], &[0xa1, 1], &[0x9b, 255, 255, 255, 255, 255, 255, 255, 255], &[0x81; 40]] {
            assert!(cbor(&mut &*b, 0).is_none(), "{b:?}");
        }
        assert_eq!(cbor(&mut &[0x26][..], 0), Some(Cbor::Int(-7)));
        assert_eq!(cbor(&mut &[0x39, 1, 0][..], 0), Some(Cbor::Int(-257)));
    }
}
