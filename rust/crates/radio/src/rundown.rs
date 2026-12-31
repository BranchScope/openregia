//! The rundown of a show: what comes one after the other, and how long each thing really lasts.

use crate::{App, Result, refuse};
use data::{Rundown, Time};

impl App {
    /// Goes to an item of a show, and writes down how long the one before really lasted. Without an item the show is over.
    pub async fn move_rundown(&self, m: &mut Rundown, to: Option<i64>) -> Result<()> {
        if to.is_some_and(|n| n < 0 || n as usize >= m.items.len()) {
            refuse!("there_is_nothing_at_this_place");
        }
        walk(m, to, Time::now());
        self.db.update(m, &["items", "started_at", "since", "item"]).await?;
        self.bus.tell(m.station_id, "rundown", m, false);
        Ok(())
    }
}

fn walk(m: &mut Rundown, to: Option<i64>, now: Time) {
    let on = m.started_at.is_some();
    if on
        && to != Some(m.index)
        && let (Some(since), Some(x)) = (m.since, m.items.get_mut(m.index as usize))
    {
        x.took = now.since(since);
    }
    match to {
        None => (m.started_at, m.since, m.index) = (None, None, 0),
        Some(n) if !on => {
            m.items.iter_mut().for_each(|x| x.took = 0.0);
            (m.started_at, m.since, m.index) = (Some(now), Some(now), n);
        }
        Some(n) if n != m.index => (m.since, m.index) = (Some(now), n),
        Some(_) => {}
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use data::RundownItem;

    #[test]
    fn it_remembers_how_long_things_lasted() {
        let t = Time::from_unix(1000);
        let mut m = Rundown { items: vec![RundownItem { took: 9.0, ..Default::default() }, Default::default()], ..Default::default() };
        walk(&mut m, Some(0), t);
        assert_eq!((m.started_at, m.items[0].took), (Some(t), 0.0));
        walk(&mut m, Some(0), t.plus(5.0));
        assert_eq!(m.since, Some(t), "it is already there");
        walk(&mut m, Some(1), t.plus(60.0));
        walk(&mut m, None, t.plus(90.0));
        assert_eq!((m.items[0].took, m.items[1].took, m.index, m.started_at, m.since), (60.0, 30.0, 0, None, None));
    }
}
