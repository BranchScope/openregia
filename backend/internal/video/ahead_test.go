package video

import (
	"context"
	"encoding/binary"
	"image/color"
	"log/slog"
	"math"
	"os/exec"
	"slices"
	"testing"
	"time"

	"openregia/internal/carry"
	"openregia/internal/flv"
	"openregia/internal/stream"
)

// station plays a tone that climbs, in pieces of a tenth of a second, from a place of its broadcast on.
type station struct {
	began time.Time
	hz    stream.Hz
}

func (s *station) pcm(from, to int64) []byte {
	b := make([]byte, 0, (to-from)*4)
	for i := from; i < to; i++ {
		t := s.hz.Sec(i)
		v := uint16(int16(12000 * math.Sin(2*math.Pi*(300*t+10*t*t))))
		b = binary.LittleEndian.AppendUint16(binary.LittleEndian.AppendUint16(b, v), v)
	}
	return b
}

func (s *station) follow(from int64) (<-chan stream.Stretch, func(), bool) {
	part := s.hz.Of(.1)
	now := s.hz.Of(time.Since(s.began).Seconds())
	if from < 0 { // milliseconds
		from = max(now+s.hz.Of(float64(from)/1000), 0)
	}
	ch, quit := make(chan stream.Stretch), make(chan struct{})
	go func() {
		defer close(ch)
		for at := from / part * part; ; at += part {
			select {
			case <-time.After(time.Until(s.began.Add(s.hz.Time(at + part)))):
			case <-quit:
				return
			}
			select {
			case ch <- stream.Stretch{PCM: s.pcm(at, at+part), Pos: at, Hz: s.hz}:
			case <-quit:
				return
			}
		}
	}()
	return ch, func() { close(quit) }, true
}

// received is what came out of an encoder, with the clock of who received it.
type received struct {
	flv.Tag
	at time.Time
	in carry.Moment // of a complete picture
}

func listenTo(pieces <-chan []byte, until func(received) bool) (out []received) {
	var m carry.Moment
	for b := range pieces {
		if len(out) == 0 && len(b) > len(flv.Opening) && string(b[:3]) == "FLV" {
			b = b[len(flv.Opening):]
		}
		for _, t := range flv.Split(b) {
			if x, ok := carry.ReadMoment(t); ok {
				m = x
				continue
			}
			if t.Setup() {
				continue
			}
			r := received{Tag: t, at: time.Now()}
			if t.Whole() {
				r.in, m = m, carry.Moment{}
			}
			if out = append(out, r); until(r) {
				return
			}
		}
	}
	return
}

// Two programs make the same video, one after the other. Each complete picture says its moment, the sound of both is cut at the same
// places, and the first one, before leaving, makes in a moment the seconds that come.
func TestAhead(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is missing")
	}
	for _, hz := range []stream.Hz{0, stream.HighRate} {
		t.Run(hz.String(), func(t *testing.T) { t.Parallel(); testAhead(t, hz) })
	}
}

