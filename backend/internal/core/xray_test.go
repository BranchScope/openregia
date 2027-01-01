package core

import (
	"testing"

	"openregia/internal/model"
	"openregia/internal/xray"
)

func TestLongest(t *testing.T) {
	p := func(v float64) *float64 { return &v }
	hole := func(at, to float64) xray.Fault { return xray.Fault{Kind: xray.Silence, At: at, To: to} }
	for _, x := range []struct {
		name   string
		m      model.Media
		faults []xray.Fault
		want   *[2]float64
	}{
		{"no silence", model.Media{Length: 200}, []xray.Fault{{Kind: xray.Fake}}, nil},
		{"a hidden track", model.Media{Length: 600}, []xray.Fault{hole(240, 500)}, &[2]float64{0, 240.4}},
		{"a word before the music", model.Media{Length: 300}, []xray.Fault{hole(5, 20)}, &[2]float64{19.6, 300}},
		{"two silences", model.Media{Length: 600, AutoCueIn: p(1), AutoCueOut: p(590)}, []xray.Fault{hole(20, 40), hole(300, 400)}, &[2]float64{39.6, 300.4}},
		{"already put right", model.Media{Length: 600, CueOut: p(240.4)}, []xray.Fault{hole(240, 500)}, nil},
	} {
		got := Longest(&x.m, x.faults)
		if (got == nil) != (x.want == nil) || got != nil && *got != *x.want {
			t.Errorf("%s: %v, not %v", x.name, got, x.want)
		}
	}
}
