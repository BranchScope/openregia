package model

// Ear is a sound that somebody set by ear: an equalizer, a compressor with three bands, and a limiter at the end. All zeros leave the
// music as it is.
type Ear struct {
	EQ      [6]float64 `json:"eq"`      // dB, from the lowest sounds to the highest: see liq.EarHz
	Squeeze [3]float64 `json:"squeeze"` // 0 to 10: how much the loud moments come down, for the bass, the middle and the treble
	Speed   float64    `json:"speed"`   // 0 to 10: how soon they do
	Louder  float64    `json:"louder"`  // dB, before the limiter
	Even    bool       `json:"even"`    // what is quiet slowly comes up, and what is loud comes down
}

// Kept within what the processor of the sound can do.
func (e *Ear) Kept() {
	in := func(v *float64, least, most float64) { *v = max(least, min(most, *v)) }
	for i := range e.EQ {
		in(&e.EQ[i], -12, 12)
	}
	for i := range e.Squeeze {
		in(&e.Squeeze[i], 0, 10)
	}
	in(&e.Speed, 0, 10)
	in(&e.Louder, -6, 8)
}
