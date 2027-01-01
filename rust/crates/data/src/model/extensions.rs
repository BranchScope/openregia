use super::*;

/// Something that whoever installs an extension writes in its page.
#[shape]
pub struct ExtensionField {
    pub key: String,
    pub label: String,
    /// "text", "number", "secret" or "yes".
    pub r#type: String,
    pub default: String,
    pub help: String,
}

/// What an extension says about itself, in its extension.json.
#[shape]
pub struct ExtensionAbout {
    pub id: String,
    pub name: String,
    pub version: String,
    pub description: String,
    pub author: String,
    pub home: String,
    /// What it asks for: the same permissions that people have.
    pub wants: KeyLimits,
    /// The servers that it speaks with.
    pub hosts: Vec<String>,
    /// What makes it start: what happens on air, or "button".
    pub when: Vec<String>,
    /// It also starts every so many minutes. 0: it does not.
    pub minutes: i64,
    pub settings: Vec<ExtensionField>,
}

/// A small program that somebody else wrote.
#[record("extensions")]
pub struct Extension {
    pub id: i64,
    /// The name that it gives itself, which does not change from one version to the next.
    pub slug: String,
    #[col(json)]
    pub about: ExtensionAbout,
    /// What it may do. Never more than what the person who installed it may.
    #[col(json)]
    pub granted: KeyLimits,
    #[col(json)]
    pub hosts: Vec<String>,
    pub user_id: i64,
    /// Where it works. Empty: on every station.
    #[col(json)]
    pub stations: Vec<i64>,
    pub is_enabled: bool,
    /// A JSON with what was written in its settings.
    #[serde(skip)]
    #[col(secret)]
    pub settings: String,
    pub created_at: Time,
    pub last_run: Option<Time>,
    pub last_error: String,
}

/// The program of an extension.
#[record("extension_programs")]
pub struct ExtensionProgram {
    pub id: i64,
    pub code: Vec<u8>,
}

/// What an extension asked to remember about a station.
#[record("extension_notes")]
pub struct ExtensionNote {
    pub id: i64,
    pub extension_id: i64,
    pub station_id: i64,
    pub notes: String,
}
