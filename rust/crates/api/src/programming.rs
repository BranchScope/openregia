//! How the AutoDJ chooses: the rotation of a big station, the energy of the day, and the way a track goes into the next one.

use crate::{Answer, Ctx, Table, bad, denied, send};
use base::Time;
use data::{EnergyCurve, Passage, Rotation};
use http::header::CACHE_CONTROL;
use radio::airplay::{RotationReport, STYLES, check_rotation};
use radio::energy::{EnergySample, Listened, check_energy, flat_days};
use radio::passages::Ask;
use serde::{Deserialize, Serialize};
use serde_json::{Map, Value};

fn on(is: bool) -> Map<String, Value> {
    Map::from_iter([("enabled".to_string(), is.into())])
}

pub fn routes(r: &mut Table) {
    let at = |s: &str| format!("/api/stations/{{station}}/{s}");
    r.on("GET", &at("rotation"), "station:view", "how_often_the_new_music_plays", rotation);
    r.on("PUT", &at("rotation"), "station:playlists", "change_how_often_the_new_music_plays", |c| async move {
        let r: Rotation = c.json_in().await?;
        let what = on(r.enabled);
        c.engine().save_rotation(r).await?;
        c.audit("update", "rotation", "", &c.st.name, what).await;
        rotation(c).await
    });
    // Where the tracks would be, before anybody turns anything on.
    r.on("POST", &at("rotation/try"), "station:view", "what_a_rotation_would_do", |c| async move {
        let mut r: Rotation = c.json_in().await?;
        check_rotation(&mut r)?;
        c.json(&c.engine().rotating(&r).await?)
    });
    r.on("POST", &at("rotation/move"), "station:playlists", "put_tracks_in_a_group_of_the_rotation", |c| async move {
        #[derive(Default, Deserialize)]
        #[serde(default)]
        struct In {
            media_ids: Vec<i64>,
            group: i64,
        }
        let i: In = c.json_in().await?;
        if i.media_ids.is_empty() || i.media_ids.len() > 1000 {
            return Err(bad("invalid_data"));
        }
        c.engine().move_to_group(&i.media_ids, i.group).await?;
        rotation(c).await
    });
    r.on("GET", &at("energy"), "station:view", "the_energy_of_the_day", energy);
    r.on("PUT", &at("energy"), "station:playlists", "change_the_energy_of_the_day", |c| async move {
        let x: EnergyCurve = c.json_in().await?;
        let what = on(x.enabled);
        c.engine().save_energy(x).await?;
        c.audit("update", "energy_of_the_day", "", &c.st.name, what).await;
        energy(c).await
    });
    r.on("GET", &at("energy/played"), "station:view", "the_energy_of_what_went_on_air", |c| async move {
        let day = c.q("day").parse().map_err(|_| bad("invalid_data"))?;
        c.json(&c.engine().energy_of(day).await?)
    });
    r.on("GET", &at("joints"), "station:view", "the_joints_between_the_tracks_to_come", |c| async move {
        let from = Time::parse(&c.q("from")).ok_or_else(|| bad("invalid_data"))?;
        let to = from.plus(60.0 * c.q_int("minutes", 120, 720).max(10) as f64);
        c.json(&c.engine().meetings(from, to, !c.q("jingles").is_empty()).await?)
    });
    r.on("GET", &at("joints/sound"), "station:playlists", "hear_a_joint", sound);
    r.on("GET", &at("joints/fixed"), "station:view", "the_joints_that_were_fixed", fixed);
    r.on("POST", &at("joints/fixed"), "station:playlists", "fix_a_joint", fix);
    r.on("DELETE", &at("joints/fixed/{id}"), "station:playlists", "give_a_joint_back_to_the_automatic_choice", |c| async move {
        c.engine().free_passage(c.id("id")).await?;
        fixed(c).await
    });
}

async fn rotation(c: Ctx) -> Answer {
    #[derive(Serialize)]
    struct Out {
        #[serde(flatten)]
        rotation: Rotation,
        styles: Vec<Rotation>,
        report: RotationReport,
    }
    let e = c.engine();
    let rotation = e.st().rotation.clone();
    c.json(&Out { report: e.rotating(&rotation).await?, rotation, styles: STYLES.clone() })
}

async fn energy(c: Ctx) -> Answer {
    #[derive(Serialize)]
    struct Out {
        #[serde(flatten)]
        curve: EnergyCurve,
        /// Somebody has drawn it.
        saved: bool,
        measured: Listened,
        /// The calmest tracks, those in the middle, the most charged.
        samples: Vec<Vec<EnergySample>>,
    }
    let e = c.engine();
    let mut curve = e.st().energy.clone();
    let saved = !curve.days.is_empty();
    if check_energy(&curve).is_err() {
        curve.days = flat_days(50);
    }
    c.json(&Out { curve, saved, measured: e.listened().await?, samples: e.energy_samples(&[5, 50, 95]).await? })
}

/// Plays two tracks where they meet: as they will, or as somebody would like them to, when the three numbers are there.
async fn sound(c: Ctx) -> Answer {
    let on = |k: &str| !c.q(k).is_empty();
    let mut h = Ask {
        from: c.q_int("from", 0, 1 << 31),
        to: c.q_int("to", 0, 1 << 31),
        jingles: [on("from_jingle"), on("to_jingle")],
        mix: on("mix"),
        always: on("always"),
        r#try: None,
    };
    if on("out") {
        let n = |k: &str| c.q(k).parse::<f64>().map_err(|_| bad("invalid_data"));
        h.r#try = Some([n("out")?, n("in")?, n("long")?]);
    }
    let file = c.engine().hear_joint(h).await?;
    c.set(CACHE_CONTROL, "private, no-cache");
    send::file(&c.head.headers, &file, "audio/mpeg").await
}

async fn fixed(c: Ctx) -> Answer {
    c.json(&c.engine().fixed_joints().await?)
}

/// Keeps how two tracks go together. To hold whatever they meet it changes the tracks themselves, and that is for whoever takes care of the
/// music.
async fn fix(c: Ctx) -> Answer {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct In {
        #[serde(flatten)]
        passage: Passage,
        always: bool,
    }
    let i: In = c.json_in().await?;
    if i.always && !radio::can_station(c.me(), c.st.id, "media") {
        return Err(denied());
    }
    c.engine().fix_passage(i.passage, i.always).await?;
    if i.always {
        c.app.bus.tell(c.st.id, "media", &(), false);
    }
    fixed(c).await
}
