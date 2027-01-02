package audio

import (
	"math"
	"math/rand"
)

// A small synthesizer: enough for an applause, a bell or a short tune. Everything that comes out of it is ours, and the same each time.

const synthRate = 48000

type tape struct {
	l, r []float64
	rnd  *rand.Rand
}

func newTape(long float64, seed int64) *tape {
	n := int(long * synthRate)
	return &tape{l: make([]float64, n), r: make([]float64, n), rnd: rand.New(rand.NewSource(seed))}
}

// add lays a sound at a moment. pan goes from 0, on the left, to 1.
func (t *tape) add(at, pan, gain float64, x []float64) {
	from := int(at * synthRate)
	a, b := gain*math.Cos(pan*math.Pi/2)*math.Sqrt2, gain*math.Sin(pan*math.Pi/2)*math.Sqrt2
	for i, v := range x {
		if k := from + i; k >= 0 && k < len(t.l) {
			t.l[k] += a * v
			t.r[k] += b * v
		}
	}
}

// between is a number by chance.
func (t *tape) between(a, b float64) float64 { return a + (b-a)*t.rnd.Float64() }

// room puts everything in a place: size from 0, a bathroom, to 1, a church.
func (t *tape) room(size, wet float64) {
	lens := []float64{0.0297, 0.0371, 0.0411, 0.0437, 0.0533, 0.0617, 0.0683, 0.0791}
	n := len(lens)
	lines, at, low := make([][]float64, n), make([]int, n), make([]float64, n)
	for i := range lines {
		lines[i] = make([]float64, int(lens[i]*(0.45+0.9*size)*synthRate))
	}
	keep := 0.72 + 0.2*size
	out := make([]float64, n)
	for i := range t.l {
		sum := 0.0
		for k := range lines {
			low[k] += 0.45 * (lines[k][at[k]] - low[k]) // the walls take the high notes first
			out[k] = low[k]
			sum += out[k]
		}
		l, r := 0.0, 0.0
		for k := range lines {
			in := t.l[i]
			if k%2 == 1 {
				in = t.r[i]
			}
			lines[k][at[k]] = 0.5*in + keep*(out[k]-sum*2/float64(n))
			at[k] = (at[k] + 1) % len(lines[k])
			if k%2 == 0 {
				l += out[k]
			} else {
				r += out[k]
			}
		}
		t.l[i] += wet * l
		t.r[i] += wet * r
	}
}

// fade takes the last seconds down to nothing, and the first instant up.
func (t *tape) fade(out float64) {
	n, k, up := len(t.l), int(out*synthRate), synthRate/2000
	for i := range min(up, n) {
		t.l[i] *= float64(i) / float64(up)
		t.r[i] *= float64(i) / float64(up)
	}
	for i := max(0, n-k); i < n; i++ {
		g := float64(n-i) / float64(k)
		t.l[i] *= g * g
		t.r[i] *= g * g
	}
}

// level makes the loudest moment as loud as that of all the others, and rounds off what would be too much.
func (t *tape) level(rms, peak float64) {
	const win = synthRate * 2 / 5
	top, s := 1e-9, 0.0
	for i := range t.l {
		s += t.l[i]*t.l[i] + t.r[i]*t.r[i]
		if i >= win {
			s -= t.l[i-win]*t.l[i-win] + t.r[i-win]*t.r[i-win]
		}
		top = max(top, s/(2*win))
	}
	most := 0.0
	for i := range t.l {
		most = max(most, math.Abs(t.l[i]), math.Abs(t.r[i]))
	}
	g := math.Pow(10, rms/20) / math.Sqrt(top)
	g = min(g, 2.2*peak/max(most, 1e-9)) // no more than this is rounded off
	soft := func(v float64) float64 {
		if a := math.Abs(v); a > 0.6*peak {
			return math.Copysign(0.6*peak+0.4*peak*math.Tanh((a-0.6*peak)/(0.4*peak)), v)
		}
		return v
	}
	for i := range t.l {
		t.l[i], t.r[i] = soft(g*t.l[i]), soft(g*t.r[i])
	}
}

// ---------------------------------------------------------------- where sounds come from

func count(long float64) int { return max(1, int(long*synthRate)) }

// noise is a hiss.
func (t *tape) noise(long float64) []float64 {
	x := make([]float64, count(long))
	for i := range x {
		x[i] = t.rnd.Float64()*2 - 1
	}
	return x
}

