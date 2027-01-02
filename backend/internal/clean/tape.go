package clean

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"slices"

	"openregia/internal/audio"
	"openregia/internal/fourier"
)

// An old recording that comes from a tape. It is heard twice: the first time the faults are measured, the second they are mended, each
// only if it was found. What cannot be measured is left as it is.

// Tape is a recording to mend. Files are on this disk.
type Tape struct {
	In      string   `json:"in"`
	Out     string   `json:"out"` // empty: nothing is written, only its parts are wanted
	Dir     string   `json:"dir"`
	Length  float64  `json:"length"`
	Encoder []string `json:"encoder"`
	Leave   []string `json:"leave"` // faults that the station wants left as they are: hum, hiss, clicks, sides, speed
}

// Hum is the sound of the mains, or of a family of its overtones, in a stretch of the tape.
type Hum struct {
	Hz   float64 `json:"hz"`
	From float64 `json:"from"`
	To   float64 `json:"to"`
	DB   float64 `json:"db"` // against what is heard

	lines []line // the overtones that are there
	heard bool   // and it is loud enough to take away
}

// line is one of its overtones.
type line struct{ hz, wide float64 }

// Faults is what was found.
type Faults struct {
	Hum    []Hum   `json:"hum"`
	Hiss   float64 `json:"hiss"`   // dB between what is heard and the hiss. 0: there is none
	Clicks float64 `json:"clicks"` // a minute
	Sides  float64 `json:"sides"`  // dB: how much louder the left is
	Empty  string  `json:"empty"`  // the side with nothing in it: left or right
	Speed  float64 `json:"speed"`  // 1.03: it ran 3% too fast. 0: there was nothing to measure it with
}

// Part is a stretch of the mended copy: talk, music, both (somebody talks over it) or quiet.
type Part struct {
	From float64 `json:"from"`
	To   float64 `json:"to"`
	Kind string  `json:"kind"`
}

// Mended is what Mend says at the end.
type Mended struct {
	Faults
	Parts  []Part  `json:"parts"`
	Length float64 `json:"length"` // of the copy
	Gain   float64 `json:"gain"`   // dB
}

const (
	hissLeast  = 45.0 // dB: a hiss further than this under what is heard is not a fault
	clickLeast = 1.0  // a minute
	sidesLeast = 1.0  // dB
	speedLeast = 0.005
	speedMost  = 0.06
	humLeast   = -58.0 // dB against what is heard
)

// Mend makes the copy. said is called with the progress, from 0 to 1.
func Mend(ctx context.Context, t Tape, said func(float64)) (r Mended, err error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	if t.Length < 2 {
		return r, errors.New("too short")
	}
	said(0)
	l, err := look(ctx, t, func(p float64) { said(p * 0.4) })
	if err != nil {
		return r, err
	}
	l.decide(t.Leave)
	if t.Out == "" { // only where the music is
		return Mended{Faults: l.Faults, Parts: l.parts, Length: l.long()}, nil
	}
	if err := l.mend(ctx, t, func(p float64) { said(0.4 + p*0.45) }); err != nil {
		return r, err
	}
	said(0.85)
	speed := 1.0
	before := ""
	if l.Speed > 0 && !slices.Contains(t.Leave, "speed") {
		speed = l.Speed
		before = fmt.Sprintf("asetrate=%d,", int(math.Round(rate/speed)))
	}
	r.Faults = l.Faults
	r.Gain, err = finish(ctx, Job{Dir: t.Dir, Out: t.Out, Encoder: t.Encoder}, before)
	r.Length = l.long() * speed
	for _, p := range l.parts {
		p.From, p.To = p.From*speed, min(p.To*speed, r.Length)
		r.Parts = append(r.Parts, p)
	}
	return r, err
}

// reel gives the two sides of a file a piece at a time.
type reel struct {
	s    *stream
	l, r []float64
	raw  []byte
}

