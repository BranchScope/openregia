package video

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"log/slog"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openregia/internal/flv"
	"openregia/internal/stream"
)

// wire is a connection inside this program. deaf makes everything that travels on it disappear, as a cable that was pulled out.
type wire struct {
	in, out chan []byte
	cut     chan struct{}
	deaf    *atomic.Bool
}

func (w wire) Send(ctx context.Context, b []byte) error {
	if w.deaf.Load() {
		return nil
	}
	select {
	case w.out <- b:
		return nil
	case <-w.cut:
	case <-ctx.Done():
	}
	return errors.New("cut")
}

func (w wire) Receive(ctx context.Context) ([]byte, error) {
	select {
	case b := <-w.in:
		return b, nil
	case <-w.cut:
	case <-ctx.Done():
	}
	return nil, errors.New("cut")
}

func (w wire) Alive(context.Context) bool { return !w.deaf.Load() }

// A computer makes the video, goes away, comes back, and goes silent: who receives it gets every picture and every piece of sound,
// one after the other, and can read them all. Needs ffmpeg.
func TestFar(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is missing")
	}
	for _, q := range []Quality{{Size: Size{W: 640, H: 360}, Video: 1200, Audio: 128, Seconds: true}, {Size: Size{W: 640, H: 360}, Video: 1500, Audio: 128, Frames: 60, Rate: 44100, Steady: true}} {
		t.Run(q.name(), func(t *testing.T) { t.Parallel(); far(t, q) })
	}
}

func (q Quality) name() string { return map[int]string{30: "30", 60: "60"}[q.fps()] }

func far(t *testing.T, q Quality) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	sound := make(chan stream.Stretch, 100)
	go func() { // a beep at the beginning of every second
		began := time.Now()
		for n := 0; ctx.Err() == nil; n++ {
			b := make([]byte, 0, 44100/10*4)
			for i := range 4410 {
				v := 0.0
				if n%10 < 2 {
					v = 12000 * math.Sin(2*math.Pi*880*float64(i)/44100)
				}
				b = binary.LittleEndian.AppendUint16(b, uint16(int16(v)))
				b = binary.LittleEndian.AppendUint16(b, uint16(int16(v)))
			}
			sound <- stream.Stretch{PCM: b, Pos: int64(n) * 4410}
			time.Sleep(time.Until(began.Add(time.Duration(n) * 100 * time.Millisecond)))
		}
	}()
	e := &Engine{Log: slog.Default(), Follow: func(int64) (<-chan stream.Stretch, func(), bool) { return sound, func() {}, true }}
	red := image.NewRGBA(image.Rect(0, 0, 200, 200))
	for i := range red.Pix {
		red.Pix[i] = map[int]uint8{0: 220, 1: 30, 2: 40, 3: 255}[i%4]
	}
	card := Card{Title: "Far away", Artist: "Somebody", Started: time.Now(), Length: 60, Cover: red}
	e.Show(Look{Station: "Test", Accent: color.RGBA{0, 160, 140, 255}, Bars: true}, card, nil)
	e.Set([]Output{{ID: "a", File: t.TempDir() + "/nobody.mkv", Quality: q}}, false)
	defer e.Close()
	e.mu.Lock()
	x := e.encoders[q]
	e.mu.Unlock()
	wait := func(what string, limit time.Duration, f func() bool) {
		t.Helper()
		at := time.Now()
		for ; !f(); time.Sleep(20 * time.Millisecond) {
			if time.Since(at) > limit {
				t.Fatalf("%s: not in %v", what, limit)
			}
		}
		t.Logf("%s: after %.1f s", what, time.Since(at).Seconds())
	}
	first, leaveFirst := x.join()
	var over atomic.Bool
	go func() {
		for range first {
		}
		over.Store(true)
	}()
	defer leaveFirst()
	time.Sleep(2 * time.Second) // by itself, for now
	if x.by.Load() != nil || x.apart.Load() {
		t.Fatal("nobody can help yet")
	}
	connect := func() (wire, *There) {
		a := wire{make(chan []byte, 4), make(chan []byte, 4), make(chan struct{}), &atomic.Bool{}}
		b := wire{a.out, a.in, a.cut, a.deaf}
		h := &There{Pipe: b, Codec: software, Clip: func(s string) string { return s }, Say: func(what string, args ...any) { t.Log(append([]any{"computer:", what}, args...)...) }}
		go func() { _ = e.Serve(ctx, a, FarHello{Name: "Studio"}) }()
		go func() { _ = h.Run(ctx) }()
		return a, h
	}
	there := func() bool { return x.by.Load() != nil }
	w, h := connect()
	wait("who was watching comes in again", 3*time.Second, over.Load)
	pieces, leave := x.join()
	wait("the work is divided", 6*time.Second, x.apart.Load)
	var got bytes.Buffer
	var gaps []string
	last, done := time.Now(), make(chan struct{})
	go func() {
		defer close(done)
		for b := range pieces {
			if d := time.Since(last); d > 2900*time.Millisecond && got.Len() > 0 {
				gaps = append(gaps, d.String())
			}
			last = time.Now()
			got.Write(b)
		}
	}()
	wait("the computer makes it", 10*time.Second, there)
	time.Sleep(3 * time.Second)
	e.Show(Look{Station: "Test", Accent: color.RGBA{200, 60, 40, 255}, Bars: true}, Card{Title: "Another one", Artist: "Somebody else", Started: time.Now(), Length: 60, Cover: red}, nil)
	time.Sleep(2 * time.Second)
	close(w.cut)
	wait("it goes away", 3*time.Second, func() bool { return !there() })
	time.Sleep(3 * time.Second)
	if h.Made.Load() < 100 {
		t.Errorf("the computer made %d pictures", h.Made.Load())
	}
	w, _ = connect()
	wait("it is back", 10*time.Second, there)
	time.Sleep(3 * time.Second)
	w.deaf.Store(true)
	wait("it goes silent", 3*time.Second, func() bool { return !there() })
	time.Sleep(3 * time.Second)
	leave()
	<-done
	if len(gaps) > 0 {
		t.Errorf("who watches waited too long: %v", gaps)
	}

	r := got.Bytes()[len(flv.Opening):]
	step := 1000 / float64(q.fps())
	at := map[byte]int64{flv.Picture: -1, flv.Sound: -1}
	most := map[byte]float64{flv.Picture: step + 1.01, flv.Sound: 1024000/float64(q.rate()) + 1.01}
	count, told := 0, false
	for _, p := range flv.Split(r) {
		if p.Setup() {
			if c := p.Content(); p.Kind() == flv.Sound { // without this the sound is taken for 44.1 kHz, and slows down
				rates := map[int]byte{48000: 3, 44100: 4}
				if len(c) < 4 || (c[2]&7)<<1|c[3]>>7 != rates[q.rate()] {
					t.Errorf("the sound does not say how it is made: % x", c)
				}
				told = true
			}
			continue
		}
		if !told {
			t.Fatal("something comes before the sound says how it is made")
		}
		k := p.Kind()
		if was := at[k]; was >= 0 && (p.At() <= was || float64(p.At()-was) > most[k]) {
			t.Errorf("kind %d goes from %d to %d ms", k, was, p.At())
		}
		at[k] = p.At()
		if k == flv.Picture {
			count++
		}
	}
	if d := at[flv.Picture] - at[flv.Sound]; d < -60 || d > 60 {
		t.Errorf("sound and pictures end %d ms apart", d)
	}
	cmd := exec.Command("ffmpeg", "-v", "error", "-i", "pipe:0", "-map", "0:v", "-map", "0:a", "-f", "null", "-progress", "pipe:1", "-")
	cmd.Stdin = bytes.NewReader(got.Bytes())
	var said bytes.Buffer
	cmd.Stderr = &said
	out, err := cmd.Output()
	if err != nil || said.Len() > 0 {
		t.Errorf("it cannot be read: %v %s", err, said.String()[:min(said.Len(), 1500)])
	}
	if s := string(out); !strings.Contains(s, "drop_frames=0") || !strings.Contains(s, "frame="+strconv.Itoa(count)+"\n") {
		t.Errorf("%d pictures arrived, and not all of them can be seen: %s", count, s[max(0, len(s)-300):])
	}
	t.Logf("%d pictures, %.1f s, all of them", count, float64(count)/float64(q.fps()))
}