// tone draws a wave whose pitch may change. kind: sine, saw, square.
func tone(kind string, long float64, hz func(s float64) float64) []float64 {
	x := make([]float64, count(long))
	p := 0.0
	for i := range x {
		d := hz(float64(i)/synthRate) / synthRate
		switch kind {
		case "sine":
			x[i] = math.Sin(2 * math.Pi * p)
		case "saw":
			x[i] = 2*p - 1 - step(p, d)
		default:
			x[i] = math.Copysign(1, 0.5-p) + step(p, d) - step(math.Mod(p+0.5, 1), d)
		}
		p = math.Mod(p+d, 1)
	}
	return x
}

// step rounds the corner of a wave, which otherwise brings notes that are not there.
func step(p, d float64) float64 {
	switch {
	case p < d:
		p /= d
		return 2*p - p*p - 1
	case p > 1-d:
		p = (p - 1) / d
		return p*p + 2*p + 1
	}
	return 0
}

func always(v float64) func(float64) float64 { return func(float64) float64 { return v } }

// slide goes from one pitch to another.
func slide(a, b, long float64) func(float64) float64 {
	return func(s float64) float64 { return a * math.Pow(b/a, min(1, s/long)) }
}

// struck are the partials of something that is hit: how high, how strong, and how fast each one dies.
type partial struct{ ratio, amp, die float64 }

func struck(hz, long float64, l []partial) []float64 {
	x := make([]float64, count(long))
	for _, p := range l {
		w := 2 * math.Pi * hz * p.ratio / synthRate
		if w > math.Pi*0.9 {
			continue
		}
		for i := range x {
			s := float64(i) / synthRate
			x[i] += p.amp * math.Sin(w*float64(i)) * math.Exp(-s*p.die) * min(1, s/0.0015)
		}
	}
	return x
}

// ---------------------------------------------------------------- what is done to them

// shaped by a curve of the volume.
func curve(x []float64, f func(s float64) float64) []float64 {
	for i := range x {
		x[i] *= f(float64(i) / synthRate)
	}
	return x
}

// puff comes up and dies away.
func puff(up, die float64) func(float64) float64 {
	return func(s float64) float64 { return min(1, s/up) * math.Exp(-max(0, s-up)*die) }
}

// held stays for a while between two slopes.
func held(up, long, down float64) func(float64) float64 {
	return func(s float64) float64 { return max(0, min(1, s/up, (long-s)/down)) }
}

// through passes a sound through a filter that may move. kind: low, band, high. q is how narrow.
func through(x []float64, kind string, q float64, hz func(s float64) float64) []float64 {
	y := make([]float64, len(x))
	var a, b float64
	k := 1 / q
	g := 0.0
	for i, v := range x {
		if i%32 == 0 {
			g = math.Tan(math.Pi * min(hz(float64(i)/synthRate), 0.45*synthRate) / synthRate)
		}
		h := (v - (g+k)*a - b) / (1 + g*(g+k))
		m := g*h + a
		a = g*h + m
		l := g*m + b
		b = g*m + l
		switch kind {
		case "low":
			y[i] = l
		case "band":
			y[i] = k * m
		default:
			y[i] = h
		}
	}
	return y
}

func plus(l ...[]float64) []float64 {
	n := 0
	for _, x := range l {
		n = max(n, len(x))
	}
	y := make([]float64, n)
	for _, x := range l {
		for i, v := range x {
			y[i] += v
		}
	}
	return y
}

func times(g float64, x []float64) []float64 {
	for i := range x {
		x[i] *= g
	}
	return x
}

// ---------------------------------------------------------------- people

// vowels are the four resonances of a mouth, and how strong each one is.
var vowels = map[string][8]float64{
	"a": {760, 1220, 2650, 3700, 1, 0.55, 0.22, 0.12},
	"e": {480, 1850, 2550, 3600, 1, 0.4, 0.25, 0.1},
	"i": {330, 2150, 2950, 3700, 1, 0.3, 0.25, 0.12},
	"o": {470, 860, 2500, 3500, 1, 0.5, 0.1, 0.05},
	"u": {340, 720, 2350, 3400, 1, 0.35, 0.06, 0.03},
}

// person is somebody in the audience: everybody has a pitch and a head of their own.
type person struct{ pitch, head, pan, far float64 }