func openReel(ctx context.Context, file string) (*reel, error) {
	s, err := open(ctx, file, 2)
	return &reel{s: s, l: make([]float64, hop), r: make([]float64, hop), raw: make([]byte, 8*hop)}, err
}

// next fills l and r. The last piece ends in silence.
func (r *reel) next() bool {
	n, _ := io.ReadFull(r.s.r, r.raw)
	if n < 8 {
		return false
	}
	clear(r.raw[n-n%8:])
	for i := range r.l {
		r.l[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(r.raw[i*8:])))
		r.r[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(r.raw[i*8+4:])))
	}
	return true
}

// ---------------------------------------------------------------- the first time

const (
	stretch = 300.0 // seconds: how long the hum is thought to stay the same
	lowStep = 8     // the hum is looked for in fewer samples
	lowRate = float64(rate) / lowStep
	lowSize = 1 << 15 // 6 seconds
	lowBins = 14266   // up to 2400 Hz
	lowTop  = 2400.0
)

// spool is what the first time writes down, and what was decided from it.
type spool struct {
	Faults
	talk, all []float32 // power of each frame: where voices are, and of everything
	tone      []float32 // how much of it stays on the same notes
	sides     [2][]float32
	low       quiet
	hums      []Hum
	clicks    []byte // in each frame
	parts     []Part
	noise     [][]float64 // for each second
	gains     [2]float64
	kind      []byte // of each frame
	shut      []bool // frames without even a hiss
	hiss      bool
	crackles  bool
}

func (h *spool) long() float64 { return float64(len(h.all)*hop) / rate }

func look(ctx context.Context, t Tape, said func(float64)) (*spool, error) {
	r, err := openReel(ctx, t.In)
	if err != nil {
		return nil, err
	}
	defer r.s.close()
	h := &spool{}
	win, x, old := window(), make([]complex128, size), make([]complex128, hop)
	p, was := make([]float64, bins), make([]float64, bins)
	mains := &mains{}
	needle := [2]*needle{{}, {}}
	lo, hi := bin(300), bin(4000)
	for k := 0; r.next(); k++ {
		if k%second == 0 {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			said(min(1, float64(k*hop)/rate/t.Length))
		}
		var e [2]float64
		for i := range hop {
			a, b := r.l[i], r.r[i]
			x[i] = old[i] * complex(win[i], 0)
			old[i] = complex(a, b)
			x[hop+i] = old[i] * complex(win[hop+i], 0)
			e[0], e[1] = e[0]+a*a, e[1]+b*b
		}
		h.sides[0], h.sides[1] = append(h.sides[0], float32(e[0]/hop)), append(h.sides[1], float32(e[1]/hop))
		mains.add(old)
		h.clicks = append(h.clicks, byte(min(9, max(needle[0].count(r.l), needle[1].count(r.r)))))
		fourier.Transform(x)
		voices, all, same, both := 0.0, 0.0, 0.0, 0.0
		for i := range p {
			p[i] = (fourier.Power(x[i]) + fourier.Power(x[(size-i)%size])) / 4
			all += p[i] * weight[i]
			if i >= lo && i < hi {
				voices += p[i] * weight[i]
				same += math.Sqrt(p[i] * was[i])
				both += (p[i] + was[i]) / 2
			}
		}
		h.low.add(p)
		p, was = was, p
		h.shut = append(h.shut, all < 1e-8)
		h.talk, h.all, h.tone = append(h.talk, float32(voices)), append(h.all, float32(all)), append(h.tone, float32(same/(both+1e-12)))
	}
	if len(h.all) < second {
		return nil, errors.New("too short")
	}
	h.hums = mains.end()
	return h, nil
}

func bin(hz float64) int { return int(hz * size / rate) }

// mains looks for hum: lines that are always there, at the same distance from each other.
type mains struct {
	tail  []complex128 // the last samples, for the filter
	low   []complex128 // fewer samples
	found []Hum
	rows  [][]float32 // of this stretch
	at    float64     // where it began
}

