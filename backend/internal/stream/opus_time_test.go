package stream

import (
	"os/exec"
	"testing"
	"time"
)

const opusStep = masterRate / opusEvery

// What an encoder says at a place of the broadcast is what another one says there: the number of a packet is enough to go from one to
// the other, and its time is that of the sound.
func TestTheSoundOfTheCallsKnowsWhereItIs(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is missing")
	}
	h := NewHub()
	h.Sync(1, map[string]int{"s/.master": 1411})
	b := onAir(t, h)
	time.Sleep(3 * time.Second)
	o := &Opus{Master: func() *Mount { return b.master }}
	ch, leave, err := o.Join()
	if err != nil {
		t.Fatal(err)
	}
	defer leave()
	last := int64(-1)
	for end := time.After(4 * time.Second); ; {
		select {
		case s := <-ch:
			if s.At.IsZero() {
				continue
			}
			if last >= 0 && s.N != last+1 {
				t.Fatalf("after %d comes %d", last, s.N)
			}
			last = s.N
			continue
		case <-end:
		}
		break
	}
	if last < 250 {
		t.Fatal("only", last, "packets")
	}
	pos := b.master.Until()
	if d := time.Since(o.When(pos)); d < -20*time.Millisecond || d > 400*time.Millisecond {
		t.Error("what has just arrived was on air", d, "ago")
	}
	if n, at := OpusNumber(opusStep*7+1, 0); n != 8 || at != opusStep*8 {
		t.Error(n, at)
	}
	got, err := OpusPackets(t.Context(), 128, 0, make([]byte, opusStep*masterBlock*50))
	if err != nil || len(got) < 50 || len(got) > 52 {
		t.Error(len(got), err)
	}
}

// After a silence the time begins again from what arrives.
func TestTheTimeOfTheCalls(t *testing.T) {
	var c opusClock
	c.start(100)
	t0 := time.Now()
	for i := range int64(50) { // some arrive late
		c.heard(t0.Add(Hz(0).Time(88200+i*opusStep)+time.Duration(i%3)*10*time.Millisecond), 88200+i*opusStep)
	}
	n, at := c.of(5)
	if want := t0.Add(Hz(0).Time(105*opusStep) - OpusLead); n != 105 || at.Sub(want).Abs() > time.Millisecond {
		t.Error(n, at.Sub(want))
	}
	c.heard(t0.Add(Hz(0).Time(132300)+10*time.Second), 132300)
	if _, at := c.of(5); at.Sub(t0.Add(Hz(0).Time(105*opusStep)+10*time.Second-OpusLead)).Abs() > time.Millisecond {
		t.Error("the silence is not in the time")
	}
}
