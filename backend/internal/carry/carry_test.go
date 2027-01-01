package carry

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"openregia/internal/flv"
)

// paper is a platform that writes down what it receives, and when.
type paper struct {
	mu    sync.Mutex
	b     bytes.Buffer
	at    []time.Time
	air   chan struct{}
	over  chan string
	bye   time.Time
	codec string
}

func (p *paper) write(b []byte) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.b.Len() > 0 {
		p.at = append(p.at, time.Now())
	} else {
		close(p.air)
	}
	p.b.Write(b)
	return true
}
func (p *paper) onAir() <-chan struct{} { return p.air }
func (p *paper) ended() <-chan string   { return p.over }
func (p *paper) close(time.Duration) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.bye = time.Now()
	return ""
}

type city struct {
	mu   sync.Mutex
	seen []*paper
}

func (c *city) open(_, codec string) (platform, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p := &paper{codec: codec, air: make(chan struct{}), over: make(chan string, 1)}
	c.seen = append(c.seen, p)
	return p, nil
}

func (c *city) visits() []*paper {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]*paper(nil), c.seen...)
}

func film(t *testing.T, dir, name, picture, size, seconds string) []flv.Tag {
	t.Helper()
	return filmIn(t, flv.H264, dir, name, picture, size, seconds)
}

func filmIn(t *testing.T, codec, dir, name, picture, size, seconds string) []flv.Tag {
	t.Helper()
	to := filepath.Join(dir, name)
	args := []string{"-v", "error", "-y", "-f", "lavfi", "-i", picture + "s=" + size + ":r=30", "-f", "lavfi", "-i", "sine=r=48000", "-t", seconds, "-pix_fmt", "yuv420p", "-g", "30", "-c:v"}
	args = append(args, map[string][]string{
		flv.H264: {"libx264", "-preset", "superfast", "-sc_threshold", "0", "-bf", "0"},
		flv.HEVC: {"libx265", "-preset", "ultrafast", "-x265-params", "log-level=none:bframes=0:scenecut=0:open-gop=0"},
		flv.AV1:  {"libsvtav1", "-preset", "12", "-svtav1-params", "pred-struct=1:rc=2:scd=0", "-b:v", "500k"},
	}[codec]...)
	if b, err := exec.Command("ffmpeg", append(args, "-c:a", "aac", "-flvflags", "no_duration_filesize", "-f", "flv", to)...).CombinedOutput(); err != nil {
		if codec != flv.H264 {
			t.Skipf("this ffmpeg does not make it: %s", b)
		}
		t.Fatalf("%v %s", err, b)
	}
	b, _ := os.ReadFile(to)
	return flv.Split(b[len(flv.Opening):])
}

// play sends a film as OpenRegia does: the first second runs, as after every start. stall stops it for a while.
func play(l *Line, tags []flv.Tag, from time.Time, end <-chan struct{}, stall func(at int64) time.Duration) {
	heads := []byte{}
	started := false
	for _, t := range tags {
		if t.Setup() {
			heads = append(heads, t...)
			continue
		}
		at := time.Duration(t.At())*time.Millisecond - 700*time.Millisecond // the encoder takes that long to start
		if d := stall(t.At()); d > 0 {
			time.Sleep(d)
		}
		select {
		case <-end:
			return
		case <-time.After(time.Until(from.Add(at))):
		}
		switch {
		case !started && t.Whole():
			started = true
			_ = l.Start(append(heads, t...))
		case started:
			_ = l.Piece(t)
		}
	}
}

func never(int64) time.Duration { return 0 }

func serve(t *testing.T) *city {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is missing")
	}
	c := &city{}
	at := filepath.Join(t.TempDir(), "s")
	ln, err := net.Listen("unix", at)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CARRIER", at)
	s := &Server{open: c.open}
	go func() { _ = s.Serve(ln) }()
	t.Cleanup(func() { ln.Close(); s.Close() })
	return c
}

