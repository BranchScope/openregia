use crate::Result;

pub struct Engine {}

impl Engine {
    pub fn songs_changed(&self) {}
    pub async fn reload(&self) -> Result<()> {
        Ok(())
    }
}