// fewer lets through what is below 2400 Hz.
var fewer = func() []float64 {
	n := 16*lowStep + 1
	f, sum := make([]float64, n), 0.0
	for i := range f {
		x := float64(i-n/2) * 2 * 2500 / rate
		f[i] = 1
		if x != 0 {
			f[i] = math.Sin(math.Pi*x) / (math.Pi * x)
		}
		f[i] *= 0.5 - 0.5*math.Cos(2*math.Pi*(float64(i)+0.5)/float64(n))
		sum += f[i]
	}
	for i := range f {
		f[i] /= sum
	}
	return f
}()

func (m *mains) add(x []complex128) {
	m.tail = append(m.tail, x...)
	for len(m.tail) >= len(fewer) {
		var v complex128
		for i, f := range fewer {
			v += m.tail[i] * complex(f, 0)
		}
		m.low = append(m.low, v)
		m.tail = m.tail[lowStep:]
	}
	m.tail = slices.Clone(m.tail)
	if len(m.low) < lowSize {
		return
	}
	a := make([]complex128, lowSize)
	for i, w := range lowWindow {
		a[i] = m.low[i] * complex(w, 0)
	}
	fourier.Transform(a)
	row := make([]float32, lowBins)
	for i := 1; i < len(row); i++ {
		row[i] = float32((fourier.Power(a[i]) + fourier.Power(a[lowSize-i])) / (lowSize * lowSize / 4))
	}
	m.rows = append(m.rows, row)
	m.low = slices.Clone(m.low[lowSize/2:])
	if float64(len(m.rows))*lowSize/2/lowRate >= stretch {
		m.close()
	}
}

var lowWindow = fourier.Hann(lowSize)

// close looks at a stretch.
func (m *mains) close() {
	long := float64(len(m.rows)) * lowSize / 2 / lowRate
	from := m.at
	m.at += long
	if len(m.rows) < 3 {
		if n := len(m.found); n > 0 && m.found[n-1].To == from {
			m.found[n-1].To = m.at
		}
		m.rows = nil
		return
	}
	n := len(m.rows[0])
	always, later, col := make([]float64, n), make([]float64, n), make([]float32, len(m.rows))
	for i := range always {
		for k, r := range m.rows {
			col[k] = r[i]
		}
		slices.Sort(col)
		always[i] = dB(float64(col[len(col)/10])) // what is there nearly all the time
		later[i] = dB(float64(col[len(col)/3]))
	}
	m.rows = nil
	first := math.Inf(-1)
	for range 2 { // that of the tape, and that of who copied it
		h, ok := family(always, later)
		if !ok || h.DB < first-25 { // so far under the first, it is a shadow
			break
		}
		first = h.DB
		h.From, h.To = from, m.at
		m.found = append(m.found, h)
		for _, x := range h.lines {
			at := int(x.hz * lowSize / lowRate)
			a, b := max(0, at-6), min(n, at+7)
			floor := around(always, at)
			for i := a; i < b; i++ {
				always[i] = floor
			}
		}
	}
}

func (m *mains) end() []Hum {
	m.close()
	// The same hum in the next stretch goes on.
	var out []Hum
	for _, h := range m.found {
		i := slices.IndexFunc(out, func(o Hum) bool { return math.Abs(o.Hz-h.Hz) < 0.06 && o.To >= h.From-1 })
		if i < 0 {
			out = append(out, h)
			continue
		}
		o := &out[i]
		w, v := o.To-o.From, h.To-h.From
		o.Hz, o.DB, o.To = (o.Hz*w+h.Hz*v)/(w+v), max(o.DB, h.DB), h.To
		for _, l := range h.lines {
			n := math.Round(l.hz / h.Hz)
			if i := slices.IndexFunc(o.lines, func(x line) bool { return math.Round(x.hz/o.Hz) == n }); i < 0 {
				o.lines = append(o.lines, l)
			} else {
				o.lines[i].wide = max(o.lines[i].wide, l.wide)
			}
		}
	}
	return out
}

