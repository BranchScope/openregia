use super::*;

/// A person who holds the remote control on Telegram.
#[record("telegram_chats")]
pub struct TelegramChat {
    pub id: i64,
    #[serde(skip)]
    pub chat_id: i64,
    #[serde(skip)]
    pub user_id: i64,
    /// The one chosen in the chat.
    pub station_id: i64,
    pub name: String,
    #[serde(skip)]
    pub locale: String,
    pub alerts: bool,
    /// The message with the menu, which follows what is on air.
    #[serde(skip)]
    pub menu: i64,
    /// When they last touched it.
    #[serde(skip)]
    pub menu_at: i64,
    pub created_at: Time,
}

/// What the station uses to join the calls of Telegram (a bot and an account) or Discord (a bot).
#[record("bot_accounts")]
pub struct BotAccount {
    pub id: i64,
    pub station_id: i64,
    /// telegram, discord
    pub kind: String,
    #[col(secret)]
    pub token: String,
    pub api_id: i64,
    #[col(secret)]
    pub api_hash: String,
    /// The signed-in Telegram account.
    #[serde(skip)]
    #[col(secret)]
    pub session: String,
    pub is_enabled: bool,
    /// Whoever runs a group or a server can bring the station there, without asking first.
    pub open: bool,
    #[col(none)]
    pub signed_in: bool,
    #[col(none)]
    pub state: Option<BotState>,
}

/// A call where the station plays: the voice chat of a Telegram group, a voice channel on Discord.
#[record("bot_calls")]
pub struct BotCall {
    pub id: i64,
    pub station_id: i64,
    pub account_id: i64,
    pub place: String,
    pub title: String,
    pub video: bool,
    pub quality: String,
    /// Of the video, as in `LiveVideo`.
    pub frames: String,
    /// Percent.
    pub volume: i64,
    pub is_enabled: bool,
    /// From there, with a command: it waits for a yes.
    pub asked: bool,
    /// off, connecting, on_air, error
    #[col(none)]
    pub status: String,
    #[col(none)]
    pub error: String,
    #[col(none)]
    pub since: Option<Time>,
    #[col(none)]
    pub viewers: Option<i64>,
}

/// What the program of the bots says about an account.
#[shape]
pub struct BotState {
    /// connecting, waiting, ready, error
    pub status: String,
    pub error: String,
    /// Of the bot.
    pub name: String,
    /// Of the Telegram account.
    pub user: String,
    /// phone, code, password: the next step to sign in
    pub need: String,
    pub invite: String,
    pub places: Vec<BotPlace>,
}

#[shape]
pub struct BotPlace {
    pub id: String,
    pub title: String,
    /// group, channel, voice, stage
    pub kind: String,
}
