package xray

import (
	"math"
	"slices"

	"openregia/internal/fourier"
)

const (
	size  = 2048
	bins  = 5    // frequencies in a band: about 110 Hz
	looks = 6000 // at most, spread over the track: a show of three hours takes as long as a song
	least = 400  // with fewer there is too little to judge
)

// spectrum keeps how loud each band was at each moment, in decibels below the loudest sound there can be.
type spectrum struct {
	every int // samples between two looks
	wait  int
	buf   []complex128
	n     int
	win   []float64
	rows  [][]uint8
	hz    float64 // width of a band
}

func newSpectrum(rate int, length float64) *spectrum {
	s := &spectrum{buf: make([]complex128, size), win: fourier.Hann(size), hz: float64(rate) / size * bins}
	s.every = max(size, int(length*float64(rate)/looks))
	return s
}

// add takes one sample of the two channels: both fit in one transform.
func (s *spectrum) add(l, r float64) {
	if s.wait > 0 {
		s.wait--
		return
	}
	s.buf[s.n] = complex(l*s.win[s.n], r*s.win[s.n])
	if s.n++; s.n < size {
		return
	}
	s.n, s.wait = 0, s.every-size
	fourier.Transform(s.buf)
	row := make([]uint8, size/2/bins)
	for b := range row {
		p := 0.0
		for k := b*bins + 1; k <= b*bins+bins; k++ {
			p += fourier.Power(s.buf[k]) + fourier.Power(s.buf[(size-k)%size])
		}
		row[b] = uint8(min(255, max(0, -20*math.Log10(math.Sqrt(p)/(size/2)+1e-13))))
	}
	s.rows = append(s.rows, row)
}

var power = func() (t [256]float64) {
	for i := range t {
		t[i] = math.Pow(10, -float64(i)/10)
	}
	return
}()

// edge is where the sound stops all at once, as if cut with a knife.
type edge struct {
	khz   float64
	sharp float64 // how deep the fall is, in decibels
	level float64 // of what there is just before it, in decibels: near the noise floor nothing can be told
	same  float64 // in how much of the track it stays where it is, from 0 to 1
}

// cut looks for the edge. Encoders throw away everything above a point that depends on the quality they were asked for, and
// saving the file again at a higher one does not bring it back.
func (s *spectrum) cut() edge {
	if len(s.rows) < least {
		return edge{}
	}
	loud := make([]float64, len(s.rows))
	for i, r := range s.rows {
		for _, v := range r[int(1000/s.hz):int(5000/s.hz)] {
			loud[i] += power[v]
		}
	}
	floor := rank(loud, 40)
	e := s.edgeIn(0, len(s.rows), loud, floor)
	if e.sharp < 15 {
		return e
	}
	parts, same := 0, 0
	for p := range 8 {
		x := s.edgeIn(len(s.rows)*p/8, len(s.rows)*(p+1)/8, loud, floor)
		if x.khz == 0 {
			continue
		}
		if parts++; x.sharp > 12 && math.Abs(x.khz-e.khz) < 0.35 {
			same++
		}
	}
	e.same = float64(same) / float64(max(parts, 1))
	return e
}

func (s *spectrum) edgeIn(from, to int, loud []float64, floor float64) edge {
	sum, n := make([]float64, len(s.rows[0])), 0
	for i := from; i < to; i++ {
		if loud[i] > floor {
			n++
			for b, v := range s.rows[i] {
				sum[b] += power[v]
			}
		}
	}
	if n < 10 {
		return edge{}
	}
	for b := range sum {
		sum[b] = 10 * math.Log10(sum[b]/float64(n)+1e-13)
	}
	k := func(hz float64) int { return int(math.Round(hz / s.hz)) }
	best := edge{khz: 1}
	for i := k(9000); i <= min(k(20600), len(sum)-k(1150)); i++ {
		near := sum[i-k(1000) : i-k(150)]
		before := rank(near, 30)
		falling := max(0, rank(sum[i-k(2600):i-k(1400)], 50)-rank(near, 50)) // music fades out by itself up there: it does not count
		if d := before - rank(sum[i+k(250):i+k(1100)], 80) - falling; d > best.sharp {
			best = edge{khz: float64(i) * s.hz / 1000, sharp: d, level: before}
		}
	}
	return best
}

// rank is the value under which there is that percentage of the list.
func rank(l []float64, percent float64) float64 {
	s := slices.Sorted(slices.Values(l))
	if len(s) == 0 {
		return 0
	}
	at := percent / 100 * float64(len(s)-1)
	i := int(at)
	return s[i] + (s[min(i+1, len(s)-1)]-s[i])*(at-float64(i))
}
