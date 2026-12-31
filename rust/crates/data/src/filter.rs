//! A condition put together a piece at a time.

use tokio_postgres::types::ToSql;

#[derive(Default)]
pub struct Filter {
    text: String,
    args: Vec<Box<dyn ToSql + Sync + Send>>,
}

impl Filter {
    /// Keeps a value, and gives back how to call it in the text.
    pub fn arg(&mut self, v: impl ToSql + Sync + Send + 'static) -> String {
        self.args.push(Box::new(v));
        format!("${}", self.args.len())
    }

    pub fn and(&mut self, what: &str) {
        self.text += if self.text.is_empty() { "WHERE " } else { " AND " };
        self.text += what;
    }

    /// The same, with one value: it takes the place of "?", even more than once.
    pub fn with(&mut self, what: &str, v: impl ToSql + Sync + Send + 'static) {
        let a = self.arg(v);
        self.and(&what.replace('?', &a));
    }

    pub fn text(&self) -> &str {
        &self.text
    }

    pub fn args(&self) -> Vec<&(dyn ToSql + Sync)> {
        self.args.iter().map(|a| &**a as &(dyn ToSql + Sync)).collect()
    }
}