// look reads what a platform received: every moment must follow the one before, at the pace of a clock.
func (p *paper) look(t *testing.T, dir string) (pictures int) {
	t.Helper()
	p.mu.Lock()
	b, at := bytes.Clone(p.b.Bytes()), append([]time.Time(nil), p.at...)
	p.mu.Unlock()
	last := map[byte]int64{}
	r := bufio.NewReader(bytes.NewReader(b[len(flv.Opening):]))
	var low, high, first time.Duration
	setups := 0
	for i := 0; ; i++ {
		tag, err := flv.Read(r)
		if err != nil {
			break
		}
		if tag.Setup() {
			setups++
			i--
			continue
		}
		if was, ok := last[tag.Kind()]; ok {
			if d := tag.At() - was; d <= 0 || d > 60 {
				t.Errorf("type %d: from %d to %d ms", tag.Kind(), was, tag.At())
			}
		}
		last[tag.Kind()] = tag.At()
		if tag.Kind() == flv.Picture && i < len(at) {
			pictures++
			late := at[i].Sub(at[0]) - time.Duration(tag.At())*time.Millisecond
			if pictures == 60 { // it has settled
				first, low, high = late, late, late
			} else if pictures > 60 {
				low, high = min(low, late), max(high, late)
			}
		}
	}
	t.Logf("%d pictures, %d ms of sound and %d ms of video; against the clock: from %v to %v", pictures, last[flv.Sound], last[flv.Picture], (low - first).Round(time.Millisecond), (high - first).Round(time.Millisecond))
	if setups != 3 {
		t.Errorf("the platform was told %d times how to read the video, instead of 3", setups)
	}
	if low < first-120*time.Millisecond || high > first+150*time.Millisecond {
		t.Errorf("the platform sees the time run or slow down")
	}
	to := filepath.Join(dir, "seen.flv")
	_ = os.WriteFile(to, b, 0o600)
	if said, _ := exec.Command("ffmpeg", "-v", "warning", "-i", to, "-f", "null", "-").CombinedOutput(); strings.TrimSpace(string(said)) != "" {
		t.Errorf("a player complains: %s", said)
	}
	return pictures
}

func raw(tags []flv.Tag) (b []byte) {
	for _, t := range tags {
		b = append(b, t...)
	}
	return b
}

// An update: OpenRegia goes away for a while and comes back. The platform must see one stream, with the card in between.
func TestUpdate(t *testing.T) {
	for _, codec := range []string{flv.H264, flv.HEVC, flv.AV1} {
		t.Run(codec, func(t *testing.T) { update(t, codec) })
	}
}

func update(t *testing.T, codec string) {
	c := serve(t)
	dir := t.TempDir()
	live, card := filmIn(t, codec, dir, "live.flv", "testsrc2=", "320x180", "20"), filmIn(t, codec, dir, "card.flv", "color=c=navy:", "320x180", "2")
	order := Order{ID: "7", To: "rtmp://x/y", Hold: 60, FPS: 30, Rate: 48000}
	for round := range 3 {
		l, err := Open(order)
		if err != nil || !l.Apart {
			t.Fatal(err)
		}
		if e := <-l.Events; !e.Here || e.Codec != []string{"", codec, codec}[round] || e.OnAir != (round > 0) {
			t.Errorf("who comes the time number %d hears %+v", round+1, e)
		}
		go func() {
			for range l.Events {
			}
		}()
		end := make(chan struct{})
		done := make(chan struct{})
		go func() { play(l, live, time.Now(), end, never); close(done) }()
		time.Sleep(time.Second)
		_ = l.Card(raw(card))
		time.Sleep(5 * time.Second)
		close(end)
		<-done
		if round < 2 {
			l.Leave()
			time.Sleep(4 * time.Second)
			Hello()
		} else {
			_ = l.Bye()
			time.Sleep(300 * time.Millisecond)
		}
	}
	if n := len(c.visits()); n != 1 {
		t.Fatalf("the platform was called %d times", n)
	}
	p := c.visits()[0]
	if p.codec != codec {
		t.Errorf("the platform was told %q", p.codec)
	}
	if n := p.look(t, dir); n < 730 {
		t.Errorf("only %d pictures in 26 seconds", n)
	}
	if p.bye.IsZero() {
		t.Error("nobody said goodbye")
	}
}

// Little stops are nobody's business; a long one shows the card, then the live goes on.
func TestStall(t *testing.T) {
	c := serve(t)
	dir := t.TempDir()
	live, card := film(t, dir, "live.flv", "testsrc2=", "320x180", "20"), film(t, dir, "card.flv", "color=c=navy:", "320x180", "2")
	l, _ := Open(Order{ID: "7", To: "rtmp://x/y", Hold: 60, FPS: 30, Rate: 48000})
	_ = l.Card(raw(card))
	stopped := false
	play(l, live, time.Now(), nil, func(at int64) time.Duration {
		if at > 5000 && !stopped {
			stopped = true
			return 6 * time.Second
		}
		return 0
	})
	_ = l.Bye()
	time.Sleep(300 * time.Millisecond)
	if n := len(c.visits()); n != 1 {
		t.Fatalf("the platform was called %d times", n)
	}
	b := c.visits()[0]
	b.mu.Lock()
	last := int64(0)
	worst := int64(0)
	r := bufio.NewReader(bytes.NewReader(b.b.Bytes()[len(flv.Opening):]))
	for {
		tag, err := flv.Read(r)
		if err != nil {
			break
		}
		if tag.Kind() == flv.Picture && !tag.Setup() {
			worst, last = max(worst, tag.At()-last), tag.At()
		}
	}
	b.mu.Unlock()
	t.Logf("%d ms in all, the longest step is %d ms", last, worst)
	if worst > 3300 || last < 18500 || last > 20500 {
		t.Error("the live lost its time")
	}
}

