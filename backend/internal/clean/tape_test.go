package clean

import (
	"context"
	"encoding/binary"
	"math"
	"math/rand/v2"
	"os/exec"
	"slices"
	"testing"
)

// chords are notes that stay, as music does.
func chords(n int, loud float64) []float64 {
	out := make([]float64, n)
	for i := range out {
		s := float64(i) / rate
		root := []float64{220, 174.6, 261.6, 196}[int(s/2)%4]
		for k, r := range []float64{1, 1.25, 1.5, 2} {
			out[i] += loud * math.Sin(2*math.Pi*root*r*s+float64(k)) * (0.6 + 0.4*math.Exp(-math.Mod(s, 0.5)*6))
		}
	}
	return out
}

func TestSpeed(t *testing.T) {
	h := func(hz, from, to float64) Hum { return Hum{Hz: hz, From: from, To: to, lines: make([]line, 4)} }
	for _, c := range []struct {
		l    []Hum
		want float64
	}{
		{nil, 0},
		{[]Hum{h(50, 0, 600)}, 0},
		{[]Hum{h(51.5, 0, 600)}, 1.03},
		{[]Hum{h(50, 0, 600), h(51.5, 0, 600)}, 1.03}, // the second is of who copied it
		{[]Hum{h(57.72, 0, 600)}, 0.962},
		{[]Hum{h(51.5, 0, 600), h(50.6, 600, 1200)}, 0}, // it changes
		{[]Hum{h(51.5, 0, 100)}, 0},                     // only for a while
		{[]Hum{h(50.1, 0, 600)}, 0},
	} {
		if got := speedOf(c.l, 600*float64(max(1, len(c.l)/2))); math.Abs(got-c.want) > 0.001 {
			t.Errorf("%v: %.4f, not %.4f", c.l, got, c.want)
		}
	}
}

func TestNotch(t *testing.T) {
	f := newNotch(50, 1)
	level := func(hz float64) float64 {
		e := 0.0
		for i := range 6 * rate {
			y := f.pass(complex(math.Sin(2*math.Pi*hz*float64(i)/rate), 0))
			if i > 4*rate {
				e += real(y) * real(y) / rate
			}
		}
		return dB(e)
	}
	if a, b := level(50), level(60); a > -40 || math.Abs(b) > 0.3 {
		t.Error(a, b)
	}
}

// A click goes, and what was under it comes back. A note that begins at once and a voice are left alone.
func TestNeedle(t *testing.T) {
	const n = 20 * hop
	x := babble(3, rate, n, 0.1)
	for i := n / 2; i < n; i++ { // a drum
		x[i] += 0.3 * math.Exp(-float64(i-n/2)/2000) * math.Sin(float64(i-n/2)*0.3)
	}
	dirty := slices.Clone(x)
	at := []int{3000, 9000, 16000}
	for _, a := range at {
		for k := range 30 {
			dirty[a+k] += 0.5 * math.Exp(-float64(k)/8)
		}
	}
	d, found := &needle{}, 0
	var out []float64
	for k := range n/hop + needleLate {
		in := make([]complex128, hop)
		for i := range in {
			if j := k*hop + i; j < n {
				in[i] = complex(0, dirty[j])
			}
		}
		d.mend(in, true)
		if k >= needleLate {
			for _, v := range in {
				out = append(out, imag(v))
			}
		}
	}
	c := &needle{}
	for k := range n/hop + 1 {
		in := make([]float64, hop)
		if k < n/hop {
			copy(in, dirty[k*hop:])
		}
		found += c.count(in)
	}
	if found < len(at) || found > len(at)+1 {
		t.Errorf("%d clicks, not %d", found, len(at))
	}
	for i, v := range out {
		if math.Abs(v-x[i]) > 0.12 {
			t.Fatalf("sample %d: %.3f, not %.3f", i, v, x[i])
		}
	}
}

// Everything that can be wrong in a tape, one thing at a time and all together.
func TestMend(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg here")
	}
	const n = 100 * rate
	base, r := make([]float64, n), rand.New(rand.NewPCG(5, 5))
	copy(base[:40*rate], babble(21, rate, 40*rate, 0.12))
	copy(base[40*rate:70*rate], chords(30*rate, 0.08))
	copy(base[70*rate:], babble(22, rate, 30*rate, 0.12))
	for i := range base {
		base[i] += 0.0002 * r.NormFloat64()
	}
	for _, c := range []struct {
		name                          string
		hum, hiss, clicks, side, fast bool
	}{{name: "nothing"}, {name: "hum", hum: true}, {name: "hiss", hiss: true}, {name: "clicks", clicks: true}, {name: "sides", side: true}, {"all", true, true, true, true, true}} {
		l, rr := slices.Clone(base), slices.Clone(base)
		for i := range l {
			a := 0.0
			if c.hum {
				for k := 1.0; k < 6; k++ {
					a += 0.008 / k * math.Sin(2*math.Pi*50*k*float64(i)/rate)
				}
			}
			if c.hiss {
				a += 0.004 * r.NormFloat64()
			}
			if c.clicks && i%(rate*3/2) < 20 {
				a += 0.4 * math.Exp(-float64(i%(rate*3/2))/6)
			}
			l[i], rr[i] = l[i]+a, rr[i]+a
			if c.side {
				l[i], rr[i] = l[i]*1.2, rr[i]*0.8
			}
		}
		b := make([]byte, 0, 4*n)
		for i := range l {
			b = binary.LittleEndian.AppendUint16(b, uint16(int16(max(-1, min(1, l[i]))*32767)))
			b = binary.LittleEndian.AppendUint16(b, uint16(int16(max(-1, min(1, rr[i]))*32767)))
		}
		dir, hz, long := t.TempDir(), "44100", 100.0
		if c.fast {
			hz, long = "45423", 100/1.03
		}
		in := exec.Command("ffmpeg", "-v", "error", "-f", "s16le", "-ar", hz, "-ac", "2", "-i", "-", "-ar", "44100", dir+"/in.wav")
		p, err := in.StdinPipe()
		if err == nil {
			err = in.Start()
		}
		if err != nil {
			t.Fatal(err)
		}
		p.Write(b)
		p.Close()
		if err := in.Wait(); err != nil {
			t.Fatal(err)
		}
		m, err := Mend(context.Background(), Tape{In: dir + "/in.wav", Out: dir + "/out.wav", Dir: dir, Length: long, Encoder: []string{"-c:a", "pcm_s16le"}}, func(float64) {})
		if err != nil {
			t.Fatal(c.name, err)
		}
		f := m.Faults
		if (len(f.Hum) == 1) != c.hum || (f.Hiss > 0) != c.hiss || (f.Clicks > 30) != c.clicks || (math.Abs(f.Sides-3.5) < 0.2) != c.side || (math.Abs(f.Speed-1.03) < 0.001) != c.fast {
			t.Errorf("%s: %+v", c.name, f)
		}
		if math.Abs(m.Length-100) > 0.2 {
			t.Errorf("%s: %.1f seconds", c.name, m.Length)
		}
		if len(m.Parts) != 3 || m.Parts[1].Kind != "music" || math.Abs(m.Parts[1].From-40) > 2 || math.Abs(m.Parts[1].To-70) > 2 || m.Parts[0].Kind != "talk" || m.Parts[2].Kind != "talk" {
			t.Errorf("%s: %+v", c.name, m.Parts)
		}
	}
}
