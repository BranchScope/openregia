// Package safety keeps a live show some seconds behind the people who make it, so that what should not have been said can be
// thrown away before anybody hears it. Those seconds are put together little by little: now and then a few hundredths of a second
// are heard twice, where the sound repeats itself anyway. The pitch stays what it was, and nobody notices.
package safety

import (
	"encoding/binary"
	"io"
	"math"
	"sync"
	"time"
)

const slower = 0.03 // of the time, while the delay grows or shrinks

// sizes are in frames: they depend on how many there are in a second.
type sizes struct {
	rate      int
	piece     int // given out at a time
	blend     int // how long a joint is
	shortest  int // of what is heard twice
	longest   int // the same
	opening   int // what has to be here before the first sound goes out
	soft      int // how the sound leaves and comes back around what was thrown away
	enough    int // the delay is as long as it has to be, more or less this
	tooMuch   int
	mostAhead int // after the longest jingle there is a little less
}

func sizesAt(rate int) sizes {
	return sizes{rate: rate, piece: rate / 20, blend: rate * 15 / 1000, shortest: rate * 8 / 1000, longest: rate * 40 / 1000,
		opening: rate * 250 / 1000, soft: rate * 10 / 1000, enough: rate / 50, tooMuch: rate * 3 / 10, mostAhead: 30 * rate}
}

// What happens to something that waits for its sound, when the sound is thrown away. See At.
const (
	Gone  = iota // it goes with it
	Last         // the last of them is still true for what comes after: a title
	Still        // it happens in any case
)

type mark struct {
	at   int64
	kind int
	do   func()
}

// Delay is a show on its way to the listeners. Write what arrives, read what goes out.
type Delay struct {
	sizes
	mu    sync.Mutex
	news  chan struct{} // closed when something changes
	want  int           // frames
	in    []int16       // what has gone out a moment ago, and what has not yet
	at    int           // the first frame that has not
	gone  int64         // frames before the beginning of in
	cover []int16
	mute  time.Time // what arrives until then is thrown away
	cut   bool      // the sound of the show begins again after something else
	up    bool      // something went out
	over  bool      // nothing else arrives
	shut  bool
	spare float64 // frames that may be heard twice, or left out, by now
	began time.Time
	given int64
	marks []mark
	due   chan []func()

	moved func(frames int)
}

// New wants the seconds of delay, and how many frames a second there are. moved is told how many seconds later
// than before the sound goes out, each time that changes.
func New(seconds float64, rate int, moved func(sec float64)) *Delay {
	d := &Delay{sizes: sizesAt(rate), news: make(chan struct{}), want: int(seconds * float64(rate)), due: make(chan []func(), 1024), moved: func(frames int) { moved(float64(frames) / float64(rate)) }}
	if moved == nil {
		d.moved = func(int) {}
	}
	go func() {
		for l := range d.due {
			for _, f := range l {
				f()
			}
		}
	}()
	return d
}

// Rate is how many frames a second there are.
func (d *Delay) Rate() int { return d.rate }

// sec is how many seconds some frames last.
func (d *Delay) sec(frames int) float64 { return float64(frames) / float64(d.rate) }

func (d *Delay) told() { close(d.news); d.news = make(chan struct{}) } // with mu held

func (d *Delay) have() int { return len(d.in)/2 - d.at }

// Write receives the sound of the show.
func (d *Delay) Write(b []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.shut || d.over {
		return 0, io.ErrClosedPipe
	}
	if !d.mute.IsZero() {
		if time.Now().Before(d.mute) {
			d.moved(-len(b) / 4)
			return len(b), nil
		}
		d.mute = time.Time{}
	}
	if past := d.longest + d.blend; d.at > past+4*d.rate { // what went out is of no use any more, except the end of it
		n := d.at - past
		d.in = append(d.in[:0], d.in[2*n:]...)
		d.at, d.gone = past, d.gone+int64(n)
	}
	for i := 0; i+3 < len(b); i += 4 {
		d.in = append(d.in, int16(binary.LittleEndian.Uint16(b[i:])), int16(binary.LittleEndian.Uint16(b[i+2:])))
	}
	d.told()
	for d.have() > d.want+d.mostAhead && !d.shut && !d.over { // a program that sends a file faster than it is heard
		news := d.news
		d.mu.Unlock()
		select {
		case <-news:
		case <-time.After(time.Second):
		}
		d.mu.Lock()
	}
	return len(b), nil
}

// End says that the show is over. What is here still goes out.
func (d *Delay) End() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.over {
		d.over = true
		d.told()
	}
}

// Over tells whether only what is here is left.
func (d *Delay) Over() bool { d.mu.Lock(); defer d.mu.Unlock(); return d.over }

// Place is the number of the next frame to go out, among all those that were written.
func (d *Delay) Place() int64 { d.mu.Lock(); defer d.mu.Unlock(); return d.gone + int64(d.at) }

