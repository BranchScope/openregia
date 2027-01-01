package core

import (
	"math"

	"openregia/internal/model"
)

// Beats tells where the first beat of a track is and how long it is from one to the next, in seconds: 0 when nobody knows.
// Measured from one end to the other, the distance is exact enough to count the beats of the whole track.
func Beats(m *model.Media) (first, period float64) {
	b := m.Beats
	if b.InPeriod <= 0 {
		return b.Out, b.OutPeriod
	}
	if n := math.Round((b.Out - b.In) / b.InPeriod); b.OutPeriod > 0 && n > 16 {
		if p := (b.Out - b.In) / n; math.Abs(p-b.InPeriod) < b.InPeriod*0.0005 { // less than a quarter of a beat from one end to the other
			return b.In, p
		}
	}
	return b.In, b.InPeriod
}
