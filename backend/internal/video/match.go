package video

import (
	"math"
	"math/cmplx"

	"openregia/internal/fourier"
)

// find tells where the piece is inside the longer sound, in samples, and how sure it is from 0 to 1.
// Volume does not matter, so it also works after loudness and processing.
func find(piece, sound []float32) (at int, score float64) {
	n := len(piece)
	if n == 0 || len(sound) < n {
		return 0, 0
	}
	var own, energy float64
	for _, v := range piece {
		own += float64(v) * float64(v)
	}
	for _, v := range sound[:n] {
		energy += float64(v) * float64(v)
	}
	if own/float64(n) < 1e-6 { // silence matches everything
		return 0, 0
	}
	dots := slide(piece, sound)
	for i := 0; ; i++ {
		if energy > 1e-6 {
			if c := dots[i] / math.Sqrt(own*energy); c > score {
				at, score = i, c
			}
		}
		if i+n >= len(sound) {
			return at, score
		}
		energy += float64(sound[i+n])*float64(sound[i+n]) - float64(sound[i])*float64(sound[i])
	}
}

// slide multiplies the piece by every part of the sound. Through the frequencies it takes a hundredth of the time.
func slide(piece, sound []float32) []float64 {
	size := 1
	for size < len(sound)+len(piece) {
		size <<= 1
	}
	a, b := make([]complex128, size), make([]complex128, size)
	for i, v := range sound {
		a[i] = complex(float64(v), 0)
	}
	for i, v := range piece {
		b[i] = complex(float64(v), 0)
	}
	fourier.Transform(a)
	fourier.Transform(b)
	for i := range a {
		a[i] = cmplx.Conj(a[i] * cmplx.Conj(b[i]))
	}
	fourier.Transform(a) // of the conjugate: it is the way back
	out := make([]float64, len(sound)-len(piece)+1)
	for i := range out {
		out[i] = real(a[i]) / float64(size)
	}
	return out
}

// slower averages stereo sound at 48 kHz down to mono at 4 kHz. What is not enough for one more sample waits for the
// next piece: leaving it out would make the sound run faster than it is.
type slower struct{ sum, n int }
