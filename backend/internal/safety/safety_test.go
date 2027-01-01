package safety

import (
	"encoding/binary"
	"math"
	"math/rand/v2"
	"testing"
	"time"
)

// sound makes some seconds, from a function of the time.
func sound(seconds float64, f func(t float64) float64) []byte {
	b := make([]byte, int(seconds*rate)*4)
	for i := range len(b) / 4 {
		v := uint16(clip(f(float64(i)/rate) * 32767))
		binary.LittleEndian.PutUint16(b[4*i:], v)
		binary.LittleEndian.PutUint16(b[4*i+2:], v)
	}
	return b
}

const rate = 44100

func tone(hz ...float64) func(float64) float64 {
	return func(t float64) (v float64) {
		for _, f := range hz {
			v += 0.6 / float64(len(hz)) * math.Sin(2*math.Pi*f*t)
		}
		return
	}
}

// power says how much of a tone there is, from 0 to about 1.
func power(s []int16, hz float64) float64 {
	var x, y float64
	for i := 0; i < len(s); i += 2 {
		a := 2 * math.Pi * hz * float64(i/2) / rate
		x += float64(s[i]) / 32768 * math.Cos(a)
		y += float64(s[i]) / 32768 * math.Sin(a)
	}
	return 2 * math.Hypot(x, y) / float64(len(s)/2)
}

// run passes a show through, a twentieth of a second at a time as a clock would.
func run(d *Delay, in []byte) (out []int16) {
	for len(in) > 0 {
		n := min(len(in), (rate/20)*4)
		_, _ = d.Write(in[:n])
		in = in[n:]
		d.mu.Lock()
		out = append(out, d.take((rate / 20))...)
		d.ripe()
		d.mu.Unlock()
	}
	return
}

// jump is the largest step between a sample and where the two before it were going: a click is one of these.
func jump(s []int16) (most float64) {
	for i := 4; i < len(s); i += 2 {
		most = max(most, math.Abs(float64(s[i])-2*float64(s[i-2])+float64(s[i-4])))
	}
	return
}

func TestTheDelayIsBuiltWithoutAnyoneNoticing(t *testing.T) {
	for name, hz := range map[string][]float64{"one note": {440}, "a low one": {65}, "a chord": {220, 277.18, 329.63, 1760}} {
		d := New(5, rate, nil)
		in := sound(200, tone(hz...))
		out := run(d, in)
		if s := d.State(); math.Abs(s.Has-5) > 0.1 {
			t.Errorf("%s: %.2f seconds after 200, want 5", name, s.Has)
		}
		clean := make([]int16, len(in)/2)
		for i := range clean {
			clean[i] = int16(binary.LittleEndian.Uint16(in[2*i:]))
		}
		if a, b := jump(out[rate:]), jump(clean); a > b*1.15+40 {
			t.Errorf("%s: a click: %.0f, in the original %.0f", name, a, b)
		}
		for _, f := range hz { // two seconds at a time: the note is the same, and no other is born beside it
			for at := 20 * rate; at < 120*rate; at += 10 * rate {
				x := out[2*at : 2*(at+2*rate)]
				if p, q := power(x, f), power(x, f*0.97); p < 0.75*0.6/float64(len(hz)) || q > p/10 {
					t.Errorf("%s: at %d s the note of %.0f Hz is %.3f, and %.3f three per cent below", name, at/rate, f, p, q)
				}
			}
		}
	}
}

func TestItGrowsAtTheRightSpeed(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	env := 0.
	speech := func(t float64) float64 { // words: bursts of a buzzing voice and of noise, with pauses
		on := math.Sin(2*math.Pi*1.7*t) > -0.3 && math.Mod(t, 7) < 6
		want := 0.
		if on {
			want = 0.5
		}
		env += (want - env) * 0.002
		v := 0.
		for h := 1.; h < 12; h++ {
			v += math.Sin(2*math.Pi*h*(120+15*math.Sin(t*2))*t) / h
		}
		return env * (0.35*v + 0.1*(r.Float64()-0.5))
	}
	d := New(10, rate, nil)
	run(d, sound(100, speech))
	if s := d.State(); s.Has < 2.3 || s.Has > 3.4 {
		t.Errorf("%.2f seconds after 100 of speech, want about 3", s.Has)
	}
}

