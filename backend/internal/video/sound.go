package video

import (
	"math"
	"math/cmplx"
	"sync"
)

const (
	Rate    = 48000           // samples per second, in stereo
	FPS     = 30              // frames per second of every video
	PerTick = Rate / FPS * 2  // samples that go with one frame
	reserve = Rate * 2        // one second, kept aside against small hiccups
	most    = Rate * 2 * 3    // beyond three seconds the oldest sound is dropped
	past    = 6 * Rate / slow // sound already used, to find the point of a video
	slow    = 12              // the comparison works on one sample out of 12: 4000 per second
)

// jar holds the sound between the station, which sends it in bursts, and the video, which takes it at a steady pace.
type jar struct {
	mu    sync.Mutex
	buf   []int16
	ready bool // false until the reserve is full, after silence too
}

func (j *jar) put(s []int16) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.buf = append(j.buf, s...)
	if len(j.buf) > most {
		j.buf = append(j.buf[:0], j.buf[len(j.buf)-reserve:]...)
	}
	j.ready = j.ready || len(j.buf) >= reserve
}

// held tells how many seconds of sound are waiting.
func (j *jar) held() float64 {
	j.mu.Lock()
	defer j.mu.Unlock()
	return float64(len(j.buf)) / (Rate * 2)
}

// take fills out and says whether it is real sound: otherwise it is silence.
func (j *jar) take(out []int16) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if !j.ready || len(j.buf) < len(out) {
		clear(out)
		j.ready = false
		return false
	}
	copy(out, j.buf)
	j.buf = append(j.buf[:0], j.buf[len(out):]...)
	return true
}

const window = 2048

var (
	hann  [window]float64
	bands [Bands + 1]int
)

func init() {
	for i := range hann {
		hann[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/window)
	}
	for i := range bands { // from 45 Hz to 14 kHz, each bar a bit higher than the previous one
		bands[i] = int(45 * math.Pow(14000.0/45, float64(i)/Bands) * window / Rate)
	}
	for i := 1; i < len(bands); i++ {
		bands[i] = max(bands[i], bands[i-1]+1)
	}
}

// meter turns the sound into the height of the bars.
type meter struct {
	last   [window]float64
	levels [Bands]float32
	work   [window]complex128
}

func (m *meter) add(pcm []int16) {
	n := len(pcm) / 2
	copy(m.last[:], m.last[n:])
	for i := range n {
		m.last[window-n+i] = (float64(pcm[2*i]) + float64(pcm[2*i+1])) / 65536
	}
}

func (m *meter) measure() [Bands]float32 {
	for i, v := range m.last {
		m.work[i] = complex(v*hann[i], 0)
	}
	fft(m.work[:])
	for b := range Bands {
		p := 0.0
		for i := bands[b]; i < bands[b+1]; i++ {
			p = max(p, cmplx.Abs(m.work[i]))
		}
		db := 20*math.Log10(p/(window/4)+1e-9) + 5*float64(b)/Bands*3 // high notes carry less energy
		v := float32(min(max((db+58)/54, 0), 1))
		if old := m.levels[b]; v < old {
			v = max(v, old-0.055)
		} else {
			v = old + (v-old)*0.7
		}
		m.levels[b] = v
	}
	return m.levels
}

// fft works in place; the length is a power of two.
func fft(a []complex128) {
	n := len(a)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			a[i], a[j] = a[j], a[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		step := cmplx.Rect(1, -2*math.Pi/float64(size))
		for i := 0; i < n; i += size {
			w := complex(1, 0)
			for k := range size / 2 {
				u, v := a[i+k], a[i+k+size/2]*w
				a[i+k], a[i+k+size/2] = u+v, u-v
				w *= step
			}
		}
	}
}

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
	fft(a)
	fft(b)
	for i := range a {
		a[i] = cmplx.Conj(a[i] * cmplx.Conj(b[i]))
	}
	fft(a) // of the conjugate: it is the way back
	out := make([]float64, len(sound)-len(piece)+1)
	for i := range out {
		out[i] = real(a[i]) / float64(size)
	}
	return out
}

// slower averages stereo sound at 48 kHz down to mono at 4 kHz. What is not enough for one more sample waits for the
// next piece: leaving it out would make the sound run faster than it is.
type slower struct{ sum, n int }

func (s *slower) add(pcm []int16, out []float32) []float32 {
	for _, v := range pcm {
		s.sum += int(v)
		if s.n++; s.n == 2*slow {
			out = append(out, float32(s.sum)/(2*slow*32768))
			s.sum, s.n = 0, 0
		}
	}
	return out
}
