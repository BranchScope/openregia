// Package fourier tells which frequencies are in a sound.
package fourier

import (
	"math"
	"math/cmplx"
	"sync"
)

// Hann is the usual window: a piece of sound fades in and out, so its ends don't look like a noise.
func Hann(n int) []float64 {
	w := make([]float64, n)
	for i := range w {
		w[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(n))
	}
	return w
}

// Transform works in place; the length is a power of two.
func Transform(a []complex128) {
	n := len(a)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		if j ^= bit; i < j {
			a[i], a[j] = a[j], a[i]
		}
	}
	turns := turnsOf(n)
	for size := 2; size <= n; size <<= 1 {
		half, every := size/2, n/size
		for i := 0; i < n; i += size {
			lo, hi := a[i:i+half:i+half], a[i+half:i+size:i+size]
			for k := range lo {
				u, v := lo[k], hi[k]*turns[k*every]
				lo[k], hi[k] = u+v, u-v
			}
		}
	}
}

// Power is how strong a frequency is, squared: finding the strongest one does not take the root.
func Power(v complex128) float64 { return real(v)*real(v) + imag(v)*imag(v) }

var known sync.Map // the angles of every step, worked out once for each length

func turnsOf(n int) []complex128 {
	if t, ok := known.Load(n); ok {
		return t.([]complex128)
	}
	t := make([]complex128, n/2)
	for i := range t {
		t[i] = cmplx.Rect(1, -2*math.Pi*float64(i)/float64(n))
	}
	known.Store(n, t)
	return t
}
