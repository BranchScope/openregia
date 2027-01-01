package clean

import (
	"context"
	"math"
	"path/filepath"

	"openregia/internal/fourier"
)

// denoise takes away from a voice what never stops and the tail of the room.
type denoise struct {
	least float64   // how little of a sound may stay
	room  float64   // how much of what was there a moment ago is still heard. 0: leave it
	clean []float64 // power of the last frame, after
	tail  [3][]float64
}

func newDenoise(least, room float64) *denoise {
	d := &denoise{least: least, room: room, clean: make([]float64, bins)}
	for i := range d.tail {
		d.tail[i] = make([]float64, bins)
	}
	return d
}

// gains says how much of each bin stays. It follows who talks slowly enough not to leave drops of sound behind.
func (d *denoise) gains(p, noise, g []float64) {
	late := d.tail[0]
	d.tail[0], d.tail[1], d.tail[2] = d.tail[1], d.tail[2], late
	for i := range g {
		n := noise[bandOf[i]] + d.room*late[i] + 1e-12
		now := max(p[i]/n-1, 0)
		snr := 0.9*d.clean[i]/n + 0.1*now
		g[i] = max(d.least, snr/(1+snr))
		d.clean[i] = g[i] * g[i] * p[i]
		late[i] = 0.5*d.tail[1][i] + 0.5*p[i] // it is the newest from now on
	}
}

// render makes the new recording.
func render(ctx context.Context, j Job, vs []*voice, p *plan, said func(float64)) error {
	mix, err := open(ctx, j.Mix, 2)
	if err != nil {
		return err
	}
	defer mix.close()
	in, den := make([]*stream, len(vs)), make([]*denoise, len(vs))
	for i, v := range vs {
		if in[i], err = open(ctx, v.file, 1); err != nil {
			return err
		}
		defer in[i].close()
		den[i] = newDenoise(amp(-20), 0.3)
	}
	out, err := create(ctx, made(j), filepath.Join(j.Dir, "encoder.txt"))
	if err != nil {
		return err
	}
	alone := newDenoise(amp(-12), 0)
	win := window()
	x, v := make([]complex128, size), make([]complex128, size)
	m, w, sum, g := make([]float64, bins), make([]float64, bins), make([]float64, bins), make([]float64, bins)
	voices := make([]float64, size)
	done := make([]complex128, size)
	fade := make([]float64, bins) // the lowest notes of a microphone are bumps and traffic
	for i := range fade {
		hz := float64(i) * rate / size
		fade[i] = math.Min(1, math.Max(0, (hz-60)/40))
	}
	for k := range p.total {
		if k%second == 0 {
			said(float64(k) / float64(len(p.total)))
			if ctx.Err() != nil {
				break
			}
		}
		clear(voices)
		clear(sum)
		for i, a := range vs {
			in[i].frame(k*hop-a.lag[k], win, v)
			fourier.Transform(v)
			for b := range w {
				if w[b] = fourier.Power(v[b]); a.on[k] {
					sum[b] += w[b] * a.gain * a.gain
				}
			}
			den[i].gains(w, a.noise[min(k/second, len(a.noise)-1)], g)
			if a.open[k] == 0 {
				continue
			}
			// The inverse is the same transform of the conjugate.
			for b := range g {
				c := v[b] * complex(g[b]*fade[b], 0)
				v[b] = complex(real(c), -imag(c))
				if b > 0 && b < size/2 {
					v[size-b] = c
				}
			}
			fourier.Transform(v)
			l := amp(a.level[k]) * a.open[k] / size
			for s := range voices {
				voices[s] += real(v[s]) * win[s] * l
			}
		}
		mix.frame(k*hop, win, x)
		fourier.Transform(x)
		for b := range m {
			m[b] = (fourier.Power(x[b]) + fourier.Power(x[(size-b)%size])) / 4
		}
		if len(vs) == 0 {
			alone.gains(m, p.noise[min(k/second, len(p.noise)-1)], g)
			for b := range g {
				g[b] = 1 - p.talk[k]*(1-g[b]) // the music is left as it is
			}
		} else {
			for b := range g {
				g[b] = math.Sqrt(remains(m[b], sum[b]))
			}
		}
		for b := range g {
			c := complex(g[b], 0)
			x[b] *= c
			if b > 0 && b < size/2 {
				x[size-b] *= c
			}
		}
		for b, c := range x {
			x[b] = complex(real(c), -imag(c))
		}
		fourier.Transform(x)
		l := amp(p.level[k]) / size
		for s := range x {
			done[s] += complex(real(x[s])*win[s]*l+voices[s], -imag(x[s])*win[s]*l+voices[s])
		}
		for _, c := range done[:hop] {
			out.put(real(c), imag(c))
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
