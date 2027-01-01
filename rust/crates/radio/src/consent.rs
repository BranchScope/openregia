//! The guests of a live show say what may be done with the recording, before they come in. What they answered is written down with the text
//! they read, and nobody here can turn a no into a yes: only the guest, by answering again.

use crate::{App, Noted, Result, hash_token, refuse, token};
use base::{Time, i18n};
use data::{Consent, GuestConsent, Station};
use serde::{Deserialize, Serialize};
use std::collections::{BTreeMap, HashMap};

/// The questions there can be, with the text of each one.
const USES: [(&str, &str); 3] = [("replay", "use_replay"), ("podcast", "use_podcast"), ("clips", "use_clips")];

pub fn uses() -> Vec<String> {
    USES.iter().map(|u| u.0.into()).collect()
}

/// What a guest reads.
#[derive(Clone, Debug, Default, Serialize)]
pub struct Terms {
    pub lang: String,
    pub text: String,
    pub live: String,
    pub uses: Vec<Use>,
    /// The mark of all this: an answer is good only for the text it was given to.
    pub read: String,
}

#[derive(Clone, Debug, Default, Serialize)]
pub struct Use {
    pub id: String,
    pub text: String,
}

/// The text of who did not write their own.
pub fn usual_terms(lang: &str, station: &str) -> String {
    i18n::t(lang, "guest_terms", &[("station", station.into())])
}

/// What the guests are asked, in their language. What the station wrote only in other languages stays there, except for English: it is better
/// to understand the usual text than not to understand the right one.
pub fn terms(st: &Station, lang: &str) -> Terms {
    let own = |l: &str| st.consent.texts.get(l).map(|s| s.replace("{station}", &st.name).trim().to_string()).filter(|s| !s.is_empty());
    let asked = USES.iter().filter(|u| st.consent.uses.iter().any(|x| x == u.0));
    let mut t = Terms {
        lang: lang.into(),
        text: own(lang).or_else(|| own("en")).unwrap_or_else(|| usual_terms(lang, &st.name)),
        live: i18n::t(lang, "use_live", &[]),
        uses: asked.map(|(id, text)| Use { id: (*id).into(), text: i18n::t(lang, text, &[]) }).collect(),
        read: String::new(),
    };
    t.read = hash_token(&format!("{lang}\n{}", t.whole()))[..24].into();
    t
}

/// What a guest sends.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct GuestAnswer {
    pub lang: String,
    pub read: String,
    pub answers: HashMap<String, bool>,
    /// That of an earlier answer, if their browser has one.
    pub code: String,
}

impl Terms {
    /// The text that is kept next to the answer.
    pub fn whole(&self) -> String {
        let all: String = self.uses.iter().map(|u| format!("\n• {}", u.text)).collect();
        format!("{}\n\n• {}{all}", self.text, self.live)
    }

    /// The questions and the yeses of an answer. Every question needs one.
    fn agreed(&self, said: &HashMap<String, bool>) -> Result<(Vec<String>, Vec<String>)> {
        let (mut asked, mut yes) = (vec![], vec![]);
        for u in &self.uses {
            let Some(v) = said.get(&u.id) else { refuse!("answer_every_question") };
            asked.push(u.id.clone());
            yes.extend(v.then(|| u.id.clone()));
        }
        Ok((asked, yes))
    }
}

/// What matters of an answer, next to a recording.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
pub struct Said {
    pub id: i64,
    pub name: String,
    /// What they do not want, or not any more.
    pub no: Vec<String>,
    /// Nobody has written an answer.
    pub waiting: bool,
}

pub fn said_by(g: &GuestConsent) -> Said {
    let waiting = g.answered_at.is_none();
    let no = |u: &&String| !waiting && (g.withdrawn.contains_key(*u) || !g.agreed.contains(u));
    Said { id: g.id, name: g.name.clone(), no: g.asked.iter().filter(no).cloned().collect(), waiting }
}

/// Writes in an answer what somebody said by voice, to the questions there are now.
pub fn said_aloud(st: &Station, g: &mut GuestConsent, lang: &str, said: &HashMap<String, bool>) -> Result<()> {
    if g.answered_at.is_some() {
        refuse!("they_have_already_answered");
    }
    let t = terms(st, lang);
    (g.asked, g.agreed) = t.agreed(said)?;
    (g.answered_at, g.lang, g.text) = (Some(Time::now()), lang.into(), t.whole());
    Ok(())
}