// around is how loud the neighbors of a line are.
func around(all []float64, at int) float64 {
	var l []float64
	for i := max(1, at-40); i < min(len(all), at+41); i++ {
		if i < at-5 || i > at+5 {
			l = append(l, all[i])
		}
	}
	return share(l, 0.5)
}

// standing is the strongest point near a frequency: where it is, how much it stands out, how strong and how wide it is.
func standing(l []float64, hz float64, slack int) (at, over, db, wide float64) {
	c := int(math.Round(hz * lowSize / lowRate))
	if c-slack < 2 || c+slack+2 >= len(l) {
		return
	}
	top := c - slack
	for i := c - slack; i <= c+slack; i++ {
		if l[i] > l[top] {
			top = i
		}
	}
	a, b, d := l[top-1], l[top], l[top+1]
	off := 0.0
	if b >= a && b >= d && a+d < 2*b {
		off = (a - d) / (2 * (a - 2*b + d))
	}
	from, to := top, top
	for from > 1 && top-from < 30 && l[from-1] > b-12 {
		from--
	}
	for to < len(l)-1 && to-top < 30 && l[to+1] > b-12 {
		to++
	}
	return (float64(top) + off) * lowRate / lowSize, b - around(l, top), b, float64(to-from+1) * lowRate / lowSize
}

// family finds the mains in what is always there. Its frequency is near 50 or 60 Hz, even when the tape runs a little wrong.
// A hum is always as loud: a note or a voice is not.
func family(l, later []float64) (h Hum, ok bool) {
	steady := func(hz float64) bool { i := int(math.Round(hz * lowSize / lowRate)); return later[i]-l[i] < 6 }
	best, score := 0.0, 0.0
	for hz := 50 * (1 - speedMost - 0.01); hz < 60*(1+speedMost+0.01); hz += 0.05 {
		s, low := 0.0, 0
		for k := 1.0; k <= 12; k++ {
			if at, over, _, wide := standing(l, hz*k, 1); over > 10 && steady(at) && wide < 0.7+hz*k*0.006 {
				if s += min(over, 30); k <= 4 {
					low++
				}
			}
		}
		if s > score && (low >= 2 || low > 0 && nominal(hz, 0.004) > 0) { // one line alone could be a note
			best, score = hz, s
		}
	}
	if score < 20 {
		return h, false
	}
	sum, w := 0.0, 0.0
	for k := 1.0; best*k < lowTop-10; k++ {
		at, over, db, wide := standing(l, best*k, 1+int(k/6))
		if over < 9 || !steady(at) {
			continue
		}
		sum, w = sum+at*k, w+k*k // the higher the overtone, the better it says where the first one is
		if k >= 3 || over > 15 {
			best = (best + 3*sum/w) / 4
		}
		h.lines = append(h.lines, line{at, wide})
		h.DB += math.Pow(10, db/10)
	}
	h.Hz, h.DB = sum/w, dB(h.DB)
	return h, nominal(h.Hz, speedMost) > 0
}

// nominal is the mains that a hum comes from: 50 or 60 Hz, or 0 when it is too far from both.
func nominal(hz, most float64) float64 {
	for _, n := range []float64{50, 60} {
		if math.Abs(hz/n-1) <= most {
			return n
		}
	}
	return 0
}

// speedOf says how fast a tape ran, from the hum that was recorded on it together with everything else. That of who copied the tape is
// right by itself, and says nothing.
func speedOf(l []Hum, long float64) float64 {
	sum, far, lo, hi := 0.0, 0.0, math.Inf(1), 0.0
	for _, h := range l {
		r, d := h.Hz/nominal(h.Hz, speedMost), h.To-h.From
		if math.Abs(r-1) >= speedLeast && len(h.lines) > 2 && d > long/5 {
			sum, far, lo, hi = sum+r*d, far+d, min(lo, r), max(hi, r)
		}
	}
	if far < long/2 || hi-lo > 0.006 { // not for most of it, or more than one speed
		return 0
	}
	return sum / far
}

