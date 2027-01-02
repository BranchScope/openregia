package clean

import (
	"math"

	"openregia/internal/fourier"
)

// A click is a moment that what comes before and after does not foresee, much shorter than anything that is played or said. It is
// found in what is left of the sound once each sample has been guessed from the ones before, and written again from what is around it.

const (
	guess      = 24  // samples that foresee the next one
	clickMost  = 200 // samples: 4.5 ms
	clickNear  = 880 // 20 ms: who talks makes the same little blow again and again
	needleLate = 2   // pieces between what comes in and what goes out
)

var guessWindow = fourier.Hann(2 * hop)

type needle struct {
	buf   []float64 // the last four pieces
	a     [guess + 1]float64
	left  []float64 // what was not foreseen
	tried [2 * hop]float64
}

// count says how many clicks there are, a piece late.
func (d *needle) count(x []float64) int { return d.push(x, false) }

// mend does the same for one side, and gives back the piece of some time ago without them.
func (d *needle) mend(x []complex128, right bool) {
	in := make([]float64, hop)
	for i, v := range x {
		if in[i] = real(v); right {
			in[i] = imag(v)
		}
	}
	d.push(in, true)
	for i := range x {
		if right {
			x[i] = complex(real(x[i]), d.buf[hop+i])
		} else {
			x[i] = complex(d.buf[hop+i], imag(x[i]))
		}
	}
}

func (d *needle) push(x []float64, fix bool) (n int) {
	if d.buf == nil {
		d.buf, d.left = make([]float64, 4*hop), make([]float64, 4*hop)
	}
	copy(d.buf, d.buf[hop:])
	copy(d.buf[3*hop:], x)
	const from, to = 2 * hop, 3 * hop
	if !d.learn(d.buf[from-hop/2 : to+hop/2]) {
		return 0
	}
	d.surprise(from, to)
	usual := d.usual(from, to)
	limit := max(9*usual, 0.0012)
	known := false
	for i := from; i < to; i++ {
		if math.Abs(d.left[i]) < limit {
			continue
		}
		if !known {
			d.surprise(from-clickNear-clickMost, from)
			d.surprise(to, min(len(d.left), to+clickNear+clickMost))
			known = true
		}
		b, peak, top := i, i, math.Abs(d.left[i])
		for k := i; k < min(b+13, len(d.left)) && b-i <= clickMost; k++ {
			if v := math.Abs(d.left[k]); v > 4*usual && v > top/30 {
				b = k
				if v > top {
					peak, top = k, v
				}
			}
		}
		a := peak
		for k := peak; k > a-4; k-- {
			if v := math.Abs(d.left[k]); v > 4*usual && v > top/8 { // it begins all at once
				a = k
			}
		}
		long := b - i
		i = b + 1
		if long > clickMost || !d.alone(a, b, top) {
			continue
		}
		n++
		if fix {
			d.write(a-1, b+1)
			d.surprise(a-1, min(b+guess+2, len(d.left)))
		}
	}
	return n
}

// alone tells a click from a voice and from a drum: nothing like it just before or after, and no sound that begins with it.
func (d *needle) alone(a, b int, top float64) bool {
	before, after, loud := 0.0, 0.0, 0.0
	from := max(0, a-clickNear)
	for _, v := range d.buf[from:a] {
		loud += v * v
	}
	if top < 0.3*math.Sqrt(loud/float64(max(1, a-from))) { // it is there, but nobody hears it
		return false
	}
	for k := from; k < a-60; k++ {
		if math.Abs(d.left[k]) > 0.4*top {
			return false
		}
	}
	end := min(len(d.left), b+clickNear)
	for k := b + 60; k < end; k++ {
		if math.Abs(d.left[k]) > 0.4*top {
			return false
		}
	}
	const few = 132 // 3 ms
	x, y := 0.0, 0.0
	for k := range few {
		i, j := max(0, a-8-k), min(end-1, b+8+k)
		before, after = before+math.Abs(d.left[i])/few, after+math.Abs(d.left[j])/few
		x, y = x+math.Abs(d.buf[i])/few, y+math.Abs(d.buf[j])/few
	}
	return after < 3*before+top/50 && y < 4*x+top/8
}

// learn finds how each sample follows from the ones before.
func (d *needle) learn(x []float64) bool {
	w := d.tried[:len(x)]
	for i, v := range x {
		w[i] = v * guessWindow[i]
	}
	var r [guess + 1]float64
	for k := range r {
		s := 0.0
		for i := k; i < len(w); i++ {
			s += w[i] * w[i-k]
		}
		r[k] = s
	}
	if r[0] < 1e-7 {
		return false
	}
	r[0] *= 1 + 1e-6
	d.a = [guess + 1]float64{1}
	e := r[0]
	for i := 1; i <= guess; i++ {
		k := r[i]
		for j := 1; j < i; j++ {
			k += d.a[j] * r[i-j]
		}
		k /= -e
		was := d.a
		for j := 1; j < i; j++ {
			d.a[j] = was[j] + k*was[i-j]
		}
		d.a[i] = k
		if e *= 1 - k*k; e <= 0 {
			return false
		}
	}
	return true
}

func (d *needle) surprise(from, to int) {
	for i := max(from, guess); i < to; i++ {
		x := d.buf[i-guess : i+1]
		s := 0.0
		for k, a := range &d.a {
			s += a * x[guess-k]
		}
		d.left[i] = s
	}
}

// usual is how big what is not foreseen normally is: the middle one of many averages, so that a click does not count.
func (d *needle) usual(from, to int) float64 {
	const n = 32
	var l [(hop + n - 1) / n]float64
	for i := range l {
		s := 0.0
		for _, v := range d.left[from+i*n : min(to, from+i*n+n)] {
			s += math.Abs(v)
		}
		l[i] = s / n
	}
	return share(l[:], 0.5) * 1.25
}

// write guesses the samples from a to b from those on both sides: the ones that leave the least surprise.
func (d *needle) write(a, b int) {
	b = min(b, len(d.buf)-guess-1)
	a = max(a, guess)
	m := b - a + 1
	if m < 1 {
		return
	}
	var c [guess + 1]float64 // how the guesses depend on each other
	for k := range c {
		for j := 0; j+k <= guess; j++ {
			c[k] += d.a[j] * d.a[j+k]
		}
	}
	c[0] *= 1 + 1e-9
	y := make([]float64, m)
	for i := range y {
		for k := -guess; k <= guess; k++ {
			if j := i + k; j < 0 || j >= m {
				y[i] -= c[max(k, -k)] * d.buf[a+j]
			}
		}
	}
	// The matrix has values only near its diagonal.
	l := make([][guess + 1]float64, m)
	for i := range l {
		for j := max(0, i-guess); j <= i; j++ {
			s := c[i-j]
			for k := max(0, i-guess); k < j; k++ {
				if j-k <= guess {
					s -= l[i][i-k] * l[j][j-k]
				}
			}
			if i == j {
				if s <= 0 {
					return
				}
				l[i][0] = math.Sqrt(s)
			} else {
				l[i][i-j] = s / l[j][0]
			}
		}
	}
	for i := range y {
		for j := max(0, i-guess); j < i; j++ {
			y[i] -= l[i][i-j] * y[j]
		}
		y[i] /= l[i][0]
	}
	for i := m - 1; i >= 0; i-- {
		for j := i + 1; j <= min(m-1, i+guess); j++ {
			y[i] -= l[j][j-i] * y[j]
		}
		y[i] /= l[i][0]
	}
	copy(d.buf[a:], y)
}
