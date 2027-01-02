package audio

import (
	"fmt"
	"math"
	"slices"
)

// The box of effects: sounds that every radio wants at hand, made here by synthesis. They belong to nobody, and nobody has to be paid
// or named for them. A station gets only those it chooses: see core/box.go.

// Boxed is one of them.
type Boxed struct {
	ID    string    `json:"id"`
	Group string    `json:"group"` // audience, bells, stings, noises, beds
	Long  float64   `json:"long"`
	Bed   *BedMarks `json:"bed,omitempty"` // music that can last as long as a voice

	make func(t *tape)
	tail float64 // how it ends
	loud float64 // dB, more or less than the others
}

// Box lists them all, in the order in which they are shown.
var Box = []Boxed{
	// ---- people
	{ID: "applause", Group: "audience", Long: 6, tail: 1.5, make: func(t *tape) {
		t.applause(110, func(s float64) float64 { return min(1, 0.25+s*1.6) * min(1, (6.2-s)/3) })
		t.room(0.55, 0.28)
	}},
	{ID: "applause_short", Group: "audience", Long: 3, tail: 1, make: func(t *tape) {
		t.applause(60, func(s float64) float64 { return min(1, 0.3+s*2.2) * min(1, (3-s)/1.6) })
		t.room(0.35, 0.22)
	}},
	{ID: "ovation", Group: "audience", Long: 8, tail: 2, make: func(t *tape) {
		t.applause(190, func(s float64) float64 { return min(1, 0.4+s*1.5) * min(1, (8.3-s)/3) })
		t.cheers(26, 5.5, 0.5)
		for _, at := range []float64{0.9, 2.3, 3.1, 4.4} {
			t.whistle(at, t.between(0.35, 0.6), 0.16)
		}
		t.room(0.7, 0.32)
	}},
	{ID: "laughs", Group: "audience", Long: 4.5, tail: 1.2, make: func(t *tape) {
		for i, p := range t.people(34) {
			t.laugh(0.05+math.Pow(t.rnd.Float64(), 1.5)*1.1, p, 5+i%6)
		}
		t.room(0.45, 0.3)
	}},
	{ID: "chuckles", Group: "audience", Long: 2.4, tail: 0.7, make: func(t *tape) {
		for i, p := range t.people(9) {
			t.laugh(0.04+t.between(0, 0.45), p, 3+i%4)
		}
		t.room(0.35, 0.25)
	}},
	{ID: "cheer", Group: "audience", Long: 4, tail: 1.5, make: func(t *tape) {
		t.cheers(44, 2.6, 1)
		t.whistle(0.7, 0.5, 0.13)
		t.whistle(1.6, 0.4, 0.1)
		t.room(0.65, 0.35)
	}},
	{ID: "aww", Group: "audience", Long: 2.8, tail: 0.8, make: func(t *tape) {
		for _, p := range t.people(30) {
			long := t.between(1.4, 1.9)
			t.add(t.between(0, 0.18), p.pan, p.far, t.say(p, "a", "o", long, 0.1, func(s float64) float64 { return 1.25 - 0.1*math.Cos(math.Pi*min(1, s/0.5)) - 0.42*max(0, s/long-0.15) }, held(0.16, long, 0.7)))
		}
		t.room(0.5, 0.3)
	}},
	{ID: "ooh", Group: "audience", Long: 2.6, tail: 0.8, make: func(t *tape) {
		for _, p := range t.people(30) {
			long := t.between(1.2, 1.7)
			t.add(t.between(0, 0.2), p.pan, p.far, t.say(p, "u", "u", long, 0.14, func(s float64) float64 { return 0.95 + 0.5*math.Sin(math.Pi*min(1, s/long)) }, held(0.14, long, 0.6)))
		}
		t.room(0.5, 0.3)
	}},
	{ID: "boo", Group: "audience", Long: 3.4, tail: 0.8, make: func(t *tape) {
		for _, p := range t.people(32) {
			long := t.between(1.6, 2.4)
			t.add(t.between(0, 0.5), p.pan, p.far, t.say(p, "u", "u", long, 0.08, func(s float64) float64 { return 0.92 - 0.16*s/long }, held(0.06, long, 0.5)))
		}
		t.room(0.5, 0.28)
	}},
	{ID: "crickets", Group: "audience", Long: 5, tail: 0.8, loud: -8, make: func(t *tape) {
		for k, c := range []struct{ hz, every, pan, far float64 }{{4350, 0.62, 0.3, 1}, {4720, 0.81, 0.75, 0.6}, {3980, 1.07, 0.5, 0.35}} {
			for at := 0.15 * float64(k); at < 4.7; at += c.every * t.between(0.97, 1.03) {
				for i := range 3 { // a wing goes over the other three times
					t.add(at+0.045*float64(i), c.pan, c.far, curve(tone("sine", 0.03, always(c.hz*(1+0.01*float64(i)))), func(s float64) float64 { return math.Sin(math.Pi * s / 0.03) }))
				}
			}
		}
		t.room(0.2, 0.1)
	}},

	// ---- bells
	{ID: "ding", Group: "bells", Long: 1.8, tail: 0.5, make: func(t *tape) { t.add(0, 0.5, 1, struck(1760, 1.8, bell)) }},
	{ID: "ding_dong", Group: "bells", Long: 2.8, tail: 0.5, make: func(t *tape) {
		soft := []partial{{1, 1, 2}, {2, 0.25, 4}, {3.01, 0.12, 7}}
		t.add(0, 0.5, 1, struck(659.26, 2, soft))
		t.add(0.62, 0.5, 1, struck(523.25, 2.1, soft))
		t.room(0.3, 0.12)
	}},
	{ID: "chimes", Group: "bells", Long: 3, tail: 0.6, make: func(t *tape) {
		for i, n := range []float64{72, 76, 79, 84} {
			t.add(0.24*float64(i), 0.3+0.13*float64(i), 1, struck(note(n), 2.2, bell))
		}
		t.room(0.4, 0.15)
	}},
	{ID: "church_bell", Group: "bells", Long: 6, tail: 1.5, make: func(t *tape) {
		for i := range 2 {
			t.add(2.1*float64(i), 0.5, 1, struck(392, 4, []partial{{0.5, 0.7, 0.55}, {1, 0.8, 0.9}, {1.19, 0.7, 1.1}, {1.5, 0.35, 1.6}, {2, 0.9, 1.3}, {2.51, 0.3, 2.6}, {2.67, 0.25, 2.8}, {3.01, 0.3, 3.2}, {4.1, 0.2, 5}, {5.4, 0.12, 7}, {6.8, 0.08, 9}}))
		}
		t.room(0.9, 0.2)
	}},
	{ID: "school_bell", Group: "bells", Long: 2.6, tail: 0.6, make: func(t *tape) {
		for at := 0.0; at < 1.9; at += 0.047 * t.between(0.96, 1.04) {
			t.add(at, 0.5, t.between(0.7, 1), struck(2150, 0.5, []partial{{1, 1, 7}, {1.34, 0.6, 9}, {1.93, 0.5, 11}, {2.72, 0.3, 15}}))
		}
		t.room(0.5, 0.18)
	}},
	{ID: "sleigh_bells", Group: "bells", Long: 3.2, tail: 0.6, make: func(t *tape) {
		for i := range 10 {
			at := 0.27 * float64(i)
			for range 9 {
				t.add(at+t.between(0, 0.045), t.rnd.Float64(), t.between(0.3, 1)*(0.7+0.3*float64((i+1)%2)), struck(t.between(3600, 6900), 0.25, []partial{{1, 1, 22}, {1.51, 0.5, 30}, {2.2, 0.3, 40}}))
			}
		}
	}},
	{ID: "gong", Group: "bells", Long: 6, tail: 2, make: func(t *tape) {
		for range 26 {
			r := t.between(1, 9)
			t.add(0, t.between(0.3, 0.7), 1/(1+0.4*r), curve(struck(92*r, 6, []partial{{1, 1, 0.5 + 0.12*r}}), func(s float64) float64 { return min(1, s/(0.004+0.05*r)) }))
		}
		t.add(0, 0.5, 1.4, struck(92, 6, []partial{{1, 1, 0.7}, {1.52, 0.6, 0.9}}))
		t.room(0.8, 0.2)
	}},

	// ---- short pieces of music
	{ID: "ta_da", Group: "stings", Long: 2.4, tail: 0.5, make: func(t *tape) {
		for _, n := range []float64{55, 62, 67, 71, 74} {
			t.brass(0, n, 0.13, 0.9)
		}
		for _, n := range []float64{48, 60, 64, 67, 72, 76} {
			t.brass(0.2, n, 1.35, 1)
		}
		t.cymbal(0.2, 0.55, 2.2)
		t.kick(0.2, 0.8)
		t.room(0.5, 0.2)
	}},
	{ID: "rimshot", Group: "stings", Long: 2, tail: 0.6, make: func(t *tape) {
		t.tom(0, 0.9, 150)
		t.snare(0.16, 0.8)
		t.kick(0.5, 1)
		t.snare(0.5, 0.9)
		t.cymbal(0.5, 0.8, 3)
		t.room(0.3, 0.15)
	}},
	{ID: "drum_roll", Group: "stings", Long: 4.6, tail: 1, make: func(t *tape) {
		for at := 0.0; at < 3; at += 0.031 * t.between(0.9, 1.1) {
			t.snare(at, (0.16+0.5*math.Pow(at/3, 1.7))*t.between(0.8, 1))
		}
		t.kick(3.05, 1.2)
		t.snare(3.05, 1)
		t.cymbal(3.05, 1, 2)
		t.room(0.4, 0.18)
	}},
	{ID: "sad_trombone", Group: "stings", Long: 3.6, tail: 0.5, make: func(t *tape) {
		for i, n := range []float64{58, 57, 56, 55} {
			long := 0.42
			if i == 3 {
				long = 1.6
			}
			f := func(s float64) float64 {
				bend := 0.0
				if i == 3 {
					bend = 0.35*math.Sin(2*math.Pi*5.5*s)*min(1, s*2) - 0.9*max(0, s-0.5)
				}
				return note(n - 12 + bend - 0.7*math.Exp(-s*18))
			}
			x := plus(tone("saw", long, f), tone("saw", long, func(s float64) float64 { return 1.003 * f(s) }))
			wah := func(s float64) float64 {
				return 480 + 900*math.Abs(math.Sin(math.Pi*min(1, s/0.4)))*map[bool]float64{true: 0.6 + 0.4*math.Cos(2*math.Pi*5.5*s), false: 1}[i == 3]
			}
			x = plus(times(0.55, through(x, "low", 0.8, always(900))), times(1.2, through(x, "band", 2.2, wah)))
			t.add(0.5*float64(i), 0.5, 0.6, curve(x, held(0.03, long, 0.1)))
		}
		t.room(0.35, 0.18)
	}},
	{ID: "right", Group: "stings", Long: 1.2, tail: 0.3, make: func(t *tape) {
		t.add(0, 0.5, 0.9, struck(note(79), 0.5, bell))
		t.add(0.13, 0.5, 1, struck(note(84), 1, bell))
	}},
	{ID: "wrong", Group: "stings", Long: 1, tail: 0.1, make: func(t *tape) {
		x := plus(tone("square", 0.8, always(147)), tone("saw", 0.8, always(155.6)))
		t.add(0, 0.5, 0.5, curve(through(x, "low", 0.8, always(2300)), held(0.006, 0.8, 0.05)))
	}},
	{ID: "winner", Group: "stings", Long: 2.2, tail: 0.5, make: func(t *tape) {
		for i, n := range []float64{67, 72, 76, 79} {
			t.pluck(0.11*float64(i), n, 0.9)
			t.add(0.11*float64(i), 0.5, 0.4, struck(note(n+12), 0.6, bell))
		}
		for _, n := range []float64{60, 72, 76, 79, 84} {
			t.brass(0.5, n, 0.9, 0.8)
			t.add(0.5, 0.5, 0.25, struck(note(n+12), 1.5, bell))
		}
		t.room(0.4, 0.2)
	}},
	{ID: "suspense", Group: "stings", Long: 5, tail: 0.6, make: func(t *tape) {
		shake := func(s float64) float64 { return 0.65 + 0.35*math.Sin(2*math.Pi*11*s) }
		for _, n := range []float64{38, 50, 51, 57, 62, 63} {
			x := plus(tone("saw", 4.4, always(note(n))), tone("saw", 4.4, always(note(n)*1.006)))
			t.add(0, 0.3+math.Mod(n, 5)/10, 0.3, curve(curve(through(x, "low", 0.9, func(s float64) float64 { return 300 + 420*s }), shake), func(s float64) float64 { return min(1, 0.15+s/3.6) * min(1, (4.4-s)/0.12) }))
		}
		t.kick(4.4, 1.1)
		t.tom(4.4, 1, 70)
		t.room(0.7, 0.25)
	}},
	{ID: "news_flash", Group: "stings", Long: 3.2, tail: 0.6, make: func(t *tape) {
		for i := range 8 { // in code, as a telegraph
			t.add(0.11*float64(i), 0.5, 0.35, curve(tone("sine", 0.06, always(note(88))), held(0.003, 0.06, 0.01)))
		}
		for i, n := range []float64{57, 57, 64} {
			at := []float64{0.9, 1.12, 1.34}[i]
			for _, k := range []float64{0, 7, 12} {
				t.brass(at, n-12+k, []float64{0.15, 0.15, 1.1}[i], 0.9)
			}
			t.tom(at, 0.9, 82)
		}
		t.cymbal(1.34, 0.4, 2.4)
		t.room(0.5, 0.22)
	}},
	{ID: "sparkle", Group: "stings", Long: 2.4, tail: 0.5, make: func(t *tape) {
		for i := range 26 {
			n := 84 + []float64{0, 2, 4, 7, 9}[i%5] + 12*float64(i/10)
			t.add(0.048*float64(i), 0.15+0.027*float64(i), 0.5+0.015*float64(i), struck(note(n), 0.9, []partial{{1, 1, 6}, {2.7, 0.3, 12}}))
		}
		t.room(0.6, 0.3)
	}},
	{ID: "countdown", Group: "stings", Long: 4, tail: 0.1, make: func(t *tape) {
		for i := range 4 {
			long, hz := 0.12, 880.0
			if i == 3 {
				long, hz = 0.8, 1760
			}
			t.add(float64(i), 0.5, 0.8, curve(plus(tone("sine", long, always(hz)), times(0.15, tone("sine", long, always(2*hz)))), held(0.004, long, 0.02)))
		}
	}},

	// ---- noises
	{ID: "whoosh", Group: "noises", Long: 1.1, tail: 0.2, make: func(t *tape) {
		near := func(s float64) float64 { return math.Exp(-math.Pow((s-0.5)/0.17, 2)) }
		x := curve(through(t.noise(1.1), "band", 1.3, func(s float64) float64 { return 350 + 4800*near(s) }), near)
		t.add(0, 0.2, 0.8, curve(slices.Clone(x), func(s float64) float64 { return 1 - s/1.1 }))
		t.add(0, 0.8, 0.8, curve(x, func(s float64) float64 { return s / 1.1 }))
	}},
	{ID: "riser", Group: "noises", Long: 3, tail: 0.05, make: func(t *tape) {
		up := func(s float64) float64 { return math.Pow(min(1, s/2.9), 2) }
		t.add(0, 0.5, 0.7, curve(through(t.noise(3), "band", 1.5, slide(300, 7000, 2.9)), up))
		for _, k := range []float64{1, 1.5, 2.005} {
			t.add(0, 0.25*k, 0.14, curve(tone("saw", 3, slide(110*k, 880*k, 2.9)), up))
		}
	}},
	{ID: "boom", Group: "noises", Long: 3, tail: 1, make: func(t *tape) {
		t.add(0, 0.5, 1.2, curve(tone("sine", 2.6, func(s float64) float64 { return 34 + 75*math.Exp(-s*9) }), puff(0.002, 2)))
		t.add(0, 0.5, 0.9, curve(through(t.noise(1.8), "low", 0.7, func(s float64) float64 { return 180 + 5200*math.Exp(-s*8) }), puff(0.001, 3.6)))
		t.room(0.85, 0.3)
	}},
	{ID: "thunder", Group: "noises", Long: 6, tail: 2, make: func(t *tape) {
		x := t.noise(6)
		rolls := make([][2]float64, 11)
		for i := range rolls {
			rolls[i] = [2]float64{math.Pow(t.rnd.Float64(), 1.6) * 3.6, t.between(0.3, 1)}
		}
		t.add(0, 0.5, 1.6, curve(through(slices.Clone(x), "low", 0.7, func(s float64) float64 { return 90 + 500*math.Exp(-s*1.3) }), func(s float64) float64 {
			v := 0.0
			for _, r := range rolls {
				if d := s - r[0]; d > 0 {
					v += r[1] * min(1, d/0.03) * math.Exp(-d*2.4)
				}
			}
			return v
		}))
		t.add(0, 0.55, 0.6, curve(through(x, "high", 0.7, always(900)), func(s float64) float64 { return (0.4 + 0.6*math.Abs(math.Sin(s*71))) * math.Exp(-s*9) }))
		t.room(0.95, 0.35)
	}},
	{ID: "boing", Group: "noises", Long: 1.1, tail: 0.2, make: func(t *tape) {
		f := func(s float64) float64 {
			return 190 * (1 + 0.45*math.Exp(-s*3)*math.Sin(2*math.Pi*(8+5*s)*s)) * (1 + 0.4*s)
		}
		t.add(0, 0.5, 0.8, curve(plus(tone("sine", 1, f), times(0.3, tone("square", 1, func(s float64) float64 { return 2 * f(s) }))), puff(0.004, 4)))
	}},
	{ID: "pop", Group: "noises", Long: 0.3, tail: 0.05, make: func(t *tape) {
		t.add(0.01, 0.5, 1, curve(tone("sine", 0.09, slide(320, 1150, 0.06)), held(0.002, 0.09, 0.05)))
		t.add(0.01, 0.5, 0.4, curve(t.noise(0.01), puff(0.0005, 500)))
	}},
	{ID: "slide_up", Group: "noises", Long: 1.2, tail: 0.1, make: func(t *tape) { t.pipe(1.1, 520, 2100) }},
	{ID: "slide_down", Group: "noises", Long: 1.3, tail: 0.1, make: func(t *tape) { t.pipe(1.2, 2100, 420) }},
	{ID: "referee", Group: "noises", Long: 1.2, tail: 0.15, make: func(t *tape) {
		pea := func(s float64) float64 { return 2780 + 130*math.Sin(2*math.Pi*38*s) }
		x := plus(tone("sine", 1, pea), times(0.6, tone("sine", 1, func(s float64) float64 { return 1.09 * pea(s) })), times(0.3, through(t.noise(1), "band", 5, always(2900))))
		t.add(0, 0.5, 0.7, curve(x, func(s float64) float64 { return held(0.012, 1, 0.05)(s) * (0.7 + 0.3*math.Sin(2*math.Pi*38*s+1)) }))
		t.room(0.5, 0.15)
	}},
	{ID: "air_horn", Group: "noises", Long: 2, tail: 0.25, make: func(t *tape) {
		for _, b := range [][2]float64{{0, 0.16}, {0.22, 0.16}, {0.44, 1.2}} {
			for _, hz := range []float64{466, 554, 699} {
				x := tone("saw", b[1], func(s float64) float64 { return hz * (1 - 0.05*math.Exp(-s*30)) * (1 - 0.06*max(0, s-b[1]+0.12)) })
				x = plus(times(0.5, through(x, "low", 0.8, always(3600))), through(x, "band", 1.8, always(1500)))
				t.add(b[0], 0.5, 0.4, curve(x, held(0.008, b[1], 0.04)))
			}
		}
		t.room(0.6, 0.18)
	}},
	{ID: "cash", Group: "noises", Long: 1.8, tail: 0.5, make: func(t *tape) {
		for i, at := range []float64{0, 0.07} { // the drawer
			t.add(at, 0.45, 0.5+0.3*float64(i), through(curve(t.noise(0.05), puff(0.001, 90)), "band", 1.4, always(1500+900*float64(i))))
		}
		t.add(0.14, 0.5, 1, struck(2637, 1.5, bell))
		t.add(0.165, 0.5, 0.6, struck(3136, 1.4, bell))
		for range 14 { // the coins
			t.add(t.between(0.12, 0.6), t.between(0.2, 0.8), t.between(0.1, 0.25), struck(t.between(4200, 8200), 0.12, []partial{{1, 1, 45}, {1.6, 0.5, 60}}))
		}
	}},
	{ID: "clock", Group: "noises", Long: 4, tail: 0.2, loud: -4, make: func(t *tape) {
		for i := range 8 {
			hz := []float64{2100, 1560}[i%2]
			t.add(0.5*float64(i), 0.5, 1, plus(struck(hz, 0.08, []partial{{1, 1, 90}, {2.3, 0.6, 120}, {4.1, 0.3, 160}}), times(0.5, through(curve(t.noise(0.012), puff(0.0004, 420)), "high", 0.7, always(2500)))))
		}
		t.room(0.1, 0.12)
	}},
	{ID: "heartbeat", Group: "noises", Long: 4, tail: 0.3, make: func(t *tape) {
		for i := range 4 {
			for k, g := range []float64{1, 0.75} {
				t.add(0.95*float64(i)+0.27*float64(k), 0.5, g, curve(tone("sine", 0.25, func(s float64) float64 { return 48 + 40*math.Exp(-s*30) }), puff(0.008, 17)))
			}
		}
	}},
	{ID: "phone", Group: "noises", Long: 3.4, tail: 0.4, make: func(t *tape) {
		for _, from := range []float64{0, 1.5} {
			for at := 0.0; at < 1; at += 0.05 {
				k := int(at/0.05) % 2
				t.add(from+at, 0.5, 0.7, struck([]float64{1318, 1568}[k], 0.35, []partial{{1, 1, 10}, {2.76, 0.5, 16}, {5.1, 0.2, 24}}))
			}
		}
		t.room(0.25, 0.12)
	}},
	{ID: "scratch", Group: "noises", Long: 0.9, tail: 0.1, make: func(t *tape) {
		at := 0.02
		for _, x := range [][3]float64{{0.13, 500, 2600}, {0.11, 2600, 600}, {0.1, 700, 3000}, {0.3, 2800, 180}} {
			long := x[0]
			t.add(at, 0.5, 1, curve(plus(through(t.noise(long), "band", 2.4, slide(x[1], x[2], long)), times(0.25, through(tone("saw", long, slide(x[1]/4, x[2]/4, long)), "band", 1.2, slide(x[1], x[2], long)))), held(0.008, long, 0.02)))
			at += long + 0.015
		}
	}},
	{ID: "typewriter", Group: "noises", Long: 3, tail: 0.4, make: func(t *tape) {
		for at := 0.0; at < 1.9; at += t.between(0.075, 0.17) {
			t.add(at, t.between(0.35, 0.65), t.between(0.6, 1), plus(through(curve(t.noise(0.04), puff(0.0005, 130)), "band", 1, always(t.between(1700, 2600))), times(0.5, struck(t.between(280, 360), 0.05, []partial{{1, 1, 70}}))))
		}
		t.add(2.05, 0.6, 0.9, struck(2489, 0.9, bell))
		t.room(0.15, 0.12)
	}},

	// ---- music for under the voice. What goes round is the same bar by bar, so that the points are exact.
	music("bed_news", 118, 4, 3, func(t *tape, at, beat float64, bar int) {
		n := []float64{45, 45, 41, 43}[bar%4]
		for i := range 8 {
			t.bass(at+beat*float64(i)/2, n-12+12*float64(i%2), beat*0.42, 0.55)
			t.hat(at+beat*float64(i)/2, 0.16+0.1*float64((i+1)%2), 45)
		}
		for i := range 2 {
			t.kick(at+2*beat*float64(i), 0.7)
			t.snare(at+beat*(1+2*float64(i)), 0.28)
		}
		for _, k := range []float64{12, 19, 24, 27 + []float64{0, 0, 1, 1}[bar%4]} {
			t.strings(at, n+k, 4*beat+0.25, 0.32, 1500)
		}
		for i := range 4 {
			t.pluck(at+beat*(float64(i)+0.5), n+24+[]float64{0, 7, 12, 7}[i], 0.16)
		}
	}, func(t *tape, at, beat float64) {
		for _, n := range []float64{33, 45, 52, 57, 60, 64} {
			t.brass(at, n, 0.5, 0.5)
			t.strings(at, n+12, 1.4, 0.3, 1800)
		}
		t.kick(at, 1.1)
		t.tom(at, 0.9, 78)
		t.cymbal(at, 0.45, 2)
	}),
	music("bed_calm", 84, 4, 2.5, func(t *tape, at, beat float64, bar int) {
		chord := [][]float64{{48, 64, 67, 71}, {45, 60, 64, 67}, {41, 57, 60, 64}, {43, 59, 62, 65}}[bar%4]
		for i, n := range chord {
			t.keys(at+0.012*float64(i), n, 0.34)
			t.keys(at+2.5*beat+0.012*float64(i), n, 0.2)
			t.strings(at, n, 4*beat+0.3, 0.22, 1100)
		}
		for i := range 4 {
			t.keys(at+beat*(float64(i)+0.5), chord[1+i%3]+12, 0.13)
			t.hat(at+beat*float64(i), 0.07, 60)
		}
		t.bass(at, chord[0]-12, 1.6*beat, 0.4)
		t.bass(at+2.5*beat, chord[0]-12, 1.2*beat, 0.32)
	}, func(t *tape, at, beat float64) {
		for i, n := range []float64{36, 48, 55, 64, 67, 72} {
			t.keys(at+0.03*float64(i), n, 0.36)
			t.strings(at, n+12, 1.8, 0.14, 1200)
		}
		t.add(at+0.1, 0.6, 0.12, struck(note(91), 1.8, bell))
	}),
	music("bed_bright", 112, 4, 2.5, func(t *tape, at, beat float64, bar int) {
		root := []float64{48, 55, 57, 53}[bar%4]
		third := []float64{4, 4, 3, 4}[bar%4]
		for i := range 4 {
			t.kick(at+beat*float64(i), 0.75)
			if i%2 == 1 {
				t.snare(at+beat*float64(i), 0.45)
			}
			t.hat(at+beat*(float64(i)+0.5), 0.28, 26)
			t.hat(at+beat*float64(i), 0.12, 60)
		}
		for _, x := range [][2]float64{{0, 0}, {0.75, 0}, {1.5, 12}, {2, 0}, {2.75, 7}, {3.5, 12}} {
			t.bass(at+beat*x[0], root-12+x[1], beat*0.4, 0.6)
		}
		for i := range 8 {
			t.pluck(at+beat*float64(i)/2, root+12+[]float64{0, 7, third + 12, 7, 12, 7, third + 12, 12}[i], 0.3)
		}
		for _, k := range []float64{0, third, 7} {
			t.keys(at+beat*0.5, root+12+k, 0.14)
			t.keys(at+beat*2.5, root+12+k, 0.14)
		}
	}, func(t *tape, at, beat float64) {
		for _, n := range []float64{36, 48, 60, 64, 67, 72} {
			t.pluck(at, n+12, 0.5)
			t.keys(at, n, 0.35)
			t.brass(at, n, 0.22, 0.4)
		}
		t.kick(at, 1)
		t.snare(at, 0.7)
		t.cymbal(at, 0.5, 2.4)
	}),
}

