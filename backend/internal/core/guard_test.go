package core

import (
	"bytes"
	"math/rand/v2"
	"testing"
	"time"

	"openregia/internal/safety"
)

// frame is one of MP3: 320 kbps at 44.1 kHz, two channels.
func frame(fill byte) []byte {
	b := bytes.Repeat([]byte{fill}, 1044)
	copy(b, []byte{0xff, 0xfb, 0xe0, 0x00})
	return b
}

// Two shows are joined between a frame and the next: whatever the pieces that arrive, only whole ones leave.
func TestWholeFrames(t *testing.T) {
	var all []byte
	for i := range 40 {
		all = append(all, frame(byte(i))...)
	}
	for start := range []int{0, 1, 700} {
		w, out := &wholes{}, []byte(nil)
		for b := all[start : len(all)-300]; len(b) > 0; {
			n := min(len(b), 1+rand.IntN(3000))
			out = append(out, w.cut(b[:n])...)
			b = b[n:]
		}
		if want := all[start : len(all)-1044]; !bytes.Equal(out, want) {
			t.Errorf("from %d: %d bytes instead of %d", start, len(out), len(want))
		}
		if !w.fits(44100) || w.fits(48000) {
			t.Error("the sound is not what it is", w.hz, w.two)
		}
	}
	w := &wholes{}
	if w.cut(bytes.Repeat([]byte{0xff, 0xfb, 0xe0, 1, 2, 3, 4}, 2000)); w.fits(44100) {
		t.Error("anything looks like MP3")
	}
}

// What is said before the turn is nowhere, and what is said after it is all there.
func TestReliefIsNotHeardBefore(t *testing.T) {
	x := &Relief{told: func() {}, turn: make(chan struct{}), gone: make(chan struct{})}
	d := &cushion{Delay: safety.New(guardLag, 44100, nil), relief: x}
	defer d.Close()
	pcm := func(v byte) []byte { return bytes.Repeat([]byte{0, v}, 2*44100/10) }
	for range 20 {
		_, _ = d.Write(pcm(1))
	}
	if n := d.State().Has; n != 0 {
		t.Fatal("kept before the turn:", n)
	}
	x.opens()
	for range 5 {
		_, _ = d.Write(pcm(2))
	}
	if n := d.State().Has; n < 0.49 {
		t.Error("something is missing:", n)
	}
	early := make(chan time.Time, 1)
	go func() {
		b := make([]byte, 4410)
		_, _ = d.Read(b)
		early <- time.Now()
		for n := 0; n < 44100*4/10; {
			m, _ := d.Read(b)
			for i := 1; i < m; i += 2 {
				if b[i] > 2 {
					t.Error("not what was said")
				}
			}
			n += m
		}
		early <- time.Now()
	}()
	time.Sleep(100 * time.Millisecond)
	at := time.Now()
	new(Engine).wake(x, nil, nil)
	if (<-early).Before(at) {
		t.Error("it went out before its turn")
	}
	<-early
}
