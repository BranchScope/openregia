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

	"openregia/internal/audio"
)

// Camera is what the browser of the host films during a live show, with the same sound that it sends to go on air. It
// arrives some seconds before that moment is broadcast, and nobody knows how many: comparing the two sounds tells it.
// Until then the picture is there with the delay that a show usually has.
//
// Times here are in seconds since the camera was turned on, by the clock of that browser.
type Camera struct {
	ID int64 // each one has its own
	// Again asks the browser to start its recording again: who begins to watch needs one from its beginning.
	Again func()

	mu      sync.Mutex
	takes   []*take   // the recordings, one after the other
	heard   []float32 // the last seconds of sound, at 4 kHz
	base    int64     // samples before those
	shown   []Turn
	lag     float64 // time of the camera minus time of the video
	found   bool
	matched bool    // at least once
	usual   float64 // seconds between what arrives from the browser and what goes on air, before knowing better
	last    float64 // what had arrived when the delay was last guessed, -1 when it never was
	seen    float64 // the moment in the last picture
	off     int     // times in a row that the two sounds did not match where they should
	next    time.Time
	busy    bool
	asked   time.Time
	closed  bool
	sound   bool          // some was found in the recordings
	count   int64         // pictures shown
	said    tail          // by the programs that read the recordings
	over    float64       // when the host turned it off, 0 before that
	zero    time.Time     // see Script
	behind  time.Duration // how late the video is, compared with the broadcast
	news    int           // grows when the script changes
	reel    reel
	ctx     context.Context
	stop    context.CancelFunc
}

// take is one recording: a WebM or MP4 stream, as it comes.
type take struct {
	at     float64
	born   time.Time
	mu     sync.Mutex
	pieces [][]byte
	gone   int // pieces no longer kept
	size   int
	over   bool
	more   chan struct{}
}

const (
	cameraRate = Rate / slow
	cameraPast = 40 // seconds of sound kept to compare
	cameraRoom = 24 << 20
)

// UsualDelay is the delay of a show when nothing better is known, on top of the reserve for the DJs: what the browser and
// the mix take together.
const UsualDelay = 1.0

// NewCamera wants the delay to begin with: see Delay and UsualDelay.
func NewCamera(usual float64, again func()) *Camera {
	c := &Camera{ID: time.Now().UnixMilli(), Again: again, usual: usual, last: -1}
	c.ctx, c.stop = context.WithCancel(context.Background())
	return c
}

func (c *Camera) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	if n := len(c.takes); n > 0 {
		c.takes[n-1].end()
	}
	c.changed()
	c.mu.Unlock()
	c.stop()
}

// End says that nothing else will be filmed. What was filmed still has to be seen: it goes on air some seconds later.
func (c *Camera) End() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.over > 0 {
		return
	}
	c.over = max(0.001, float64(c.base+int64(len(c.heard)))/cameraRate)
	if n := len(c.takes); n > 0 {
		t := c.takes[n-1]
		if len(c.heard) == 0 { // no sound: the clock is good enough
			c.over = t.at + time.Since(t.born).Seconds()
		}
		t.end()
	}
	c.changed()
}

// Left is how long it takes until the last picture has been on air.
func (c *Camera) Left() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.over == 0 || c.zero.IsZero() {
		return 0
	}
	return time.Until(c.zero.Add(time.Duration(c.over*float64(time.Second)) + c.behind))
}

// Start begins a new recording.
func (c *Camera) Start(at float64) {
	t := &take{at: at, born: time.Now(), more: make(chan struct{})}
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

// Show says from when the camera must be seen, or not, and where.
func (c *Camera) Show(t Turn) {
	c.mu.Lock()
	defer c.mu.Unlock()
	t = t.Clean()
	n := len(c.shown)
	other := n > 0 && len(c.takes) > 0 && (c.shown[n-1].Spot == Large) != (t.Spot == Large)
	if c.shown = append(c.shown, t); n > 200 {
		c.shown = slices.Clone(c.shown[100:])
	}
	c.changed()
	if other { // the pictures are needed in another size: see lens
		go c.again()
	}
}

// Hide takes the camera away from what is on air now.
func (c *Camera) Hide() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.shown = append(c.shown, Turn{At: c.seen})
	c.changed()
}

// Shift says that the sound goes out some seconds later than before, or earlier: the pictures follow it.
func (c *Camera) Shift(seconds float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lag -= seconds
}

// Lag tells how many seconds pass between the camera and the video, once they are in step.
func (c *Camera) Lag() (seconds float64, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	last := float64(c.base+int64(len(c.heard))) / cameraRate
	return max(0, last-c.seen), c.found
}

// Delay is how many seconds passed between what arrived from the browser and what went on air, the last time that the
// two sounds matched. Zero when they never did.
func (c *Camera) Delay() float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.matched {
		return 0
	}
	return c.usual
}

// Report tells what could be read of the recordings: whether there was any sound, how many pictures were shown, and what
// the programs that read them complained about.
func (c *Camera) Report() (sound bool, pictures int64, said string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sound, c.count, c.said.String()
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
	cmd := exec.CommandContext(c.ctx, "ffmpeg", slices.Concat([]string{"-v", "error", "-analyzeduration", "500000"}, audio.Pipe(), []string{"-vn", "-af", "aresample=async=1:first_pts=0", "-f", "s16le", "-ar", strconv.Itoa(Rate), "-ac", "2", "pipe:1"})...)
	cmd.Stderr = &c.said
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
		c.hear(at, new(slower).add(pcm, nil)) // a whole number of them in every piece
		at += int64(len(pcm) / (2 * slow))
	}
}

