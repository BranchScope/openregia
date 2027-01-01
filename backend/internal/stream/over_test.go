package stream

import (
	"encoding/binary"
	"math"
	"testing"
	"time"
)

func note(hz, loud float64, from, n int64, rate float64) []int16 {
	out := make([]int16, n)
	for i := range out {
		out[i] = int16(math.Sin(2*math.Pi*hz*float64(from+int64(i))/rate) * loud * 32767)
	}
	return out
}

// power is how much of a tone there is in a piece of sound.
func power(pcm []int16, hz, rate float64) float64 {
	var a, b float64
	for i, v := range pcm {
		x := 2 * math.Pi * hz * float64(i) / rate
		a, b = a+float64(v)/32768*math.Cos(x), b+float64(v)/32768*math.Sin(x)
	}
	return 2 * math.Hypot(a, b) / float64(len(pcm))
}

func TestOver(t *testing.T) {
	const piece = masterRate / 10
	master := &Mount{hub: NewHub(), ctype: Master, Bitrate: 1411, clients: map[*Client]struct{}{}}
	src := &source{}
	master.src = src
	o := &Over{}
	o.Lower(0.1)
	m, done := o.Open(master)
	defer done()
	sound, stop := m.follow(0)
	defer stop()
	// The station is a tone of 500 Hz. Between the third and the fourth second somebody says one of 1500, in pieces that come late and
	// together, as from a phone.
	began := time.Now()
	for i := int64(0); i < 50; i++ {
		one := note(500, 0.3, i*piece, piece, masterRate)
		b := make([]byte, 0, piece*4)
		for _, v := range one {
			b = binary.LittleEndian.AppendUint16(binary.LittleEndian.AppendUint16(b, uint16(v)), uint16(v))
		}
		master.mu.Lock()
		master.send(src, &chunk{data: b, at: began.Add(time.Duration(i) * 20 * time.Millisecond)}, false) // five times faster than the clock
		master.mu.Unlock()
		if i == 25 {
			o.Say(m.position()*OverRate/masterRate-OverRate/100, note(1500, 0.001, 0, OverRate/50, OverRate)) // half too late: nothing moves for it
			if got := o.first + int64(len(o.voice)) - m.position(); got > masterRate/100+masterRate/500 {
				t.Errorf("a piece that is half too late ends %d samples ahead", got)
			}
			if o.Late() == 0 {
				t.Error("it was late")
			}
			for k := int64(0); k < 50; k++ {
				o.Say(3*OverRate+k*OverRate/50, note(1500, 0.05, k*OverRate/50, OverRate/50, OverRate))
			}
		}
		time.Sleep(time.Until(began.Add(time.Duration(i) * 20 * time.Millisecond)))
	}
	var left []int16
	for len(left) < 50*piece {
		select {
		case c := <-sound:
			if c.begins() != int64(len(left)) {
				t.Fatalf("a hole at %d: the piece begins at %d", len(left), c.begins())
			}
			if wait := time.Since(c.at); wait < OverLate-5*time.Millisecond {
				t.Fatalf("it went out after %v", wait)
			}
			for i := 0; i < len(c.data); i += 4 {
				left = append(left, int16(binary.LittleEndian.Uint16(c.data[i:])))
			}
		case <-time.After(4 * time.Second):
			t.Fatal("no sound")
		}
	}
	at := func(sec float64) []int16 { return left[int(sec*masterRate):int((sec+0.1)*masterRate)] }
	for _, x := range []struct{ sec, station, voice float64 }{{1, 0.3, 0}, {2.5, 0.3, 0}, {3.3, 0.03, 0.2}, {3.9, 0.03, 0.2}, {4.5, 0.03, 0}} {
		s, v := power(at(x.sec), 500, masterRate), power(at(x.sec), 1500, masterRate)
		if math.Abs(s-x.station) > x.station*0.15+0.005 || math.Abs(v-x.voice) > x.voice*0.35+0.005 {
			t.Errorf("at %.1f s the station is at %.3f (wanted %.3f) and the voice at %.3f (wanted about %.3f)", x.sec, s, x.station, v, x.voice)
		}
	}
	if s := power(at(2.88), 1500, masterRate); s > 0.1 {
		t.Errorf("the voice began early: %.3f", s)
	}
	if o.Late() != 0 {
		t.Error("nothing more was late")
	}
	o.Say(0, note(1500, 0.05, 0, 480, OverRate))
	if o.Late() == 0 {
		t.Error("what comes too late must be said")
	}
}

func TestSmaller(t *testing.T) {
	// Pieces of any length, one after the other, give every sample once.
	next, all := int64(0), []int16{}
	for pos, n := int64(0), int64(0); pos < 2*masterRate; pos += n {
		n = 700 + pos%911
		b := make([]byte, 0, n*4)
		for _, v := range note(1000, 0.5, pos, n, masterRate) {
			b = binary.LittleEndian.AppendUint16(binary.LittleEndian.AppendUint16(b, uint16(v)), uint16(v))
		}
		at, out := smaller(&chunk{data: b, till: pos + n}, 0)
		if at != next {
			t.Fatalf("after %d comes %d", next, at)
		}
		next, all = at+int64(len(out)), append(all, out...)
	}
	if p := power(all[:OverRate], 1000, OverRate); p < 0.45 || p > 0.51 {
		t.Errorf("the tone is at %.3f", p)
	}
}
