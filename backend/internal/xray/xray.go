// Package xray looks for what is wrong in the sound of a file, without listening to it: it passes over the samples once. Saying
// that a good file is bad makes people throw it away, so wherever there is a doubt it keeps quiet.
package xray

import (
	"math"
	"slices"
)

// What can be wrong.
const (
	Fake     = "fake"     // saved again at a higher quality than the file it comes from. Value: the kbit/s of that one, more or less
	Short    = "short"    // the file ends before it says. At: where. Value: how long it says it is
	Abrupt   = "abrupt"   // the music stops all at once. At: where
	Clipped  = "clipped"  // recorded too loud, with the tops cut off
	OneSide  = "one_side" // a channel is silent. Value: 1 the left one, 2 the right one. At: from where, if not from the beginning
	Opposite = "opposite" // the two channels cancel each other in mono
	Silence  = "silence"  // in the middle. At and To
	Damaged  = "damaged"  // pieces that cannot be read. At: the first one. Value: how many
	Broken   = "broken"   // nothing can be read
)

// Kinds are all of them, the worst first.
var Kinds = []string{Broken, Short, Damaged, OneSide, Clipped, Fake, Opposite, Silence, Abrupt}

// Fault is something wrong in a file. The times are in seconds.
type Fault struct {
	Kind  string    `json:"kind"`
	At    float64   `json:"at"`
	To    float64   `json:"to"`
	Value float64   `json:"value"`
	More  []float64 `json:"more,omitempty"` // the other places
}

// File is what is known about a file without listening to it.
type File struct {
	Codec    string
	Kbps     int
	Lossless bool
	Rate     int
	Channels int       // of the samples given to Add, 1 or 2
	Length   float64   // about
	Says     float64   // the length written in the file, 0 if there is none or it is only a guess
	Errors   []float64 // where the decoder could not go on
}

const (
	blocks   = 4    // in a second
	quiet    = 1e-3 // -60 dB: under this it is silence
	dead     = 3e-4 // -70 dB
	heard    = 5e-3 // -46 dB
	pause    = 10.0 // seconds of silence that are too many
	steps    = 50   // of the loudness, up to the loudest sound there can be
	tallest  = 2 * steps
	fine     = 8    // parts of a step
	shortest = 30.0 // seconds: under this it is a jingle, which may well stop all at once
)

type block struct{ l, r, both float32 }

// Scan is the work on one file.
type Scan struct {
	f      File
	n      int
	per    int
	l2, r2 float64
	lr     float64
	blocks []block
	tops   [2][tallest * fine]int
	spec   *spectrum
	flat   flats
	tail   []float32 // the last second and a half, in turn
}

func New(f File) *Scan {
	return &Scan{f: f, per: max(1, f.Rate/blocks), spec: newSpectrum(f.Rate, f.Length), flat: newFlats(f.Rate), tail: make([]float32, f.Rate*3/2)}
}

// Add takes the next samples, one channel after the other.
func (s *Scan) Add(pcm []float32) {
	for i := 0; i+s.f.Channels <= len(pcm); i += s.f.Channels {
		l := pcm[i]
		r := pcm[i+s.f.Channels-1]
		x, y := float64(l), float64(r)
		s.l2, s.r2, s.lr = s.l2+x*x, s.r2+y*y, s.lr+x*y
		a, b := math.Abs(x), math.Abs(y)
		s.tops[0][min(int(a*steps*fine), tallest*fine-1)]++
		s.tops[1][min(int(b*steps*fine), tallest*fine-1)]++
		s.flat.add(a)
		s.spec.add(x, y)
		s.tail[s.n%len(s.tail)] = float32(max(a, b))
		if s.n++; s.n%s.per == 0 {
			n := float64(s.per)
			c := 0.0
			if d := math.Sqrt(s.l2 * s.r2); d > 0 {
				c = s.lr / d
			}
			s.blocks = append(s.blocks, block{float32(math.Sqrt(s.l2 / n)), float32(math.Sqrt(s.r2 / n)), float32(c)})
			s.l2, s.r2, s.lr = 0, 0, 0
		}
	}
}

// Seconds is how much was listened to.
func (s *Scan) Seconds() float64 { return float64(s.n) / float64(s.f.Rate) }