/// What a guest answered on their page, now written down.
pub struct Agreed {
    pub said: Said,
    /// What opens their own page.
    pub code: String,
    /// It was not there before.
    pub fresh: bool,
}

impl App {
    /// Writes down what a guest answered on their page. The same answer given again is not written twice.
    pub async fn agree(&self, st: &Station, name: &str, a: Option<&GuestAnswer>) -> Result<Agreed> {
        let Some(a) = a else { refuse!("first_read_and_answer") };
        let lang = i18n::matching(&a.lang).unwrap_or_default();
        let t = terms(st, &lang);
        if lang.is_empty() || a.read != t.read {
            refuse!("the_text_has_changed_read_it_again");
        }
        let (asked, agreed) = t.agreed(&a.answers)?;
        let text = t.whole();
        if let Ok(g) = self.consent_by_code(st.id, &a.code).await
            && (&*g.name, &g.text, &g.lang, &g.agreed) == (name, &text, &lang, &agreed)
            && g.withdrawn.is_empty()
        {
            return Ok(Agreed { said: said_by(&g), code: a.code.clone(), fresh: false });
        }
        let (now, code) = (Time::now(), token(18));
        let mut g = GuestConsent {
            station_id: st.id,
            created_at: now,
            answered_at: Some(now),
            name: name.into(),
            way: "page".into(),
            lang,
            text,
            asked,
            agreed,
            code: hash_token(&code),
            ..Default::default()
        };
        self.db.insert(&mut g).await?;
        Ok(Agreed { said: said_by(&g), code, fresh: true })
    }

    /// The answer of who has the code.
    pub async fn consent_by_code(&self, station: i64, code: &str) -> Result<GuestConsent> {
        if !code.is_empty()
            && let Some(g) = self.db.one("WHERE station_id = $1 AND code = $2", &[&station, &hash_token(code)]).await?
        {
            return Ok(g);
        }
        refuse!("this_page_is_no_longer_valid")
    }

    /// Writes down somebody who is in the show and has not answered yet: who calls on the phone has no page to read.
    pub async fn unasked(&self, st: &Station, name: &str) -> Result<Said> {
        let mut g =
            GuestConsent { station_id: st.id, created_at: Time::now(), name: name.into(), way: "phone".into(), asked: st.consent.uses.clone(), ..Default::default() };
        self.db.insert(&mut g).await?;
        Ok(said_by(&g))
    }

