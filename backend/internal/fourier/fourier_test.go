package fourier

import (
	"math"
	"math/cmplx"
	"testing"
)

func TestTransform(t *testing.T) {
	for _, n := range []int{2, 8, 512} {
		a := make([]complex128, n)
		for i := range a {
			a[i] = complex(math.Sin(float64(i*i)), 0)
		}
		want := make([]complex128, n)
		for k := range want {
			for i, v := range a {
				want[k] += v * cmplx.Rect(1, -2*math.Pi*float64(i*k%n)/float64(n))
			}
		}
		Transform(a)
		for k := range a {
			if cmplx.Abs(a[k]-want[k]) > 1e-9 {
				t.Fatalf("%d points, frequency %d: %v, not %v", n, k, a[k], want[k])
			}
		}
	}
}
