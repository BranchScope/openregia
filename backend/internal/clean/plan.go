package clean

import (
	"context"
	"math"
	"slices"

	"openregia/internal/fourier"
)

// plan is what has to be done to the recording itself at each moment.
type plan struct {
	total []float64   // how loud it is
	rest  []float64   // and without the voices that are cleaned apart
	noise [][]float64 // as for a voice: used when there is nothing else
	talk  []float64   // from 0 to 1: somebody is talking
	level []float64   // dB
}

const second = rate / hop // frames

// survey goes through everything once, and writes down how loud it is.
func survey(ctx context.Context, j Job, vs []*voice, n int, said func(float64)) (*plan, error) {
	mix, err := open(ctx, j.Mix, 2)
	if err != nil {
		return nil, err
	}
	defer mix.close()
	in := make([]*stream, len(vs))
	for i, v := range vs {
		if in[i], err = open(ctx, v.file, 1); err != nil {
			return nil, err
		}
		defer in[i].close()
		v.total = make([]float64, n)
	}
	p := &plan{total: make([]float64, n), rest: make([]float64, n)}
	low := make([]*quiet, len(vs)+1)
	for i := range low {
		low[i] = &quiet{}
	}
	win, x, m, sum := window(), make([]complex128, size), make([]float64, bins), make([]float64, bins)
	for k := range n {
		if k%second == 0 {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			said(float64(k) / float64(n))
		}
		mix.frame(k*hop, win, x)
		fourier.Transform(x)
		for i := range m { // the two channels together: half of what the two halves have
			m[i], sum[i] = (fourier.Power(x[i])+fourier.Power(x[(size-i)%size]))/4, 0
			p.total[k] += m[i] * weight[i]
		}
		low[len(vs)].add(m)
		for i, v := range vs {
			in[i].frame(k*hop-v.lag[k], win, x)
			fourier.Transform(x)
			w := make([]float64, bins)
			for b := range w {
				w[b] = fourier.Power(x[b])
				v.total[k] += w[b] * weight[b]
				if v.on[k] {
					sum[b] += w[b] * v.gain * v.gain
				}
			}
			low[i].add(w)
		}
		for i := range m {
			p.rest[k] += m[i] * weight[i] * remains(m[i], sum[i])
		}
	}
	for i, v := range vs {
		v.noise = low[i].done(4, 1.6)
	}
	part, more := 4, 1.6
	if len(vs) > 0 { // music kept low under who talks is not a room: only the very least is sure
		part, more = 9, 2
	}
	p.noise = low[len(vs)].done(part, more)
	return p, nil
}

// remains is how much of the power of the recording is left without the voices. They are taken away twice: what stays of a voice
// is heard as an echo of the clean one.
func remains(mix, voices float64) float64 { return max(0.003, 1-2.5*voices/(mix+1e-12)) }

// quiet finds what never stops in a sound, such as a hiss or a fan: in each band, the least there is for a few seconds.
type quiet struct {
	smooth, least []float64
	n, open       int // frames: all, and since the line was opened
	list          [][]float64
}

func (q *quiet) add(p []float64) {
	if q.smooth == nil {
		q.smooth = make([]float64, len(bands)-1)
	}
	if q.n%second == 0 {
		q.least = slices.Repeat([]float64{math.Inf(1)}, len(bands)-1)
		q.list = append(q.list, q.least)
	}
	q.n++
	mean, all := make([]float64, len(q.smooth)), 0.0
	for b := range mean {
		for _, v := range p[bands[b]:bands[b+1]] {
			mean[b] += v / float64(bands[b+1]-bands[b])
		}
		all += mean[b]
	}
	if all < 3e-4 { // below -80 dB: a line that is closed is not a quiet room
		q.open = 0
		return
	}
	for b, s := range mean {
		if q.open == 0 {
			q.smooth[b] = s
		}
		if q.smooth[b] = 0.6*q.smooth[b] + 0.4*s; q.open > 5 {
			q.least[b] = min(q.least[b], q.smooth[b])
		}
	}
	q.open++
}

