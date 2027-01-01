//! Questions to the database. They are written in SQL: what a struct adds is only the list of its columns.

use crate::{Map, Time, Vault, change};
use deadpool_postgres::{Hook, HookError, Manager, ManagerConfig, Object, Pool, RecyclingMethod, Runtime};
use std::fmt;
use std::str::FromStr;
use std::sync::Arc;
use std::time::Duration;
use tokio_postgres::NoTls;
use tokio_postgres::error::SqlState;
use tokio_postgres::row::RowIndex;
use tokio_postgres::types::{FromSql, FromSqlOwned, ToSql};

pub type Value = Box<dyn ToSql + Sync + Send>;
pub type Args<'a> = &'a [&'a (dyn ToSql + Sync)];

/// A row of an answer.
pub struct Row(tokio_postgres::Row);

impl Row {
    /// What is in a column. Null is worth nothing, zero or no: the columns that a new version adds to an old database are empty.
    pub fn get<'a, I: RowIndex + fmt::Display, V: FromSql<'a> + Default>(&'a self, column: I) -> V {
        self.0.get::<_, Option<V>>(column).unwrap_or_default()
    }
}

impl std::ops::Deref for Row {
    type Target = tokio_postgres::Row;
    fn deref(&self) -> &Self::Target {
        &self.0
    }
}

#[derive(Debug)]
pub enum Error {
    /// Something with the same name, or address, is already there.
    Taken(String),
    Db(tokio_postgres::Error),
    Other(String),
}

impl fmt::Display for Error {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        match self {
            Error::Taken(s) | Error::Other(s) => f.write_str(s),
            Error::Db(e) => match e.as_db_error() {
                Some(d) => write!(f, "{} ({})", d.message(), d.code().code()),
                None => write!(f, "{e}"),
            },
        }
    }
}

impl std::error::Error for Error {}

impl From<tokio_postgres::Error> for Error {
    fn from(e: tokio_postgres::Error) -> Self {
        match e.as_db_error() {
            Some(d) if *d.code() == SqlState::UNIQUE_VIOLATION => Error::Taken(d.constraint().unwrap_or_default().to_string()),
            _ => Error::Db(e),
        }
    }
}

impl From<deadpool_postgres::PoolError> for Error {
    fn from(e: deadpool_postgres::PoolError) -> Self {
        match e {
            deadpool_postgres::PoolError::Backend(e) => e.into(),
            e => Error::Other(e.to_string()),
        }
    }
}

pub struct Column {
    pub name: &'static str,
    pub sql: &'static str,
    /// What a value goes through before it gets there.
    pub cast: &'static str,
    pub secret: bool,
}

/// What `#[record]` writes for each table.
pub trait Record: Sized + Send + Sync {
    const TABLE: &'static str;
    /// The columns, for a `SELECT`.
    const SELECT: &'static str;
    const COLUMNS: &'static [Column];
    const KEY: usize;

    fn read(row: &Row, vault: &Vault) -> Result<Self, Error>;
    fn write(&self, vault: &Vault) -> Vec<Value>;
    /// Whether the database must choose the value of a column.
    fn chosen_there(&self, column: usize) -> bool;
    /// Takes what the database has chosen.
    fn adopt(&mut self, fresh: Self);
    fn stamp(&mut self, new: bool, now: Time);
    /// Its number. 0: it is new, or it has none.
    fn row_id(&self) -> i64;
    fn set_station(&mut self, id: i64);
    /// What is worked out each time and never saved, as it is called in JSON.
    const DERIVED: &'static [&'static str];
    /// Takes what a request changes. What it does not mention stays as it was.
    fn merge(&mut self, from: &mut Map) -> Result<(), String>;
}

#[derive(Clone)]
pub struct Db {
    pool: Pool,
    pub vault: Arc<Vault>,
}

/// Several changes that happen together, or not at all: without `commit` nothing has happened.
pub struct Tx {
    client: Option<Object>,
    pub vault: Arc<Vault>,
}

