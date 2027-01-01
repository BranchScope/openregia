//! Who people are, and what they may do.

use crate::text::{clean, clip};
use crate::{App, Result, refuse};
use base64::Engine;
use base64::prelude::{BASE64_STANDARD_NO_PAD, BASE64_URL_SAFE_NO_PAD};
use data::{ApiKey, KeyLimits, Role, RolePermission, Session, Time, User};
use sha2::{Digest, Sha256};
use std::collections::HashMap;
use std::net::IpAddr;
use std::sync::Mutex;
use std::time::{Duration, Instant};
use tokio::sync::Semaphore;

/// Permissions of the whole installation, with the text shown in the control panel.
pub const GLOBAL_ACTIONS: [(&str, &str); 7] = [
    ("settings", "change_the_system_settings"),
    ("stations", "create_edit_and_delete_stations"),
    ("users", "manage_users_and_roles"),
    ("storage", "manage_storage"),
    ("backups", "manage_backups"),
    ("custom_fields", "manage_custom_fields"),
    ("logs", "see_logs_and_activity"),
];

/// Permissions of a station.
pub const STATION_ACTIONS: [(&str, &str); 15] = [
    ("view", "see_the_station"),
    ("reports", "see_reports"),
    ("logs", "see_logs"),
    ("profile", "edit_profile_and_branding"),
    ("broadcast", "start_stop_and_skip_tracks"),
    ("streamers", "manage_djs"),
    ("mounts", "manage_streams_and_hls"),
    ("relays", "manage_relays"),
    ("media", "manage_music"),
    ("playlists", "manage_playlists_and_schedule"),
    ("webhooks", "manage_integrations"),
    ("podcasts", "manage_podcasts"),
    ("studio", "use_the_studio_live"),
    ("practice", "practice_in_the_studio_nobody_hears"), // who uses the studio, or manages the DJs, can too
    ("room", "keep_order_in_the_room"),
];

/// Random letters: `n` bytes of them.
pub fn token(n: usize) -> String {
    let b: Vec<u8> = (0..n.div_ceil(32)).flat_map(|_| vault::random::<32>()).take(n).collect();
    BASE64_URL_SAFE_NO_PAD.encode(b)
}

/// An identifier that nobody else has.
pub fn uuid() -> String {
    let mut b = vault::random::<16>();
    (b[6], b[8]) = (b[6] & 15 | 64, b[8] & 63 | 128);
    let h = hex::encode(b);
    format!("{}-{}-{}-{}-{}", &h[..8], &h[8..12], &h[12..16], &h[16..20], &h[20..])
}

pub fn hash_token(t: &str) -> String {
    hex::encode(Sha256::digest(t))
}

/// Tells whether two secrets are the same, without telling how long it took to find out.
pub fn same(a: &str, b: &str) -> bool {
    !a.is_empty() && Sha256::digest(a) == Sha256::digest(b)
}

/// The memory used by many sign-ins at once has a limit.
static SLOTS: Semaphore = Semaphore::const_new(4);

async fn argon(p: &str, salt: Vec<u8>, memory: u32, times: u32, lanes: u32, size: usize) -> Option<Vec<u8>> {
    let _slot = SLOTS.acquire().await.ok()?;
    let p = p.as_bytes().to_vec();
    tokio::task::spawn_blocking(move || {
        let params = argon2::Params::new(memory, times, lanes, Some(size)).ok()?;
        let mut out = vec![0; size];
        argon2::Argon2::new(argon2::Algorithm::Argon2id, argon2::Version::V0x13, params).hash_password_into(&p, &salt, &mut out).ok()?;
        Some(out)
    })
    .await
    .ok()?
}

pub async fn hash_password(p: &str) -> String {
    let salt = vault::random::<16>();
    let k = argon(p, salt.to_vec(), 19 * 1024, 2, 1, 32).await.expect("these are good settings");
    format!("argon2id$2$19456$1${}${}", BASE64_STANDARD_NO_PAD.encode(salt), BASE64_STANDARD_NO_PAD.encode(k))
}

