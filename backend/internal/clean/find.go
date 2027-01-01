package clean

import (
	"context"
	"math"
	"slices"

	"openregia/internal/fourier"
)

// voice is what one person said, on their own microphone, from before they went on air until after.
type voice struct {
	file string
	lag  []int  // for each frame of the recording, how many samples later than here it is heard there
	on   []bool // it is in the recording
	gain float64

	total []float64   // how loud each frame is
	noise [][]float64 // what never stops, band by band, a second at a time
	open  []float64   // what the plan gives to each frame, from 0 to 1
	level []float64   // and how much louder it is made, in dB
}

// find looks for each voice in the recording: when it is on air, and how much later it is heard. What somebody says with the
// microphone closed, or while they wait to be put through, is on their tape and not in the recording: it must never come out.
func find(ctx context.Context, j Job, frames int, said func(float64)) (vs []*voice, err error) {
	mix, err := shrink(ctx, j.Mix, j.Dir)
	if err != nil {
		return nil, err
	}
	defer mix.close()
	for i, file := range j.Voices {
		s, err := shrink(ctx, file, j.Dir)
		if err != nil {
			return nil, err
		}
		v := &voice{file: file}
		ok := v.place(ctx, mix, s, frames, func(p float64) { said((float64(i) + p) / float64(len(j.Voices))) })
		s.close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if ok {
			vs = append(vs, v)
		}
	}
	return vs, nil
}

const (
	heard = 1 << 14 // a second and a half of a voice
	early = smallRate
	sharp = 9.0 // how much the right place stands out: by chance nothing goes beyond six

	piece = 4096 // a third of a second: is it there, and how strong
	step  = 1024
	loose = 60 // samples the delay may move by
)

// seek slides a second and a half of a voice over n samples of the recording, which begin before it. Only when things happen
// counts, not how loud they are: the music does not hide it. It gives the best delay between two, and how much it stands out.
func seek(mix, s *small, at, before, n, from, to int) (lag int, clear float64) {
	x, y, a, b := make([]float64, heard), make([]float64, n), make([]complex128, n), make([]complex128, n)
	s.read(at, x)
	mix.read(at-before, y)
	for i := range a {
		b[i] = complex(y[i], 0)
		if i < heard {
			a[i] = complex(x[i], 0)
		}
	}
	fourier.Transform(a)
	fourier.Transform(b)
	for i := range a {
		c := a[i] * complex(real(b[i]), -imag(b[i])) // upside down, so that the same transform brings it back
		if m, f := math.Hypot(real(c), imag(c)), min(i, n-i)*smallRate/n; f < 200 || f > 4500 || m == 0 {
			a[i] = 0
		} else {
			a[i] = c / complex(m, 0)
		}
	}
	fourier.Transform(a)
	best, sum := before+from, 0.0
	for i := range n - heard {
		sum += real(a[i]) * real(a[i])
		if i >= before+from && i <= before+to && real(a[i]) > real(a[best]) {
			best = i
		}
	}
	return best - before, real(a[best]) / math.Sqrt(sum/float64(n-heard)+1e-12)
}

// seen is a moment of a tape, and how much later it is heard in the recording.
type seen struct{ at, lag int }

func roughly(ctx context.Context, mix, s *small, usual float64, off int) (sure []seen) {
	var all []seen
	x := make([]float64, heard)
	for at := 0; at < s.len && ctx.Err() == nil; at += 2 * heard {
		if s.read(at, x); dB(power(x)) < usual-8 {
			continue
		}
		if lag, clear := seek(mix, s, at, early-off, 4*heard, off-early, off+3*heard-early-1); clear > sharp {
			all = append(all, seen{at, lag})
		}
	}
	for i, p := range all { // the ones around have to agree
		near := 0
		for k := max(0, i-4); k < min(len(all), i+5); k++ {
			if k != i && abs(all[k].lag-p.lag) < smallRate/20 {
				near++
			}
		}
		if near > 1 || near > 0 && len(all) < 4 {
			sure = append(sure, p)
		}
	}
	return sure
}

// elsewhere looks for a few pieces of a tape in the whole recording.
func elsewhere(ctx context.Context, mix, s *small, usual float64) []seen {
	x, tried := make([]float64, heard), 0
	for at := 0; at < s.len && tried < 6 && ctx.Err() == nil; at += heard {
		if s.read(at, x); dB(power(x)) < usual-3 {
			continue
		}
		off, most := 0, sharp
		for from := 0; from < mix.len && ctx.Err() == nil; from += 3 * heard {
			if lag, clear := seek(mix, s, at, at-from, 4*heard, from-at, from-at+3*heard-1); clear > most {
				off, most = lag, clear
			}
		}
		if most > sharp {
			if sure := roughly(ctx, mix, s, usual, off); len(sure) > 1 {
				return sure
			}
		}
		at += s.len / 8
		tried++
	}
	return nil
}

