//! Places on the map, and who is near them.

use serde::{Deserialize, Serialize};

/// Where somebody listens from, as far as it is known.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Spot {
    pub country: String,
    pub lat: f64,
    pub lon: f64,
}

/// What is around some places, and some whole countries.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Area {
    /// Latitude and longitude of each.
    pub places: Vec<(f64, f64)>,
    pub km: f64,
    pub countries: Vec<String>,
}

/// In kilometers, as the crow flies.
pub fn distance(a: (f64, f64), b: (f64, f64)) -> f64 {
    let (lat, lon) = ((b.0 - a.0).to_radians() / 2.0, (b.1 - a.1).to_radians() / 2.0);
    let x = lat.sin().powi(2) + a.0.to_radians().cos() * b.0.to_radians().cos() * lon.sin().powi(2);
    2.0 * 6371.0 * x.sqrt().min(1.0).asin()
}

/// The area that somebody is in: the nearest of those around a place, or else the one of their country.
pub fn area_of(areas: &[Area], s: &Spot) -> Option<usize> {
    let mut best = None;
    let mut far = f64::INFINITY;
    if s.lat != 0.0 || s.lon != 0.0 {
        for (i, a) in areas.iter().enumerate() {
            for p in &a.places {
                let d = distance(*p, (s.lat, s.lon));
                if d <= a.km && d < far {
                    (best, far) = (Some(i), d);
                }
            }
        }
    }
    if best.is_none() && !s.country.is_empty() {
        best = areas.iter().position(|a| a.countries.contains(&s.country));
    }
    best
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_nearest_place_wins_and_then_the_country() {
        let at = |lat, lon, country: &str| Spot { country: country.into(), lat, lon };
        let areas = [
            Area { places: vec![(45.4643, 9.1895)], km: 60.0, ..Default::default() }, // Milan
            Area { places: vec![(45.6983, 9.6773)], km: 60.0, ..Default::default() }, // Bergamo
            Area { countries: vec!["IT".into()], ..Default::default() },
        ];
        assert_eq!(area_of(&areas, &at(45.5845, 9.2744, "IT")), Some(0)); // Monza
        assert_eq!(area_of(&areas, &at(45.6, 9.6, "IT")), Some(1));
        assert_eq!(area_of(&areas, &at(40.8522, 14.2681, "IT")), Some(2));
        assert_eq!(area_of(&areas, &at(48.8534, 2.3488, "FR")), None);
        assert_eq!(area_of(&areas, &Spot::default()), None);
        assert!((distance((45.4643, 9.1895), (40.8522, 14.2681)) - 658.0).abs() < 5.0);
    }
}
