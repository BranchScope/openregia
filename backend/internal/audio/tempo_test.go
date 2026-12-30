package audio

import (
	"math"
	"math/rand"
	"testing"
)

// song makes up a track: a bass drum on every beat, a hi-hat in between, chords of a key, and some noise.
func song(bpm, first, long float64, chords [][]float64) []float64 {
	r := rand.New(rand.NewSource(1))
	x := make([]float64, int(long*beatRate))
	hit := func(at, amp, hz, decay float64) {
		for i := range beatRate / 4 {
			j := int(at*beatRate) + i
			if j >= len(x) {
				return
			}
			t := float64(i) / beatRate
			v := math.Sin(2 * math.Pi * hz * t)
			if hz > 3000 {
				v = r.Float64()*2 - 1
			}
			x[j] += amp * v * math.Exp(-t*decay)
		}
	}
	p := 60 / bpm
	for n, t := 0, first; t < long; n, t = n+1, t+p {
		hit(t, 0.7, 55, 18)
		hit(t+p/2, 0.15, 4000, 60)
	}
	for i := range x {
		t := float64(i) / beatRate
		for _, hz := range chords[int(t/(p*4))%len(chords)] {
			x[i] += 0.06 * math.Sin(2*math.Pi*hz*t)
		}
		x[i] += 0.01 * (r.Float64()*2 - 1)
	}
	return x
}

func TestTempo(t *testing.T) {
	c, f, g := []float64{261.63, 329.63, 392}, []float64{349.23, 440, 523.25}, []float64{392, 493.88, 587.33}
	for _, x := range []struct{ bpm, first float64 }{{124, 0.31}, {128, 1.1}, {98.5, 0.6}, {140, 0.2}, {87, 0.9}, {172, 0.4}} {
		m, err := tempoOf(song(x.bpm, x.first, 120, [][]float64{c, f, g, c}), 0, 120)
		if err != nil {
			t.Fatal(x.bpm, err)
		}
		k := m.BPM / x.bpm
		if math.Abs(k-1) > 0.004 && math.Abs(k-0.5) > 0.002 && math.Abs(k-2) > 0.008 {
			t.Errorf("%v: found %v", x.bpm, m.BPM)
		}
		if !m.Steady {
			t.Errorf("%v: beats not found: %+v", x.bpm, m)
			continue
		}
		p := 60 / x.bpm / k
		off := func(at float64) float64 {
			d := math.Mod(at-x.first, p/max(1, math.Round(1/k)))
			d = math.Mod(d+10*p, 60/x.bpm)
			return min(d, 60/x.bpm-d)
		}
		bias := 0.008
		if off(m.In) > bias || off(m.Out) > bias {
			t.Errorf("%v: beats off by %.3f and %.3f", x.bpm, off(m.In), off(m.Out))
		}
		if last := m.Out + math.Floor((m.OutEnd-m.Out)/m.OutPeriod)*m.OutPeriod; off(last) > bias+0.012 {
			t.Errorf("%v: after a while the beats are off by %.3f", x.bpm, off(last))
		}
		if m.Key != "C" {
			t.Errorf("%v: key %q", x.bpm, m.Key)
		}
	}
	if m, err := tempoOf(make([]float64, 60*beatRate), 0, 60); err == nil && m.Steady {
		t.Error("silence has no beats")
	}
}

func TestKeysThatGoTogether(t *testing.T) {
	for _, x := range []struct {
		a, b string
		n    int
	}{{"C", "C", 0}, {"C", "Am", 1}, {"C", "G", 1}, {"C", "F", 1}, {"C", "F#", 2}, {"Am", "Em", 1}, {"Am", "C", 1}, {"C", "", 2}, {"Bb", "Gm", 1}, {"D", "Bm", 1}, {"D", "Am", 2}} {
		if n := Near(x.a, x.b); n != x.n {
			t.Errorf("%s and %s: %d, not %d", x.a, x.b, n, x.n)
		}
	}
}
