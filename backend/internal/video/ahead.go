package video

import (
	"cmp"
	"context"
	"io"
	"math"
	"strconv"
	"sync/atomic"
	"time"

	"openregia/internal/carry"
	"openregia/internal/flv"
	"openregia/internal/stream"
)

// An update replaces this program, and who watches a live must not notice. The carrier keeps the connections with the platforms, but it
// cannot make a video: so before leaving, the video runs. The same encoders go on with the sound prepared for the next minutes, as fast
// as they can, and the carrier keeps each piece until its moment. The new OpenRegia then begins from the same moment of the broadcast:
// each complete picture goes out with its place in it, so that the carrier knows where one can take the turn of the other.

// Tape is what the station is going to play, and what there is to see meanwhile.
type Tape struct {
	Hz      stream.Hz                   // samples a second
	Till    int64                       // it ends here, in the count of the broadcast
	Samples func(from, to int64) []byte // as the master: see stream.Stretch
	Scenes  []Scene                     // what changes, in order
	Room    int                         // how many bytes the carrier can keep
}

// Scene is what the video shows from a moment on.
type Scene struct {
	Pos  int64
	Look Look
	Card Card
	Clip *Clip
}

const (
	farthest = 45 * time.Second // how long the video can run ahead
	mingle   = 50               // what was prepared takes the place of the station in such a part of a second
	together = 2                // a video begins at a multiple of so many seconds: who takes its place has the complete pictures at the same moments
)

// resampled turns a place of the master, which is a multiple of meet, into the same one at the rate of the videos.
func resampled(pos int64, hz stream.Hz) int64 {
	if hz == stream.HighRate {
		return pos
	}
	return pos / 147 * 160
}

// meet is every how many samples of the master there is one of the videos at the same moment.
func meet(hz stream.Hz) int64 {
	if hz == stream.HighRate {
		return 1
	}
	return 147
}

// moment is when a sample of the videos is on air, from the beginning of the count.
func moment(at int64) time.Duration { return time.Duration(at) * 62500 / 3 }

// Ahead begins to run. It is the last thing this program does for the lives: it ends with Leave. False: nobody would keep the pieces.
func (e *Engine) Ahead(t *Tape) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	some, pages := 0, 0
	for _, p := range e.outputs {
		if p.apart.Load() {
			some++
		}
		if p.shelf != nil {
			pages++
		}
	}
	if some+pages == 0 || e.camera != nil || !e.placed.Load() || e.tape.Load() != nil {
		e.Log.Info("the video does not run ahead", "lives", some, "pages", pages, "camera", e.camera != nil, "placed", e.placed.Load())
		return false
	}
	for _, p := range e.outputs {
		p.ahead.Store(int64(cmp.Or(t.Room, carry.LivesRoom) / max(some, 1)))
	}
	e.tape.Store(t)
	return true
}

// WaitAhead waits until every live has run that far, for a while: until then people would see pictures again. Where the video is made
// hardly faster than it plays there is nothing to wait for.
func (e *Engine) WaitAhead(ctx context.Context, far, most time.Duration) {
	lead := func() time.Duration {
		e.mu.Lock()
		defer e.mu.Unlock()
		least := far
		for _, p := range e.outputs {
			if p.apart.Load() {
				least = min(least, time.Duration(p.lead.Load()))
			}
		}
		return least
	}
	if e.tape.Load() == nil {
		return
	}
	for end, was := time.Now().Add(most), lead(); was < far && time.Now().Before(end) && ctx.Err() == nil; {
		time.Sleep(time.Second)
		now := lead()
		if now-was < 200*time.Millisecond {
			return
		}
		was = now
	}
}

// pour fills the jar with the sound of the master, whose places are known, from one of them on. It returns where it got.
func (e *Engine) pour(ctx context.Context, sound <-chan stream.Stretch, next int64, j *jar) int64 {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var first stream.Stretch
	select {
	case first = <-sound:
	case <-time.After(5 * time.Second):
	case <-ctx.Done():
	}
	if len(first.PCM) == 0 {
		return next
	}
	hz := first.Hz
	every := meet(hz)
	if next < 0 {
		every = hz.Of(together)
	}
	next = (max(next, first.Pos) + every - 1) / every * every
	var got atomic.Int64
	got.Store(next)
	e.placed.Store(true)
	defer e.placed.Store(false)
	// Without "nobuffer": it throws away the first 4096 samples, and everything would be earlier than its place.
	e.decode(ctx, []string{"-probesize", "32", "-analyzeduration", "0", "-f", "s16le", "-ar", hz.String(), "-ac", "2"}, j, resampled(next, hz), func(in io.Writer) {
		next := next
		for s := first; ; {
			if s.Hz != hz { // the station came back with another rate, and its places are counted with it
				got.Store(-1)
				return
			}
			size := int64(len(s.PCM) / 4)
			if s.Pos > next { // a hole: it starts again from the other side of it
				got.Store(s.Pos)
				return
			}
			if s.Pos+size > next {
				b := s.PCM[(next-s.Pos)*4:]
				if t := e.tape.Load(); t != nil && next < t.Till && j.running() { // before, it would lose what it has no room for
					e.runOn(ctx, t, next, b, in)
					return
				}
				if _, err := in.Write(b); err != nil {
					return
				}
				next += int64(len(b) / 4)
				got.Store(next)
			}
			var ok bool
			select {
			case s, ok = <-sound:
				if !ok {
					return
				}
			case <-time.After(15 * time.Second): // the station stopped
				return
			case <-ctx.Done():
				return
			}
		}
	})
	return got.Load()
}