// ---------------------------------------------------------------- what to do

func (h *spool) decide(leave []string) {
	n := len(h.all)
	wants := func(k string) bool { return !slices.Contains(leave, k) }

	// The two sides, where there is something to hear.
	usual := float64(shareOf(h.all, 0.6))
	var diff []float64
	var of [2]float64
	for k := 0; k+second <= n; k += second {
		var e [2]float64
		loud := false
		for i := k; i < k+second; i++ {
			e[0], e[1] = e[0]+float64(h.sides[0][i]), e[1]+float64(h.sides[1][i])
			loud = loud || float64(h.all[i]) > usual/4
		}
		if loud {
			diff = append(diff, dB(e[0]/second)-dB(e[1]/second))
			of[0], of[1] = of[0]+e[0], of[1]+e[1]
		}
	}
	h.gains = [2]float64{1, 1}
	if len(diff) > 0 {
		mid, wide := share(diff, 0.5), share(diff, 0.75)-share(diff, 0.25)
		switch {
		case mid > 30:
			h.Empty = "right"
		case mid < -30:
			h.Empty = "left"
		case math.Abs(mid) >= sidesLeast && wide < 2.5:
			h.Sides = mid
			if wants("sides") {
				h.gains = [2]float64{amp(-mid / 2), amp(mid / 2)}
			}
		}
	}
	if !wants("sides") {
		h.Empty = ""
	}

	// The hum against what is heard.
	program := dB(usual)
	h.Hum = []Hum{}
	for i := range h.hums {
		x := &h.hums[i]
		x.DB -= program
		if x.heard = x.DB > humLeast; x.heard {
			h.Hum = append(h.Hum, *x)
		}
	}
	h.Speed = speedOf(h.hums, h.long())

	// Who talks, and what never stops under everything.
	near := h.low.done(4, 1.6)
	h.silent(near)
	base := calmest(near, 300, 0.05)
	h.sort(base)
	h.countClicks()
	h.crackles = h.Clicks > 0 && wants("clicks")
	local := calmest(near, 30, 0.2)
	h.noise = make([][]float64, len(local))
	var last []float64
	learned := func(s int) bool { // where music plays, it is not known what is under it
		k := min(s*second+second/2, n-1)
		return h.kind[k] == 't' || h.kind[k] == 'q'
	}
	for s := range local {
		if learned(s) {
			last = local[s]
		}
		h.noise[s] = last
	}
	last = nil
	for s := len(local) - 1; s >= 0; s-- {
		if learned(s) {
			last = local[s]
		} else if h.noise[s] == nil {
			if h.noise[s] = last; last == nil {
				h.noise[s] = base[s]
			}
		}
	}
	var far []float64
	for s, l := range h.noise {
		if k := s * second; k < n && float64(h.all[k]) > usual/4 {
			far = append(far, program-dB(hissing(l)))
		}
	}
	if d := share(far, 0.5); d < hissLeast {
		h.Hiss = d
		h.hiss = wants("hiss")
	}
}

// countClicks leaves the music out, if there is anything else: an instrument can make the same noise.
func (h *spool) countClicks() {
	n, of := [2]float64{}, [2]float64{1e-9, 1e-9}
	for k, c := range h.clicks {
		i := 0
		if h.kind[k] == 'm' {
			i = 1
		}
		n[i], of[i] = n[i]+float64(c), of[i]+1
	}
	a, b := n[0]/of[0]*60*rate/hop, n[1]/of[1]*60*rate/hop
	if of[0] < 30*second && b >= 30*clickLeast {
		h.Clicks = b
	} else if of[0] >= 30*second && a >= clickLeast {
		h.Clicks = a
	}
}

