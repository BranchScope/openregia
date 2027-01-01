package audio

import (
	"math"
	"testing"
)

func TestTopOf(t *testing.T) {
	spectrum := func(cut float64) []float64 {
		s := make([]float64, 2048)
		for i := range s {
			khz := float64(i) / 2048 * 22.05
			if s[i] = math.Pow(10, -khz/5); khz > cut { // what an encoder leaves above its limit
				s[i] = 1e-9
			}
		}
		return s
	}
	for _, cut := range []float64{11, 16, 17, 19, 20.5} {
		if got := topOf(spectrum(cut), 22050); got < cut-0.1 || got > cut+0.35 { // it looks at 250 Hz at a time, from above
			t.Errorf("%.1f kHz instead of %.1f", got, cut)
		}
	}
	if got := topOf(make([]float64, 2048), 22050); got != 0 {
		t.Errorf("silence goes up to %.1f kHz", got)
	}
}