// End says what is wrong. What is only known after the last sample comes with f.
func (s *Scan) End(says float64, errors []float64) []Fault {
	long := s.Seconds()
	if long < 0.5 {
		return []Fault{{Kind: Broken}}
	}
	out := []Fault{}
	var bad []float64
	for _, at := range errors { // the first piece and the last one are often only what other programs wrote around the music
		if at > 1 && at < long-2 && (len(bad) == 0 || at-bad[len(bad)-1] > 3) {
			bad = append(bad, at)
		}
	}
	missing := max(2, says/100)
	if len(bad) > 0 { // a damaged piece takes away a moment of its own
		missing = max(5, says/20)
	}
	short := says > 0 && says-long > missing
	if short {
		out = append(out, Fault{Kind: Short, At: long, Value: says})
	}
	if len(bad) > 0 {
		out = append(out, Fault{Kind: Damaged, At: bad[0], Value: float64(len(bad)), More: bad[1:min(len(bad), 20)]})
	}
	if f, ok := s.oneSide(); ok {
		out = append(out, f)
	} else if s.opposite() {
		out = append(out, Fault{Kind: Opposite})
	}
	if s.clipped() {
		out = append(out, Fault{Kind: Clipped})
	}
	if k := s.cameFrom(); k > 0 {
		out = append(out, Fault{Kind: Fake, Value: float64(k)})
	}
	out = append(out, s.silences()...)
	if !short && s.abrupt() {
		out = append(out, Fault{Kind: Abrupt, At: long})
	}
	return out
}

// cameFrom says at how many kbit/s the sound was saved once, if it was at fewer than the file pretends.
func (s *Scan) cameFrom() int {
	if s.f.Rate < 44100 {
		return 0
	}
	// What the file claims. The cuts are the ones of the encoders that people use, measured one by one.
	good := [3]int{192, 224, 300}
	switch s.f.Codec {
	case "mp3":
		good = [3]int{224, 256, 300}
	case "aac", "opus", "vorbis", "wmav2", "wmapro":
	default:
		if !s.f.Lossless {
			return 0
		}
		good = [3]int{}
	}
	e := s.spec.cut()
	if e.level < -88 || e.same < 0.75 || e.sharp < 25 {
		return 0
	}
	switch {
	case e.khz <= 16.95 && s.f.Kbps >= good[0]:
		return 128
	case e.khz > 16.95 && e.khz <= 17.75 && s.f.Kbps >= good[1]:
		return 160
	case e.khz > 17.75 && e.khz <= 19.1 && e.sharp >= 32 && s.f.Kbps >= good[2]:
		return 192
	}
	return 0
}

// oneSide looks for a channel that is silent while the other plays: always, or from some point to the end.
func (s *Scan) oneSide() (Fault, bool) {
	if s.f.Channels < 2 {
		return Fault{}, false
	}
	var off [2]int
	playing := 0
	last := [2]int{-1, -1} // where each channel was last heard
	for i, b := range s.blocks {
		if max(b.l, b.r) < heard {
			continue
		}
		playing++
		for c, v := range [2]float32{b.l, b.r} {
			if v < dead {
				off[c]++
			} else {
				last[c] = i
			}
		}
	}
	for c := range off {
		if playing >= 5*blocks && off[c]*10 >= playing*9 {
			return Fault{Kind: OneSide, Value: float64(c + 1)}, true
		}
		if missing := float64(last[1-c]-last[c]) / blocks; last[c] >= 0 && missing >= 30 && missing*8 >= s.Seconds() {
			return Fault{Kind: OneSide, At: float64(last[c]+1) / blocks, Value: float64(c + 1)}, true
		}
	}
	return Fault{}, false
}

func (s *Scan) opposite() bool {
	if s.f.Channels < 2 {
		return false
	}
	n, against := 0, 0
	for _, b := range s.blocks {
		if b.l > heard && b.r > heard {
			if n++; b.both < -0.85 {
				against++
			}
		}
	}
	return n >= 5*blocks && against*10 >= n*7
}

func (s *Scan) silences() (out []Fault) {
	from, sounded := 0, false
	for i := 0; i <= len(s.blocks); i++ {
		if i < len(s.blocks) && max(s.blocks[i].l, s.blocks[i].r) < quiet {
			continue
		}
		if long := float64(i-from) / blocks; sounded && i < len(s.blocks) && long >= pause {
			out = append(out, Fault{Kind: Silence, At: float64(from) / blocks, To: float64(i) / blocks})
		}
		from, sounded = i+1, true
	}
	return
}

