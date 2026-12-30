package video

import (
	"context"
	"encoding/binary"
	"image"
	"io"
	"math"
	"os/exec"
	"slices"
	"strconv"
	"sync"
	"time"
)

// Camera is what the browser of the host films during a live show, with the same sound that it sends to go on air. It
// arrives some seconds before that moment is broadcast, and nobody knows how many: comparing the two sounds tells it.
//
// Times here are in seconds since the camera was turned on, by the clock of that browser.
type Camera struct {
	// Again asks the browser to start its recording again: who begins to watch needs one from its beginning.
	Again func()

	mu     sync.Mutex
	takes  []*take   // the recordings, one after the other
	heard  []float32 // the last seconds of sound, at 4 kHz
	base   int64     // samples before those
	shown  []turn
	lag    float64 // time of the camera minus time of the video
	found  bool
	seen   float64 // the moment in the last picture
	off    int     // times in a row that the two sounds did not match where they should
	next   time.Time
	busy   bool
	asked  time.Time
	closed bool
	ctx    context.Context
	stop   context.CancelFunc
}

// take is one recording: a WebM or MP4 stream, as it comes.
type take struct {
	at     float64
	mu     sync.Mutex
	pieces [][]byte
	gone   int // pieces no longer kept
	size   int
	over   bool
	more   chan struct{}
}

type turn struct {
	at float64
	on bool
}

const (
	cameraRate = Rate / slow
	cameraPast = 40 // seconds of sound kept to compare
	cameraRoom = 24 << 20
)

func NewCamera(again func()) *Camera {
	c := &Camera{Again: again}
	c.ctx, c.stop = context.WithCancel(context.Background())
	return c
}

func (c *Camera) Close() {
	c.mu.Lock()
	c.closed = true
	if n := len(c.takes); n > 0 {
		c.takes[n-1].end()
	}
	c.mu.Unlock()
	c.stop()
}

// Start begins a new recording.
func (c *Camera) Start(at float64) {
	t := &take{at: at, more: make(chan struct{})}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	if n := len(c.takes); n > 0 {
		c.takes[n-1].end()
	}
	if c.takes = append(c.takes, t); len(c.takes) > 3 {
		c.takes = c.takes[1:]
	}
	go c.listen(t)
}

// Write adds a piece to the recording.
func (c *Camera) Write(b []byte) {
	c.mu.Lock()
	var t *take
	if n := len(c.takes); n > 0 {
		t = c.takes[n-1]
	}
	c.mu.Unlock()
	if t != nil {
		t.add(b)
	}
}

// Show says from when the camera must be seen, or not.
func (c *Camera) Show(at float64, on bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.shown = append(c.shown, turn{at, on}); len(c.shown) > 200 {
		c.shown = slices.Clone(c.shown[100:])
	}
}

// Lag tells how many seconds pass between the camera and the video, once they are in step.
func (c *Camera) Lag() (seconds float64, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	last := float64(c.base+int64(len(c.heard))) / cameraRate
	return max(0, last-c.seen), c.found
}

func (t *take) add(b []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.over {
		return
	}
	t.pieces, t.size = append(t.pieces, b), t.size+len(b)
	for t.size > cameraRoom {
		t.size -= len(t.pieces[0])
		t.pieces, t.gone = t.pieces[1:], t.gone+1
	}
	close(t.more)
	t.more = make(chan struct{})
}

func (t *take) end() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.over {
		t.over = true
		close(t.more)
	}
}

func (t *take) whole() bool { t.mu.Lock(); defer t.mu.Unlock(); return t.gone == 0 }

// copy writes the recording from its beginning until it ends.
func (t *take) copy(ctx context.Context, w io.WriteCloser) {
	defer w.Close()
	for i := 0; ; {
		t.mu.Lock()
		var list [][]byte
		if i >= t.gone {
			list = slices.Clone(t.pieces[i-t.gone:])
		}
		lost, over, more := i < t.gone, t.over, t.more
		t.mu.Unlock()
		if lost {
			return
		}
		for _, b := range list {
			if _, err := w.Write(b); err != nil {
				return
			}
			i++
		}
		if len(list) > 0 {
			continue
		}
		if over {
			return
		}
		select {
		case <-more:
		case <-ctx.Done():
			return
		}
	}
}

// listen follows the sound of a recording.
func (c *Camera) listen(t *take) {
	cmd := exec.CommandContext(c.ctx, "ffmpeg", "-v", "error", "-analyzeduration", "500000", "-i", "pipe:0", "-vn", "-af", "aresample=async=1:first_pts=0", "-f", "s16le", "-ar", strconv.Itoa(Rate), "-ac", "2", "pipe:1")
	in, err := cmd.StdinPipe()
	if err != nil {
		return
	}
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return
	}
	go t.copy(c.ctx, in)
	defer func() { _ = cmd.Wait() }()
	raw, pcm := make([]byte, Rate/10*4), make([]int16, Rate/10*2)
	at := int64(t.at * cameraRate)
	for {
		if _, err := io.ReadFull(out, raw); err != nil {
			return
		}
		for i := range pcm {
			pcm[i] = int16(binary.LittleEndian.Uint16(raw[2*i:]))
		}
		c.hear(at, slower(pcm, nil))
		at += int64(len(pcm) / (2 * slow))
	}
}

// hear puts a piece of sound in its place, with silence where something is missing.
func (c *Camera) hear(at int64, s []float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	end := c.base + int64(len(c.heard))
	switch {
	case at < end:
		s = s[min(int64(len(s)), end-at):]
	case at-end > cameraPast*cameraRate:
		c.heard, c.base = nil, at
	default:
		c.heard = append(c.heard, make([]float32, at-end)...)
	}
	c.heard = append(c.heard, s...)
	if most := cameraPast * cameraRate; len(c.heard) > most*3/2 {
		c.base += int64(len(c.heard) - most)
		c.heard = append(c.heard[:0], c.heard[len(c.heard)-most:]...)
	}
}

