//! The phone app of a station: what goes in it, and its key.

use crate::{App, Error, Result, clip, said};
use app::{Icons, Key, Look};
use data::{Station, StationApp, Time};
use serde_json::{Map, json};
use sha2::{Digest, Sha256};
use std::sync::Arc;

/// Said by the app itself, without the page.
const TEXTS: [&str; 8] = [
    "the_app_uses_the_microphone_for_voice_messages",
    "the_station_does_not_answer_check_the_connection",
    "try_again",
    "listen",
    "stop",
    "pause",
    "on_air_now",
    "podcasts",
];

fn wrong(e: String) -> Error {
    Error::Other(format!("app: {e}"))
}

/// Pictures and keys take a while: not where the others wait.
async fn away<T: Send + 'static>(f: impl FnOnce() -> app::Result<T> + Send + 'static) -> Result<T> {
    tokio::task::spawn_blocking(f).await.map_err(|e| wrong(e.to_string()))?.map_err(wrong)
}

impl App {
    /// The address the app of a station opens.
    pub fn app_address(&self, st: &Station) -> String {
        if st.domain.is_empty() { self.url("") } else { format!("https://{}", st.domain) }
    }

    /// What the app would be like, when there is none yet.
    pub fn usual_app(&self, st: &Station) -> StationApp {
        let address = self.app_address(st);
        let host = url::Url::parse(&address).ok().and_then(|u| u.host_str().map(str::to_string)).unwrap_or_default();
        StationApp { station_id: st.id, is_enabled: true, name: clip(&st.name, 30).into(), package: app::usual_id(&host, &st.short_name), ..Default::default() }
    }

    /// The app of a station, if it has one. When something it is made of has changed, it is a new version.
    pub async fn station_app(&self, st: &Station) -> Result<Option<StationApp>> {
        let Some(mut a) = self.db.one::<StationApp>("WHERE station_id = $1", &[&st.id]).await? else { return Ok(None) };
        let mut h = Sha256::new();
        let picture = self.app_picture(st).await;
        for b in
            app::template().into_iter().chain([&*picture, a.name.as_bytes(), a.package.as_bytes(), self.app_color(st, &a).as_bytes(), self.app_address(st).as_bytes()])
        {
            h.update((b.len() as u64).to_le_bytes());
            h.update(b);
        }
        let made: String = h.finalize().iter().map(|b| format!("{b:02x}")).collect();
        if a.made != made {
            let now = (Time::now().unix() - 1_767_225_600) / 60;
            (a.version, a.code, a.made) = (a.version + 1, now.max(a.code + 1), made);
            self.db.update(&mut a, &["version", "code", "made"]).await?;
        }
        Ok(Some(a))
    }

    async fn app_picture(&self, st: &Station) -> Vec<u8> {
        let b = &st.branding;
        let kind = if b.app_icon.is_empty() { "logo" } else { "app_icon" };
        if b.app_icon.is_empty() && b.logo.is_empty() { vec![] } else { tokio::fs::read(self.brand_path(st, kind)).await.unwrap_or_default() }
    }

    fn app_color(&self, st: &Station, a: &StationApp) -> String {
        [&a.color, &st.branding.accent].into_iter().find(|c| !c.is_empty()).cloned().unwrap_or_else(|| "#e4572e".into())
    }

    pub async fn app_icons(&self, st: &Station, a: &StationApp) -> Result<Icons> {
        let (picture, color) = (self.app_picture(st).await, self.app_color(st, a));
        // A picture that cannot be read is no reason to have no app.
        let made = move || app::icons(&picture, &color).or_else(|_| app::icons(&[], &color));
        away(made).await
    }

    /// Makes a file of the app: for the phones, for Google Play or for the iPhone.
    pub async fn make_app(&self, st: &Station, a: &StationApp, kind: &'static str) -> Result<Vec<u8>> {
        let mut texts = Map::new();
        for lang in base::i18n::codes() {
            let l: Map<_, _> = TEXTS.iter().map(|id| (id.to_string(), base::i18n::t(&lang, id, &[]).into())).collect();
            texts.insert(lang, l.into());
        }
        let about = json!({"address": self.app_address(st), "station": st.short_name, "name": a.name, "color": self.app_color(st, a), "texts": texts});
        let look = Look { id: a.package.clone(), name: a.name.clone(), version: a.version, code: a.code, icons: self.app_icons(st, a).await?, about };
        let (private, certificate) = (a.private_key.clone(), a.certificate.clone());
        let made = move || match kind {
            "ios" => app::ios(&look),
            "aab" => app::aab(&look, &Key::read(&private, &certificate)?),
            _ => app::apk(&look, &Key::read(&private, &certificate)?),
        };
        away(made).await
    }

    /// The file for the phones, made once for each version.
    pub async fn apk(self: &Arc<Self>, st: &Station, a: &StationApp) -> Result<std::path::PathBuf> {
        let folder = self.path("apps");
        let start = format!("{}-", st.id);
        let to = folder.join(format!("{start}{}-{}.apk", a.code, clip(&a.made, 12)));
        if !tokio::fs::try_exists(&to).await.unwrap_or(false) {
            let b = self.make_app(st, a, "apk").await?;
            tokio::fs::create_dir_all(&folder).await?;
            let mut old = tokio::fs::read_dir(&folder).await?;
            while let Some(f) = old.next_entry().await? {
                if f.file_name().to_string_lossy().starts_with(&start) {
                    let _ = tokio::fs::remove_file(f.path()).await;
                }
            }
            let tmp = self.tmp(".apk");
            tokio::fs::write(&tmp, b).await?;
            tokio::fs::rename(&tmp, &to).await?;
        }
        Ok(to)
    }

    /// Gives a new app its key.
    pub async fn app_key(&self, a: &mut StationApp) -> Result<()> {
        if a.private_key.is_empty() {
            let name = a.name.clone();
            let k = away(move || Key::new(&name)).await?;
            (a.private_key, a.certificate) = (k.private.clone(), k.certificate.clone());
        }
        Ok(())
    }

    /// What Google wants to know about the key.
    pub fn app_fingerprint(&self, a: &StationApp) -> String {
        Key::read(&a.private_key, &a.certificate).map(|k| k.fingerprint()).unwrap_or_default()
    }

    /// After an update of OpenRegia the apps can be new too.
    pub(crate) async fn refresh_apps(&self) {
        for st in self.db.all::<Station>("WHERE id IN (SELECT station_id FROM station_apps)", &[]).await.unwrap_or_default() {
            if let Err(e) = self.station_app(&st).await {
                tracing::warn!(err = %e, station = st.name, "app not looked at");
            }
        }
    }

    /// Whether what people get from the page is an app.
    pub fn good_app(a: &StationApp) -> Result<()> {
        if a.name.is_empty() {
            return Err(said!("give_the_app_a_name"));
        }
        if !app::good_id(&a.package) {
            return Err(said!("the_id_of_the_app_is_not_valid"));
        }
        Ok(())
    }
}
