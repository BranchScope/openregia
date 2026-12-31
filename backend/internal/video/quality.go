package video

import (
	"cmp"
	"runtime"
)

// threads is as many as the picture needs: every one of them costs a little more work.
func (s Size) threads() int {
	switch n := s.W * s.H; {
	case n <= 1280*720:
		return 2
	case n <= 1920*1080:
		return 4
	}
	return max(4, min(runtime.NumCPU(), 12))
}

// Quality is what one encoder makes. Every output with the same quality shares the encoder.
type Quality struct {
	Size    Size
	Video   int  // kbps
	Audio   int  // kbps
	Seconds bool // every second stands on its own: see gop
	Even    bool // its complete pictures must stay small: see burst
	Steady  bool // always the same weight, even when the picture hardly moves: what some platforms ask for
	Rate    int  // of the sound. 0: the one it already has
	Frames  int  // pictures per second. 0: as many as FPS
}

// fps is how many pictures it has in a second.
func (q Quality) fps() int { return cmp.Or(q.Frames, FPS) }

// FPS are the pictures in a second.
func (q Quality) FPS() int { return q.fps() }

// gop is the distance between two complete pictures, in frames. Telegram, the calls and the public page hand the
// video out in pieces of one second.
func (q Quality) gop() int {
	if q.Seconds {
		return q.fps()
	}
	return 2 * q.fps()
}

// burst is how much the encoder may send at once, in kbits. Where every second travels on its own, one that weighs much
// more than the others arrives late. In a call the pictures behind a complete one wait until it has gone through, and the
// video stops for a moment: there it must be small. Elsewhere that would only show, as a flicker every second in what
// stands still.
func (q Quality) burst() int {
	if q.Even {
		return q.Video / 8
	}
	if q.Seconds {
		return q.Video / 2
	}
	return q.Video * 3 / 2
}
