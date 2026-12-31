use serde::{Deserialize, Serialize};

/// One of the things in the live video, measured on a picture of 1280 x 720 points, or 720 x 1280.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Piece {
    pub id: String,
    pub x: f64,
    pub y: f64,
    pub w: f64,
    pub h: f64,
    /// Of the letters.
    #[serde(skip_serializing_if = "zero")]
    pub size: f64,
    /// center, right
    #[serde(skip_serializing_if = "String::is_empty")]
    pub align: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub text: String,
}

fn zero(v: &f64) -> bool {
    *v == 0.0
}