// music is a bed: two bars that come in, twice what goes round, and the last hit.
func music(id string, bpm float64, bars int, ring float64, bar func(t *tape, at, beat float64, n int), last func(t *tape, at, beat float64)) Boxed {
	beat := math.Round(60/bpm*1000) / 1000
	long := 4 * beat
	round := 2 * bars // what goes round
	m := BedMarks{LoopFrom: round3(2 * long), LoopTo: round3(float64(2+round) * long), Hit: round3(float64(2+2*round) * long), Bar: round3(long)}
	return Boxed{ID: id, Group: "beds", Long: m.Hit + ring, Bed: &m, tail: 1, loud: -2, make: func(t *tape) {
		for i := range 2 + 2*round {
			bar(t, float64(i)*long, beat, i+2*bars-2) // the first two are the end of the turn before
		}
		last(t, m.Hit, beat)
	}}
}

// cheers are people who shout for joy, each one with their own.
func (t *tape) cheers(n int, until, g float64) {
	for i, p := range t.people(n) {
		for at := t.between(0, 0.5); at < until; {
			long := t.between(0.6, 1.5)
			from, to := "a", "a"
			if i%3 == 0 {
				from, to = "e", "a"
			} else if i%3 == 1 {
				from, to = "u", "u"
			}
			top := t.between(1.5, 2.3)
			t.add(at, p.pan, g*p.far*(1-0.5*at/until), t.say(p, from, to, long, 0.2, func(s float64) float64 { return top * (0.85 + 0.25*math.Sin(math.Pi*min(1, 0.15+s/long))) }, held(0.07, long, 0.3)))
			at += long * t.between(1, 1.9)
		}
	}
}

