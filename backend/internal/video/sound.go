package video

import (
	"openregia/internal/fourier"

	"math"
	"sync"
)

const (
	Rate    = 48000           // samples per second, in stereo
	FPS     = 30              // steps of the clock in a second, and pictures too, unless a video wants more: see Quality.Frames
	PerTick = Rate / FPS * 2  // samples that go with one step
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
	fade  = fourier.Hann(window)
	bands [Bands + 1]int
)

func init() {
	for i := range bands { // from 45 Hz to 14 kHz, each bar a bit higher than the previous one
		bands[i] = int(45 * math.Pow(14000.0/45, float64(i)/Bands) * window / Rate)
	}
	for i := 1; i < len(bands); i++ {
		bands[i] = max(bands[i], bands[i-1]+1)
	}
}

// meter turns the sound into the height of the bars.
type meter struct {
	quick  bool // it is read at every step, not every second one: the bars must fall as fast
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
		m.work[i] = complex(v*fade[i], 0)
	}
	fourier.Transform(m.work[:])
	rise, fall := 0.7, 0.055
	if m.quick {
		rise, fall = 1-math.Sqrt(1-rise), fall/2
	}
	for b := range Bands {
		p := 0.0
		for i := bands[b]; i < bands[b+1]; i++ {
			p = max(p, fourier.Power(m.work[i]))
		}
		db := 10*math.Log10(p/(window/4*window/4)+1e-18) + 5*float64(b)/Bands*3 // high notes carry less energy
		v := float32(min(max((db+58)/54, 0), 1))
		if old := m.levels[b]; v < old {
			v = max(v, old-float32(fall))
		} else {
			v = old + (v-old)*float32(rise)
		}
		m.levels[b] = v
	}
	return m.levels
}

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
