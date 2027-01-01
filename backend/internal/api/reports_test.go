package api

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// The audience of a track, compared with looking at every listener: a whole month is asked at once.
func TestHeardBetween(t *testing.T) {
	type stay struct{ from, to int64 }
	for range 200 {
		var all []stay
		var came, left []int64
		for range rand.IntN(30) {
			s := stay{from: rand.Int64N(50)}
			if s.to = s.from + 1 + rand.Int64N(20); rand.IntN(6) == 0 {
				s.to = 1 << 60 // still here
			} else {
				left = append(left, s.to)
			}
			all, came = append(all, s), append(came, s.from)
		}
		slices.Sort(came)
		slices.Sort(left)
		from := rand.Int64N(60)
		to := from + rand.Int64N(10)
		var want int64
		for _, s := range all {
			if from < to && s.from < to && s.to > from {
				want++
			}
		}
		if got := heardBetween(came, left, from, to); got != want {
			t.Fatalf("%v from %d to %d: %d, not %d", all, from, to, got, want)
		}
	}
}
