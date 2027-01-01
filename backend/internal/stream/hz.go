package stream

import (
	"cmp"
	"strconv"
	"time"
)

// Hz is how many samples a second the sound of a station has, from Liquidsoap to the encoders. Zero: 44100.
type Hz int

const (
	masterRate    = 44100
	HighRate   Hz = 48000
	highMaster    = Master + "; rate=48000"
)

// Num is the number, also where nobody wrote it.
func (r Hz) Num() int { return cmp.Or(int(r), masterRate) }

func (r Hz) String() string { return strconv.Itoa(r.Num()) }

// Time is how long some samples last.
func (r Hz) Time(n int64) time.Duration {
	hz := int64(r.Num())
	return time.Duration(n/hz)*time.Second + time.Duration(n%hz)*time.Second/time.Duration(hz) // in one go, those of a broadcast do not fit
}

// Of is how many samples there are in some seconds.
func (r Hz) Of(sec float64) int64 { return int64(sec * float64(r.Num())) }

// now is the place of this moment in a broadcast that has always been on.
func (r Hz) now() int64 { return time.Now().UnixMilli() * int64(r.Num()) / 1000 }

// Sec is how many seconds some samples last.
func (r Hz) Sec(n int64) float64 { return float64(n) / float64(r.Num()) }

// Kind is the content type that Liquidsoap gives to its sound.
func (r Hz) Kind() string {
	if r == HighRate {
		return highMaster
	}
	return Master
}

// masterHz reads it back. The kind is then the same for every rate.
func masterHz(ctype string) (string, Hz) {
	if ctype == highMaster {
		return Master, HighRate
	}
	return ctype, masterRate
}

// Hz is the rate of the sound of an address, where its samples are counted: that of its station.
func (m *Mount) Hz() Hz { return Hz(Hz(m.hz.Load()).Num()) }

// SetHz says at what rate the sound will come. While there is one, its own counts.
func (m *Mount) SetHz(r Hz) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.src == nil && m.standin == nil {
		m.tune(r)
	}
}

// tune changes the rate. What was set aside goes away, and who follows the sound has to begin again: the places of the broadcast are
// counted in samples, and go faster or slower from here on. They never go back. With mu held.
func (m *Mount) tune(r Hz) {
	if r.Num() == m.Hz().Num() {
		return
	}
	m.hz.Store(int64(r))
	m.pos = max(m.pos, r.now())
	m.ring, m.ringSize = nil, 0
	m.Bitrate = r.Kbps()
	for f := range m.followers {
		delete(m.followers, f)
		close(f)
	}
	for t := range m.taps {
		delete(m.taps, t)
		close(t)
	}
}

// Kbps is how much room the samples take.
func (r Hz) Kbps() int { return r.Num() * masterBlock * 8 / 1000 }
