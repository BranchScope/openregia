package stream

import (
	"encoding/binary"
	"io"
	"sync/atomic"
	"testing"
	"time"
)

// station imitates Liquidsoap: it sends the number of every sample, as the sound of the station and, on the other side of the
// stereo, as that of an address.
type fakeStation struct {
	h      *Hub
	m      *Mount
	o      *Own
	now    atomic.Int64 // samples played
	began  atomic.Int64 // what had been played when the other one was connected. Below zero: it is off
	own    atomic.Pointer[io.PipeWriter]
	refuse atomic.Bool
	ons    atomic.Int64
}

func ramp(from int64, n int, side int) []byte {
	b := make([]byte, n*masterBlock)
	for i := range n {
		binary.LittleEndian.PutUint16(b[i*masterBlock+side*2:], uint16((from+int64(i))%30000+1))
	}
	return b
}

func play(t *testing.T) *fakeStation {
	h := NewHub()
	h.Sync(1, map[string]int{"a/.master": 1411})
	f := &fakeStation{h: h, m: h.Mount("a/.master")}
	f.began.Store(-1)
	f.o = &Own{Name: "x", On: func() bool {
		f.ons.Add(1)
		if f.refuse.Load() {
			return false
		}
		r, w := io.Pipe()
		f.began.Store(-2) // at the next piece
		f.own.Store(w)
		go f.o.Receive(r, func() { w.CloseWithError(io.ErrClosedPipe) })
		return true
	}, Off: func() {
		if w := f.own.Swap(nil); w != nil {
			w.Close()
		}
		f.began.Store(-1)
	}, After: func() (int64, bool) { v := f.began.Load(); return v, v >= 0 }}
	r, w := io.Pipe()
	go h.Publish(f.m, Master, r, func() { r.Close() })
	tick := time.NewTicker(20 * time.Millisecond)
	t.Cleanup(func() { tick.Stop(); w.Close() })
	go func() {
		for range tick.C {
			n := f.now.Load()
			if _, err := w.Write(ramp(n, 882, 0)); err != nil {
				return
			}
			if o := f.own.Load(); o != nil {
				f.began.CompareAndSwap(-2, n)
				go o.Write(ramp(n, 882, 1))
				time.Sleep(time.Millisecond)
			}
			f.now.Add(882)
		}
	}()
	time.Sleep(300 * time.Millisecond)
	return f
}

// hear follows a sound for a while, and says how many samples were of the one and of the other. Every one has to be the right one:
// where one takes the place of the other both are heard.
func hear(t *testing.T, m *Mount, zero int64, long time.Duration) (station, own int) {
	t.Helper()
	sound, stop := m.follow(m.position())
	defer stop()
	last := int64(-1)
	for end := time.After(long); ; {
		select {
		case <-end:
			return
		case c := <-sound:
			if last >= 0 && c.begins() != last {
				t.Fatal("a hole of", c.begins()-last)
			}
			last = c.till
			for i := 0; i < len(c.data); i += masterBlock {
				want := (c.begins()+int64(i/masterBlock)-zero)%30000 + 1
				l, r := int64(int16(binary.LittleEndian.Uint16(c.data[i:]))), int64(int16(binary.LittleEndian.Uint16(c.data[i+2:])))
				switch {
				case l == want && r == 0:
					station++
				case r == want && l == 0:
					own++
				case l+r < want-2 || l+r > want+2:
					t.Fatal("this sample is not where it should be", l, r, want)
				}
			}
		}
	}
}

func TestOwn(t *testing.T) {
	f := play(t)
	zero, _, _ := f.m.zero()
	if f.ons.Load() != 0 {
		t.Fatal("it is on, and nobody listens")
	}
	m, done := f.o.Open(f.m)
	if s, o := hear(t, m, zero, 1500*time.Millisecond); s == 0 || o < 20000 {
		t.Fatal("first the station, then its own", s, o)
	}
	_, done2 := f.o.Open(f.m)
	done()
	if s, o := hear(t, m, zero, 500*time.Millisecond); s != 0 || o == 0 {
		t.Fatal("somebody is still listening", s, o)
	}
	f.own.Swap(nil).Close() // it stops by itself
	f.refuse.Store(true)
	time.Sleep(100 * time.Millisecond)
	if s, o := hear(t, m, zero, time.Second); s == 0 || o != 0 {
		t.Fatal("without it one hears the station", s, o)
	}
	f.refuse.Store(false)
	time.Sleep(4500 * time.Millisecond)
	if s, o := hear(t, m, zero, 500*time.Millisecond); s != 0 || o == 0 {
		t.Fatal("it did not come back", s, o)
	}
	done2()
	time.Sleep(300 * time.Millisecond)
	if f.own.Load() != nil || f.o.Heard() != nil {
		t.Fatal("nobody listens any more, and it is still on")
	}
}

// While something else plays in the place of the station, each sound has what was prepared for it.
func TestOwnMeanwhile(t *testing.T) {
	h := NewHub()
	h.Sync(1, map[string]int{"a/.master": 1411})
	m := h.Mount("a/.master")
	in := m.StandIn(1000, 0)
	o := &Own{Name: "x", On: func() bool { return false }, Off: func() {}, After: func() (int64, bool) { return 0, false }}
	in.Play(ramp(0, 441, 0), map[string][]byte{"x": ramp(0, 441, 1)}, "", time.Now())
	out, done := o.Open(m)
	defer done()
	go func() {
		for i := range int64(20) {
			time.Sleep(10 * time.Millisecond)
			in.Play(ramp((i+1)*441, 441, 0), map[string][]byte{"x": ramp((i+1)*441, 441, 1)}, "", time.Now())
		}
	}()
	if s, own := hear(t, out, 1000, 400*time.Millisecond); s != 0 || own == 0 {
		t.Fatal(s, own)
	}
	if b := out.ring[0].data; b[0] != 0 || b[2] == 0 {
		t.Fatal("what came before is the sound of the station")
	}
}

// Who comes back to an Ogg stream waits for the track that begins: what was there before is silence.
func TestBegins(t *testing.T) {
	now := time.Now()
	m := &Mount{begun: now.Add(-time.Minute)}
	time.AfterFunc(40*time.Millisecond, func() { m.mu.Lock(); m.begun = time.Now(); m.mu.Unlock() })
	if m.begins(now); time.Since(now) < 40*time.Millisecond || time.Since(now) > 250*time.Millisecond {
		t.Fatal("it did not wait for the track", time.Since(now))
	}
	now = time.Now()
	if m.begins(now.Add(-time.Second)); time.Since(now) > 150*time.Millisecond {
		t.Fatal("it waits for nothing")
	}
}