// Again is for who comes back before all of it has gone out: the show goes on. false: it is too late.
func (d *Delay) Again() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.shut || !d.over {
		return false
	}
	d.over = false
	n := min(d.soft, d.have())
	for i := range n { // what was broken off in the middle of a word
		v := float64(n-i) / float64(n)
		for c := range 2 {
			p := &d.in[len(d.in)-2*(n-i)+c]
			*p = int16(float64(*p) * v)
		}
	}
	return true
}

// Close ends everything now: what is here is never heard.
func (d *Delay) Close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.close()
}

func (d *Delay) close() {
	if d.shut {
		return
	}
	d.shut = true
	var l []func()
	for _, m := range d.marks {
		if m.kind == Still {
			l = append(l, m.do)
		}
	}
	d.marks = nil
	d.due <- l
	close(d.due)
	d.told()
}

// At does something when what arrives from now on goes out.
func (d *Delay) At(kind int, do func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.shut {
		if kind == Still {
			go do()
		}
		return
	}
	d.marks = append(d.marks, mark{d.gone + int64(len(d.in)/2), kind, do})
}

// Drop throws away everything that has not gone out yet, and what arrives for a while. cover is heard in its place. It tells how
// many seconds are gone.
func (d *Delay) Drop(cover []int16, deaf time.Duration) float64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.shut {
		return 0
	}
	n := d.have()
	end := d.gone + int64(len(d.in)/2)
	var keep []mark
	last := -1
	for i, m := range d.marks {
		if m.kind == Last {
			last = i
		}
	}
	for i, m := range d.marks {
		if m.kind == Still || i == last {
			m.at = end
			keep = append(keep, m)
		}
	}
	d.marks = keep
	past := d.in[:2*d.at]
	if least := int((deaf + 500*time.Millisecond).Seconds() * float64(d.rate)); d.cover == nil || len(d.cover)/2 < least {
		whole := make([]int16, 2*max(least, len(cover)/2))
		copy(whole, cover)
		for i := range min(d.soft, len(cover)/2) { // it ends where the show begins again
			for c := range 2 {
				p := &whole[len(cover)/2*2-2*(i+1)+c]
				*p = int16(float64(*p) * float64(i) / float64(d.soft))
			}
		}
		for i := range min(d.soft, d.at) { // what was going out leaves backwards: it is the only sound here that may be heard
			v := 1 - float64(i)/float64(d.soft)
			for c := range 2 {
				whole[2*i+c] = clip(float64(whole[2*i+c])*(1-v) + float64(past[2*(d.at-1-i)+c])*v)
			}
		}
		if d.cover != nil { // pressed again: the one in progress was about to end
			fade(whole, d.cover, d.soft)
		}
		d.cover = whole
	}
	for i := range d.in[2*d.at:] { // nothing of it stays, not even in the memory
		d.in[2*d.at+i] = 0
	}
	d.at = len(d.in) / 2
	d.cut, d.up, d.spare = true, true, 0
	if deaf > 0 {
		d.mute = time.Now().Add(deaf)
	}
	d.moved(-n)
	d.told()
	return d.sec(n)
}

// fade lets what was playing leave over the beginning of something else.
func fade(to, was []int16, soft int) {
	n := min(soft, len(was)/2)
	for i := range n {
		v := 1 - float64(i)/float64(n)
		for c := range 2 {
			to[2*i+c] = clip(float64(to[2*i+c])*(1-v) + float64(was[2*i+c])*v)
		}
	}
}

// State is what the host has to know.
type State struct {
	Has     float64 `json:"has"`     // seconds that can still be thrown away
	Want    float64 `json:"want"`    // how many there have to be
	Covered float64 `json:"covered"` // seconds of something else before the show is heard again
	Deaf    bool    `json:"deaf"`    // what is being said now is thrown away too
}

func (d *Delay) State() State {
	d.mu.Lock()
	defer d.mu.Unlock()
	return State{d.sec(d.have()), d.sec(d.want), d.sec(len(d.cover) / 2), time.Now().Before(d.mute)}
}

// Read gives out the show at the speed of a clock.
func (d *Delay) Read(b []byte) (int, error) {
	n := min(len(b)/4, d.piece)
	if n == 0 {
		return 0, io.ErrShortBuffer
	}
	if d.began.IsZero() {
		d.began = time.Now()
	}
	due := d.began.Add(time.Duration(float64(d.given) / float64(d.rate) * float64(time.Second)))
	time.Sleep(time.Until(due))
	for {
		d.mu.Lock()
		if d.shut {
			d.mu.Unlock()
			return 0, io.EOF
		}
		out := d.take(n)
		if len(out) > 0 {
			d.ripe()
			d.mu.Unlock()
			for i, v := range out {
				binary.LittleEndian.PutUint16(b[2*i:], uint16(v))
			}
			d.given += int64(len(out) / 2)
			if late := time.Since(due); late > 200*time.Millisecond { // the clock starts again after a wait
				d.began = d.began.Add(late)
			}
			return 2 * len(out), nil
		}
		if d.over {
			d.close()
			d.mu.Unlock()
			return 0, io.EOF
		}
		news := d.news
		d.mu.Unlock()
		select {
		case <-news:
		case <-time.After(time.Second):
		}
	}
}

