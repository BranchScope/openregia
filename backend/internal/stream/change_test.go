package stream

import (
	"bytes"
	"testing"
	"time"
)

// Whatever the pieces the encoder sends, the listeners are left at the end of a frame, and the place of the broadcast follows.
func TestWatchCutsBetweenFrames(t *testing.T) {
	var all []byte
	sizes := []int{190, 211, 187, 205, 333, 198, 201}
	for i, n := range sizes {
		all = append(all, adts(n, byte(i+1))...)
	}
	for piece := 50; piece < 600; piece += 37 {
		for cut := 1; cut < len(all)/piece; cut++ {
			m := &Mount{ctype: "audio/aac"}
			w := m.Watch()
			var got []byte
			for i := 0; i*piece < len(all); i++ {
				if i == cut {
					w.cut = true
				}
				b := all[i*piece : min((i+1)*piece, len(all))]
				if c := w.add(&chunk{data: b}); c != nil {
					got = append(got, c.data...)
				}
			}
			whole := 0
			for _, n := range sizes {
				if whole >= cut*piece {
					break
				}
				whole += n
			}
			if len(got) != whole || !bytes.Equal(got, all[:whole]) {
				t.Fatalf("pieces of %d, cut at %d: %d bytes went out, not %d", piece, cut, len(got), whole)
			}
			if b := w.Cut(); !bytes.Equal(b, got) {
				t.Fatalf("pieces of %d, cut at %d: it remembers %d bytes of %d", piece, cut, len(b), len(got))
			}
			if n := CountFrames(got); n == 0 || n > len(sizes) {
				t.Fatalf("%d frames", n)
			}
		}
	}
}

func TestWatchPlaceOfTheLastFrame(t *testing.T) {
	m := &Mount{ctype: "audio/aac"}
	w := m.Watch()
	a, b := adts(200, 1), adts(200, 2)
	w.add(&chunk{data: a[:150], till: 5000})
	w.cut = true
	c := w.add(&chunk{data: append(append([]byte{}, a[150:]...), b...), till: 7048})
	if c == nil || len(c.data) != 50 || c.till != 7048-1024 {
		t.Fatalf("it ends at %+v", c)
	}
	if w.add(&chunk{data: b}) != nil {
		t.Fatal("something went out after the cut")
	}
}

// The station takes the place of who stood in with its first sound, without the silence it starts with.
func TestStandInYields(t *testing.T) {
	m := &Mount{}
	x := m.StandIn(1000)
	sound := tone(440, 100)
	if x.instead(&chunk{data: sound}) != nil {
		t.Fatal("it left before being asked")
	}
	done := make(chan time.Time)
	go func() { done <- x.Yield() }()
	for {
		m.mu.Lock()
		asked := !x.yields.IsZero()
		m.mu.Unlock()
		if asked {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if x.instead(&chunk{data: make([]byte, 400)}) != nil {
		t.Fatal("it left for the silence")
	}
	quiet := make([]byte, 40*masterBlock)
	c := x.instead(&chunk{data: append(quiet, sound...)})
	if c == nil || len(c.data) < len(sound)-2*masterBlock || len(c.data) > len(sound) {
		t.Fatalf("it gave its place to %v", c)
	}
	<-done
	if m.standin != nil {
		t.Fatal("it is still there")
	}
}