// hear puts a piece of sound in its place, with silence where something is missing.
func (c *Camera) hear(at int64, s []float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sound = true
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
	last := float64(base+int64(len(sound))) / cameraRate // the newest sound while frame n goes out
	if c.found {                                         // only around the place where it was
		mid := int((float64(n)/FPS+c.lag)*cameraRate) - int(base) - len(piece)
		from, to := max(0, mid-cameraRate/2), min(len(sound), mid+len(piece)+cameraRate/2)
		if from+len(piece) > to {
			sound = nil
		} else {
			sound, base = sound[from:to], base+int64(from)
		}
	}
	go func() {
		defer caught()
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
			if d := last - float64(n)/FPS - lag; d > 0 && d < cameraPast {
				c.usual, c.matched = d, true
			}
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

// moment tells what the camera filmed for frame n, and whether and where it must be seen.
func (c *Camera) moment(n int64, after float64) (at float64, t Turn) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || !c.found && !c.guess(float64(n)/FPS) {
		return 0, Turn{}
	}
	at = float64(n)/FPS + after + c.lag
	c.seen = at
	return at, c.turn(at)
}

// turn tells whether the camera must be seen at a moment, and where. With c.mu held.
func (c *Camera) turn(at float64) (now Turn) {
	if c.over > 0 && at >= c.over {
		return now
	}
	for _, t := range c.shown {
		if t.At <= at {
			now = t
		}
	}
	return now
}

// soon tells how it must be seen in half a second: there is something to prepare.
func (c *Camera) soon(n int64) Turn {
	if c == nil {
		return Turn{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || !c.found && c.last < 0 {
		return Turn{}
	}
	return c.turn(float64(n)/FPS + c.lag + 0.5)
}

// cut tells whether the faces are cut out of a recording when it begins.
func (c *Camera) cut(t *take) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.turn(t.at+0.3).Spot != Large
}

// guess chooses a delay while the two sounds are not matched yet, or when nobody is talking. It keeps the one it has as
// long as it makes sense, so the picture does not jump.
func (c *Camera) guess(now float64) bool {
	if c.over > 0 { // nothing else arrives: it stays where it was
		return c.last >= 0
	}
	last := float64(c.base+int64(len(c.heard))) / cameraRate
	if len(c.heard) == 0 { // no sound at all: the clock is good enough
		n := len(c.takes)
		if n == 0 {
			return false
		}
		last = c.takes[n-1].at + time.Since(c.takes[n-1].born).Seconds()
	}
	if d := last - now - c.lag; c.last < 0 || (d < 0.5 || d > c.usual+4) && last > c.last { // while nothing arrives there is nothing to go back to
		c.lag = last - c.usual - now
	}
	c.last = last
	return true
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
	fps   int
	views []*view
	last  *frame
	when  float64 // the moment of the last picture
	until float64 // the beginning of the last recording that was opened
}

type view struct {
	*film
	at, fps float64
}

func newLens(c *Camera, box image.Rectangle, fps int) *lens {
	return &lens{cam: c, box: box, fps: fps, until: -1}
}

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
		box := l.box
		if l.cam.cut(t) { // each face gets its own size later
			box = image.Rect(0, 0, reelW, reelH)
		}
		l.views = append(l.views, &view{newFilmFrom(ctx, box, t, l.fps, &l.cam.said), t.at, float64(l.fps)})
	}
	for len(l.views) > 1 && l.views[1].at <= at {
		if _, _ = l.views[1].at0(at); l.views[1].last == nil && !l.views[1].ended {
			break // still opening: the last picture stays a little longer
		}
		l.views[0].close()
		l.views = l.views[1:]
	}
	if len(l.views) == 0 {
		if at > 0 {
			l.cam.again()
		}
	} else if v := l.views[0]; at >= v.at {
		if pic, end := v.at0(at); pic != nil && !end && v.count > int64((at-v.at)*v.fps)-int64(l.fps/5) { // not while it catches up
			if pic != l.last {
				l.cam.mu.Lock()
				l.cam.count++
				l.cam.mu.Unlock()
			}
			keep(&l.last, pic)
			l.when = at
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
func (v *view) at0(at float64) (*frame, bool) { return v.film.at(int64((at - v.at) * v.fps)) }

// newFilmFrom reads the pictures of a recording that is still coming.
func newFilmFrom(ctx context.Context, box image.Rectangle, t *take, fps int, said io.Writer) *film {
	ctx, cancel := context.WithCancel(ctx)
	f := &film{pics: make(chan *frame, 6), cancel: cancel}
	w, h := strconv.Itoa(box.Dx()), strconv.Itoa(box.Dy())
	cmd := gentle(ctx, 2, FFmpeg, slices.Concat([]string{"-v", "error", "-threads", "2", "-analyzeduration", "500000"}, audio.Pipe(), []string{"-an",
		"-vf", "fps=" + strconv.Itoa(fps) + ":start_time=0,scale=" + w + ":" + h + ":force_original_aspect_ratio=increase:out_color_matrix=bt709:out_range=tv,crop=" + w + ":" + h + ",setsar=1",
		"-pix_fmt", "yuv420p", "-f", "rawvideo", "pipe:1"})...)
	cmd.Stderr = said
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		close(f.pics)
		return f
	}
	f.read(ctx, cmd, box, func() { t.copy(ctx, in) })
	return f
}
