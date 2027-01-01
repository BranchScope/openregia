//! Optional part of OpenRegia: it plays the stations in the calls of Telegram and Discord, and reads the announcements aloud.

pub mod account;
pub mod api;
pub mod count;
pub mod discord;
pub mod ear;
#[cfg(test)]
mod fake;
pub mod natural;
pub mod onnx;
pub mod piper;
pub mod shape;
pub mod speech;
pub mod telegram;
pub mod text;

/// Who knows how to make the calls of this kind of account.
pub fn service(kind: &str) -> Option<std::sync::Arc<dyn account::Service>> {
    match kind {
        "discord" => Some(std::sync::Arc::new(discord::Shared(std::sync::Arc::default()))),
        "telegram" => Some(std::sync::Arc::new(telegram::Shared::default())),
        _ => {
            tracing::warn!("no calls of this kind: {kind}");
            None
        }
    }
}