// silent is for a sound that stops completely between a word and the next: whatever was taken for a noise is not one.
func (h *spool) silent(noise [][]float64) {
	of := make([]int, len(noise))
	for a := 0; a < len(h.shut); {
		b := a
		for b < len(h.shut) && h.shut[b] == h.shut[a] {
			b++
		}
		if h.shut[a] && b-a < 2*second { // longer, and it is only between two recordings
			for k := a; k < b; k++ {
				of[min(k/second, len(of)-1)]++
			}
		}
		a = b
	}
	for s, l := range noise {
		n := 0
		for k := max(0, s-4); k < min(len(of), s+5); k++ {
			n += of[k]
		}
		if n > second/4 {
			for b := range l {
				l[b] = 1e-9
			}
		}
	}
}

// hissing is how loud the noise is, without the hum.
func hissing(noise []float64) (s float64) {
	for i := bin(1000); i < bins; i++ {
		s += noise[bandOf[i]] * weight[i]
	}
	return s
}

func shareOf(l []float32, of float64) float32 {
	s := slices.Sorted(slices.Values(l))
	return s[min(int(of*float64(len(s))), len(s)-1)]
}

// calmest gives, for each second and band, a low share of what there is for some time before and after.
func calmest(l [][]float64, reach int, of float64) [][]float64 {
	out := make([][]float64, len(l))
	step := max(1, reach/10)
	for s := 0; s < len(l); s += step {
		row := make([]float64, len(bands)-1)
		near := make([]float64, 0, 2*reach)
		for b := range row {
			near = near[:0]
			for k := max(0, s-reach); k < min(len(l), s+reach+1); k += max(1, reach/100) {
				if l[k][b] > 0 {
					near = append(near, l[k][b])
				}
			}
			row[b] = share(near, of)
		}
		for k := s; k < min(len(l), s+step); k++ {
			out[k] = row
		}
	}
	return out
}

// ---------------------------------------------------------------- talk and music

// sort tells the talking from the music: who talks stops all the time, between a word and the next, and never stays on a note; music
// does the opposite. Where the stops are full of something else, it is over music.
func (h *spool) sort(base [][]float64) {
	n := len(h.talk)
	h.kind = make([]byte, n)
	low := make([]float64, len(base))
	for s, l := range base {
		for i := bin(300); i < bin(4000); i++ {
			low[s] += l[bandOf[i]] * weight[i]
		}
	}
	under := func(k int) float64 { return low[min(k/second, len(low)-1)] }
	x, sum := make([]float64, n), make([]float64, n+1)
	for k, v := range h.talk {
		x[k] = max(float64(v)-under(k), 0)
		sum[k+1] = sum[k] + x[k]
	}
	mean := func(a, b int) float64 { a, b = max(a, 0), min(b, n); return (sum[b] - sum[a]) / float64(max(b-a, 1)) }
	usual := float64(shareOf(h.talk, 0.6))

	// The way that explains best what is heard, when every change has a cost.
	const change = 25.0
	from := make([][2]byte, n)
	cost := [2]float64{} // talk, music
	for k := range n {
		ref := min(mean(k-2*second, k), mean(k, k+2*second))
		if k < second {
			ref = mean(k, k+2*second)
		} else if k > n-second {
			ref = mean(k-2*second, k)
		}
		talks := -0.4
		if x[k] < ref*0.06 {
			talks = 2.4
		} else if t := h.tone[k]; t < 0.75 {
			talks += 0.5
		} else if t > 0.93 {
			talks -= 0.5
		}
		if ref < usual*0.003 { // nobody is there
			talks = 0
		}
		next := cost
		for s := range next {
			if from[k][s] = byte(s); cost[1-s]+change < cost[s] {
				from[k][s], next[s] = byte(1-s), cost[1-s]+change
			}
		}
		cost = [2]float64{next[0] - talks, next[1] + talks}
	}
	at := byte(0)
	if cost[1] < cost[0] {
		at = 1
	}
	for k := n - 1; k >= 0; k-- {
		h.kind[k] = "tm"[at]
		at = from[k][at]
	}

	// Where nothing is heard for some seconds.
	for a := 0; a < n; {
		b := a
		for b < n && mean(b-second/4, b+second/4) < max(usual*0.003, under(b)*0.5) {
			b++
		}
		if b-a > 4*second {
			for k := a; k < b; k++ {
				h.kind[k] = 'q'
			}
		}
		a = b + 1
	}

	// Somebody talks over music: even the longest stops are far from what never stops.
	const wide = 6 * second
	runs(h.kind, func(a, b int, c byte) {
		if c != 't' {
			return
		}
		over := make([]bool, b-a)
		for i := a; i+min(wide, b-a) <= b; i += second / 2 {
			j := i + min(wide, b-a)
			part := slices.Sorted(slices.Values(x[i:j]))
			if least := part[len(part)/20]; j-i >= 3*second && least > 5*under(i) && least > mean(i, j)*0.002 {
				for k := i; k < j; k++ {
					over[k-a] = true
				}
			}
		}
		for k, v := range over {
			if v {
				h.kind[a+k] = 'b'
			}
		}
	})
	// What is left between two and lasts a moment goes with the longer one.
	runs(slices.Clone(h.kind), func(a, b int, c byte) {
		if b-a > 2*second || b-a == n {
			return
		}
		with := a - 1
		if a == 0 || b < n && length(h.kind, b, 1) > length(h.kind, a-1, -1) {
			with = b
		}
		for k, v := a, h.kind[with]; k < b; k++ {
			h.kind[k] = v
		}
	})
	names := map[byte]string{'t': "talk", 'm': "music", 'b': "both", 'q': "quiet"}
	runs(h.kind, func(a, b int, c byte) {
		h.parts = append(h.parts, Part{float64(a*hop) / rate, float64(b*hop) / rate, names[c]})
	})
}