func (t *tape) people(n int) []person {
	l := make([]person, n)
	for i := range l {
		if l[i] = (person{t.between(105, 165), t.between(0.93, 1.03), t.rnd.Float64(), t.between(0.35, 1)}); i%2 == 1 {
			l[i].pitch, l[i].head = t.between(185, 290), t.between(1.1, 1.24)
		}
	}
	return l
}

// say is a mouth that goes from a vowel to another. breath, from 0 to 1, is how much air is heard in it.
func (t *tape) say(p person, from, to string, long, breath float64, hz, loud func(s float64) float64) []float64 {
	wave := tone("saw", long, func(s float64) float64 { return p.pitch * hz(s) })
	air := t.noise(long)
	shake := t.between(0, 6)
	for i := range wave {
		s := float64(i) / synthRate
		wave[i] = ((1-breath)*wave[i] + breath*1.4*air[i]) * loud(s) * (1 + 0.06*math.Sin(2*math.Pi*23*s+shake))
	}
	wave = through(wave, "low", 0.6, always(1900)) // a throat is softer than a saw
	a, b := vowels[from], vowels[to]
	out := make([]float64, len(wave))
	for k := range 4 {
		f := through(wave, "band", 6+2*float64(k), func(s float64) float64 { return p.head * (a[k] + (b[k]-a[k])*min(1, s/long)) })
		for i, v := range f {
			w := float64(i) / float64(len(f))
			out[i] += v * (a[4+k] + (b[4+k]-a[4+k])*w)
		}
	}
	return out
}

// laugh is one person who laughs: short breaths, a few each second, that get lower and tired.
func (t *tape) laugh(at float64, p person, breaths int) {
	every := t.between(0.17, 0.235)
	vowel := []string{"a", "a", "e", "o", "i"}[t.rnd.Intn(5)]
	top := t.between(1.15, 1.6)
	for i := range breaths {
		part := float64(i) / float64(breaths)
		high := (1 + (top-1)*math.Sin(math.Pi*min(1, 0.25+part))) * t.between(0.96, 1.05)
		long := every * t.between(0.55, 0.7)
		// the h, and then the voice
		t.add(at, p.pan, 0.35*p.far*(1-0.5*part), t.say(p, vowel, vowel, 0.05, 1, always(1), held(0.02, 0.05, 0.03)))
		t.add(at+0.035, p.pan, p.far*(1-0.6*part), t.say(p, vowel, vowel, long, 0.16, func(s float64) float64 { return high * (1.06 - 0.22*s/long) }, puff(0.014, 14)))
		at += every * (1 + 0.35*part) * t.between(0.93, 1.07)
	}
}

// clap is two hands. Each pair of them has its own sound.
func (t *tape) clap(hz, q float64) []float64 {
	x := curve(t.noise(0.045), func(s float64) float64 {
		return math.Exp(-s*230) + 0.35*math.Exp(-math.Abs(s-0.006)*420) + 0.05*math.Exp(-s*70)
	})
	return plus(through(x, "band", q, always(hz)), times(0.25, through(x, "high", 0.7, always(3800))))
}

// applause: so many people, each one with their hands and their pace. loud is how many of them clap at a moment, from 0 to 1.
func (t *tape) applause(people int, loud func(s float64) float64) {
	long := float64(len(t.l)) / synthRate
	for range people {
		hz, q, pan, far := t.between(750, 2300), t.between(0.9, 2.4), t.rnd.Float64(), math.Pow(t.between(0.3, 1), 1.6)
		every, will := t.between(0.19, 0.3), t.rnd.Float64()
		hands := [][]float64{t.clap(hz, q), t.clap(hz*1.07, q), t.clap(hz*0.95, q)}
		for at := t.between(0, 0.35); at < long; at += every * t.between(0.9, 1.1) {
			if loud(at) > will {
				t.add(at, pan, far*t.between(0.7, 1), hands[t.rnd.Intn(3)])
			}
		}
	}
}

// ---------------------------------------------------------------- instruments

func note(n float64) float64 { return 440 * math.Pow(2, (n-69)/12) }