func (v *voice) place(ctx context.Context, mix, s *small, frames int, said func(float64)) bool {
	var loud []float64 // of pieces
	x, mean := make([]float64, piece), 0.0
	for at := 0; at+piece <= s.len; at += piece {
		s.read(at, x)
		loud = append(loud, power(x))
		mean += power(x)
	}
	mean /= float64(max(len(loud), 1))
	if mean < 1e-8 {
		return false
	}
	usual := dB(share(slices.DeleteFunc(loud, func(p float64) bool { return p < mean }), 0.5)) // of who talks, when they do

	// First, roughly how late it is, every few seconds.
	sure := roughly(ctx, mix, s, usual, 0)
	if len(sure) < 2 { // a show that was broken off: the voices begin again with its second part
		sure = elsewhere(ctx, mix, s, usual)
	}
	if len(sure) < 2 {
		return false
	}

	// Then, piece by piece, where exactly it is and how strong.
	type found struct {
		lag        int
		gain       float64
		voice, mix float64 // how strong the two are
	}
	n := frames*hop/4/step + 1
	l := make([]found, n)
	m, x := make([]float64, piece+2*loose), make([]float64, piece)
	var gains []float64
	lag, k := sure[0].lag, 0
	for i := range l {
		if i%256 == 0 {
			if ctx.Err() != nil {
				return false
			}
			said(0.1 + 0.9*float64(i)/float64(n))
		}
		at := i * step // of the recording
		for k+1 < len(sure) && abs(sure[k+1].at+sure[k+1].lag-at) <= abs(sure[k].at+sure[k].lag-at) {
			k++
		}
		if abs(lag-sure[k].lag) > loose/2 {
			lag = sure[k].lag
		}
		l[i].lag = lag
		s.read(at-lag, x)
		e := power(x) * piece
		if dB(e/piece) < usual-16 {
			continue
		}
		mix.read(at-loose, m)
		all := power(m) * piece
		fit := func(to int) (best int, most float64) {
			for d := -to; d <= to; d++ {
				c := 0.0
				for j, v := range x {
					c += v * m[j+loose+d]
				}
				if c > most {
					best, most = d, c
				}
			}
			return
		}
		d, c := fit(3)
		if c*c < 0.3*e*all {
			if d2, c2 := fit(loose); c2 > c*1.1 {
				d, c = d2, c2
			}
		}
		l[i] = found{lag + d, c / e, e, all}
		if c*c > 0.1*e*all {
			lag += d
			gains = append(gains, c/e)
		}
	}
	if len(gains) < 5 {
		return false
	}
	v.gain = share(gains, 0.6)

	// Whether it is on air. Under loud music anything looks a little like a voice, so there it takes a longer look.
	var sayers []int
	yes := make([]bool, n)
	for i, f := range l {
		if f.voice == 0 {
			continue
		}
		sayers = append(sayers, i)
		if v.gain*v.gain*f.voice > 0.09*f.mix {
			yes[i] = f.gain > v.gain*0.55
		} else {
			_, clear := seek(mix, s, i*step-f.lag+piece/2-heard/2, heard/2-f.lag, 2*heard, f.lag-20, f.lag+20)
			yes[i] = clear > 6
		}
		if i%64 == 0 && ctx.Err() != nil {
			return false
		}
	}
	on, last, was := make([]bool, n), -1, false
	for k, i := range sayers {
		votes := 0
		for _, o := range sayers[max(0, k-2):min(len(sayers), k+3)] {
			if yes[o] {
				votes++
			} else {
				votes--
			}
		}
		is, from := votes > 0, i
		if is && was { // in between nobody spoke
			from = last
		} else if is { // the first word begins softly
			from = max(last+1, i-3)
		}
		for k := from; k <= i; k++ {
			on[k] = is
		}
		last, was = i, is
	}
	v.lag, v.on = make([]int, frames), make([]bool, frames)
	for f := range v.on {
		i := max(0, min((f*hop+size/2-piece*2)/4/step, n-1)) // the piece around it
		v.lag[f], v.on[f] = l[i].lag*4, on[i]
	}
	return true
}

func power(x []float64) (p float64) {
	for _, v := range x {
		p += v * v
	}
	return p / float64(len(x))
}

func abs(n int) int { return max(n, -n) }