// runOn goes on with what was prepared. b is what the station plays at that place: for a moment one hears both.
func (e *Engine) runOn(ctx context.Context, t *Tape, at int64, b []byte, in io.Writer) {
	e.Log.Info("the video runs ahead")
	part, mix := t.Hz.Of(.1), t.Hz.Num()/mingle
	for ; at < t.Till && ctx.Err() == nil; at += part {
		x := t.Samples(at, min(at+part, t.Till))
		for i := 0; i+3 < len(b) && i+3 < len(x) && i/4 < mix; i++ {
			if i%2 == 0 {
				k := float64(i/4) / float64(mix)
				v := math.Round(float64(int16(uint16(b[i])|uint16(b[i+1])<<8))*(1-k) + float64(int16(uint16(x[i])|uint16(x[i+1])<<8))*k)
				x[i], x[i+1] = byte(int16(v)), byte(uint16(int16(v))>>8)
			}
		}
		b = nil
		if _, err := in.Write(x); err != nil {
			return
		}
	}
	<-ctx.Done()
}

// notTooFar waits when the video has run far enough. start is when its first step was on air, if it had not run.
func (e *Engine) notTooFar(ctx context.Context, start time.Time, n int64) {
	for time.Duration(n)*time.Second/FPS-time.Since(start) > farthest && ctx.Err() == nil {
		time.Sleep(20 * time.Millisecond)
	}
}

// scene is what the video shows at a place, while it runs. nil: the same as before.
func (t *Tape) scene(at int64, show *shown, n int64) *shown {
	var out *shown
	for len(t.Scenes) > 0 && resampled(t.Scenes[0].Pos, t.Hz) <= at {
		s := t.Scenes[0]
		t.Scenes = t.Scenes[1:]
		out = &shown{version: show.version, look: s.Look, card: s.Card}
		if c := s.Clip; c != nil {
			out.start = c.Start
			out.clip = &located{path: c.Path, mute: c.Sound, n: n, at: c.Start + float64(at-resampled(s.Pos, t.Hz))/Rate}
		}
	}
	return out
}

// keepsUp waits for who makes the pictures somewhere else: what goes there and back must not become too much. With less it would seem late.
func (x *encoder) keepsUp(ctx context.Context, next int64) {
	for end := time.Now().Add(patience); x.ahead() && next-x.made.Load() > 5*FPS/2 && ctx.Err() == nil && time.Now().Before(end); {
		time.Sleep(3 * time.Millisecond)
	}
}

// moment is where a picture is in the broadcast. With mu held.
func (x *encoder) moment(at int64) (carry.Moment, bool) {
	p := x.heard
	if p == nil || p.base < 0 || x.count == 0 {
		return carry.Moment{}, false
	}
	n := int64(math.Floor(float64(at-p.base)*FPS/1000 + 0.05))
	i := n - p.first
	if i < 0 || i >= int64(len(p.places)) || p.places[i] < 0 {
		return carry.Moment{}, false
	}
	rest := time.Duration(float64(at-p.base)*1e6 - float64(n)*1e9/FPS)
	if rest.Abs() < 1500*time.Microsecond { // the times of a video are in milliseconds
		rest = 0
	}
	return carry.Moment{At: moment(p.places[i]) + rest, Of: x.count}, true
}

// marked says where a complete picture is in the broadcast, if it is known. With mu held.
func (x *encoder) marked(b flv.Tag) flv.Tag {
	m, ok := x.moment(b.At())
	if !ok {
		return nil
	}
	return m.Tag(b.At())
}

// pad is how many samples of silence go before the sound of a video which begins at a place, so that its pieces begin where those of any
// other program do: one can go on after the other, and nobody hears it.
func (q Quality) padded(at int64) Quality {
	q.pad = 0
	if at >= 0 {
		piece := 1024 * float64(Rate) / float64(q.rate())
		q.pad = int(math.Round(math.Mod(float64(at), piece)))
	}
	return q
}

// before is when the first piece of sound goes, in seconds, if it comes out with so many samples of delay.
func (q Quality) before(delay int) string {
	return strconv.FormatFloat(-float64(delay)/float64(q.rate())-float64(q.pad)/Rate, 'f', 6, 64)
}
