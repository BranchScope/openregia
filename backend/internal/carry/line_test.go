package carry

import (
	"bufio"
	"bytes"
	"slices"
	"testing"
	"time"

	"openregia/internal/flv"
)

// seen is a picture or a piece of sound that the platform received.
type seen struct {
	flv.Tag
	late time.Duration // against the clock
}

func (p *paper) all() (pictures, sound []seen) {
	p.mu.Lock()
	defer p.mu.Unlock()
	r := bufio.NewReader(bytes.NewReader(p.b.Bytes()[len(flv.Opening):]))
	for i := 0; ; {
		t, err := flv.Read(r)
		if err != nil {
			return
		}
		if t.Setup() {
			continue
		}
		x := seen{t, p.at[min(i, len(p.at)-1)].Sub(p.at[0]) - time.Duration(t.At())*time.Millisecond}
		if i++; t.Kind() == flv.Sound {
			sound = append(sound, x)
		} else {
			pictures = append(pictures, x)
		}
	}
}

// marked puts the moments of the broadcast among the pieces of a film that begins at one of them.
func marked(tags []flv.Tag, from time.Duration, of uint64) (out []flv.Tag) {
	for _, t := range tags {
		if t.Whole() {
			out = append(out, Moment{from + time.Duration(t.At())*time.Millisecond, of}.Tag(t.At()))
		}
		out = append(out, t)
	}
	return out
}

// begin opens the live, and sends what comes before a picture of a film together with it.
func (c *city) begin(t *testing.T, tags []flv.Tag) (l *Line, rest []flv.Tag) {
	t.Helper()
	l, err := Open(Order{ID: "7", To: "rtmp://x/y", Hold: 60, FPS: 30, Rate: 48000})
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for range l.Events {
		}
	}()
	var heads []byte
	for i, x := range tags {
		if _, moment := ReadMoment(x); moment || x.Setup() {
			heads = append(heads, x...)
		} else if x.Whole() {
			_ = l.Start(append(heads, x...))
			return l, tags[i+1:]
		}
	}
	t.Fatal("no complete picture")
	return nil, nil
}

// An update as it should be: OpenRegia runs ahead before leaving, and the next one goes on from the same moment of the broadcast, though
// it is not as punctual. Who watches gets each picture of the film once, in order, at its time: nothing else tells that somebody left.
func TestNobodyNotices(t *testing.T) {
	c := serve(t)
	dir := t.TempDir()
	live := film(t, dir, "live.flv", "testsrc2=", "320x180", "24")
	pictures := slices.DeleteFunc(slices.Clone(live), func(x flv.Tag) bool { return x.Kind() != flv.Picture || x.Setup() })
	for _, late := range []time.Duration{-300 * time.Millisecond, 0, 250 * time.Millisecond} { // the second one, compared to the first
		t.Run(late.String(), func(t *testing.T) {
			began := time.Now()
			at := func(x flv.Tag) time.Time { return began.Add(time.Duration(x.At()) * time.Millisecond) }
			l, left := c.begin(t, marked(live, time.Hour, 5))
			ahead := false
			for _, x := range left {
				if x.At() >= 4500 && !ahead {
					ahead = true
					_ = l.Ahead()
				}
				if x.At() >= 12000 {
					break
				}
				if x.At() < 4500 {
					time.Sleep(time.Until(at(x)))
				}
				_ = l.Piece(x)
			}
			l.Leave()
			time.Sleep(time.Until(began.Add(6300 * time.Millisecond)))
			// The new one has a time of its own, and starts from wherever it is.
			var again []flv.Tag
			for _, x := range marked(live, time.Hour, 5) {
				if x.Setup() && x.At() == 0 && len(again) < 3 {
					if _, moment := ReadMoment(x); !moment {
						again = append(again, x)
					}
				} else if x.At() >= 6000 {
					again = append(again, x.Moved(x.At()-6000))
				}
			}
			l, left = c.begin(t, again)
			for _, x := range left {
				time.Sleep(time.Until(at(x).Add(6*time.Second + late)))
				if x.At() > 11000 {
					break
				}
				_ = l.Piece(x)
			}
			_ = l.Bye()
			time.Sleep(500 * time.Millisecond)
			p := c.visits()[len(c.visits())-1]
			got, sound := p.all()
			for i, x := range got {
				if i >= len(pictures) || !bytes.Equal(x.Content(), pictures[i].Content()) {
					t.Fatalf("the picture at %d ms is not the one that comes after", x.At())
				}
				if d := x.At() - pictures[i].At() + pictures[0].At(); d < -2 || d > 2 {
					t.Fatalf("the picture at %d ms goes at %d", pictures[i].At(), x.At())
				}
				if x.late > 400*time.Millisecond || x.late < -400*time.Millisecond {
					t.Fatalf("the picture at %d ms leaves %v late", x.At(), x.late)
				}
			}
			for i := range sound[1:] {
				if d := sound[i+1].At() - sound[i].At(); d < 20 || d > 23 {
					t.Errorf("from a piece of sound to the next, at %d: %d ms", sound[i].At(), d)
				}
			}
			if n := len(got); n < 480 {
				t.Errorf("only %d pictures", n)
			}
		})
	}
}

