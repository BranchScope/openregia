package core

import (
	"runtime"
	"time"

	"openregia/internal/video"
)

// A video has 30 pictures a second. Whoever makes the radio can ask for 50 or 60 where the place takes them, or leave it on
// automatic: 60 while the processor has room for them or a computer makes the video, 30 otherwise.
const (
	automatic = "auto"
	quickest  = 60
	roomy     = 50 // percent of the processor in use: over this, automatic stays at 30
)

// CleanFrames puts right what people chose.
func CleanFrames(choice string) string {
	if choice == "50" || choice == "60" || choice == automatic {
		return choice
	}
	return ""
}

// paces are the pictures per second that every output got. What automatic decides stays until the output is turned off,
// because a change interrupts it. The exception is a processor that cannot keep up: there the interruption is worth it.
type paces struct {
	got  map[string]int
	lost map[video.Quality]int64 // pictures, at the last look
}

// pace tells how many pictures a second an output gets, 0 for the usual ones. With vmu held.
func (e *Engine) pace(id, choice string) int {
	switch CleanFrames(choice) {
	case "50":
		return 50
	case "60":
		return quickest
	case automatic:
		n, ok := e.paces.got[id]
		if !ok {
			if v := e.video.Load(); v != nil && v.Helper() != nil || e.app.room() {
				n = quickest
			}
			if e.paces.got == nil {
				e.paces.got = map[string]int{}
			}
			e.paces.got[id] = n
		}
		return n
	}
	return 0
}

// CallsPace is the one of the calls.
func (e *Engine) CallsPace() int {
	e.vmu.Lock()
	defer e.vmu.Unlock()
	_, frames, _ := e.botsVideo()
	return e.pace(callsVideo, frames)
}

// keepUp brings the automatic videos back to 30 when more than a second of pictures was lost since the last look. With vmu held.
func (e *Engine) keepUp(v *video.Engine) {
	lost := map[video.Quality]int64{}
	slow := false
	for _, x := range v.Encoders() {
		if x.Quality.Frames > 0 {
			was, ok := e.paces.lost[x.Quality]
			lost[x.Quality] = x.Late
			slow = slow || ok && x.Late-was > video.FPS
		}
	}
	e.paces.lost = lost
	for id := range e.paces.got {
		if slow {
			e.paces.got[id] = 0
		}
	}
}

// room tells whether the processor can take on more work: how busy it was in the last minutes, or since the computer was
// turned on if the program has just started.
func (a *App) room() bool {
	if runtime.NumCPU() < 2 {
		return false
	}
	v := &a.vitals
	v.mu.Lock()
	defer v.mu.Unlock()
	last := v.last[max(0, len(v.last)-int(3*time.Minute/vitalEvery)):]
	if len(last) == 0 {
		busy, _, total := machineTime()
		return total > 0 && busy/total*100 < roomy
	}
	use := 0.0
	for _, x := range last {
		use += x.CPU / float64(len(last))
	}
	return use < roomy
}
