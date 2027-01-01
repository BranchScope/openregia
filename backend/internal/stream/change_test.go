package stream

import (
	"bytes"
	"encoding/hex"
	"slices"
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
	x := m.StandIn(1000, 0)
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

// Who comes back does not hear the silence that Liquidsoap had encoded before its turn.
func TestSilenceBeforeComingBack(t *testing.T) {
	frame := func(head string, size int, id byte) []byte {
		b, err := hex.DecodeString(head)
		if err != nil {
			t.Fatal(err)
		}
		b = append(b, make([]byte, size-len(b))...)
		b[size-1] = id
		return b
	}
	quiet := "fffbe264000ff00000690000000800000d20000001000001a400000020000034800000044c414d45"
	sound := "fffbe2640008f2cd0b456bdfd92000000d200000010bf42b0b2fffa4800000348000000400000392"
	leaning := "fffbe0644a800db78bc4867fa00000000d20c0000019cd83135df7800800003483800004300a7fcf"
	for _, x := range []struct {
		name   string
		frames [][]byte
		first  byte
	}{
		{"mp3", [][]byte{frame(quiet, 1045, 1), frame(quiet, 1045, 2), frame(quiet, 1045, 3), frame(sound, 1045, 4), frame(quiet, 1045, 5), frame(sound, 1045, 6), frame(sound, 1045, 7)}, 4},
		{"mp3 that leans on the frame before", [][]byte{frame(quiet, 1045, 1), frame(quiet, 1045, 2), frame(quiet, 1045, 3), frame(leaning, 1044, 4), frame(sound, 1045, 5), frame(sound, 1045, 6)}, 3},
		{"no silence", [][]byte{frame(sound, 1045, 1), frame(sound, 1045, 2), frame(sound, 1045, 3), frame(sound, 1045, 4), frame(sound, 1045, 5)}, 1},
		{"aac", [][]byte{frame("fff1508022e2742111450014500146ff810a5a5a5a5a5a5a", 279, 1), frame("fff1508022e2742111450014500146ff810a5a5a5a5a5a5a", 279, 2), frame("fff1508022e2742121450014500146ff810a5a5a5a5a5a5a", 279, 3),
			frame("fff150802d4248214c368007fffffffe4887b79a89bd4d90", 362, 4), frame("fff15080188274217a0fffffe0000455ad8847091ef409ec", 196, 5)}, 4},
		{"aac+", [][]byte{frame("fff15c8022e2742111450014500146ddf2415d0800000000", 279, 1), frame("fff15c8022e2742111450014500146ddf2415d0800000000", 279, 2), frame("fff15c8022c27421214500145001469d2170000000000000", 278, 3),
			frame("fff15c8022e274214dd88000001ffffffbf07c1f5f34d95e", 279, 4), frame("fff15c8022e274214dd88000001ffffffbf07c1f5f34d95e", 279, 5)}, 4},
	} {
		all := append([]byte("the end of a frame"), bytes.Join(x.frames, nil)...)
		for _, step := range []int{100, 700, 1500, len(all)} {
			var got []byte
			send := fromFrame(func(b []byte, _ string) bool { got = append(got, b...); return true })
			for b := range slices.Chunk(all, step) {
				send(slices.Clone(b), "")
			}
			if want := bytes.Join(x.frames[x.first-1:], nil); !bytes.Equal(got, want) {
				t.Errorf("%s, %d bytes at a time: %d bytes instead of %d", x.name, step, len(got), len(want))
			}
		}
	}
}