impl Db {
    /// Waits for the database: it may take a while to start.
    pub async fn open(address: &str, vault: Arc<Vault>) -> Result<Db, Error> {
        let mut config = tokio_postgres::Config::from_str(address).map_err(|e| Error::Other(format!("the address of the database is wrong: {e}")))?;
        if config.get_connect_timeout().is_none() {
            config.connect_timeout(Duration::from_secs(5));
        }
        config.application_name("openregia");
        let manager = Manager::from_config(config, NoTls, ManagerConfig { recycling_method: RecyclingMethod::Fast });
        // Our questions are many and short: preparing machine code for the longer ones takes more than answering them. And on the disks
        // of today jumping from one point to another costs like reading in a row, so the indexes are worth using. With more room than the 4
        // MB it has by itself, the database reads a month of a large radio through them, and not all the years.
        const OURS: &str = "SET jit = off; SET random_page_cost = 1.1;
            SELECT set_config('work_mem', '16MB', false) WHERE pg_size_bytes(current_setting('work_mem')) < 16 * 1024 * 1024";
        let ours = Hook::async_fn(|c, _| Box::pin(async move { c.batch_execute(OURS).await.map_err(HookError::Backend) }));
        let pool = Pool::builder(manager).max_size(40).runtime(Runtime::Tokio1).post_create(ours).build().map_err(|e| Error::Other(e.to_string()))?;
        let db = Db { pool, vault };
        let mut tries = 0;
        loop {
            match db.pool.get().await {
                Ok(_) => return Ok(db),
                Err(e) if tries == 200 => return Err(Error::Other(format!("database not reachable: {}", Error::from(e)))),
                Err(_) => tries += 1,
            }
            tokio::time::sleep(Duration::from_millis(200)).await;
        }
    }

    async fn client(&self) -> Result<Object, Error> {
        Ok(self.pool.get().await?)
    }

    /// Part of what somebody is doing with a request: it says so, and is taken back if it fails.
    async fn on_its_own(&self, sql: &str) -> Result<Option<Tx>, Error> {
        if change::writes(sql) { self.begin().await.map(Some) } else { Ok(None) }
    }

    /// The tables are not the ones they were: whoever knew them is let go.
    pub fn forget_connections(&self) {
        self.pool.retain(|_, _| false);
    }

    /// Begins several changes that happen together.
    pub async fn begin(&self) -> Result<Tx, Error> {
        let c = self.client().await?;
        c.batch_execute(&beginning()).await?;
        Ok(Tx { client: Some(c), vault: self.vault.clone() })
    }
}

impl Tx {
    async fn client(&self) -> Result<&Object, Error> {
        self.client.as_ref().ok_or_else(|| Error::Other("it is over".into()))
    }

    async fn on_its_own(&self, _: &str) -> Result<Option<Tx>, Error> {
        Ok(None)
    }

    pub async fn commit(mut self) -> Result<(), Error> {
        if let Some(c) = &self.client {
            c.batch_execute("COMMIT").await?;
        }
        self.client = None;
        Ok(())
    }
}

impl Drop for Tx {
    fn drop(&mut self) {
        if let (Some(c), Ok(now)) = (self.client.take(), tokio::runtime::Handle::try_current()) {
            now.spawn(async move { c.batch_execute("ROLLBACK").await });
        }
    }
}

/// Every transaction says which change it belongs to: see `change`.
fn beginning() -> String {
    match change::now() {
        Some(c) => {
            c.wrote.store(true, std::sync::atomic::Ordering::Relaxed);
            format!("BEGIN; SELECT set_config('openregia.change', '{}', true)", c.id)
        }
        None => "BEGIN".into(),
    }
}

