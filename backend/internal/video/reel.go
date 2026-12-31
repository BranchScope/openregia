package video

import (
	"bufio"
	"encoding/binary"
	"os/exec"
	"slices"
	"strconv"
	"sync"
	"time"

	"openregia/internal/audio"
	"openregia/internal/flv"
)

// The devices that draw the video by themselves receive the camera alone, as soon as it is filmed, and show each
// picture when they hear the sound that goes with it. It arrives before that sound does, so even a few words are seen
// from the first to the last, and the server does not have to draw and encode the whole video for them.

// Shot is one picture of the camera, or what a decoder must know before the ones that follow.
type Shot struct {
	At    float64 // seconds, by the clock of the camera
	Key   bool    // complete: a decoder can begin here
	Setup bool
	Data  []byte // H.264, each piece after its length
}

const (
	reelW, reelH = 1280, 720
	reelKbps     = 2000
	reelKept     = 25. // seconds: nobody hears the radio later than this
)

// reel encodes the recordings of a camera once, for all the devices.
type reel struct {
	mu   sync.Mutex
	on   bool
	list []Shot
	gone int64 // shots no longer kept
	news chan struct{}
}

func (r *reel) add(s Shot) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.list = append(r.list, s)
	if s.Key && s.At-r.list[0].At > reelKept*1.5 { // from a complete picture, with what comes before it
		from := 0
		for i, x := range r.list {
			if x.Setup && s.At-x.At > reelKept {
				from = i
			}
		}
		r.gone += int64(from)
		r.list = slices.Clone(r.list[from:])
	}
	r.tell()
}

// tell wakes up who is waiting. With r.mu held.
func (r *reel) tell() {
	if r.news != nil {
		close(r.news)
		r.news = nil
	}
}

// Shots returns the pictures from number n on, the number of the next one, and a channel that closes when something
// changes.
func (c *Camera) Shots(n int64) (list []Shot, next int64, more <-chan struct{}) {
	r := &c.reel
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.on {
		r.on = true
		go c.roll()
	}
	if r.news == nil {
		r.news = make(chan struct{})
	}
	from := min(max(n-r.gone, 0), int64(len(r.list)))
	return slices.Clone(r.list[from:]), r.gone + int64(len(r.list)), r.news
}

// Begin is the number of the shot from which who hears a moment of the broadcast must begin.
func (c *Camera) Begin(moment time.Time) int64 {
	at := -1.
	if s := c.Script(); !s.Zero.IsZero() && !moment.IsZero() {
		at = moment.Sub(s.Zero).Seconds()
	}
	r := &c.reel
	r.mu.Lock()
	defer r.mu.Unlock()
	from := 0
	for i, x := range r.list {
		if x.Setup && x.At <= at {
			from = i
		}
	}
	return r.gone + int64(from)
}

// Script says when the camera must be seen.
type Script struct {
	Zero  time.Time // the moment of the broadcast when the clock of the camera began. Unknown at first
	Turns []Turn
	Over  float64 // when it was turned off, 0 while it is on
	Gone  bool    // nobody has to see it any longer
	n     int
}

// Turn shows the camera, or hides it, from a moment on.
type Turn struct {
	At   float64 `json:"at"`
	On   bool    `json:"on"`
	Spot string  `json:"spot,omitempty"`
	Cuts []Cut   `json:"cuts,omitempty"`
	Bare bool    `json:"bare,omitempty"` // the picture as it comes, without writing who is on air over it
}

func (c *Camera) Script() Script {
	c.mu.Lock()
	defer c.mu.Unlock()
	return Script{Zero: c.zero, Turns: slices.Clone(c.shown), Over: c.over, Gone: c.closed, n: c.news}
}

// Same tells whether nothing changed from another one.
func (s Script) Same(o Script) bool { return s.n == o.n }

// place tells the devices to which moment of the broadcast the camera belongs: at is the one shown in frame n.
func (c *Camera) place(n int64, at time.Time) {
	c.moment(n, 0) // it may have to guess
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || !c.found && c.last < 0 {
		return
	}
	c.behind = time.Since(at)
	zero := at.Add(-time.Duration((float64(n)/FPS + c.lag) * float64(time.Second)))
	if c.zero.IsZero() || zero.Sub(c.zero).Abs() > 50*time.Millisecond {
		c.zero = zero
		c.changed()
	}
}

// changed tells the devices that there is something new in the script. With c.mu held.
func (c *Camera) changed() {
	c.news++
	c.reel.mu.Lock()
	c.reel.tell()
	c.reel.mu.Unlock()
}

// roll encodes one recording after the other.
func (c *Camera) roll() {
	defer caught()
	last := -1.
	for c.ctx.Err() == nil {
		c.mu.Lock()
		now, over := float64(c.base+int64(len(c.heard)))/cameraRate, c.over > 0
		c.mu.Unlock()
		list := c.after(last, now)
		if len(list) == 0 {
			if over {
				return
			}
			if last < 0 { // the one there is began too long ago
				c.again()
			}
			select {
			case <-c.ctx.Done():
			case <-time.After(60 * time.Millisecond):
			}
			continue
		}
		last = list[0].at
		c.rollOne(list[0])
	}
}

func (c *Camera) rollOne(t *take) {
	w, h := strconv.Itoa(reelW), strconv.Itoa(reelH)
	rate := strconv.Itoa(reelKbps) + "k"
	cmd := exec.CommandContext(c.ctx, "nice", slices.Concat([]string{"-n", "3", "ffmpeg", "-v", "error", "-threads", "2", "-analyzeduration", "500000"}, audio.Pipe(), []string{"-an",
		"-vf", "fps=" + strconv.Itoa(FPS) + ":start_time=0,scale=" + w + ":" + h + ":force_original_aspect_ratio=increase:out_color_matrix=bt709:out_range=tv,crop=" + w + ":" + h + ",setsar=1",
		"-c:v", "libx264", "-preset", "superfast", "-tune", "zerolatency", "-profile:v", "main", "-threads", "2", "-g", strconv.Itoa(FPS), "-keyint_min", strconv.Itoa(FPS), "-sc_threshold", "0",
		"-b:v", rate, "-maxrate", rate, "-bufsize", rate, "-pix_fmt", "yuv420p", "-color_range", "tv", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709",
		"-flush_packets", "1", "-flvflags", "no_duration_filesize", "-f", "flv", "pipe:1"})...)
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
	r := bufio.NewReaderSize(out, 1<<16)
	if _, err := r.Discard(len(flv.Opening)); err != nil {
		return
	}
	var setup []byte
	for {
		tag, err := flv.Read(r)
		if err != nil {
			return
		}
		if s, ok := shotIn(tag, t.at); ok {
			if s.Setup {
				setup = s.Data
				continue
			}
			if s.Key { // each second can be the first one for somebody
				c.reel.add(Shot{At: s.At, Setup: true, Data: setup})
			}
			c.reel.add(s)
		}
	}
}

// shotIn reads a picture out of a piece of FLV.
func shotIn(tag []byte, from float64) (Shot, bool) {
	if tag[0]&0x1f != flv.Picture || len(tag) < 11+5+4+1 || tag[12] > 1 {
		return Shot{}, false
	}
	ms := binary.BigEndian.Uint32([]byte{tag[7], tag[4], tag[5], tag[6]})
	return Shot{At: from + float64(ms)/1000, Key: tag[11]>>4 == 1, Setup: tag[12] == 0, Data: tag[16 : len(tag)-4]}, true
}
