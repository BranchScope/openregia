package audio

import (
	"math"
	"math/rand"
	"testing"
)

// tune makes half a minute of something that looks like music: notes that fade away, and drums.
func tune(perMinute, drums, hats float64, harmonics int, hold float64, drive float64) []float64 {
	rnd := rand.New(rand.NewSource(1))
	pcm := make([]float64, 30*beatRate)
	beat := 60 / perMinute
	scale := []float64{220, 261.6, 329.6, 392, 440}
	for at, n := 0.0, 0; at < 29; at, n = at+beat, n+1 {
		hz := scale[n*3%len(scale)]
		for i := int(at * beatRate); i < min(int((at+4*beat)*beatRate), len(pcm)); i++ {
			t := float64(i)/beatRate - at
			for h := 1; h <= harmonics; h++ {
				pcm[i] += 0.2 * math.Exp(-t/hold) * math.Sin(2*math.Pi*hz*float64(h)*t) / float64(h)
			}
			pcm[i] += drums * math.Exp(-t/0.12) * math.Sin(2*math.Pi*55*t)
			if u := math.Mod(t, beat/4); t < beat {
				pcm[i] += hats * math.Exp(-u/0.03) * (rnd.Float64()*2 - 1)
			}
		}
	}
	for i := range pcm {
		pcm[i] = math.Tanh(pcm[i] * drive)
	}
	return pcm
}

func TestEnergyFollowsTheMusic(t *testing.T) {
	lullaby := energyOf(tune(50, 0, 0, 2, 0.8, 1))
	ballad := energyOf(tune(76, 0.15, 0.02, 4, 1, 1))
	pop := energyOf(tune(112, 0.5, 0.12, 8, 1.2, 1.5))
	dance := energyOf(tune(138, 0.9, 0.4, 14, 2, 4))
	t.Logf("lullaby %.0f, ballad %.0f, pop %.0f, dance %.0f", lullaby, ballad, pop, dance)
	if !(lullaby+4 < ballad && ballad+8 < pop && pop+8 < dance) {
		t.Errorf("lullaby %.0f, ballad %.0f, pop %.0f, dance %.0f", lullaby, ballad, pop, dance)
	}
	// A pad that never stops is as full as a crowded room, but nothing happens in it.
	pad := make([]float64, 30*beatRate)
	for i := range pad {
		pad[i] = 0.3*math.Sin(2*math.Pi*220*float64(i)/beatRate) + 0.3*math.Sin(2*math.Pi*330*float64(i)/beatRate)
	}
	if e := energyOf(pad); e < 0 || e > lullaby {
		t.Errorf("a pad has %.0f, a lullaby %.0f", e, lullaby)
	}
	if lullaby < 0 || dance > 100 {
		t.Error("outside the scale")
	}
}

// The same recording at half the volume is not calmer.
func TestEnergyDoesNotFollowTheVolume(t *testing.T) {
	a := tune(112, 0.5, 0.12, 8, 1.2, 1.5)
	b := make([]float64, len(a))
	for i := range a {
		b[i] = a[i] / 8
	}
	if x, y := energyOf(a), energyOf(b); math.Abs(x-y) > 0.5 {
		t.Errorf("%.1f and %.1f", x, y)
	}
	if e := energyOf(make([]float64, 30*beatRate)); e >= 0 {
		t.Error("silence has no energy:", e)
	}
	if e := energyOf(make([]float64, 100)); e >= 0 {
		t.Error("too short:", e)
	}
}