func closed(l *Line, within time.Duration) bool {
	end := time.After(within)
	for {
		select {
		case e, ok := <-l.Events:
			if !ok || e.Closed {
				return true
			}
		case <-end:
			return false
		}
	}
}

// The ways a live ends.
func TestEnds(t *testing.T) {
	c := serve(t)
	dir := t.TempDir()
	live, card := film(t, dir, "live.flv", "testsrc2=", "320x180", "8"), raw(film(t, dir, "card.flv", "color=c=navy:", "320x180", "2"))
	other := film(t, dir, "other.flv", "testsrc2=", "640x360", "8")
	begin := func(o Order, f []flv.Tag, card []byte) *Line {
		l, err := Open(o)
		if err != nil {
			t.Fatal(err)
		}
		go play(l, f, time.Now(), nil, never)
		time.Sleep(500 * time.Millisecond)
		if card != nil {
			_ = l.Card(card)
		}
		time.Sleep(1500 * time.Millisecond)
		return l
	}
	gone := func(i int) bool { p := c.visits()[i]; p.mu.Lock(); defer p.mu.Unlock(); return !p.bye.IsZero() }
	// OpenRegia does not come back.
	begin(Order{ID: "1", To: "a", Hold: 2, FPS: 30, Rate: 48000}, live, card).Leave()
	time.Sleep(time.Second)
	if gone(0) {
		t.Error("it did not wait")
	}
	time.Sleep(1500 * time.Millisecond)
	if !gone(0) {
		t.Error("it waits forever")
	}
	// It goes away before the card is ready: better to say goodbye than to freeze.
	begin(Order{ID: "2", To: "a", Hold: 60, FPS: 30, Rate: 48000}, live, nil).Leave()
	time.Sleep(200 * time.Millisecond)
	if !gone(1) {
		t.Error("frozen")
	}
	// It comes back with another address, or another quality: the platform starts over.
	begin(Order{ID: "3", To: "a", Hold: 60, FPS: 30, Rate: 48000}, live, card).Leave()
	l := begin(Order{ID: "3", To: "b", Hold: 60, FPS: 30, Rate: 48000}, live, card)
	if len(c.visits()) != 4 || !gone(2) || gone(3) {
		t.Errorf("another address: %d", len(c.visits()))
	}
	l.Leave()
	if l = begin(Order{ID: "3", To: "b", Hold: 60, FPS: 30, Rate: 48000}, other, card); !closed(l, time.Second) || !gone(3) {
		t.Error("another quality on the same connection")
	}
	// The platform hangs up, and OpenRegia gets to know what it said.
	l = begin(Order{ID: "4", To: "a", Hold: 60, FPS: 30, Rate: 48000}, live, card)
	c.visits()[len(c.visits())-1].over <- "bad key"
	said := ""
	for e := range l.Events {
		if e.Closed {
			said = e.Said
		}
	}
	if said != "bad key" {
		t.Errorf("said %q", said)
	}
	// Two at once with the same name: the last one stays.
	a := begin(Order{ID: "5", To: "a", Hold: 60, FPS: 30, Rate: 48000}, live, card)
	n := len(c.visits())
	b := begin(Order{ID: "5", To: "a", Hold: 60, FPS: 30, Rate: 48000}, live, card)
	if !closed(a, time.Second) || closed(b, 200*time.Millisecond) || len(c.visits()) != n {
		t.Error("two at once")
	}
	_ = b.Bye()
	if !closed(b, time.Second) {
		t.Error("no answer to the goodbye")
	}
}

// Without the separate program the same work is done here.
func TestAlone(t *testing.T) {
	t.Setenv("CARRIER", "/nowhere")
	if Apart() {
		t.Fatal("there is one")
	}
	l, err := Open(Order{ID: "1", To: "rtmp://127.0.0.1:1/x", FPS: 30, Rate: 48000})
	if err != nil || l.Apart {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is missing")
	}
	go play(l, film(t, t.TempDir(), "live.flv", "testsrc2=", "320x180", "8"), time.Now(), nil, never)
	for e := range l.Events {
		if e.Closed && strings.Contains(e.Said, "refused") {
			return
		}
		t.Log(e)
	}
	t.Error("nobody said that the platform refused")
}

var _ io.Writer = (*tail)(nil)
