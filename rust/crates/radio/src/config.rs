use std::path::PathBuf;

/// What is decided before the program starts: the variables of the environment.
#[derive(Clone, Debug, Default)]
pub struct Config {
    pub database: String,
    pub data: PathBuf,
    pub web: PathBuf,
    pub locales: PathBuf,
    /// Where the certificates of Alexa are, instead of the store of Amazon. Only for the tests.
    pub alexa_certs: String,
    pub http: String,
    pub https: String,
    pub stream: String,
    pub shoutcast: String,
    pub sftp: String,
    /// The ports as they are seen from outside.
    pub public_stream: String,
    pub public_shoutcast: String,
    pub public_sftp: String,
    /// Where the key of the secrets is: never in the database, never in a backup.
    pub keys: PathBuf,
    /// HTTPS certificates: nginx reads them too.
    pub certs: PathBuf,
    /// Who issues the certificates. Empty: Let's Encrypt.
    pub acme: String,
    /// Chosen during the installation.
    pub domain: String,
    /// The name of the nginx that was installed together with OpenRegia.
    pub proxy: String,
    /// Needed to create the first administrator. "off": not needed.
    pub setup_code: String,
    /// Where browsers find this server, when it cannot tell by itself.
    pub public_ip: String,
    pub srt: String,
    /// Only for the tests.
    pub cloudflare: String,
    /// Where the pretend listeners come in, when it is not one of our own doors: see `crowd`.
    pub crowd: String,
    /// A trial: nothing leaves this computer, and what is far away is only read.
    pub trial: bool,
    /// How to start the process of a station: a program and its first words.
    pub station: Vec<String>,
    /// No sound at all: only for the tests.
    pub no_stations: bool,
    /// Megabytes that the process of a station may take. 0: no limit.
    pub station_memory: u64,
    /// Where the list of the shop of the community is.
    pub shop: String,
}

pub fn env(k: &str, usual: &str) -> String {
    std::env::var(k).ok().filter(|v| !v.is_empty()).unwrap_or_else(|| usual.into())
}

impl Config {
    pub fn from_env() -> Config {
        let data = PathBuf::from(env("DATA_DIR", "/var/openregia"));
        let folder = |k: &str, usual: &str| std::env::var(k).ok().filter(|v| !v.is_empty()).map_or_else(|| data.join(usual), PathBuf::from);
        let trim = |k: &str| env(k, "").trim().to_string();
        Config {
            database: env("DATABASE_URL", "postgres://openregia:openregia@db:5432/openregia?sslmode=disable"),
            web: env("WEB_DIR", "/app/web").into(),
            locales: env("LOCALES_DIR", "/app/locales").into(),
            alexa_certs: trim("ALEXA_CERTS"),
            http: env("HTTP_ADDR", ":8080"),
            https: env("HTTPS_ADDR", ":8443"),
            stream: env("STREAM_ADDR", ":8000"),
            shoutcast: env("SHOUTCAST_ADDR", ":8001"),
            sftp: env("SFTP_ADDR", ":2022"),
            public_stream: env("PUBLIC_STREAM_PORT", "8000"),
            public_shoutcast: env("PUBLIC_SHOUTCAST_PORT", "8001"),
            public_sftp: env("PUBLIC_SFTP_PORT", "2022"),
            keys: folder("KEY_DIR", "secret"),
            certs: folder("CERT_DIR", "keys"),
            acme: trim("ACME_DIRECTORY"),
            domain: trim("DOMAIN").to_lowercase(),
            proxy: trim("TRUSTED_PROXY"),
            setup_code: trim("SETUP_CODE"),
            public_ip: trim("PUBLIC_IP"),
            srt: "127.0.0.1:6011".into(),
            cloudflare: trim("CLOUDFLARE_API"),
            crowd: trim("CROWD_ADDRESS"),
            trial: matches!(&*trim("OPENREGIA_TRIAL").to_lowercase(), "1" | "on" | "yes" | "true"),
            station: vec![std::env::current_exe().map_or_else(|_| "openregia".into(), |p| p.to_string_lossy().into_owned()), "station".into()],
            no_stations: false,
            station_memory: env("STATION_MEMORY_MB", "1024").parse().unwrap_or(1024),
            shop: env("SHOP_URL", "https://raw.githubusercontent.com/BranchScope/openregia/main/shop/index.json"),
            data,
        }
    }

    /// The port of an address such as ":8000".
    pub fn port(address: &str) -> u16 {
        address.rsplit(':').next().and_then(|p| p.parse().ok()).unwrap_or(0)
    }
}
