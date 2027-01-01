package audio

import (
	"math"
	"math/rand"
	"testing"
)

// tune is a track with a bass drum, plucked chords and, from a moment on, somebody who sings: notes reached from below, that tremble,
// with a new vowel at each syllable.
func sung(long, from float64) (l, r []float64) {
	const rate = singRate
	rnd := rand.New(rand.NewSource(7))
	l, r = make([]float64, int(long*rate)), make([]float64, int(long*rate))
	put := func(at, length float64, v func(t float64) float64, left, right float64) {
		for i := range int(length * rate) {
			if j := int(at*rate) + i; j < len(l) {
				x := v(float64(i) / rate)
				l[j] += x * left
				r[j] += x * right
			}
		}
	}
	chords := [][]float64{{220, 261.63, 329.63}, {174.61, 220, 261.63}, {196, 246.94, 293.66}}
	for n := 0; float64(n)*0.5 < long; n++ {
		at, chord := float64(n)*0.5, chords[n/4%3]
		put(at, 0.2, func(t float64) float64 { return 0.4 * math.Sin(2*math.Pi*55*t) * math.Exp(-t*18) }, 1, 1)
		for _, hz := range chord {
			put(at, 0.5, func(t float64) float64 {
				x := 0.0
				for k := 1.0; k < 9; k++ {
					x += math.Sin(2*math.Pi*hz*k*t) / k
				}
				return 0.05 * x * math.Exp(-t*5)
			}, 1, 0.8)
		}
	}
	if from < 0 {
		return
	}
	vowels := [][2]float64{{750, 1200}, {300, 2300}, {450, 900}, {500, 1800}}
	for at, n := from, 0; at < long; n++ {
		note, length, v := 220*math.Pow(2, float64(rnd.Intn(8))/12), 0.35+0.3*rnd.Float64(), vowels[rnd.Intn(4)]
		phase := 0.0
		put(at, length, func(t float64) float64 {
			hz := note * (1 - 0.09*math.Exp(-t*14) + 0.018*math.Sin(2*math.Pi*5.5*t))
			phase += 2 * math.Pi * hz / rate
			x := 0.0
			for k := 1.0; k*hz < 4500; k++ {
				near := func(f float64) float64 { return math.Exp(-math.Pow((k*hz-f)/160, 2)) }
				x += math.Sin(k*phase) * (0.15/k + near(v[0]) + 0.6*near(v[1]))
			}
			return 0.16 * x * min(1, t*30, (length-t)*30)
		}, 1, 1)
		at += length
		if n%6 == 5 {
			at += 0.5
		}
	}
	return
}

func TestSinging(t *testing.T) {
	for _, from := range []float64{5, 12.5, 21} {
		if at := firstWords(voiceSigns(sung(60, from))); math.Abs(at-from) > 1 {
			t.Errorf("the voice comes at %v s: heard at %.2f", from, at)
		}
	}
	if at := firstWords(voiceSigns(sung(60, -1))); at >= 0 {
		t.Errorf("nobody sings: a voice was heard at %.2f", at)
	}
	if at := firstWords(voiceSigns(sung(2, -1))); at >= 0 {
		t.Errorf("two seconds are not enough: %.2f", at)
	}
	if at := firstWords(voiceSigns(nil, nil)); at >= 0 {
		t.Errorf("nothing at all: %.2f", at)
	}
}