func (t *tape) kick(at, g float64) {
	x := curve(tone("sine", 0.35, func(s float64) float64 { return 46 + 110*math.Exp(-s*38) }), puff(0.001, 11))
	t.add(at, 0.5, g, plus(x, times(0.2, curve(t.noise(0.006), puff(0.0005, 700)))))
}
func (t *tape) snare(at, g float64) {
	t.add(at, 0.5, g, plus(times(0.45, struck(185, 0.2, []partial{{1, 1, 22}, {1.78, 0.5, 30}})), times(0.7, through(curve(t.noise(0.22), puff(0.001, 19)), "high", 0.7, always(1400)))))
}
func (t *tape) hat(at, g, die float64) {
	t.add(at, 0.62, g, through(curve(t.noise(min(0.5, 5/die)), puff(0.0008, die)), "high", 0.8, always(7600)))
}
func (t *tape) tom(at, g, hz float64) {
	t.add(at, 0.35+hz/600, g, curve(tone("sine", 0.5, func(s float64) float64 { return hz * (1 + 0.5*math.Exp(-s*26)) }), puff(0.001, 8)))
}
func (t *tape) cymbal(at, g, die float64) {
	long := min(4, 6/die)
	metal := make([]float64, count(long))
	for _, hz := range []float64{3170, 4130, 4890, 5630, 6710, 7930, 9110} {
		metal = plus(metal, times(0.06, tone("square", long, always(hz*t.between(0.99, 1.01)))))
	}
	x := plus(metal, times(0.5, t.noise(long)))
	t.add(at, 0.4, g, through(curve(x, func(s float64) float64 { return min(1, s/0.001) * (0.6*math.Exp(-s*die) + 0.4*math.Exp(-s*die*5)) }), "high", 0.7, always(3600)))
}

// brass is a section of horns on one note.
func (t *tape) brass(at, n, long, g float64) {
	x := make([]float64, count(long))
	for k := range 3 {
		off := 1 + 0.004*float64(k-1)
		x = plus(x, tone("saw", long, func(s float64) float64 {
			return note(n) * off * (1 + 0.006*math.Sin(2*math.Pi*5.2*s)*min(1, s*2)) * (1 - 0.03*math.Exp(-s*40))
		}))
	}
	x = through(x, "low", 0.9, func(s float64) float64 { return 500 + 3600*min(1, s/0.045)*math.Exp(-s*0.9) })
	t.add(at, 0.3+math.Mod(n, 5)/12, g/3, curve(x, held(0.018, long, min(0.25, long/2))))
}

// strings is a soft section that holds a note.
func (t *tape) strings(at, n, long, g, bright float64) {
	for k := range 4 {
		off := 1 + 0.0035*(float64(k)-1.5)
		turn := t.between(0, 6)
		x := tone("saw", long, func(s float64) float64 { return note(n) * off * (1 + 0.003*math.Sin(2*math.Pi*4.7*s+turn)) })
		t.add(at, 0.15+0.23*float64(k), g/4, curve(through(x, "low", 0.7, always(bright)), held(min(0.35, long/3), long, min(0.4, long/3))))
	}
}

// keys is an electric piano.
func (t *tape) keys(at, n, g float64) {
	hz := note(n)
	x := make([]float64, count(1.9))
	for i := range x {
		s := float64(i) / synthRate
		x[i] = math.Sin(2*math.Pi*hz*s+1.3*math.Exp(-s*5)*math.Sin(2*math.Pi*hz*s)+0.35*math.Exp(-s*18)*math.Sin(2*math.Pi*hz*7*s)) * min(1, s/0.002) * math.Exp(-s*2.3) * min(1, (1.9-s)/0.1)
	}
	t.add(at, 0.35+math.Mod(n, 7)/20, g, x)
}

func (t *tape) bass(at, n, long, g float64) {
	x := plus(tone("saw", long, always(note(n))), times(0.8, tone("sine", long, always(note(n)))))
	t.add(at, 0.5, g/2, curve(through(x, "low", 1.1, func(s float64) float64 { return 260 + 900*math.Exp(-s*14) }), held(0.004, long, min(0.05, long/2))))
}

// pluck is a short bright string.
func (t *tape) pluck(at, n, g float64) {
	x := tone("saw", 0.6, always(note(n)))
	t.add(at, 0.65-math.Mod(n, 5)/15, g, curve(through(x, "low", 1.6, func(s float64) float64 { return 350 + 4200*math.Exp(-s*11) }), func(s float64) float64 { return min(1, s/0.002) * math.Exp(-s*6.5) * min(1, (0.6-s)/0.05) }))
}

var bell = []partial{{1, 1, 3}, {2.76, 0.45, 6}, {5.4, 0.2, 11}, {8.93, 0.08, 20}}