func testAhead(t *testing.T, hz stream.Hz) {
	s := &station{began: time.Now().Add(-10 * time.Second), hz: hz}
	q := Quality{Size: Size{W: 320, H: 180}, Video: 300, Audio: 64, Seconds: true}
	begin := func() (*Engine, <-chan []byte) {
		e := &Engine{Log: slog.Default(), Follow: s.follow, Count: 9}
		e.Show(Look{Station: "Test", Accent: color.RGBA{0, 160, 140, 255}, Bars: true}, Card{Title: "One", Started: s.began, Length: 60}, nil)
		e.Set([]Output{{ID: "a", File: t.TempDir() + "/nobody.mkv", Quality: q}}, false)
		e.mu.Lock()
		x := e.encoders[q]
		e.outputs["a"].apart.Store(true) // as if somebody kept the pieces
		e.mu.Unlock()
		pieces, leave := x.joinMarked()
		t.Cleanup(leave)
		return e, pieces
	}
	one, a := begin()
	end := time.Now().Add(4 * time.Second)
	first := listenTo(a, func(r received) bool { return time.Now().After(end) })
	now := s.hz.Of(time.Since(s.began).Seconds())
	if !one.Ahead(&Tape{Hz: s.hz, Till: now + s.hz.Of(60), Samples: s.pcm, Scenes: []Scene{{Pos: now + s.hz.Of(5), Card: Card{Title: "Two", Started: time.Now().Add(5 * time.Second), Length: 60}}}}) {
		t.Fatal("it does not run")
	}
	ran := time.Now()
	till := first[len(first)-1].At() + 20000
	first = append(first, listenTo(a, func(r received) bool { return r.At() > till })...)
	if d := time.Since(ran); d > 12*time.Second {
		t.Errorf("twenty seconds of video took %v", d)
	}
	one.Close()
	two, b := begin()
	end = time.Now().Add(4 * time.Second)
	second := listenTo(b, func(r received) bool { return time.Now().After(end) })
	two.Close()

	if one.Late()+two.Late() > 0 {
		t.Skip("this computer is too busy: some pictures were left out")
	}
	// In each one everything is regular, also where it begins to run.
	moments := func(l []received) (map[time.Duration]int64, []received) {
		out := map[time.Duration]int64{}
		var sound []received
		last, was := int64(-1), received{}
		for _, r := range l {
			if r.Kind() == flv.Sound {
				if n := len(sound); n > 0 && (r.At()-sound[n-1].At() < 20 || r.At()-sound[n-1].At() > 23) {
					t.Errorf("from a piece of sound to the next, at %d: %d ms", r.At(), r.At()-sound[n-1].At())
				}
				sound = append(sound, r)
				continue
			}
			if d := r.At() - last; last >= 0 && (d < 30 || d > 70) { // the odd ones may be missing, when nothing moves
				t.Errorf("from a picture to the next, at %d: %d ms", r.At(), d)
			}
			last = r.At()
			if !r.Whole() {
				continue
			}
			if r.in.Of != 9 {
				t.Errorf("the complete picture at %d does not say its moment", r.At())
				continue
			}
			if was.Of(9) && ((r.in.At-was.in.At)-time.Duration(r.At()-was.At())*time.Millisecond).Abs() > 2*time.Millisecond {
				t.Errorf("at %d the video goes at another pace than the broadcast", r.At())
			}
			out[r.in.At] = r.At()
			was = r
		}
		return out, sound
	}
	m1, s1 := moments(first)
	m2, s2 := moments(second)
	both := 0
	for at, x := range m2 {
		y, ok := m1[at]
		if !ok {
			continue
		}
		both++
		// The pieces of sound of the two begin together.
		near := func(l []received, at int64) int64 {
			for _, r := range l {
				if r.At() >= at-1 {
					return r.At() - at
				}
			}
			return 99
		}
		if a, b := near(s1, y), near(s2, x); a-b > 1 || b-a > 1 {
			t.Errorf("the sound of the picture at %v begins %d ms after it, or %d", at, a, b)
		}
	}
	if both < 2 {
		t.Errorf("only %d complete pictures at the same moment, out of %d and %d", both, len(m1), len(m2))
	}
}

func (r received) Of(n uint64) bool { return r.in.Of == n }

func TestPadded(t *testing.T) {
	for _, rate := range []int{0, 44100} {
		q := Quality{Rate: rate}
		for n := range int64(2000) {
			at := n * PerTick / 2
			p := q.padded(at).pad
			if piece := 1024 * float64(Rate) / float64(q.rate()); math.Abs(math.Remainder(float64(at)-float64(p), piece)) > 0.51 || p < 0 || float64(p) > piece+1 {
				t.Fatalf("at %d: %d", at, p)
			}
		}
	}
	if (Quality{}).padded(-1).pad != 0 {
		t.Error("nobody knows where it is")
	}
}

// What takes the place of the sound of the station does it little by little.
func TestRunOn(t *testing.T) {
	e := &Engine{Log: slog.Default()}
	ctx, stop := context.WithCancel(context.Background())
	level := func(v int16, n int) (b []byte) {
		for range 2 * n {
			b = binary.LittleEndian.AppendUint16(b, uint16(v))
		}
		return b
	}
	var got []byte
	in := writer(func(b []byte) { got = append(got, b...); stop() })
	e.runOn(ctx, &Tape{Till: 44100, Samples: func(from, to int64) []byte { return level(-9000, int(to-from)) }}, 0, level(9000, 2000), in)
	was := int16(9000)
	for i := 0; i < len(got); i += 4 {
		v := int16(binary.LittleEndian.Uint16(got[i:]))
		if v > was || was-v > 40 {
			t.Fatalf("from %d to %d at sample %d", was, v, i/4)
		}
		was = v
	}
	if was != -9000 {
		t.Error("it does not get there:", was)
	}
}

// The sound is where its place says: ffmpeg must not lose the beginning.
func TestPlaceOfSound(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is missing")
	}
	e, j := &Engine{Log: slog.Default()}, newJar()
	var b []byte
	for i := range 2 * 44100 {
		v := int16(9000)
		if i >= 44100 { // two channels: from half a second on
			v = -9000
		}
		b = binary.LittleEndian.AppendUint16(b, uint16(v))
	}
	sound := make(chan stream.Stretch, 1)
	sound <- stream.Stretch{PCM: b}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { e.pour(ctx, sound, 0, j); close(done) }()
	defer func() { stop(); <-done }()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		j.mu.Lock()
		first := j.next - int64(len(j.buf)/2)
		i := slices.IndexFunc(j.buf, func(v int16) bool { return v < 0 })
		j.mu.Unlock()
		if i < 0 {
			continue
		}
		if at := first + int64(i/2); at < Rate/2-5 || at > Rate/2+5 {
			t.Errorf("what is at %d says that it is at %d", Rate/2, at)
		}
		return
	}
	t.Fatal("no sound")
}

type writer func([]byte)

func (w writer) Write(b []byte) (int, error) { w(b); return len(b), nil }