    /// Takes back a yes, or all of them. What they had answered stays written.
    pub async fn withdraw(&self, g: &mut GuestConsent, r#use: &str) -> Result<Vec<String>> {
        let gone: Vec<String> = g.agreed.iter().filter(|u| !g.withdrawn.contains_key(*u) && (r#use.is_empty() || *u == r#use)).cloned().collect();
        if gone.is_empty() {
            refuse!("there_is_nothing_to_withdraw");
        }
        g.withdrawn.extend(gone.iter().map(|u| (u.clone(), Time::now())));
        self.db.update(g, &["withdrawn"]).await?;
        Ok(gone)
    }

    /// Adds a live show to those of some guests.
    pub async fn was_there(&self, guests: &[i64], session: i64) {
        let sql = "UPDATE guest_consents SET sessions = coalesce(nullif(sessions, 'null'), '[]') || to_jsonb($1::bigint)
            WHERE id = ANY($2) AND NOT coalesce(nullif(sessions, 'null'), '[]') @> to_jsonb($1::bigint)";
        self.db.run(sql, &[&session, &guests]).await.noted("the guests of a show");
    }

    /// The guests of some live shows.
    pub async fn guests_in(&self, station: i64, sessions: &[i64]) -> Result<BTreeMap<i64, Vec<Said>>> {
        let mut out: BTreeMap<i64, Vec<Said>> = BTreeMap::new();
        let sql = "WHERE station_id = $1 AND EXISTS (SELECT 1 FROM jsonb_array_elements(sessions) x WHERE x::bigint = ANY($2)) ORDER BY id";
        for g in self.db.all::<GuestConsent>(sql, &[&station, &sessions]).await? {
            for id in g.sessions.iter().filter(|id| sessions.contains(id)) {
                out.entry(*id).or_default().push(said_by(&g));
            }
        }
        Ok(out)
    }

    /// How many guests of a live show do not want one of the uses of its recording, or have not been asked.
    pub(crate) async fn against(&self, station: i64, session: i64, r#use: &str) -> Result<usize> {
        if self.engine(station).st().consent.since.is_none() {
            return Ok(0);
        }
        let all = self.guests_in(station, &[session]).await?.remove(&session).unwrap_or_default();
        Ok(all.iter().filter(|s| s.waiting || s.no.iter().any(|u| u == r#use)).count())
    }

    /// Changes what the guests are asked. Those who are already in stay, with what they answered.
    pub async fn save_consent(&self, st: &Station, c: Consent) -> Result<()> {
        let mut new = Consent { on: c.on, since: st.consent.since, ..Default::default() };
        new.uses = uses().into_iter().filter(|u| c.uses.contains(u)).collect();
        let known = i18n::codes();
        for (lang, s) in c.texts {
            let s = s.trim();
            if s.is_empty() || !known.contains(&lang) {
                continue;
            }
            if s.chars().count() > 5000 {
                refuse!("the_text_is_too_long");
            }
            new.texts.insert(lang, s.into());
        }
        if new.on && new.since.is_none() {
            new.since = Some(Time::now());
        }
        self.db.run("UPDATE stations SET consent = $2 WHERE id = $1", &[&st.id, &serde_json::to_value(new)?]).await?;
        self.engine(st.id).reload().await
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn what_the_guests_read() {
        i18n::load(std::path::Path::new("../../../locales"));
        let texts = |l: &[(&str, &str)]| l.iter().map(|(a, b)| (a.to_string(), b.to_string())).collect::<BTreeMap<_, _>>();
        let mut st = Station { name: "Radio Lina".into(), ..Default::default() };
        st.consent = Consent { on: true, uses: vec!["clips".into(), "podcast".into()], texts: texts(&[("it", "Ciao da {station}.")]), since: None };
        let (it, de) = (terms(&st, "it"), terms(&st, "de"));
        assert!(it.text == "Ciao da Radio Lina." && de.text != it.text, "{it:?} {de:?}");
        assert_eq!(it.uses.iter().map(|u| &*u.id).collect::<Vec<_>>(), ["podcast", "clips"]);
        assert!(it.whole().contains(&it.uses[1].text) && it.whole().contains(&it.live)); // what is kept is all that was read
        let mut marks = vec![it.read, de.read];
        st.consent.uses.pop(); // one question less is another text
        marks.push(terms(&st, "it").read);
        st.name = "Radio Nora".into();
        marks.push(terms(&st, "it").read);
        marks.sort();
        marks.dedup();
        assert_eq!(marks.len(), 4);
        st.consent.texts.insert("en".into(), "Hello.".into());
        assert_eq!(terms(&st, "de").text, "Hello.");
    }

    #[test]
    fn what_they_said() {
        let t = Terms { uses: uses().into_iter().map(|id| Use { id, ..Default::default() }).collect(), ..Default::default() };
        let said = |l: &[(&str, bool)]| l.iter().map(|(u, v)| (u.to_string(), *v)).collect::<HashMap<_, _>>();
        assert!(t.agreed(&said(&[("replay", true), ("podcast", false)])).is_err()); // a question without an answer
        let (asked, agreed) = t.agreed(&said(&[("replay", true), ("podcast", true), ("clips", false), ("other", true)])).unwrap();
        assert!(asked.len() == 3 && agreed == ["replay", "podcast"]);
        let mut g = GuestConsent { asked, agreed, ..Default::default() };
        assert!(said_by(&g).waiting && said_by(&g).no.is_empty());
        g.answered_at = Some(Time::now());
        assert!(!said_by(&g).waiting && said_by(&g).no == ["clips"]);
        g.withdrawn.insert("replay".into(), Time::now());
        assert_eq!(said_by(&g).no, ["replay", "clips"]);
        assert!(said_aloud(&Station::default(), &mut g, "en", &HashMap::new()).is_err()); // over another answer
    }
}