pub async fn check_password(hash: &str, p: &str) -> bool {
    let f: Vec<&str> = hash.split('$').collect();
    let ["argon2id", times, memory, lanes, salt, want] = f[..] else { return false };
    let (Ok(times), Ok(memory), Ok(lanes)) = (times.parse(), memory.parse(), lanes.parse()) else { return false };
    let (Ok(salt), Ok(want)) = (BASE64_STANDARD_NO_PAD.decode(salt), BASE64_STANDARD_NO_PAD.decode(want)) else { return false };
    argon(p, salt, memory, times, lanes, want.len()).await.is_some_and(|k| Sha256::digest(k) == Sha256::digest(want))
}

pub fn valid_password(p: &str) -> Result<()> {
    if p.chars().count() < 8 {
        refuse!("the_password_needs_at_least_8");
    }
    Ok(())
}

// ------------------------------------------------------------------ permissions

/// Tells whether the key that somebody came in with lets this through. Without a key, or with one that has no limits, everything goes.
fn lets(u: &User, f: impl Fn(&KeyLimits) -> bool) -> bool {
    u.limits.as_deref().is_none_or(f)
}

fn holds(l: &[String], action: &str) -> bool {
    l.iter().any(|a| a == "all" || a == action)
}

pub fn is_super(u: &User) -> bool {
    u.limits.is_none() && u.roles.iter().any(|r| r.is_super)
}

fn given(u: &User, action: &str) -> bool {
    u.roles.iter().any(|r| r.is_super || r.global.iter().any(|g| g == action))
}

pub fn can_global(u: &User, action: &str) -> bool {
    lets(u, |l| holds(&l.global, action)) && given(u, action)
}

pub fn can_station(u: &User, station: i64, action: &str) -> bool {
    // Who only keeps order in the room sees nothing else.
    let may = |l: &[String]| {
        holds(l, action) || action == "view" && l.iter().any(|a| a != "room") || action == "practice" && l.iter().any(|a| a == "studio" || a == "streamers")
    };
    lets(u, |l| (l.stations.is_empty() || l.stations.contains(&station)) && may(&l.actions))
        && (given(u, "stations") || u.roles.iter().flat_map(|r| &r.permissions).any(|p| p.station_id == station && may(&p.actions)))
}

/// Tells whether `u` already has every permission of these roles: only then can they assign them, or edit someone who has them.
pub fn covers(u: &User, roles: &[Role]) -> bool {
    is_super(u)
        || roles
            .iter()
            .all(|r| !r.is_super && r.global.iter().all(|g| can_global(u, g)) && r.permissions.iter().all(|p| p.actions.iter().all(|a| can_station(u, p.station_id, a))))
}

// ------------------------------------------------------------------ sessions

pub const SESSION_DAYS: i64 = 14;
/// Seconds to type the second factor.
const PENDING: f64 = 600.0;

impl App {
    pub async fn user_by_id(&self, id: i64) -> Result<Option<User>> {
        Ok(self.users("WHERE id = $1", &[&id]).await?.pop())
    }

    /// Users with their roles.
    pub async fn users(&self, rest: &str, args: &[&(dyn data::ToSql + Sync)]) -> Result<Vec<User>> {
        let mut l = self.db.all::<User>(rest, args).await?;
        if l.is_empty() {
            return Ok(l);
        }
        let ids: Vec<i64> = l.iter().map(|u| u.id).collect();
        let roles = self.roles("WHERE id IN (SELECT role_id FROM user_roles WHERE user_id = ANY($1)) ORDER BY id", &[&ids]).await?;
        let has = self.db.rows("SELECT user_id, role_id FROM user_roles WHERE user_id = ANY($1)", &[&ids]).await?;
        for u in &mut l {
            let mine: Vec<i64> = has.iter().filter(|r| r.get::<_, i64>(0) == u.id).map(|r| r.get(1)).collect();
            u.roles = roles.iter().filter(|r| mine.contains(&r.id)).cloned().collect();
            u.is_super_role = is_super(u);
            (u.two_fa, u.has_password) = (!u.totp_secret.is_empty(), !u.password_hash.is_empty());
        }
        Ok(l)
    }

