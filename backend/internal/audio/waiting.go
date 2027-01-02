package audio

import (
	"encoding/binary"
	"math"
	"math/rand"
)

// Waiting is the music for when a station cannot be heard for a moment, and has not chosen any: a minute and a half, calm, made here
// by nobody but this program. Its end goes on into its beginning, so that it can be played round and round. Stereo, 44.1 kHz, 16 bits.
func Waiting() []byte {
	const (
		sr   = 44100
		beat = 36750 // samples: 72 a minute
		bar  = 4 * beat
		bars = 28
		all  = bar * bars
	)
	L, R := make([]float64, all), make([]float64, all)
	// What is still sounding at the end is heard at the beginning.
	put := func(at, n int, pan, vol float64, f func(x float64) float64) {
		l, r := math.Cos(pan*math.Pi/2)*vol, math.Sin(pan*math.Pi/2)*vol
		for i := range n {
			v := f(float64(i) / sr)
			k := (at + i) % all
			L[k] += v * l
			R[k] += v * r
		}
	}
	hz := func(note int) float64 { return 440 * math.Pow(2, float64(note-69)/12) }
	pad := func(at int, note int, pan, vol float64) {
		const long = bar + bar/2
		f := hz(note)
		put(at, long, pan, vol, func(x float64) float64 {
			t := x / (float64(long) / sr)
			env := math.Pow(math.Sin(math.Pi*t), 1.3)
			slow := 1 + 0.0016*math.Sin(2*math.Pi*0.23*x+pan*5)
			p := 2 * math.Pi * f * x
			return env * (math.Sin(p*slow) + math.Sin(p*1.003) + 0.22*math.Sin(2*p*0.9985) + 0.06*math.Sin(3*p))
		})
	}
	keys := func(at int, note int, pan, vol float64) { // as an electric piano, far away
		f := hz(note)
		put(at, int(3.2*sr), pan, vol, func(x float64) float64 {
			p := 2 * math.Pi * f * x
			env := min(x/0.006, 1) * math.Exp(-1.5*x) * min((3.2-x)/0.4, 1)
			return env * math.Sin(p+(0.9*math.Exp(-5*x)+0.12)*math.Sin(p)+0.25*math.Exp(-14*x)*math.Sin(7*p))
		})
	}
	bass := func(at int, note, beats int, vol float64) {
		f, long := hz(note), float64(beats)*beat/sr
		put(at, beats*beat, 0.5, vol, func(x float64) float64 {
			p := 2 * math.Pi * f * x
			return min(x/0.03, 1) * min((long-x)/0.12, 1) * math.Exp(-0.35*x) * (math.Sin(p) + 0.2*math.Sin(2*p))
		})
	}
	// Four chords, and four more in the middle. The first note is the bass.
	first := [][]int{{41, 57, 60, 64, 67}, {38, 57, 60, 65, 64}, {34, 58, 62, 65, 69}, {36, 58, 60, 65, 67}}
	middle := [][]int{{43, 58, 62, 65, 69}, {45, 60, 64, 67, 72}, {34, 58, 62, 65, 72}, {36, 58, 62, 64, 67}}
	parts := [][][]int{first, first, middle, first, middle, first, first}
	melody := rand.New(rand.NewSource(7))
	for n := range bars {
		at, ch := n*bar, parts[n/4][n%4]
		for i, note := range ch[1:] {
			pad(at-bar/4+all, note, 0.2+0.2*float64(i), 0.05)
		}
		bass(at, ch[0], 3, 0.17)
		bass(at+3*beat, ch[0], 1, 0.11)
		for i, k := range []int{1, 2, 3, 4, 3, 2} { // the chord, a note at a time
			if n/4 == 3 && i%2 == 1 { // it breathes halfway through
				continue
			}
			keys(at+i*beat/2+beat/2, ch[k], 0.35+0.06*float64(i), 0.055+0.012*float64(i%2))
		}
		if n%2 == 1 && n/4 != 3 { // and something above, now and then
			a, b := ch[1+melody.Intn(4)]+12, ch[1+melody.Intn(4)]+12
			keys(at+2*beat, a, 0.68, 0.06)
			keys(at+3*beat+beat/2, b, 0.3, 0.045)
		}
	}
	// A room around it: each side hears the other one a little later, more and more quietly.
	wetL, wetR := make([]float64, all), make([]float64, all)
	for i, d := range []int{1423, 2791, 4517, 7919, 13229, 27563, 41341} {
		g := 0.26 * math.Pow(0.72, float64(i))
		for k := range all {
			from := k - d
			if from < 0 {
				from += all
			}
			wetL[k] += g * R[from]
			wetR[k] += g * L[from]
		}
	}
	top := 0.0
	for k := range all {
		L[k] += wetL[k]
		R[k] += wetR[k]
		top = max(top, math.Abs(L[k]), math.Abs(R[k]))
	}
	out := make([]byte, 0, all*4)
	for k := range all {
		for _, v := range []float64{L[k], R[k]} {
			out = binary.LittleEndian.AppendUint16(out, uint16(int16(math.Round(v/top*0.5*32767))))
		}
	}
	return out
}