// abrupt tells whether the music stops while it is as loud as it usually is.
func (s *Scan) abrupt() bool {
	if s.Seconds() < shortest {
		return false
	}
	t := make([]float64, 0, len(s.tail))
	for i := range s.tail {
		t = append(t, float64(s.tail[(s.n+i)%len(s.tail)]))
	}
	for end := len(t); len(t) > end-s.f.Rate/7 && t[len(t)-1] < dead; { // encoders put a moment of nothing at the end
		t = t[:len(t)-1]
	}
	rms := func(l []float64) float64 {
		sum := 0.0
		for _, v := range l {
			sum += v * v
		}
		return math.Sqrt(sum / float64(max(len(l), 1)))
	}
	ms := s.f.Rate / 1000
	usual := make([]float64, 0, len(s.blocks))
	for _, b := range s.blocks {
		usual = append(usual, float64(max(b.l, b.r)))
	}
	end, before := rms(t[max(0, len(t)-20*ms):]), rms(t[max(0, len(t)-1000*ms):max(0, len(t)-20*ms)])
	middle := rank(usual, 50)
	return middle > heard && end > middle*0.7 && before > middle*0.7
}

// clipped looks at how many samples there are of each loudness. The louder, the fewer; when the tops were cut off they all
// pile up at the same height instead, also after the file was made smaller or quieter.
func (s *Scan) clipped() bool {
	most := 0.0
	for _, all := range s.tops {
		total, run, last := 0, 0, 0
		for _, n := range all {
			total += n
		}
		if total == 0 {
			continue
		}
		for i, n := range all { // the height that almost nothing goes beyond
			if run += n; float64(run) >= 0.9999*float64(total) {
				last = i
				break
			}
		}
		if last < steps*fine/10 {
			continue
		}
		var h [tallest]int
		wide := min(fine, max(1, (last+steps/2)/steps)) // a file that was made quieter has smaller steps
		for i, n := range all {
			h[min(i/wide, tallest-1)] += n
		}
		last /= wide
		smooth := func(i int) float64 {
			return float64(h[i-1]+h[i]+h[min(i+1, tallest-1)]) / 3
		}
		left := total
		for _, n := range h[:4] {
			left -= n
		}
		fewest, hushed := smooth(3), float64(h[0]+h[1])/2
		for i := 5; i < min(last, tallest-2); i++ {
			left -= h[i-1]
			fewest = min(fewest, smooth(i-2))
			if float64(left+h[i-1]) > 0.002*float64(total) {
				if pile := smooth(i) / max(fewest, 1); pile < 60 && hushed > 1.3*fewest { // otherwise it is a tone made by a machine
					most = max(most, pile)
				}
			}
		}
	}
	limit := 2.2
	if s.f.Lossless {
		limit = 5
	} else if s.f.Kbps >= 250 {
		limit = 3.5
	}
	return most >= limit && !s.flat.always()
}

// flats tells the sounds that are flat by nature, like the ones of the old video games, from those that became flat because
// they were too loud: the first ones are flat also where they are quiet.
type flats struct {
	win  []float64
	all  [tallest]int
	flat [tallest]int
}

func newFlats(rate int) flats { return flats{win: make([]float64, 0, rate/100)} }

func (f *flats) add(v float64) {
	if f.win = append(f.win, v); len(f.win) < cap(f.win) {
		return
	}
	top := slices.Max(f.win)
	if top > 0.02 {
		high, under := 0, 0
		for _, v := range f.win {
			if v >= 0.89*top {
				high++
			} else if v >= 0.79*top {
				under++
			}
		}
		at := min(int(top*steps), tallest-1)
		f.all[at]++
		if high > 6*max(under, 1) {
			f.flat[at]++
		}
	}
	f.win = f.win[:0]
}

func (f *flats) always() bool {
	total, run, top := 0, 0, 0
	for _, n := range f.all {
		total += n
	}
	for i, n := range f.all {
		if run += n; run*200 >= total*199 {
			top = i
			break
		}
	}
	share := func(from, to int) bool {
		all, flat := 0, 0
		for i := from; i < to; i++ {
			all, flat = all+f.all[i], flat+f.flat[i]
		}
		return all > 20 && flat*4 > all
	}
	return share(top*3/10, top*65/100) && share(top*9/10, tallest)
}