    /// Roles with their permissions.
    pub async fn roles(&self, rest: &str, args: &[&(dyn data::ToSql + Sync)]) -> Result<Vec<Role>> {
        let mut l = self.db.all::<Role>(rest, args).await?;
        let ids: Vec<i64> = l.iter().map(|r| r.id).collect();
        let all = self.db.all::<RolePermission>("WHERE role_id = ANY($1) ORDER BY id", &[&ids]).await?;
        for r in &mut l {
            r.permissions = all.iter().filter(|p| p.role_id == r.id).cloned().collect();
        }
        Ok(l)
    }

    pub async fn new_session(&self, user: i64, ip: &str, agent: &str, full: bool) -> Result<String> {
        let (t, now) = (token(32), Time::now());
        let mut s = Session {
            id: hash_token(&t),
            user_id: user,
            two_fa_ok: full,
            ip: ip.into(),
            user_agent: clip(&clean(agent), 250).into(),
            created_at: now,
            last_seen: now,
            expires_at: if full { now.days(SESSION_DAYS) } else { now.plus(PENDING) },
            ..Default::default()
        };
        self.db.insert(&mut s).await?;
        Ok(t)
    }

    pub async fn session(&self, token: &str) -> Result<Option<Session>> {
        if token.is_empty() {
            return Ok(None);
        }
        let now = Time::now();
        let Some(mut s) = self.db.one::<Session>("WHERE id = $1 AND expires_at > $2", &[&hash_token(token), &now]).await? else { return Ok(None) };
        if s.two_fa_ok && s.last_seen.ago() > 300.0 {
            (s.last_seen, s.expires_at) = (now, now.days(SESSION_DAYS));
            self.db.update(&mut s, &["last_seen", "expires_at"]).await?;
        }
        Ok(Some(s))
    }

    /// Whoever this key belongs to, or what is wrong with it.
    pub async fn user_by_key(&self, key: &str) -> Result<Option<User>> {
        let (id, secret) = key.split_once(':').unwrap_or_default();
        let Some(mut k) = self.db.one::<ApiKey>("WHERE id = $1", &[&id]).await? else { return Ok(None) };
        let h = hash_token(secret);
        if !same(&k.hash, &h) && !same(&k.sealed, &h) {
            return Ok(None);
        }
        if k.expires_at.is_some_and(|t| t.ago() >= 0.0) {
            refuse!("this_key_has_expired");
        }
        if k.last_used.is_none_or(|t| t.ago() > 60.0) {
            k.last_used = Some(Time::now());
            let _ = self.db.update(&mut k, &["last_used"]).await;
        }
        let Some(mut u) = self.user_by_id(k.user_id).await? else { return Ok(None) };
        u.limits = k.limits.map(Box::new);
        Ok(Some(u))
    }

    /// Makes the links to choose a password worth nothing, once the password or the address they went to is another one.
    pub async fn drop_links(&self, user: i64) -> Result<()> {
        self.db.run("DELETE FROM login_tokens WHERE user_id = $1", &[&user]).await?;
        Ok(())
    }
}

// ------------------------------------------------------------------ attempts

/// Counts what people try.
#[derive(Default)]
pub struct Limiter(Mutex<Tries>);

#[derive(Default)]
struct Tries {
    of: HashMap<String, (Vec<Instant>, Duration)>,
    swept: Option<Instant>,
}

impl Limiter {
    /// Lets each key through at most `n` times in a while.
    pub fn allow(&self, key: &str, n: usize, window: Duration) -> bool {
        let now = Instant::now();
        let mut t = self.0.lock().unwrap();
        if t.of.len() > 20_000 && t.swept.is_none_or(|s| now - s > Duration::from_secs(10)) {
            // Not at every request: it would be what slows the server down.
            t.swept = Some(now);
            t.of.retain(|_, (at, w)| at.last().is_some_and(|a| now - *a <= *w));
        }
        let (at, w) = t.of.entry(key.into()).or_default();
        *w = window;
        at.retain(|a| now - *a <= window);
        if at.len() >= n {
            return false;
        }
        at.push(now);
        true
    }