// The recordings of a camera that were already sent to the computer and are over are not kept: each can take 24 MB.
func TestFarForgetsRecordings(t *testing.T) {
	c := NewCamera(1, func() {})
	defer c.Close()
	f := &Far{out: make(chan []byte, 1000), done: make(chan struct{}), stop: func() {}, taken: map[*take]bool{}}
	for i := range 20 {
		k := &take{at: float64(i), born: time.Now(), more: make(chan struct{})}
		k.add([]byte("film"))
		c.takes = append(c.takes, k) // as Start does, without the program that listens
		if n := len(c.takes); n > 1 {
			c.takes[n-2].end()
		}
		c.takes = c.takes[max(0, len(c.takes)-3):]
		f.watch(&tick{n: int64(i), camera: c})
	}
	if n := len(f.taken); n > 3 {
		t.Errorf("%d recordings kept", n)
	}
}

// shower tells a computer about one track after the other, and looks at what it has before the next one.
type shower struct {
	next func() []byte
	look func()
}

func (s shower) Receive(context.Context) ([]byte, error) {
	s.look()
	if b := s.next(); b != nil {
		return b, nil
	}
	return nil, errors.New("over")
}
func (shower) Send(context.Context, []byte) error { return nil }
func (shower) Alive(context.Context) bool         { return true }

// The photo and the logo stay there after hundreds of covers, and the covers of the past do not stay open.
func TestFarKeepsThePhoto(t *testing.T) {
	small := func(n int) image.Image {
		m := image.NewRGBA(image.Rect(0, 0, 16, 16))
		fillRect(m, m.Rect, color.RGBA{uint8(n), uint8(n >> 8), 99, 255})
		return m
	}
	f := &Far{out: make(chan []byte, 10), done: make(chan struct{}), stop: func() {}, names: map[image.Image]string{}, there: map[string]bool{}, clips: map[string]string{}}
	h := &There{}
	look := Look{Photo: small(70000), Logo: small(70001)}
	n, missing := 0, 0
	h.Pipe = shower{func() []byte {
		if len(f.out) == 0 && n < 500 {
			n++
			f.known(&shown{version: n, look: look, card: Card{Cover: small(40 * n)}})
		}
		if len(f.out) == 0 {
			return nil
		}
		return <-f.out
	}, func() {
		if s := h.shows[uint32(n)]; s != nil && (s.look.Photo == nil || s.look.Logo == nil || s.card.Cover == nil) {
			missing++
		}
	}}
	if _ = h.Run(t.Context()); n != 500 || missing > 0 {
		t.Errorf("after %d tracks a picture was missing %d times", n, missing)
	}
	if len(h.images) > pictures || len(h.order) != len(h.images) {
		t.Errorf("%d pictures kept, %d names", len(h.images), len(h.order))
	}
}
