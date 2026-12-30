package video

import (
	"slices"
	"sync"
	"time"
)

// On the public page the picture can be drawn by the device of whoever is watching, over the same sound the radio
// player is already playing. The server only says how high the bars are, and which line is being sung, together with
// the moment of the broadcast they belong to: a few hundred bytes per second instead of a whole video.

const (
	PerSecond = 15                   // beats, like the bars of the video
	block     = Rate / PerSecond * 2 // samples measured at a time
	kept      = PerSecond * 40       // beats remembered
	step      = time.Second / PerSecond
)

// Beat is the height of the bars at one moment of the broadcast.
type Beat struct {
	At   time.Time
	Bars [Bands]byte
}

// Song is where the track on air is, for the lyrics.
type Song struct {
	Started  time.Time
	At       time.Time // at this moment of the broadcast
	Position float64   // the track was this many seconds into its file
	Lyrics   []Line
}

// beats measures the sound as soon as it arrives, without the reserve that the video keeps.
type beats struct {
	mu    sync.Mutex
	meter meter
	part  []int16
	n     int64
	zero  time.Time    // when the first sample arrived. The sound comes in bursts, so the earliest estimate is the right one
	early [2]time.Time // the earliest of the previous seconds and of these ones
	turn  time.Time
	ring  []Beat
	total int64 // beats measured since the beginning, to tell each reader what is new
	news  chan struct{}
}

// restart begins a new count, when the sound comes from a new decoder.
func (b *beats) restart() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.part, b.n, b.early, b.turn = b.part[:0], 0, [2]time.Time{}, time.Time{}
}

func (b *beats) put(s []int16, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.part = append(b.part, s...)
	fresh := false
	for len(b.part) >= block {
		b.n++
		zero := now.Add(-time.Duration(b.n) * step)
		if now.Sub(b.turn) > 10*time.Second {
			b.early, b.turn = [2]time.Time{b.early[1], zero}, now
			if b.early[0].IsZero() {
				b.early[0] = zero
			}
		}
		if zero.Before(b.early[1]) {
			b.early[1] = zero
		}
		b.zero = b.early[0]
		if b.early[1].Before(b.zero) {
			b.zero = b.early[1]
		}
		b.meter.add(b.part[block-2*window : block])
		x := Beat{At: b.zero.Add(time.Duration(b.n)*step - time.Second*window/2/Rate)}
		for i, v := range b.meter.measure() {
			x.Bars[i] = byte(v*255 + 0.5)
		}
		b.part = append(b.part[:0], b.part[block:]...)
		if len(b.ring) >= kept*2 {
			b.ring = append(b.ring[:0], b.ring[len(b.ring)-kept:]...)
		}
		b.ring = append(b.ring, x)
		b.total++
		fresh = true
	}
	if fresh && b.news != nil {
		close(b.news)
		b.news = nil
	}
}

// Beats returns what was measured after the first `seen` beats, how many there are in total, and a channel that
// closes when there are more.
func (e *Engine) Beats(seen int64) (list []Beat, total int64, more <-chan struct{}) {
	b := &e.beats
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.news == nil {
		b.news = make(chan struct{})
	}
	have := min(b.total-min(seen, b.total), int64(min(len(b.ring), kept)))
	return slices.Clone(b.ring[len(b.ring)-int(have):]), b.total, b.news
}

// Song tells where the track on air is. ok is false until something has been shown.
func (e *Engine) Song() (s Song, ok bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.song, !e.song.At.IsZero()
}