// done gives the noise of each second: the least of the ones around, and a little more, because the least is less than the usual.
// One part of them, the quietest, does not count: a sound that fades into silence is for a moment below the room.
func (q *quiet) done(part int, more float64) [][]float64 {
	out := make([][]float64, len(q.list))
	var near []float64
	for i := range out {
		out[i] = make([]float64, len(bands)-1)
		for b := range out[i] {
			near = near[:0]
			for k := max(0, i-4); k < min(len(out), i+5); k++ {
				if v := q.list[k][b]; !math.IsInf(v, 1) {
					near = append(near, v)
				}
			}
			if slices.Sort(near); len(near) > 0 {
				out[i][b] = near[(len(near)-1)/part] * more
			}
		}
	}
	return out
}

// loud tells how loud the noise of a second is.
func loud(noise []float64) (s float64) {
	for i := range weight {
		s += noise[bandOf[i]] * weight[i]
	}
	return s
}

// decide turns what was measured into what to do.
func (p *plan) decide(vs []*voice) (talk, ducked float64) {
	n := len(p.total)
	p.talk, p.level = make([]float64, n), make([]float64, n)
	if len(vs) == 0 {
		return p.alone(), 0
	}
	said, usual := make([][]float64, len(vs)), make([]float64, len(vs))
	for i, v := range vs {
		said[i] = make([]float64, n)
		floor := make([]float64, len(v.noise))
		for s := range floor {
			floor[s] = loud(v.noise[s])
		}
		var l []float64
		for k := range said[i] {
			f := floor[min(k/second, len(floor)-1)]
			said[i][k] = dB(max(v.total[k]-f, 0))
			if v.total[k] > f*10 && v.on[k] {
				l = append(l, said[i][k])
			} else if v.total[k] < f*6 {
				said[i][k] = -120
			}
		}
		usual[i] = share(l, 0.6)
	}
	for i, v := range vs {
		talks := make([]bool, n)
		for k := range talks {
			talks[k] = v.on[k] && said[i][k] > usual[i]-24
			for o := range vs { // somebody else, heard from the speakers or across the table
				if o != i && talks[k] {
					most := slices.Max(said[o][max(0, k-second/2) : k+1])
					talks[k] = most-usual[o] < said[i][k]-usual[i]+13
				}
			}
		}
		v.open = soft(hold(talks, 3, 4, 10), 2, 8)
		v.level = even(said[i], talks, 6*second, speech, usual[i], 20)
		for k := range v.level { // the loudest words a little lower, the quietest a little higher
			d := said[i][k] + v.level[k] - speech
			v.level[k] -= 0.5*max(0, d) + 0.25*max(-8, min(0, d+3))
		}
		v.level = glide(v.level, 2)
		for k, o := range v.open {
			p.talk[k] = max(p.talk[k], o)
		}
	}
	someone := make([]bool, n)
	for k, v := range p.talk {
		someone[k] = v > 0.5
		if someone[k] {
			talk += float64(hop) / rate
		}
	}
	someone = hold(someone, 0, second/3, second*3/4)
	rest := make([]float64, n)
	plays, hiss := make([]bool, n), make([]bool, n)
	for k := range rest {
		rest[k] = dB(p.rest[k])
		hiss[k] = rest[k] < -30 && p.rest[k] < 5*loud(p.noise[min(k/second, len(p.noise)-1)])
		plays[k] = !someone[k] && !hiss[k] && rest[k] > -50
	}
	bed := even(rest, plays, 6*second, music, music, 6)
	count := 0
	for k := range bed {
		near := slices.Max(rest[max(0, k-second/3):min(n, k+second/3+1)])
		if someone[k] {
			if low := min(bed[k], speech-under-near); near > -60 {
				ducked, count = ducked+bed[k]-low, count+1
				bed[k] = low
			}
		}
		if hiss[k] { // an open microphone, and nobody talks
			bed[k] = min(0, bed[k]) - 22
		}
	}
	p.level = glide(bed, second/4)
	return talk, ducked / float64(max(count, 1))
}