    pub fn reset(&self, key: &str) {
        self.0.lock().unwrap().of.remove(key);
    }
}

/// What attempts are counted by. Whoever has an IPv6 address has billions of them, all with the same first half.
pub fn net_of(ip: &str) -> String {
    match ip.split('%').next().unwrap_or(ip).parse::<IpAddr>().map(|a| a.to_canonical()) {
        Ok(IpAddr::V4(a)) => a.to_string(),
        Ok(IpAddr::V6(a)) => {
            let first = u128::from(a) >> 64 << 64;
            format!("{}/64", std::net::Ipv6Addr::from(first))
        }
        Err(_) => ip.into(),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test]
    async fn passwords_of_1_x_are_good() {
        // Made by 1.10 for "password of a test".
        let h = hash_password("password of a test").await;
        assert!(h.starts_with("argon2id$2$19456$1$") && check_password(&h, "password of a test").await);
        assert!(!check_password(&h, "another").await && !check_password("", "").await);
        assert_eq!(token(24).len(), 32);
        assert_eq!(token(40).len(), 54);
    }

    #[test]
    fn attempts() {
        let l = Limiter::default();
        let w = Duration::from_secs(60);
        assert!((0..3).all(|_| l.allow("a", 3, w)) && !l.allow("a", 3, w) && l.allow("b", 3, w));
        l.reset("a");
        assert!(l.allow("a", 3, w));
        assert_eq!(net_of("2001:db8:1:2:3::4"), "2001:db8:1:2::/64");
        assert_eq!(net_of("::ffff:1.2.3.4"), "1.2.3.4");
    }

    #[test]
    fn permissions() {
        let role = |global: &[&str], station: i64, actions: &[&str]| Role {
            global: global.iter().map(|s| s.to_string()).collect(),
            permissions: vec![RolePermission { station_id: station, actions: actions.iter().map(|s| s.to_string()).collect(), ..Default::default() }],
            ..Default::default()
        };
        let u = User { roles: vec![role(&["users"], 1, &["media", "studio"])], ..Default::default() };
        assert!(can_station(&u, 1, "view") && can_station(&u, 1, "media") && !can_station(&u, 1, "broadcast") && !can_station(&u, 2, "view"));
        assert!(covers(&u, &[role(&[], 1, &["media"])]) && !covers(&u, &[role(&["storage"], 1, &[])]) && !covers(&u, &[Role { is_super: true, ..Default::default() }]));
    }

    #[test]
    fn a_key_with_limits() {
        let all = |l: &[&str]| l.iter().map(|s| s.to_string()).collect::<Vec<_>>();
        let key = |u: &User, stations: &[i64], actions: &[&str], global: &[&str]| User {
            limits: Some(Box::new(KeyLimits { stations: stations.to_vec(), actions: all(actions), global: all(global), ..Default::default() })),
            ..u.clone()
        };
        let boss = User { roles: vec![Role { is_super: true, ..Default::default() }], ..Default::default() };
        let k = key(&boss, &[1], &["media"], &[]);
        assert!(can_station(&k, 1, "view") && can_station(&k, 1, "media") && !can_station(&k, 1, "playlists") && !can_station(&k, 2, "media"));
        assert!(!is_super(&k) && !can_global(&k, "users") && !covers(&k, &boss.roles), "not even the key of an administrator goes further");
        let k = key(&boss, &[], &["all"], &["users"]);
        assert!(can_station(&k, 7, "broadcast") && can_global(&k, "users") && !can_global(&k, "storage") && !is_super(&k));
        // It gives nothing that its owner does not have.
        let role = Role { permissions: vec![RolePermission { station_id: 1, actions: all(&["media"]), ..Default::default() }], ..Default::default() };
        let k = key(&User { roles: vec![role], ..Default::default() }, &[], &["all"], &["users", "stations"]);
        assert!(can_station(&k, 1, "media") && !can_station(&k, 1, "broadcast") && !can_station(&k, 2, "view") && !can_global(&k, "users"));
    }
}
