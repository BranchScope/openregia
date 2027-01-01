use super::*;

#[record("users")]
pub struct User {
    pub id: i64,
    pub email: String,
    pub name: String,
    #[serde(skip)]
    pub password_hash: String,
    /// Empty: the browser's language.
    pub locale: String,
    #[col(auto)]
    pub theme: String,
    #[serde(skip)]
    #[col(secret)]
    pub totp_secret: String,
    #[serde(skip)]
    #[col(json)]
    pub recovery_codes: Vec<String>,
    pub created_at: Time,
    pub updated_at: Time,
    #[col(none)]
    pub roles: Vec<Role>,
    #[serde(skip_serializing_if = "String::is_empty")]
    #[col(none)]
    pub password: String,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    #[col(none)]
    pub role_ids: Vec<i64>,
    #[serde(rename = "two_factor")]
    #[col(none)]
    pub two_fa: bool,
    #[serde(rename = "is_admin")]
    #[col(none)]
    pub is_super_role: bool,
    /// Without one, they sign in with an account of another service.
    #[col(none)]
    pub has_password: bool,
    /// Of the key that it came in with.
    #[serde(skip)]
    #[col(none)]
    pub limits: Option<Box<KeyLimits>>,
}

#[record("roles")]
pub struct Role {
    pub id: i64,
    pub name: String,
    pub is_super: bool,
    #[col(json)]
    pub global: Vec<String>,
    #[serde(rename = "stations")]
    #[col(none)]
    pub permissions: Vec<RolePermission>,
    #[col(none)]
    pub user_count: i64,
}

/// The actions granted to a role on a single station.
#[record("role_permissions")]
pub struct RolePermission {
    #[serde(skip)]
    pub id: i64,
    #[serde(skip)]
    pub role_id: i64,
    pub station_id: i64,
    #[col(json)]
    pub actions: Vec<String>,
}

#[record("sessions")]
pub struct Session {
    /// sha256 of the token.
    pub id: String,
    #[serde(skip)]
    pub user_id: i64,
    #[serde(skip)]
    pub two_fa_ok: bool,
    pub ip: String,
    pub user_agent: String,
    pub created_at: Time,
    pub last_seen: Time,
    pub expires_at: Time,
    #[col(none)]
    pub current: bool,
}

/// What a key can do of what its owner can.
#[shape]
pub struct KeyLimits {
    /// It looks, and changes nothing.
    pub reads: bool,
    /// Empty: every station.
    pub stations: Vec<i64>,
    pub actions: Vec<String>,
    pub global: Vec<String>,
}

#[record("api_keys")]
pub struct ApiKey {
    pub id: String,
    pub user_id: i64,
    #[serde(skip)]
    pub hash: String,
    pub comment: String,
    pub created_at: Time,
    pub last_used: Option<Time>,
    pub expires_at: Option<Time>,
    /// None: whatever its owner can do.
    #[col(json)]
    pub limits: Option<KeyLimits>,
    /// The hash of a key with limits or an end. 1.x knows nothing about them: going back there, such a key must open nothing.
    #[serde(skip)]
    pub sealed: String,
    #[serde(skip_serializing_if = "is_none")]
    #[col(none)]
    pub user: Option<Box<serde_json::Value>>,
    #[serde(skip_serializing_if = "String::is_empty")]
    #[col(none)]
    pub secret: String,
}

#[record("passkeys")]
pub struct Passkey {
    pub id: i64,
    #[serde(skip)]
    pub user_id: i64,
    pub name: String,
    #[serde(skip)]
    pub cred_id: Vec<u8>,
    #[serde(skip)]
    pub data: Vec<u8>,
    pub created_at: Time,
    pub last_used: Option<Time>,
}

/// A service where people already have an account, such as Google or Keycloak: with that they sign in here too.
#[record("sign_ins")]
pub struct SignIn {
    pub id: i64,
    pub name: String,
    /// Its address, as it writes it in its tokens.
    pub issuer: String,
    pub client_id: String,
    #[serde(skip)]
    #[col(secret)]
    pub secret: String,
    /// Only written, never shown.
    #[serde(skip_serializing_if = "String::is_empty")]
    #[col(none)]
    pub new_secret: String,
    #[col(none)]
    pub has_secret: bool,
    /// Whoever is not here yet comes in with this role. 0: nobody new.
    pub role_id: i64,
    /// New people only from this domain.
    pub domain: String,
    /// Its addresses are good even when it does not say that they were checked.
    pub trusts_email: bool,
    pub is_enabled: bool,
}

/// The account that a person has there.
#[record("identities")]
pub struct Identity {
    pub id: i64,
    pub user_id: i64,
    pub sign_in_id: i64,
    /// How the service calls them: the address may change, this does not.
    #[serde(skip)]
    pub subject: String,
    pub email: String,
    pub created_at: Time,
    pub last_used: Option<Time>,
    /// Of the service.
    #[col(none)]
    pub name: String,
}

/// For password recovery and single-use sign-in links.
#[record("login_tokens")]
pub struct LoginToken {
    pub id: i64,
    pub user_id: i64,
    pub hash: String,
    pub expires_at: Time,
}

#[record("setting_rows")]
pub struct SettingRow {
    #[col(key)]
    pub key: String,
    #[col(json)]
    pub value: serde_json::Value,
}

#[record("audit_logs")]
pub struct AuditLog {
    pub id: i64,
    pub created_at: Time,
    pub user_id: i64,
    pub user_name: String,
    /// create, update, delete, action
    pub operation: String,
    pub class: String,
    pub target_id: String,
    pub target: String,
    pub station_id: i64,
    #[col(json)]
    pub changes: Option<serde_json::Value>,
    /// What it was part of: see `undo`.
    pub change: i64,
    /// The permission it took.
    #[serde(skip)]
    pub access: String,
    pub undone_at: Option<Time>,
    #[col(none)]
    pub can_undo: bool,
}