// Without a word: the last pictures repeat, from a complete one on, and for a player it is a stream like any other.
func TestPicturesRepeat(t *testing.T) {
	c := serve(t)
	dir := t.TempDir()
	l, left := c.begin(t, film(t, dir, "live.flv", "testsrc2=", "320x180", "8"))
	began := time.Now()
	for _, x := range left {
		if x.At() > 3400 {
			break
		}
		time.Sleep(time.Until(began.Add(time.Duration(x.At()) * time.Millisecond)))
		_ = l.Piece(x)
	}
	l.Leave()
	time.Sleep(5 * time.Second)
	p := c.visits()[0]
	got, _ := p.all()
	was := map[string]int{}
	worst := 0
	for i, x := range got {
		if at, ok := was[string(x.Content())]; ok {
			worst = max(worst, i-at)
		} else if x.At() > 3500 {
			t.Fatalf("at %d ms there is a picture that nobody made", x.At())
		}
		was[string(x.Content())] = i
	}
	if worst < 30 || worst > 90 {
		t.Errorf("they repeat every %d pictures", worst)
	}
	if n := len(got); n < 240 || n > 265 {
		t.Errorf("%d pictures in eight seconds and a half", n)
	}
	p.look(t, dir)
}

func TestRecent(t *testing.T) {
	picture := func(whole bool, n byte) flv.Tag {
		kind := byte(0x27)
		if whole {
			kind = 0x17
		}
		return tag(flv.Picture, int64(n), []byte{kind, 1, 0, 0, 0, n})
	}
	var r recent
	for i := range 200 {
		r.add(picture(i%10 == 0, byte(i)), 20)
		if n := len(r.list); i > 40 && (n < 20 || n > 31) || r.starts[0] != 0 || r.list[0][0] != 0x17 {
			t.Fatalf("after %d pictures: %d, from %x", i, n, r.list[0][0])
		}
	}
	if r.size != 21*len(r.list) {
		t.Errorf("%d bytes for %d pictures", r.size, len(r.list))
	}
}

func TestMoment(t *testing.T) {
	m := Moment{3*time.Hour + 1, 7}
	x := m.Tag(1 << 30)
	if got, ok := ReadMoment(x); !ok || got != m || x.At() != 1<<30 || !x.Setup() {
		t.Error(got, ok, x.At())
	}
	for _, b := range [][]byte{nil, []byte("openregia"), []byte("onMetaDataaaaaaaaaaaaaaaa")} {
		if _, ok := ReadMoment(tag(flv.Facts, 0, b)); ok {
			t.Errorf("%q", b)
		}
	}
	k := known{1000, m}
	if at, ok := k.place(Moment{m.At + time.Second, 7}); !ok || at != 2000 || k.when(3000) != m.At+2*time.Second {
		t.Error(at, ok)
	}
	if _, ok := k.place(Moment{m.At, 8}); ok {
		t.Error("two counts that have nothing to do with each other")
	}
}
