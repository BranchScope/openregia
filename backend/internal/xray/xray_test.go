package xray

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"openregia/internal/fourier"
)

const rate = 44100

// music is not music, but it is loud and quiet, low and high like it: noise that goes down with the frequency, louder on each
// beat, up to where top says.
func music(seconds int, top float64, seed uint64) []float64 {
	rng := rand.New(rand.NewPCG(seed, 1))
	const n = 4096
	total := seconds * rate
	out, win := make([]float64, total+n), fourier.Hann(n)
	for at := 0; at < total; at += n / 2 {
		b := make([]complex128, n)
		for k := 4; k < n/2; k++ {
			hz := float64(k) * rate / n
			if hz > top {
				break
			}
			a := 1 / (1 + hz/400) * math.Abs(rng.NormFloat64())
			p := rng.Float64() * 2 * math.Pi
			b[k] = complex(a*math.Cos(p), a*math.Sin(p))
			b[n-k] = complex(real(b[k]), -imag(b[k]))
		}
		fourier.Transform(b)
		for i := range b {
			out[at+i] += real(b[i]) * win[i]
		}
	}
	peak := 0.0
	for i := range out {
		out[i] *= 0.25 + 0.75*math.Exp(-float64(i%(rate/2))/(rate/8))
		peak = max(peak, math.Abs(out[i]))
	}
	for i := range out {
		out[i] *= 0.9 / peak
	}
	return out[:total]
}

func stereo(l, r []float64) []float32 {
	out := make([]float32, 0, len(l)*2)
	for i := range l {
		out = append(out, float32(l[i]), float32(r[i]))
	}
	return out
}

func times(l []float64, by float64) []float64 {
	out := make([]float64, len(l))
	for i, v := range l {
		out[i] = v * by
	}
	return out
}

func fadeOut(l []float64) []float64 {
	out := slices.Clone(l)
	for i := range 3 * rate {
		out[len(out)-1-i] *= float64(i) / (3 * rate)
	}
	return out
}

func find(f File, pcm []float32, says float64, errors ...float64) []Fault {
	f.Rate, f.Channels = rate, 2
	f.Length = float64(len(pcm)/2) / rate
	s := New(f)
	for part := range slices.Chunk(pcm, 8192) {
		s.Add(part)
	}
	return s.End(says, errors)
}

func kinds(l []Fault) (out []string) {
	for _, f := range l {
		out = append(out, f.Kind)
	}
	return
}

func TestFaults(t *testing.T) {
	a, b := fadeOut(music(40, 22000, 1)), fadeOut(music(40, 22000, 2))
	low := fadeOut(music(40, 16000, 1))
	loud := times(a, 5)
	for i := range loud {
		loud[i] = min(1, max(-1, loud[i])) * 0.98
	}
	still := make([]float64, 15*rate)
	hole := slices.Concat(a, still, a)
	half := slices.Clone(b)
	for i := 5 * rate; i < len(half); i++ {
		half[i] = 0
	}
	flac, mp3 := File{Codec: "flac", Lossless: true, Kbps: 900}, File{Codec: "mp3", Kbps: 320}
	for _, x := range []struct {
		name   string
		f      File
		pcm    []float32
		says   float64
		errors []float64
		want   []string
	}{
		{"nothing wrong", flac, stereo(a, b), 40, nil, nil},
		{"the ends of a file are not damaged", mp3, stereo(a, b), 40, []float64{0, 0.2, 39}, nil},
		{"a flac made from a small file", flac, stereo(low, low), 40, nil, []string{Fake}},
		{"a 320 made from a small file", mp3, stereo(low, low), 40, nil, []string{Fake}},
		{"a small file that says so", File{Codec: "mp3", Kbps: 128}, stereo(low, low), 40, nil, nil},
		{"an encoder nobody measured", File{Codec: "mp2", Kbps: 384}, stereo(low, low), 40, nil, nil},
		{"distorted", flac, stereo(loud, loud), 40, nil, []string{Clipped}},
		{"distorted, then made quieter", flac, stereo(times(loud, 0.5), times(loud, 0.5)), 40, nil, []string{Clipped}},
		{"only the left channel", flac, stereo(a, make([]float64, len(a))), 40, nil, []string{OneSide}},
		{"the right channel dies", flac, stereo(a, half), 40, nil, []string{OneSide}},
		{"one against the other", flac, stereo(a, times(a, -1)), 40, nil, []string{Opposite}},
		{"a long silence", flac, stereo(hole, hole), 95, nil, []string{Silence}},
		{"cut", mp3, stereo(a[:30*rate], a[:30*rate]), 40, nil, []string{Short}},
		{"cut, and the file does not know", mp3, stereo(a[:30*rate+rate/50], a[:30*rate+rate/50]), 0, nil, []string{Abrupt}},
		{"damaged", mp3, stereo(a, b), 40, []float64{10, 10.1, 11, 25}, []string{Damaged}},
		{"empty", mp3, nil, 40, nil, []string{Broken}},
	} {
		got := find(x.f, x.pcm, x.says, x.errors...)
		if !slices.Equal(kinds(got), x.want) {
			t.Errorf("%s: %+v, not %v", x.name, got, x.want)
			continue
		}
		switch x.name {
		case "the right channel dies":
			if f := got[0]; f.Value != 2 || f.At < 4.5 || f.At > 5.5 {
				t.Errorf("%s: %+v", x.name, f)
			}
		case "a long silence":
			if f := got[0]; f.At < 38 || f.At > 40.3 || f.To < 54.7 || f.To > 55.3 {
				t.Errorf("%s: %+v", x.name, f)
			}
		case "damaged":
			if f := got[0]; f.At != 10 || f.Value != 2 || !slices.Equal(f.More, []float64{25}) {
				t.Errorf("%s: %+v", x.name, f)
			}
		case "a flac made from a small file":
			if got[0].Value != 128 {
				t.Errorf("%s: %+v", x.name, got[0])
			}
		}
	}
}

// A tone, or the square waves of a game of forty years ago, are flat by nature.
func TestTones(t *testing.T) {
	tone, game := make([]float64, 30*rate), make([]float64, 30*rate)
	for i := range tone {
		tone[i] = 0.9 * math.Sin(2*math.Pi*440*float64(i)/rate)
		v := 0.9 * math.Exp(-float64(i%(rate/4))/(rate/8))
		if math.Mod(float64(i)*330/rate, 1) < 0.5 {
			v = -v
		}
		game[i] = v
	}
	for name, l := range map[string][]float64{"tone": tone, "game": game} {
		if got := kinds(find(File{Codec: "flac", Lossless: true}, stereo(l, l), 0)); slices.Contains(got, Clipped) || slices.Contains(got, Fake) {
			t.Errorf("%s: %v", name, got)
		}
	}
}