// alone is for when there is only the recording: it tells who talks from the music, and evens both out.
func (p *plan) alone() (talk float64) {
	n := len(p.total)
	l := make([]float64, n)
	for k := range l {
		l[k] = dB(p.total[k])
	}
	talks, plays := make([]bool, n), make([]bool, n)
	for k := range n {
		if k%(second/4) == 0 {
			part := p.total[max(0, k-2*second):min(n, k+2*second)]
			mean, low := 0.0, 0
			for _, v := range part {
				mean += v / float64(len(part))
			}
			for _, v := range part { // who talks stops all the time, music does not
				if v < mean*0.06 {
					low++
				}
			}
			talks[k] = float64(low) > 0.16*float64(len(part)) && mean > 1e-6
		} else {
			talks[k] = talks[k-1]
		}
		plays[k] = !talks[k] && l[k] > -50
	}
	talks = hold(talks, second, 0, 0)
	words := make([]bool, n)
	for k, t := range talks {
		if words[k] = t && l[k] > dB(slices.Max(p.total[max(0, k-2*second):min(n, k+2*second)]))-18; t {
			talk += float64(hop) / rate
		}
	}
	p.talk = soft(talks, second/2, second/2)
	a, b := even(l, words, second*3/2, speech, speech, 12), even(l, plays, 6*second, music, music, 6)
	for k := range p.level {
		if p.total[k] < 5*loud(p.noise[min(k/second, len(p.noise)-1)]) && l[k] < -36 { // nobody talks, for a moment
			a[k], b[k] = min(0, a[k])-6, min(0, b[k])-6
		}
		p.level[k] = a[k]*p.talk[k] + b[k]*(1-p.talk[k])
	}
	p.level = glide(p.level, second/4)
	return talk
}

// hold keeps something on through short gaps, from a little before to a little after. What lasts less than least is a click.
func hold(l []bool, least, before, after int) []bool {
	out := make([]bool, len(l))
	for i := 0; i < len(l); {
		if !l[i] {
			i++
			continue
		}
		end := i
		for end < len(l) && l[end] {
			end++
		}
		if end-i >= least {
			for k := max(0, i-before); k < min(len(l), end+after); k++ {
				out[k] = true
			}
		}
		i = end
	}
	return out
}

// soft opens and closes without a click.
func soft(l []bool, in, out int) []float64 {
	v := make([]float64, len(l))
	now := 0.0
	for k := range v {
		next := slices.Contains(l[k:min(len(l), k+in)], true)
		if next {
			now = min(1, now+1/float64(in))
		} else {
			now = max(0, now-1/float64(out))
		}
		v[k] = now
	}
	return v
}

// even says how many dB bring something to a target, looking at it for a while before and after. most is the limit.
func even(l []float64, on []bool, around int, target, usual, most float64) []float64 {
	sum, n := make([]float64, len(l)+1), make([]float64, len(l)+1)
	for k, d := range l {
		sum[k+1], n[k+1] = sum[k], n[k]
		if on[k] {
			sum[k+1] += math.Pow(10, d/10)
			n[k+1]++
		}
	}
	out := make([]float64, len(l))
	for k := range out {
		a, b := max(0, k-around), min(len(l), k+around)
		few := float64(around) / 6 // as if there were some of the usual: one word does not decide
		sure, gain := n[b]-n[a], 0.0
		if sure > 0 {
			gain = sure * (target - dB((sum[b]-sum[a])/sure))
		}
		out[k] = max(-most, min(most, (gain+few*(target-usual))/(sure+few)))
	}
	return out
}

// glide is the average of what is around.
func glide(l []float64, around int) []float64 {
	sum := make([]float64, len(l)+1)
	for k, v := range l {
		sum[k+1] = sum[k] + v
	}
	out := make([]float64, len(l))
	for k := range out {
		a, b := max(0, k-around), min(len(l), k+around+1)
		out[k] = (sum[b] - sum[a]) / float64(b-a)
	}
	return out
}