func TestWhatIsThrownAwayIsNeverHeard(t *testing.T) {
	moved := 0
	d := New(5, rate, func(sec float64) { moved += int(math.Round(sec * rate)) })
	out := run(d, sound(200, tone(440)))
	said := make(chan string, 8)
	d.At(Gone, func() { said <- "picture" })
	d.At(Last, func() { said <- "old title" })
	d.At(Last, func() { said <- "title" })
	d.At(Still, func() { said <- "end" })
	out = append(out, run(d, sound(3, tone(3000)))...) // the wrong word, still inside
	jingle := make([]int16, 2*3*rate)
	for i, v := 0, sound(3, tone(1500)); i < len(jingle); i++ {
		jingle[i] = int16(binary.LittleEndian.Uint16(v[2*i:]))
	}
	before := d.State().Has
	if gone := d.Drop(jingle, 0); math.Abs(gone-before) > 0.01 || gone < 4.8 {
		t.Errorf("%.2f seconds thrown away, there were %.2f", gone, before)
	}
	at := len(out)
	out = append(out, run(d, sound(200, tone(440)))...)
	for i := 0; i+rate/5 < len(out); i += rate / 5 {
		if p := power(out[i:i+rate/5], 3000); p > 0.01 {
			t.Fatalf("the wrong word is there at %.1f s: %.4f", float64(i)/2/rate, p)
		}
	}
	if p := power(out[at+2*rate/10:at+2*rate*29/10], 1500); p < 0.55 {
		t.Errorf("the jingle is not in its place: %.3f", p)
	}
	if j := jump(out[at-200 : at+200]); j > 3000 {
		t.Errorf("a click where it was cut: %.0f", j)
	}
	if j := jump(out[at+2*3*rate-200 : at+2*3*rate+200]); j > 3000 {
		t.Errorf("a click where the show comes back: %.0f", j)
	}
	if h := d.State().Has; math.Abs(h-5) > 0.1 {
		t.Errorf("the delay did not come back: %.2f", h)
	}
	if want := d.have() - d.opening; math.Abs(float64(moved-want)) > rate/10 {
		t.Errorf("it says that the sound moved by %d frames, and it moved by %d", moved, want)
	}
	d.Close()
	for _, want := range []string{"title", "end"} {
		select {
		case got := <-said:
			if got != want {
				t.Errorf("waiting for its sound: %q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("%q never came", want)
		}
	}
	if len(said) > 0 {
		t.Errorf("one too many: %q", <-said)
	}
}

func TestALongJingleIsPaidBack(t *testing.T) {
	d := New(5, rate, nil)
	run(d, sound(3, tone(440)))
	d.Drop(make([]int16, 2*12*rate), 0)
	run(d, sound(13, tone(440)))
	if h := d.State().Has; h < 11 {
		t.Fatalf("%.2f seconds after a jingle of twelve", h)
	}
	run(d, sound(300, tone(440)))
	if h := d.State().Has; math.Abs(h-5) > 0.4 {
		t.Errorf("%.2f seconds five minutes later, want 5", h)
	}
}

func TestTheLastWordsGoOut(t *testing.T) {
	d := New(5, rate, nil)
	in := sound(1, tone(440))
	go func() {
		_, _ = d.Write(in)
		d.End()
	}()
	b := make([]byte, 1<<16)
	n := 0
	for {
		k, err := d.Read(b)
		n += k
		if err != nil {
			break
		}
	}
	if n != len(in) {
		t.Errorf("%d bytes out of %d", n, len(in))
	}
	if d.Again() {
		t.Error("it was over")
	}
}
