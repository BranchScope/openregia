// Package level measures how loud the sound of a station is while it goes out.
package level

import (
	"encoding/binary"
	"math"
	"sync"
)

const Floor = -90.0 // what silence reads, in dB

// Reading is one tenth of a second of sound.
type Reading struct {
	Left, Right float64 // highest samples, in dB below full scale
	Loudness    float64 // of the last three seconds, in LUFS
	Full        int64   // samples at full scale so far: many in a row mean the sound is cut
}

// Meter follows ITU-R BS.1770. Give it samples of 16 bits, in stereo.
type Meter struct {
	mu     sync.Mutex
	block  int // samples in a tenth of a second
	ch     [2]channel
	n      int
	recent [30]float64 // power of the last three seconds, a tenth each
	at     int
	filled int
	now    Reading
	ready  chan struct{}
	over   bool
}

type channel struct {
	shelf, high biquad
	peak, sum   float64
}

type biquad struct{ b0, b1, b2, a1, a2, x1, x2, y1, y2 float64 }

func (f *biquad) next(x float64) float64 {
	y := f.b0*x + f.b1*f.x1 + f.b2*f.x2 - f.a1*f.y1 - f.a2*f.y2
	f.x2, f.x1, f.y2, f.y1 = f.x1, x, f.y1, y
	return y
}

// The two filters of the standard, worked out for this sample rate.
func filters(rate float64) (shelf, high biquad) {
	const f0, g, q = 1681.974450955533, 3.999843853973347, 0.7071752369554196
	k := math.Tan(math.Pi * f0 / rate)
	vh := math.Pow(10, g/20)
	vb := math.Pow(vh, 0.4996667741545416)
	a0 := 1 + k/q + k*k
	shelf = biquad{b0: (vh + vb*k/q + k*k) / a0, b1: 2 * (k*k - vh) / a0, b2: (vh - vb*k/q + k*k) / a0, a1: 2 * (k*k - 1) / a0, a2: (1 - k/q + k*k) / a0}
	const f1, q1 = 38.13547087602444, 0.5003270373238773
	k = math.Tan(math.Pi * f1 / rate)
	a0 = 1 + k/q1 + k*k
	high = biquad{b0: 1, b1: -2, b2: 1, a1: 2 * (k*k - 1) / a0, a2: (1 - k/q1 + k*k) / a0}
	return
}

// New wants how many samples a second there are.
func New(rate int) *Meter {
	m := &Meter{block: rate / 10, ready: make(chan struct{}), now: Reading{Left: Floor, Right: Floor, Loudness: Floor}}
	for i := range m.ch {
		m.ch[i].shelf, m.ch[i].high = filters(float64(rate))
	}
	return m
}

func (m *Meter) Add(pcm []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for ; len(pcm) >= 4; pcm = pcm[4:] {
		for i := range m.ch {
			c, s := &m.ch[i], int16(binary.LittleEndian.Uint16(pcm[2*i:]))
			if s == math.MaxInt16 || s == math.MinInt16 {
				m.now.Full++
			}
			x := float64(s) / 32768
			c.peak = max(c.peak, math.Abs(x))
			y := c.high.next(c.shelf.next(x))
			c.sum += y * y
		}
		if m.n++; m.n == m.block {
			m.close()
		}
	}
}

func (m *Meter) close() {
	m.recent[m.at] = (m.ch[0].sum + m.ch[1].sum) / float64(m.block)
	m.at, m.filled = (m.at+1)%len(m.recent), min(m.filled+1, len(m.recent))
	sum := 0.0
	for _, p := range m.recent[:m.filled] {
		sum += p
	}
	m.now.Left, m.now.Right = db(20, m.ch[0].peak), db(20, m.ch[1].peak)
	m.now.Loudness = max(Floor, db(10, sum/float64(m.filled))-0.691)
	for i := range m.ch {
		m.ch[i].peak, m.ch[i].sum = 0, 0
	}
	m.n = 0
	if !m.over {
		close(m.ready)
		m.ready = make(chan struct{})
	}
}

// Stop tells whoever is reading that no more sound will come.
func (m *Meter) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.over {
		m.over = true
		close(m.ready)
	}
}

func db(k, v float64) float64 {
	if v <= 0 {
		return Floor
	}
	return max(Floor, k*math.Log10(v))
}

// Read returns the last reading and a channel that closes when there is a newer one. ok is false after Stop.
func (m *Meter) Read() (now Reading, newer <-chan struct{}, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.now, m.ready, !m.over
}
