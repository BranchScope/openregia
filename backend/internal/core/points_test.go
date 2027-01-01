package core

import (
	"math"
	"testing"

	"openregia/internal/model"
)

func TestBeats(t *testing.T) {
	for name, x := range map[string]struct {
		b             model.MediaBeats
		first, period float64
	}{
		"nobody knows":          {model.MediaBeats{}, 0, 0},
		"only the beginning":    {model.MediaBeats{In: 1, InPeriod: .5}, 1, .5},
		"only the end":          {model.MediaBeats{Out: 90, OutPeriod: .5}, 90, .5},
		"from end to end":       {model.MediaBeats{In: 1, InPeriod: .4999, Out: 201, OutPeriod: .5002}, 1, .5},
		"it changes on the way": {model.MediaBeats{In: 1, InPeriod: .5, Out: 181.25, OutPeriod: .52}, 1, .5},
	} {
		if f, p := Beats(&model.Media{Beats: x.b}); f != x.first || math.Abs(p-x.period) > 1e-9 {
			t.Errorf("%s: %v %v", name, f, p)
		}
	}
}