/// `INSERT` for some of the columns.
fn insert_sql<T: Record>(skip: &[bool]) -> String {
    let used = || T::COLUMNS.iter().zip(skip).filter(|(_, skip)| !**skip).map(|(c, _)| c);
    let names: Vec<_> = used().map(|c| format!("\"{}\"", c.name)).collect();
    let values: Vec<_> = used().enumerate().map(|(i, c)| format!("${}{}", i + 1, c.cast)).collect();
    format!("INSERT INTO {} ({}) VALUES ({})", T::TABLE, names.join(", "), values.join(", "))
}

fn refs(v: &[Value]) -> Vec<&(dyn ToSql + Sync)> {
    v.iter().map(|v| &**v as &(dyn ToSql + Sync)).collect()
}

/// The same questions, outside and inside a transaction.
macro_rules! questions {
    () => {
        /// The rows that a query returns.
        pub async fn rows(&self, sql: &str, args: Args<'_>) -> Result<Vec<Row>, Error> {
            if let Some(tx) = self.on_its_own(sql).await? {
                let out = Box::pin(tx.rows(sql, args)).await?;
                tx.commit().await?;
                return Ok(out);
            }
            let c = self.client().await?;
            let s = c.prepare_cached(sql).await?;
            Ok(c.query(&s, args).await?.into_iter().map(Row).collect())
        }

        /// Changes something, and says how many rows.
        pub async fn run(&self, sql: &str, args: Args<'_>) -> Result<u64, Error> {
            if let Some(tx) = self.on_its_own(sql).await? {
                let n = Box::pin(tx.run(sql, args)).await?;
                tx.commit().await?;
                return Ok(n);
            }
            let c = self.client().await?;
            let s = c.prepare_cached(sql).await?;
            Ok(c.execute(&s, args).await?)
        }

        /// Several statements without values, one after the other.
        pub async fn script(&self, sql: &str) -> Result<(), Error> {
            Ok(self.client().await?.batch_execute(sql).await?)
        }

        /// The first column of every row.
        pub async fn list<V: FromSqlOwned + Default>(&self, sql: &str, args: Args<'_>) -> Result<Vec<V>, Error> {
            self.rows(sql, args).await?.iter().map(|r| Ok(r.try_get::<_, Option<V>>(0)?.unwrap_or_default())).collect()
        }

        /// The first column of the first row. Empty if there is none, or if it is null.
        pub async fn value<V: FromSqlOwned + Default>(&self, sql: &str, args: Args<'_>) -> Result<V, Error> {
            match self.rows(sql, args).await?.first() {
                Some(r) => Ok(r.try_get::<_, Option<V>>(0)?.unwrap_or_default()),
                None => Ok(V::default()),
            }
        }

        /// Everything in a table that fits: `rest` is what follows `FROM table`, such as `WHERE station_id = $1 ORDER BY id`.
        pub async fn all<T: Record>(&self, rest: &str, args: Args<'_>) -> Result<Vec<T>, Error> {
            let sql = format!("SELECT {} FROM {} {rest}", T::SELECT, T::TABLE);
            self.rows(&sql, args).await?.iter().map(|r| T::read(r, &self.vault)).collect()
        }

        pub async fn one<T: Record>(&self, rest: &str, args: Args<'_>) -> Result<Option<T>, Error> {
            debug_assert!(!rest.contains(" LIMIT "), "it is added here: {rest}");
            Ok(self.all(&format!("{rest} LIMIT 1"), args).await?.pop())
        }

        pub async fn get<T: Record>(&self, id: i64) -> Result<Option<T>, Error> {
            self.one("WHERE id = $1", &[&id]).await
        }

        /// Adds it. Whatever the database chooses, such as its number, is there afterwards.
        pub async fn insert<T: Record>(&self, r: &mut T) -> Result<(), Error> {
            r.stamp(true, Time::now());
            let skip: Vec<_> = (0..T::COLUMNS.len()).map(|i| r.chosen_there(i)).collect();
            let mut values = r.write(&self.vault);
            let mut n = 0;
            values.retain(|_| {
                n += 1;
                !skip[n - 1]
            });
            let sql = insert_sql::<T>(&skip);
            if !skip.contains(&true) {
                self.run(&sql, &refs(&values)).await?;
                return Ok(());
            }
            let rows = self.rows(&format!("{sql} RETURNING {}", T::SELECT), &refs(&values)).await?;
            let row = rows.first().ok_or_else(|| Error::Other("nothing was added".into()))?;
            r.adopt(T::read(row, &self.vault)?);
            Ok(())
        }

        /// Adds it, or takes the place of the one with the same key.
        pub async fn put<T: Record>(&self, r: &mut T) -> Result<(), Error> {
            r.stamp(true, Time::now());
            let skip = vec![false; T::COLUMNS.len()];
            let set: Vec<_> = T::COLUMNS.iter().enumerate().filter(|(i, _)| *i != T::KEY).map(|(_, c)| format!("\"{0}\" = excluded.\"{0}\"", c.name)).collect();
            let sql = format!("{} ON CONFLICT (\"{}\") DO UPDATE SET {}", insert_sql::<T>(&skip), T::COLUMNS[T::KEY].name, set.join(", "));
            self.run(&sql, &refs(&r.write(&self.vault))).await?;
            Ok(())
        }

        /// Writes everything it has. A new one is added.
        pub async fn save<T: Record>(&self, r: &mut T) -> Result<(), Error> {
            if r.chosen_there(T::KEY) {
                return self.insert(r).await;
            }
            let all: Vec<_> = T::COLUMNS.iter().map(|c| c.name).collect();
            self.update(r, &all).await
        }

        /// Writes some of its columns, and leaves the others to whoever is changing them.
        pub async fn update<T: Record>(&self, r: &mut T, columns: &[&str]) -> Result<(), Error> {
            r.stamp(false, Time::now());
            let values = r.write(&self.vault);
            let mut args: Vec<&(dyn ToSql + Sync)> = vec![&*values[T::KEY]];
            let mut set = vec![];
            for (i, c) in T::COLUMNS.iter().enumerate() {
                if i != T::KEY && (columns.contains(&c.name) || c.name == "updated_at") {
                    args.push(&*values[i]);
                    set.push(format!("\"{}\" = ${}{}", c.name, args.len(), c.cast));
                }
            }
            debug_assert!(columns.iter().all(|n| T::COLUMNS.iter().any(|c| c.name == *n)), "a column that is not there: {columns:?}");
            let sql = format!("UPDATE {} SET {} WHERE \"{}\" = $1", T::TABLE, set.join(", "), T::COLUMNS[T::KEY].name);
            self.run(&sql, &args).await?;
            Ok(())
        }

        pub async fn delete<T: Record>(&self, id: i64) -> Result<u64, Error> {
            self.run(&format!("DELETE FROM {} WHERE id = $1", T::TABLE), &[&id]).await
        }

        pub async fn count<T: Record>(&self, rest: &str, args: Args<'_>) -> Result<i64, Error> {
            self.value(&format!("SELECT count(*) FROM {} {rest}", T::TABLE), args).await
        }

        /// A value of the settings.
        pub async fn setting<T: serde::de::DeserializeOwned + Default>(&self, key: &str) -> Result<Option<T>, Error> {
            let l = self.list::<serde_json::Value>("SELECT value FROM setting_rows WHERE key = $1", &[&key]).await?;
            l.into_iter().next().map(|v| crate::loose(v).map_err(|e| Error::Other(format!("{key}: {e}")))).transpose()
        }

        pub async fn put_setting<T: serde::Serialize + ?Sized>(&self, key: &str, value: &T) -> Result<(), Error> {
            let v = serde_json::to_value(value).map_err(|e| Error::Other(e.to_string()))?;
            self.run("INSERT INTO setting_rows (key, value) VALUES ($1, $2) ON CONFLICT (key) DO UPDATE SET value = excluded.value", &[&key, &v]).await?;
            Ok(())
        }
    };
}

impl Db {
    questions!();
}

impl Tx {
    questions!();
}
