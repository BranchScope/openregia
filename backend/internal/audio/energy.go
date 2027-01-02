package audio

import (
	"context"
	"math"
	"math/cmplx"
	"slices"

	"openregia/internal/fourier"
)

// Listen reads a track once and tells how charged it sounds, from 0 (a lullaby) to 100 (as loud and busy as it gets), and, for
// whoever asks, its tempo. A track without a beat has an energy all the same: the error is about the tempo only.
func Listen(ctx context.Context, p string, from, to float64, tempo bool) (energy float64, t *Tempo, err error) {
	pcm, err := samples(ctx, p)
	if err != nil {
		return -1, nil, err
	}
	if tempo {
		t, err = tempoOf(pcm, from, to)
	}
	if long := float64(len(pcm)) / beatRate; to <= from || to > long {
		from, to = min(from, long), long
	}
	return energyOf(pcm[int(from*beatRate):int(to*beatRate)]), t, err
}

// energyOf looks at three things that do not depend on how high the volume of the file is: how little it breathes between loud
// and quiet, how much happens every second, and how bright it is. A voice and a guitar are low in all three, a crowded dance
// floor is high.
func energyOf(pcm []float64) float64 {
	const size, hop = 1024, 512
	n := (len(pcm) - size) / hop
	if n < 20 {
		return -1
	}
	loud := make([]float64, n)
	for i := range loud {
		s := 0.0
		for _, v := range pcm[i*hop : i*hop+size] {
			s += v * v
		}
		loud[i] = 10 * math.Log10(s/size+1e-12)
	}
	sorted := slices.Sorted(slices.Values(loud))
	top := sorted[n*95/100]
	if top < -65 { // nothing in there
		return -1
	}
	gain := math.Pow(10, (-15-top)/20) // as if they were all recorded at the same volume
	win, buf := fourier.Hann(size), make([]complex128, size)
	last, now := make([]float64, size/2), make([]float64, size/2)
	var full, busy, bright float64
	heard := 0
	for i := range n {
		full += max(loud[i]-top, -30)
		for j := range size {
			buf[j] = complex(pcm[i*hop+j]*win[j]*gain, 0)
		}
		fourier.Transform(buf)
		all, high, more := 0.0, 0.0, 0.0
		for k := 1; k < size/2; k++ {
			a := cmplx.Abs(buf[k])
			if all += a * a; k > 170 { // 1800 Hz
				high += a * a
			}
			if now[k] = math.Log1p(a); i > 0 {
				more += max(0, now[k]-last[k])
			}
		}
		last, now = now, last
		busy += more / (size / 2)
		if loud[i] > top-30 {
			bright += max(10*math.Log10(high/all+1e-9), -45)
			heard++
		}
	}
	full, busy, bright = full/float64(n), busy/float64(n), bright/float64(max(heard, 1))
	score := func(v, middle, wide float64) float64 { return 1 / (1 + math.Exp((middle-v)/wide)) }
	busy = score(busy, 0.09, 0.03)
	return 100 * (0.45*busy + 0.3*busy*score(full, -6, 2) + 0.25*score(bright, -19, 5)) // one long note is full too, but it is calm
}