func runs(l []byte, each func(a, b int, c byte)) {
	for a := 0; a < len(l); {
		b := a + length(l, a, 1)
		each(a, b, l[a])
		a = b
	}
}

func length(l []byte, at, step int) (n int) {
	for i := at; i >= 0 && i < len(l) && l[i] == l[at]; i += step {
		n++
	}
	return n
}

// ---------------------------------------------------------------- the second time

// notch takes away one frequency, and almost nothing around it.
type notch struct {
	b0, b1, b2, a1, a2 float64
	x1, x2, y1, y2     complex128
}

func newNotch(hz, wide float64) *notch {
	w := 2 * math.Pi * hz / rate
	alpha := math.Sin(w) * math.Sinh(math.Ln2/2*math.Log2((hz+wide/2)/(hz-wide/2))*w/math.Sin(w))
	a0 := 1 + alpha
	return &notch{b0: 1 / a0, b1: -2 * math.Cos(w) / a0, b2: 1 / a0, a1: -2 * math.Cos(w) / a0, a2: (1 - alpha) / a0}
}

func (f *notch) pass(x complex128) complex128 {
	y := complex(f.b0, 0)*x + complex(f.b1, 0)*f.x1 + complex(f.b2, 0)*f.x2 - complex(f.a1, 0)*f.y1 - complex(f.a2, 0)*f.y2
	f.x2, f.x1, f.y2, f.y1 = f.x1, x, f.y1, y
	return y
}

// bank is a hum being taken away.
type bank struct {
	from, to int // samples
	filters  []*notch
}

func newBank(h Hum) *bank {
	b := &bank{from: int(h.From * rate), to: int(h.To * rate)}
	for _, l := range h.lines {
		b.filters = append(b.filters, newNotch(l.hz, max(0.6, l.wide*1.2)))
	}
	return b
}

func (b *bank) pass(at int, x []complex128) {
	const settle = rate / 2
	for i, v := range x {
		k := at + i
		if k < b.from-settle || k > b.to+settle {
			continue
		}
		y := v
		for _, f := range b.filters {
			y = f.pass(y)
		}
		wet := 1.0
		if b.from > 0 {
			wet = min(wet, max(0, float64(k-b.from+settle)/settle))
		}
		wet = min(wet, max(0, float64(b.to+settle-k)/settle))
		x[i] = v + (y-v)*complex(wet, 0)
	}
}