// ripe starts what was waiting for the sound that has just gone out. With mu held.
func (d *Delay) ripe() {
	var l []func()
	i := 0
	for ; i < len(d.marks) && d.marks[i].at <= d.gone+int64(d.at) && d.cover == nil; i++ {
		l = append(l, d.marks[i].do)
	}
	if i > 0 {
		d.marks = append(d.marks[:0], d.marks[i:]...)
		select {
		case d.due <- l:
		default: // it would take a minute of something stuck
		}
	}
}

// take gives the next frames, n at most. With mu held.
func (d *Delay) take(n int) []int16 {
	if d.cover != nil {
		n = min(n, len(d.cover)/2)
		out := d.cover[:2*n]
		if d.cover = d.cover[2*n:]; len(d.cover) == 0 {
			d.cover = nil
		}
		d.moved(n)
		return out
	}
	if h := d.have(); h == 0 || !d.up && h < d.opening && !d.over {
		return nil
	}
	d.up = true
	out := d.stretch(n)
	if d.cut {
		d.cut = false
		for i := range min(d.soft, len(out)/2) {
			for c := range 2 {
				out[2*i+c] = int16(float64(out[2*i+c]) * float64(i) / float64(d.soft))
			}
		}
	}
	return out
}

func clip(v float64) int16 { return int16(max(-32768, min(32767, math.Round(v)))) }

// stretch gives the next frames of the show, and moves the delay a little towards what it has to be. With mu held.
func (d *Delay) stretch(n int) []int16 {
	h := d.have()
	n = min(n, h)
	gap := d.want - h
	out := make([]int16, 0, 2*n)
	if d.over || -d.tooMuch < gap && gap < d.enough {
		d.spare = 0
		out = append(out, d.in[2*d.at:2*(d.at+n)]...)
		d.at += n
		return out
	}
	d.spare = min(d.spare+float64(n)*slower, 2*float64(d.longest))
	way := -1 // back, to hear it twice
	if gap < 0 {
		way = 1
	}
	best, by, from := -1., 0, 0
	if d.spare >= float64(d.shortest) && n == d.piece {
		most := min(d.longest, int(d.spare), max(d.shortest, gap*-way))
		for at := d.at; at < d.at+d.piece-d.blend; at += d.piece / 5 {
			if way < 0 && at < most || at+d.blend+most > len(d.in)/2 {
				continue
			}
			if like, l := d.alike(at, way, most); like > best {
				best, by, from = like, l, at
			}
		}
	}
	// It waits for a good place, and is less and less hard to please.
	if best < 0.97-0.9*max(0, d.spare-float64(d.longest))/float64(d.longest) {
		out = append(out, d.in[2*d.at:2*(d.at+n)]...)
		d.at += n
		return out
	}
	out = append(out, d.in[2*d.at:2*from]...)
	to := from + way*by
	for i := range d.blend {
		v := float64(i) / float64(d.blend)
		for c := range 2 {
			out = append(out, clip(float64(d.in[2*(from+i)+c])*(1-v)+float64(d.in[2*(to+i)+c])*v))
		}
	}
	d.at = to + d.blend
	d.spare -= float64(by)
	d.moved(-way * by)
	rest := min(n-len(out)/2, d.have())
	out = append(out, d.in[2*d.at:2*(d.at+rest)]...)
	d.at += rest
	return out
}

const coarse = 4

// alike looks for how far from a place, in a direction, the sound is the most like it. 1 is the same sound.
func (d *Delay) alike(at, way, most int) (float64, int) {
	mono := func(i int) float64 { return float64(d.in[2*i]) + float64(d.in[2*i+1]) }
	lo, hi := at, at+d.blend
	if way < 0 {
		lo -= most
	} else {
		hi += most
	}
	thin := make([]float64, (hi-lo)/coarse)
	for i := range thin {
		for j := range coarse {
			thin[i] += mono(lo + i*coarse + j)
		}
	}
	n := d.blend / coarse
	a := thin[(at-lo)/coarse:]
	a = a[:min(n, len(a))]
	var ea float64
	for _, v := range a {
		ea += v * v
	}
	if math.Sqrt(ea/float64(len(a))) < 30*2*coarse { // a pause: -60 dB
		return 1, most
	}
	best, by := -1., d.shortest
	for l := d.shortest / coarse; l <= most/coarse; l++ {
		s := (at-lo)/coarse + way*l
		if s < 0 || s+len(a) > len(thin) {
			continue
		}
		var x, eb float64
		for i, v := range a {
			w := thin[s+i]
			x += v * w
			eb += w * w
		}
		if like := x / math.Sqrt(ea*eb+1); like > best {
			best, by = like, l*coarse
		}
	}
	top, exact := -1., by
	for l := max(d.shortest, by-coarse); l <= min(most, by+coarse); l++ { // to the single sample: the high notes need it
		var x, e1, e2 float64
		for i := range d.blend {
			v, w := mono(at+i), mono(at+way*l+i)
			x += v * w
			e1 += v * v
			e2 += w * w
		}
		if like := x / math.Sqrt(e1*e2+1); like > top {
			top, exact = like, l
		}
	}
	return top, exact
}
