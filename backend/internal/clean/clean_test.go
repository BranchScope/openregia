package clean

import (
	"context"
	"encoding/binary"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

// babble is a made-up voice: notes that slide, with breaks as between words.
func babble(seed uint64, rate, n int, loud float64) []float64 {
	r, out := rand.New(rand.NewPCG(seed, 7)), make([]float64, n)
	for at := 0; at < n; {
		long, hz, up := rate/10+r.IntN(rate/4), 110+r.Float64()*120, r.Float64()*60-30
		tone, ph := 2+r.Float64()*12, 0.0
		for i := range min(long, n-at) {
			x := float64(i) / float64(long)
			ph += 2 * math.Pi * (hz + up*x) / float64(rate)
			for k := 1.0; k < 22; k++ {
				out[at+i] += loud * math.Sin(k*ph) * math.Exp(-math.Abs(k-tone)/3) * math.Sin(math.Pi*x)
			}
		}
		at += long + rate/25 + r.IntN(rate/8)
	}
	return out
}

func tape(t *testing.T, x []float64) *small {
	f, err := os.CreateTemp(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	b := make([]byte, 0, len(x)*2)
	for _, v := range x {
		b = binary.LittleEndian.AppendUint16(b, uint16(int16(max(-1, min(1, v))*32767)))
	}
	if _, err := f.Write(b); err != nil {
		t.Fatal(err)
	}
	return &small{f, len(x)}
}

// Somebody talks for a minute, and is on air only for some of it, later than on their tape and under music.
func TestPlace(t *testing.T) {
	const n = 60 * smallRate
	said, music, r := babble(1, smallRate, n, 0.2), make([]float64, n), rand.New(rand.NewPCG(3, 3))
	for i := range music {
		s := float64(i) / smallRate
		music[i] = 0.1*math.Sin(2*math.Pi*220*s) + 0.1*math.Sin(2*math.Pi*331*s*(1+0.0001*s)) + 0.02*(r.Float64()*2-1)
	}
	onAir := func(s float64) bool { return s > 10 && s < 25 || s > 40 && s < 52 }
	for _, late := range []int{smallRate / 4, 3 * smallRate, -smallRate / 2, 20 * smallRate} {
		mix := make([]float64, n+max(late, 0))
		for i := range mix {
			mix[i] = music[i%n]
			if k := i - late; k >= 0 && k < n && onAir(float64(k)/smallRate) {
				mix[i] += 0.5 * said[k]
			}
		}
		frames := len(mix) * 4 / hop
		v := &voice{}
		if !v.place(context.Background(), tape(t, mix), tape(t, said), frames, func(float64) {}) {
			t.Errorf("%d: not found", late)
			continue
		}
		wrong := 0
		for f, on := range v.on {
			s := float64(f*hop+size/2)/rate - float64(late)/smallRate
			near := slices.ContainsFunc([]float64{10, 25, 40, 52}, func(e float64) bool { return math.Abs(s-e) < 0.5 })
			if !near && on != onAir(s) {
				wrong++
			}
			if on && onAir(s) && !near && abs(v.lag[f]-late*4) > 12 {
				t.Fatalf("%d: at %.1f s it is %d samples late", late, s, v.lag[f])
			}
		}
		if wrong > 0 {
			t.Errorf("%d: %d frames wrong of %d", late, wrong, frames)
		}
		if v.gain < 0.45 || v.gain > 0.55 {
			t.Errorf("%d: gain %.2f", late, v.gain)
		}
	}
	if v := (&voice{}); v.place(context.Background(), tape(t, music), tape(t, said), n*4/hop, func(float64) {}) {
		t.Error("somebody who was never on air was found")
	}
	if v := (&voice{}); v.place(context.Background(), tape(t, music), tape(t, make([]float64, n)), n*4/hop, func(float64) {}) {
		t.Error("silence was found")
	}
}

func TestHold(t *testing.T) {
	l := make([]bool, 30)
	l[3] = true // a click
	for i := 10; i < 15; i++ {
		l[i] = true
	}
	for i, v := range hold(l, 3, 2, 4) {
		if v != (i >= 8 && i < 19) {
			t.Error(i, v)
		}
	}
}

func TestEven(t *testing.T) {
	l, on := make([]float64, 60*second), make([]bool, 60*second)
	for k := range l {
		l[k], on[k] = -30, k%3 > 0
		if k > 30*second {
			l[k] = -16
		}
		if !on[k] {
			l[k] = -70
		}
	}
	g := even(l, on, 6*second, -20, -20, 20)
	if a, b := g[15*second], g[50*second]; math.Abs(a-10) > 1.5 || math.Abs(b+4) > 1 {
		t.Error(a, b)
	}
	if g := even(l, make([]bool, len(l)), 6*second, -20, -20, 20); math.Abs(g[100]) > 0.1 {
		t.Error("nobody talks, and it moves:", g[100])
	}
}

func TestQuiet(t *testing.T) {
	r, q := rand.New(rand.NewPCG(1, 1)), &quiet{}
	for k := range 20 * second {
		p := make([]float64, bins)
		for i := range p {
			if p[i] = 0.01 * r.ExpFloat64(); k%60 > 15 && k/second != 13 { // a voice over a hiss
				p[i] += 5
			}
			if k < 3*second { // a closed line
				p[i] = 0
			}
			if d := k - 14*second; d >= 0 && d < second/2 { // it fades into silence for a moment
				p[i] *= math.Pow(0.5, float64(d))
			}
		}
		q.add(p)
	}
	for s, n := range q.done(4, 1.6) {
		for b, v := range n {
			if s > 8 && (v < 0.003 || v > 0.03) {
				t.Fatalf("second %d, band %d: %.4f", s, b, v)
			}
		}
	}
}

func wav(t *testing.T, file string, x []float64) {
	b := make([]byte, 0, len(x)*2)
	for _, v := range x {
		b = binary.LittleEndian.AppendUint16(b, uint16(int16(max(-1, min(1, v))*32767)))
	}
	cmd := exec.Command("ffmpeg", "-v", "error", "-f", "s16le", "-ar", "44100", "-ac", "1", "-i", "-", "-y", file)
	in, err := cmd.StdinPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		t.Fatal(err)
	}
	in.Write(b)
	in.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
}

// The whole of it, with two voices: one loud, one faint, and a hiss.
func TestRun(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg here")
	}
	const n = 40 * rate
	dir, r := t.TempDir(), rand.New(rand.NewPCG(5, 5))
	a, b, mix := babble(11, rate, n, 0.15), babble(12, rate, n, 0.03), make([]float64, n)
	for i := range mix {
		if s := i / rate; s%20 < 10 || s%20 > 17 {
			b[i] = 0
		}
		if s := i / rate; s%20 > 8 {
			a[i] = 0
		}
		a[i] += 0.002 * r.NormFloat64()
		b[i] += 0.002 * r.NormFloat64()
		mix[i] = a[i] + b[i]
	}
	j := Job{Mix: dir + "/mix.wav", Voices: []string{dir + "/a.wav", dir + "/b.wav"}, Length: n / rate, Out: dir + "/out.wav", Encoder: []string{"-c:a", "pcm_s16le"}, Dir: dir}
	wav(t, j.Mix, mix)
	wav(t, j.Voices[0], a)
	wav(t, j.Voices[1], b)
	rep, err := Run(context.Background(), j, func(float64) {})
	if err != nil || rep.Way != "voices" || rep.Used != 2 {
		t.Fatal(rep, err)
	}
	raw, err := exec.Command("ffmpeg", "-v", "error", "-i", j.Out, "-ac", "1", "-f", "s16le", "-").Output()
	if err != nil || abs(len(raw)/2-n) > rate/20 {
		t.Fatal(len(raw)/2, err)
	}
	loud := func(from, to float64) float64 {
		p := 0.0
		for i := int(from * rate); i < int(to*rate); i++ {
			v := float64(int16(binary.LittleEndian.Uint16(raw[i*2:]))) / 32768
			p += v * v
		}
		return dB(p / ((to - from) * rate))
	}
	one, two, none := loud(22, 27), loud(31, 36), loud(18.5, 19.5)
	t.Logf("voices %.1f and %.1f dB, in between %.1f", one, two, none)
	if math.Abs(one-two) > 3 || none > one-40 {
		t.Error("not even, or not quiet")
	}
	if l, _ := filepath.Glob(dir + "/*"); len(l) != 5 { // the encoder leaves its notes
		t.Error("something was left behind:", l)
	}
}