func (h *spool) mend(ctx context.Context, t Tape, said func(float64)) error {
	r, err := openReel(ctx, t.In)
	if err != nil {
		return err
	}
	defer r.s.close()
	out, err := create(ctx, made(Job{Dir: t.Dir}), filepath.Join(t.Dir, "encoder.txt"))
	if err != nil {
		return err
	}
	var banks []*bank
	if !slices.Contains(t.Leave, "hum") {
		for _, x := range h.hums {
			if x.heard {
				banks = append(banks, newBank(x))
			}
		}
	}
	pick := [2]*needle{{}, {}}
	talk, play := newDenoise(amp(-16), 0), newDenoise(amp(-9), 0)
	win := window()
	old, done := make([]complex128, hop), make([]complex128, size)
	x, now := make([]complex128, size), make([]complex128, hop)
	m, g, q := make([]float64, bins), make([]float64, bins), make([]float64, bins)
	n := len(h.all)
	over := 1.0 // from music to talk, without a step
	for k := 0; k <= n+needleLate; k++ {
		if k%second == 0 {
			if said(min(1, float64(k)/float64(n))); ctx.Err() != nil {
				break
			}
		}
		if !r.next() {
			clear(r.l)
			clear(r.r)
		}
		for i := range now {
			a, b := r.l[i]*h.gains[0], r.r[i]*h.gains[1]
			switch h.Empty {
			case "left":
				a = b
			case "right":
				b = a
			}
			now[i] = complex(a, b)
		}
		for _, b := range banks {
			b.pass(k*hop, now)
		}
		if h.crackles {
			pick[0].mend(now, false)
			pick[1].mend(now, true)
			if k < needleLate {
				continue
			}
		}
		at := k
		if h.crackles {
			at -= needleLate
		}
		if at > n {
			break
		}
		if !h.hiss {
			if at < n {
				for _, c := range now {
					out.put(real(c), imag(c))
				}
			}
			continue
		}
		for i := range hop {
			x[i] = old[i] * complex(win[i], 0)
			old[i] = now[i]
			x[hop+i] = now[i] * complex(win[hop+i], 0)
		}
		fourier.Transform(x)
		for b := range m {
			m[b] = (fourier.Power(x[b]) + fourier.Power(x[(size-b)%size])) / 4
		}
		f := min(at, n-1)
		noise := h.noise[min(f/second, len(h.noise)-1)]
		talk.gains(m, noise, g)
		play.gains(m, noise, q)
		if c := h.kind[f]; c == 't' || c == 'q' {
			over = min(1, over+2.0/second)
		} else {
			over = max(0, over-2.0/second)
		}
		for b := range g {
			c := complex(over*g[b]+(1-over)*q[b], 0)
			x[b] *= c
			if b > 0 && b < size/2 {
				x[size-b] *= c
			}
		}
		for b, c := range x { // the inverse is the same transform of the conjugate
			x[b] = complex(real(c), -imag(c))
		}
		fourier.Transform(x)
		for s := range x {
			done[s] += complex(real(x[s])*win[s]/size, -imag(x[s])*win[s]/size)
		}
		if at > 0 { // the first piece is from before the beginning
			for _, c := range done[:hop] {
				out.put(real(c), imag(c))
			}
		}
		copy(done, done[hop:])
		clear(done[hop:])
	}
	err = out.close()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// Archival is how the mended copy of a file is written: without losses if the file had none.
func Archival(f *audio.Format) (args []string, ext string) {
	if !f.Lossless {
		args, ext = f.Encoder(), f.Ext()
	} else {
		args, ext = []string{"-c:a", "flac", "-compression_level", "5", "-sample_fmt", "s16", "-f", "flac"}, "flac"
	}
	if f.Channels == 1 {
		args = append([]string{"-ac", "1"}, args...)
	}
	return args, ext
}