// compare looks for the last sound on air, which ended at frame n, in that of the camera. It works aside, and not often.
func (c *Camera) compare(heard []float32, n int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.busy || c.closed || time.Now().Before(c.next) || len(heard) < cameraRate*5/2 {
		return
	}
	c.busy = true
	piece := slices.Clone(heard[len(heard)-cameraRate*5/2:])
	sound, base := slices.Clone(c.heard), c.base
	if c.found { // only around the place where it was
		mid := int((float64(n)/FPS+c.lag)*cameraRate) - int(base) - len(piece)
		from, to := max(0, mid-cameraRate/2), min(len(sound), mid+len(piece)+cameraRate/2)
		if from+len(piece) > to {
			sound = nil
		} else {
			sound, base = sound[from:to], base+int64(from)
		}
	}
	go func() {
		at, score := find(piece, sound)
		lag := float64(base+int64(at+len(piece)))/cameraRate - float64(n)/FPS
		c.mu.Lock()
		defer c.mu.Unlock()
		c.busy = false
		switch {
		case score < 0.5 && !c.found:
			c.next = time.Now().Add(time.Second)
		case score < 0.5:
			if c.next = time.Now().Add(5 * time.Second); energy(piece) > 1e-5 { // silence says nothing
				if c.off++; c.off >= 6 { // it slipped away: for example the connection of the host stopped for a while
					c.found, c.off = false, 0
				}
			}
		default:
			if !c.found || math.Abs(lag-c.lag) > 0.03 {
				c.lag = lag
			}
			c.found, c.off, c.next = true, 0, time.Now().Add(10*time.Second)
		}
	}()
}

func energy(s []float32) float64 {
	e := 0.
	for _, v := range s {
		e += float64(v) * float64(v)
	}
	return e / float64(max(1, len(s)))
}

// moment tells what the camera filmed for frame n, and whether it must be seen.
func (c *Camera) moment(n int64) (at float64, on bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.found || c.closed {
		return 0, false
	}
	at = float64(n)/FPS + c.lag
	c.seen = at
	for _, t := range c.shown {
		if t.at <= at {
			on = t.on
		}
	}
	return at, on
}

// after returns the recordings that begin after a moment and are still whole. Those that began long before now would take
// too much to catch up.
func (c *Camera) after(at, now float64) []*take {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []*take
	for _, t := range c.takes {
		if t.at > at && now-t.at < 6 && t.whole() {
			out = append(out, t)
		}
	}
	return out
}

func (c *Camera) again() {
	c.mu.Lock()
	ask := !c.closed && time.Since(c.asked) > 5*time.Second
	if ask {
		c.asked = time.Now()
	}
	c.mu.Unlock()
	if ask && c.Again != nil {
		go c.Again()
	}
}

// lens gives one encoder the pictures of the camera, at its size.
type lens struct {
	cam   *Camera
	box   image.Rectangle
	views []*view
	last  *frame
	when  float64 // the moment of the last picture
	until float64 // the beginning of the last recording that was opened
}

type view struct {
	*film
	at float64
}

func newLens(c *Camera, box image.Rectangle) *lens { return &lens{cam: c, box: box, until: -1} }

func (l *lens) close() {
	if l == nil {
		return
	}
	for _, v := range l.views {
		v.close()
	}
}

// picture returns what was filmed at a moment, nil when there is nothing.
func (l *lens) picture(ctx context.Context, at float64) *frame {
	for _, t := range l.cam.after(l.until, at) {
		l.until = t.at
		l.views = append(l.views, &view{newFilmFrom(ctx, l.box, t), t.at})
	}
	for len(l.views) > 1 && l.views[1].at <= at {
		if _, _ = l.views[1].at0(at); l.views[1].last == nil && !l.views[1].ended {
			break // still opening: the last picture stays a little longer
		}
		l.views[0].close()
		l.views = l.views[1:]
	}
	if len(l.views) == 0 {
		l.cam.again()
	} else if v := l.views[0]; at >= v.at {
		if pic, end := v.at0(at); pic != nil && !end && v.count > int64((at-v.at)*FPS)-FPS/5 { // not while it catches up
			l.last, l.when = pic, at
		} else if end && len(l.views) == 1 {
			v.close()
			l.views = nil
		}
	}
	if at-l.when > 3 { // it froze
		return nil
	}
	return l.last
}

// at0 is film.at with the time of the camera.
func (v *view) at0(at float64) (*frame, bool) { return v.film.at(int64((at - v.at) * FPS)) }

// newFilmFrom reads the pictures of a recording that is still coming.
func newFilmFrom(ctx context.Context, box image.Rectangle, t *take) *film {
	ctx, cancel := context.WithCancel(ctx)
	f := &film{pics: make(chan *frame, 6), cancel: cancel}
	w, h := strconv.Itoa(box.Dx()), strconv.Itoa(box.Dy())
	cmd := exec.CommandContext(ctx, "nice", "-n", "2", "ffmpeg", "-v", "error", "-threads", "2", "-analyzeduration", "500000", "-i", "pipe:0", "-an",
		"-vf", "fps="+strconv.Itoa(FPS)+":start_time=0,scale="+w+":"+h+":force_original_aspect_ratio=increase:out_color_matrix=bt709:out_range=tv,crop="+w+":"+h+",setsar=1",
		"-pix_fmt", "yuv420p", "-f", "rawvideo", "pipe:1")
	in, err := cmd.StdinPipe()
	if err != nil {
		close(f.pics)
		return f
	}
	f.read(ctx, cmd, box, func() { t.copy(ctx, in) })
	return f
}
