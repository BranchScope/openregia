package core

import (
	"testing"

	"openregia/internal/audio"
)

func TestCheckAd(t *testing.T) {
	hum := func(seconds, level float64) []float32 {
		l := make([]float32, int(seconds*audio.Loudness))
		for i := range l {
			l[i] = float32(level)
		}
		return l
	}
	for _, x := range []struct {
		name    string
		sound   []float32
		want    float64
		refused bool
	}{
		{"an ad", hum(30, 3000), 30, false},
		{"as long as it may be", hum(300, 3000), 300, false},
		{"too long, whatever the file says", hum(302, 3000), 0, true},
		{"too short", hum(1, 3000), 0, true},
		{"nothing at all", nil, 0, true},
		{"silence", hum(30, 20), 0, true},
		{"quiet, but there", append(hum(29, 0), hum(1, 400)...), 30, false},
	} {
		if got, err := checkAd(x.sound); got != x.want || (err != nil) != x.refused {
			t.Errorf("%s: %v, %v", x.name, got, err)
		}
	}
}