// whistle is made with two fingers.
func (t *tape) whistle(at, long, g float64) {
	x := tone("sine", long, func(s float64) float64 { return 1900 + 1300*math.Sin(math.Pi*min(1, s/(long*0.75))) })
	t.add(at, t.rnd.Float64(), g, curve(plus(x, times(0.2, through(t.noise(long), "band", 4, always(2600)))), held(0.03, long, 0.06)))
}

// pipe is the whistle with a stick that goes in and out.
func (t *tape) pipe(long, a, b float64) {
	hz := slide(a, b, long)
	x := plus(tone("sine", long, func(s float64) float64 { return hz(s) * (1 + 0.012*math.Sin(2*math.Pi*6.5*s)) }), times(0.12, tone("sine", long, func(s float64) float64 { return 3 * hz(s) })), times(0.12, through(t.noise(long), "band", 3, hz)))
	t.add(0, 0.5, 0.8, curve(x, held(0.02, long, 0.06)))
	t.room(0.3, 0.12)
}

// RenderBox writes one of them: a 48 kHz WAV.
func RenderBox(id, dst string) error {
	i := slices.IndexFunc(Box, func(b Boxed) bool { return b.ID == id })
	if i < 0 {
		return fmt.Errorf("there is no sound %q", id)
	}
	t := Box[i].play()
	return writePlain(dst, t.l, t.r, synthRate)
}

func (b *Boxed) play() *tape {
	seed := int64(7)
	for _, c := range b.ID {
		seed = seed*31 + int64(c)
	}
	t := newTape(b.Long, seed)
	b.make(t)
	t.level(-15+b.loud, 0.84)
	t.fade(b.tail)
	return t
}
