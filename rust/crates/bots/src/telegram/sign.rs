//! Signing in with an account, one step at a time: the phone number, then the code, then the password if it has one.

use super::{Line, Telegram, signed_out, wrong_app};
use crate::account::{Desk, Problem, Settings, Step, problem};
use base64::Engine;
use base64::prelude::BASE64_URL_SAFE_NO_PAD;
use grammers_client::client::PasswordToken;
use grammers_client::session::types::{PeerAuth, PeerId, PeerInfo};
use grammers_client::session::{Session, SessionData};
use grammers_client::tl::{enums, functions, types};
use grammers_client::{InvocationError, SignInError};
use std::sync::Arc;
use std::time::Duration;
use tokio::time::timeout;

/// A sign-in halfway.
#[derive(Default)]
pub struct Sign {
    line: Option<Line>,
    phone: String,
    hash: String,
    password: Option<PasswordToken>,
}

/// What is still needed, and what went wrong.
struct Stop(&'static str, Problem);

/// Reads what an account signed in with. It is written as the program of 1.x does: an account goes on working in both.
pub fn read(s: &str, mut with: SessionData) -> Option<SessionData> {
    let b = BASE64_URL_SAFE_NO_PAD.decode(s.trim_end_matches('=')).ok().filter(|b| b.len() == 271)?;
    with.home_dc = b[0].into();
    with.dc_options.get_mut(&with.home_dc)?.auth_key = Some(b[6..262].try_into().ok()?);
    let id = i64::from_be_bytes(b[262..270].try_into().ok()?);
    with.peer_infos.insert(PeerId::self_user(), PeerInfo::User { id, auth: Some(PeerAuth::default()), bot: Some(b[270] != 0), is_self: Some(true) });
    Some(with)
}

pub fn write(line: &Line, api_id: i32, id: i64) -> Option<String> {
    let home = line.memory.home_dc_id().ok()?;
    let key = line.memory.dc_option(home).ok()??.auth_key?;
    let b = [&[home as u8][..], &api_id.to_be_bytes(), &[0], &key, &id.to_be_bytes(), &[0]].concat();
    Some(BASE64_URL_SAFE_NO_PAD.encode(b))
}

fn explain(e: InvocationError) -> Stop {
    let knows = |l: &[&str]| l.iter().any(|n| e.is(n));
    match e {
        _ if wrong_app(&e) => Stop("phone", problem("the_api_id_or_hash_is_wrong")),
        _ if knows(&["PHONE_NUMBER_*"]) => Stop("phone", problem("telegram_does_not_know_this_number")),
        _ if knows(&["PHONE_CODE_EXPIRED"]) => Stop("phone", problem("the_code_has_expired")),
        _ if knows(&["PHONE_CODE_*"]) => Stop("code", problem("the_code_is_wrong")),
        _ if knows(&["PASSWORD_HASH_INVALID"]) => Stop("password", problem("the_password_is_wrong")),
        InvocationError::Rpc(ref r) if r.is("FLOOD_WAIT") || r.is("PHONE_PASSWORD_FLOOD") => {
            Stop("phone", Problem { id: "too_many_attempts_try_later", detail: r.value.map(|v| v.to_string()).unwrap_or_default() })
        }
        e => Stop("phone", e.into()),
    }
}

impl Telegram {
    pub(super) async fn sign_in(&self, d: &Desk, step: &Step) {
        let s = d.settings();
        let mut l = self.sign.lock().await;
        let end = match timeout(Duration::from_secs(60), self.one_step(&mut l, &s, step)).await {
            Ok(e) => e,
            Err(_) => Err(Stop("phone", "no answer".into())),
        };
        let mut state = d.state();
        state.login_seq = step.seq;
        match end {
            Ok((need, session)) => {
                (state.need, state.login_error) = (need, "");
                state.detail.clear();
                if !session.is_empty() {
                    state.session = session;
                }
            }
            Err(Stop(need, e)) => (state.need, state.login_error, state.detail) = (need, e.id, e.detail),
        }
    }

    /// Takes a step, and says what is needed next, or what to sign in with from now on.
    async fn one_step(&self, l: &mut Sign, s: &Settings, step: &Step) -> Result<(&'static str, String), Stop> {
        if !step.phone.is_empty() {
            l.line.take().iter().for_each(Line::close);
            let line = Line::open(s.api_id, Arc::new(self.blank().into())).0;
            *l = Sign { line: Some(line.clone()), phone: step.phone.clone(), ..Default::default() };
            l.hash = send_code(&line, s, &step.phone).await.map_err(explain)?;
            return Ok(("code", String::new()));
        }
        let Some(line) = l.line.clone() else { return Ok(("phone", String::new())) };
        let id = if !step.code.is_empty() {
            let ask =
                functions::auth::SignIn { phone_number: l.phone.clone(), phone_code_hash: l.hash.clone(), phone_code: Some(step.code.clone()), email_verification: None };
            match line.it.invoke(&ask).await {
                Ok(enums::auth::Authorization::Authorization(a)) => a.user.id(),
                Ok(enums::auth::Authorization::SignUpRequired(_)) => return Err(Stop("phone", problem("telegram_does_not_know_this_number"))),
                Err(e) if e.is("SESSION_PASSWORD_NEEDED") => {
                    l.password = Some(self.password(&line).await.map_err(explain)?);
                    return Ok(("password", String::new()));
                }
                Err(e) => return Err(explain(e)),
            }
        } else if !step.password.is_empty() {
            let how = match l.password.take() {
                Some(p) => p,
                None => self.password(&line).await.map_err(explain)?,
            };
            match line.it.check_password(how, &step.password).await {
                Ok(u) => u.id().bare_id_unchecked(),
                Err(SignInError::InvalidPassword(_)) => return Err(Stop("password", problem("the_password_is_wrong"))),
                Err(SignInError::Other(e)) if !signed_out(&e) => return Err(explain(e)),
                Err(e) => return Err(Stop("phone", e.into())),
            }
        } else {
            return Ok(("phone", String::new()));
        };
        let session = write(&line, s.api_id, id).ok_or_else(|| Stop("phone", "the key is not there".into()))?;
        line.close();
        *l = Sign::default();
        Ok(("", session))
    }

    /// How to prove that one knows the password. It works once.
    async fn password(&self, line: &Line) -> Result<PasswordToken, InvocationError> {
        let enums::account::Password::Password(p) = line.it.invoke(&functions::account::GetPassword {}).await?;
        Ok(PasswordToken::new(p))
    }
}

/// Asks for the code. An account lives in one of the places of Telegram: when it is another one, it says which.
async fn send_code(line: &Line, s: &Settings, phone: &str) -> Result<String, InvocationError> {
    let settings = types::CodeSettings {
        allow_flashcall: false,
        current_number: false,
        allow_app_hash: false,
        allow_missed_call: false,
        allow_firebase: false,
        unknown_number: false,
        logout_tokens: None,
        token: None,
        app_sandbox: None,
    };
    let ask = functions::auth::SendCode { phone_number: phone.into(), api_id: s.api_id, api_hash: s.api_hash.clone(), settings: settings.into() };
    let sent = match line.it.invoke(&ask).await {
        Err(InvocationError::Rpc(e)) if e.code == 303 && e.value.is_some() => {
            let lost = |_| InvocationError::Dropped("the address of Telegram is lost");
            let old = line.memory.home_dc_id().map_err(lost)?;
            line.handle.disconnect_from_dc(old);
            line.memory.set_home_dc_id(e.value.unwrap_or_default() as i32).await.map_err(lost)?;
            line.it.invoke(&ask).await?
        }
        r => r?,
    };
    match sent {
        enums::auth::SentCode::Code(c) => Ok(c.phone_code_hash),
        _ => Err(InvocationError::Dropped("Telegram does not send the code")),
    }
}
