//! The rundown of a show, and the prompter that follows it on a phone.

use crate::crud::{Resource, register};
use crate::events::{Hello, tell};
use crate::{Answer, Ctx, Fault, Table, bad, missing};
use data::{Rundown, Show, Time};
use radio::token;
use serde::Deserialize;

pub fn routes(r: &mut Table) {
    register::<Rundown>(r);
    const ONE: &str = "/api/stations/{station}/rundowns/{id}";
    r.on("POST", &format!("{ONE}/go"), "station:studio", "move_to_an_item_of_the_rundown", |c| async move {
        let m = c.own::<Rundown>().await?;
        go(c, m).await
    });
    r.on("POST", &format!("{ONE}/key"), "station:studio", "change_the_link_of_the_prompter", |c| async move {
        let mut m = c.own::<Rundown>().await?;
        m.key = token(18);
        c.app.db.update(&mut m, &["key"]).await?;
        c.json(&m)
    });
    const PUBLIC: &str = "/api/public/{station}/prompter/{key}";
    r.on("GET", PUBLIC, "public", "the_rundown_for_the_prompter", |c| async move { c.json(&prompted(&c).await?) });
    r.on("GET", &format!("{PUBLIC}/events"), "public", "the_rundown_as_it_moves_on", |c| async move {
        let m = prompted(&c).await?;
        let mut hello = Hello::default();
        hello.say("rundown", &m);
        #[derive(Deserialize)]
        struct Which {
            id: i64,
        }
        let mine = move |n: &radio::News| n.kind == "rundown" && serde_json::from_slice::<Which>(&n.data).is_ok_and(|x| x.id == m.id);
        tell(&c, c.st.id, mine, hello)
    });
    r.on("POST", &format!("{PUBLIC}/go"), "public", "move_on_from_the_prompter", |c| async move {
        let m = prompted(&c).await?;
        go(c, m).await
    });
}

async fn prompted(c: &Ctx) -> Result<Rundown, Fault> {
    let key = c.piece("key");
    if key.len() < 16 {
        return Err(missing());
    }
    c.app.db.one("WHERE station_id = $1 AND key = $2", &[&c.st.id, &key]).await?.ok_or_else(missing)
}

async fn go(c: Ctx, mut m: Rundown) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        /// Missing: the show is over.
        index: Option<i64>,
    }
    c.app.move_rundown(&mut m, c.json_in::<In>().await?.index).await?;
    c.json(&m)
}

const KINDS: [&str; 5] = ["talk", "track", "guest", "jingle", "break"];

impl Resource for Rundown {
    const PATH: &'static str = "rundowns";
    const PERM: &'static str = "studio";
    const CLASS: &'static str = "rundown";

    fn name(&self) -> String {
        self.name.clone()
    }

    async fn defaults(_: &Ctx, m: &mut Self) -> Result<(), Fault> {
        m.created_at = Time::now();
        Ok(())
    }

    async fn check(c: &Ctx, old: Option<&Self>, m: &mut Self) -> Result<(), Fault> {
        m.name = m.name.trim().into();
        if m.name.is_empty() || m.name.chars().count() > 120 {
            return Err(bad("give_the_rundown_a_name"));
        }
        if m.items.len() > 200 {
            return Err(bad("too_many_items"));
        }
        if let Some(s) = m.show_id
            && c.app.db.count::<Show>("WHERE station_id = $1 AND id = $2", &[&c.st.id, &s]).await? == 0
        {
            m.show_id = None;
        }
        for x in &mut m.items {
            (x.title, x.seconds) = (x.title.trim().into(), x.seconds.clamp(0, 6 * 3600));
            if !KINDS.contains(&&*x.kind) {
                x.kind = "talk".into();
            }
            if x.title.chars().count() > 200 || x.text.chars().count() > 20_000 {
                return Err(bad("the_text_is_too_long"));
            }
        }
        match old {
            None => (m.key, m.started_at, m.index, m.since) = (token(18), None, 0, None),
            // Where the show is does not change by writing.
            Some(o) => {
                (m.key, m.started_at, m.since, m.created_at) = (o.key.clone(), o.started_at, o.since, o.created_at);
                m.index = o.index.min(m.items.len() as i64 - 1).max(0);
            }
        }
        m.updated_at = Time::now();
        Ok(())
    }

    async fn after(c: &Ctx, _: Option<&Self>, m: Option<&Self>) {
        if let Some(m) = m {
            c.app.bus.tell(m.station_id, "rundown", m, false);
        }
    }
}
