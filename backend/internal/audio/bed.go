package audio

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"math/cmplx"
	"strconv"
	"time"

	"openregia/internal/fourier"
)

// BedMarks are the points that let a track last as long as somebody talks. Seconds of the file.
type BedMarks struct {
	Start    float64 `json:"start"`
	LoopFrom float64 `json:"loop_from"`
	LoopTo   float64 `json:"loop_to"`
	Hit      float64 `json:"hit"` // -1: it has none
	Bar      float64 `json:"bar"` // 0: no beat
}

const (
	bedLongest = 40.0 // seconds of a loop: more would only weigh
	bedSooner  = 45.0 // the loop begins within these
	bedSeam    = 0.03 // the two ends of a loop cross over each other
	bedEarly   = 0.02 // the hit is taken from a little before
	bedGap     = 0.25 // silence between the loop and the hit, in the file that is made
	BedTail    = 15.0 // how long the last hit may ring
)

// FindBed looks for them: where the music begins, a stretch whose end is like its beginning, and the last hit that rings out.
func FindBed(p string) (*BedMarks, error) {
	pcm, err := samples(context.Background(), p)
	if err != nil {
		return nil, err
	}
	if len(pcm) < 3*beatRate {
		return nil, errors.New("too short for a bed")
	}
	return findBed(pcm), nil
}

func findBed(pcm []float64) *BedMarks {
	const tick = beatRate / 100
	loud := make([]float64, len(pcm)/tick) // dB, every hundredth of a second
	top := -120.0
	for i := range loud {
		s := 0.0
		for _, v := range pcm[i*tick : (i+1)*tick] {
			s += v * v
		}
		loud[i] = 10 * math.Log10(s/tick+1e-12)
		top = max(top, loud[i])
	}
	first, last := 0, len(loud)-1
	for first < last && loud[first] < top-38 {
		first++
	}
	for last > first && loud[last] < top-45 {
		last--
	}
	m := &BedMarks{Start: max(0, float64(first)/100-0.02), Hit: -1}
	end := float64(last+1) / 100
	on := onsets(pcm)
	m.Hit = lastHit(on, loud, m.Start, end)
	until := end
	if m.Hit >= 0 {
		until = m.Hit
	}
	// Beats make a loop that goes on dancing. Without them any two moments that are alike will do.
	a, b := int(m.Start/perStep), min(int(until/perStep), len(on))
	step, from := 0.1, m.Start
	if guess := beatPeriod(on[a:b]); guess > 0 {
		if first, period, sure := grid(on[a:b], guess); sure > 1.9 {
			step, from, m.Bar = period, m.Start+first+early, round3(4*period)
			for from-period >= m.Start-0.05 {
				from -= period
			}
			if m.Hit >= 0 { // it falls on a beat
				if h := from + math.Round((m.Hit-from)/period)*period; math.Abs(h-m.Hit) < 0.06 {
					until = h
				}
			}
		}
	}
	m.LoopFrom, m.LoopTo = alikeMoments(pcm, from, until, step, m.Bar)
	m.Start, m.Hit = round3(m.Start), round3(m.Hit)
	return m
}

func round3(v float64) float64 { return math.Round(v*1000) / 1000 }

// lastHit is the last strong beginning of a sound, when from there on everything only dies away.
func lastHit(on, loud []float64, start, end float64) float64 {
	most := 0.0
	for _, v := range on {
		most = max(most, v)
	}
	n := min(len(on), int(end/perStep))
	level := func(from, to float64) float64 { // the loudest hundredth between two moments
		v := -120.0
		for i := max(0, int(from*100)); i < min(len(loud), int(to*100)); i++ {
			v = max(v, loud[i])
		}
		return v
	}
	body := level(start, end)
	for i := n - 1; i > 0 && float64(i)*perStep > max(start+2, end-BedTail); i-- {
		if on[i] < 0.3*most || on[i] < on[i-1] || i+1 < len(on) && on[i] < on[i+1] {
			continue
		}
		at := float64(i)*perStep + early
		switch {
		case level(at, at+0.15) < body-12: // the last notes of something that fades out by itself
			return -1
		case end-at < 0.35: // cut: nothing rings
			return -1
		case level(at+0.5*(end-at), end) > level(at, at+0.15)-6: // it goes on as before
			return -1
		}
		return at
	}
	return -1
}

// alikeMoments finds where a loop begins and ends: what comes after its end, if the music went on, is what comes after its beginning.
func alikeMoments(pcm []float64, from, until, step, bar float64) (a, b float64) {
	const size = 2048
	bands := 20
	win := fourier.Hann(size)
	buf := make([]complex128, size)
	look := func(at float64) []float64 { // the colors of the sound at a moment
		v := make([]float64, bands)
		i := int(at * beatRate)
		if i < 0 || i+size > len(pcm) {
			return v
		}
		for j := range size {
			buf[j] = complex(pcm[i+j]*win[j], 0)
		}
		fourier.Transform(buf)
		for k := 2; k < size/2; k++ {
			v[min(bands-1, int(float64(bands)*math.Log2(float64(k)/2)/math.Log2(size/4)))] += cmplx.Abs(buf[k])
		}
		for k := range v {
			v[k] = math.Log1p(v[k])
		}
		return v
	}
	half := step / 2 // two looks for each beat
	if bar == 0 {
		half = step
	}
	n := int((until - from) / half)
	if n < 4 {
		return round3(from), round3(until)
	}
	looks := make([][]float64, n+1)
	for i := range looks {
		looks[i] = look(from + float64(i)*half)
	}
	far := func(i, j int) float64 {
		s := 0.0
		for k := range looks[i] {
			d := looks[i][k] - looks[j][k]
			s += d * d
		}
		return math.Sqrt(s)
	}
	unit, least, around := 1, int(4/half), int(1.5/half) // looks
	if bar > 0 {
		unit, least, around = 8, 16, 8 // whole bars, two at least
	}
	best := math.Inf(1)
	a, b = from, from+float64(n/unit*unit)*half
	for i := 0; i < n && float64(i)*half < bedSooner; i += max(unit/2, 1) {
		for j := i + least; j <= n && float64(j-i)*half <= bedLongest; j += unit {
			s, k := 0.0, 0.0
			for d := -around; d < around; d++ {
				if i+d < 0 || j+d >= n {
					continue
				}
				s += far(i+d, j+d)
				k++
			}
			if k < float64(around) { // too near one of the ends to tell
				continue
			}
			// A longer loop tires less, and one that begins a little later lets the beginning be a beginning.
			s = s/k + 0.25*math.Exp(-float64(j-i)*half/8) + 0.01*float64(i)*half/4
			if i == 0 {
				s += 0.1
			}
			if s < best {
				best, a, b = s, from+float64(i)*half, from+float64(j)*half
			}
		}
	}
	// The ends meet on the very sample.
	w, reach := beatRate*15/100, beatRate*3/100
	x, y := int(a*beatRate), int(b*beatRate)
	if x-w >= 0 && y+w+reach < len(pcm) {
		most, at := 0.0, 0
		for d := -reach; d <= reach; d++ {
			s, e := 0.0, 1e-9
			for k := -w; k < w; k++ {
				v := pcm[y+d+k]
				s += pcm[x+k] * v
				e += v * v
			}
			if s /= math.Sqrt(e); s > most {
				most, at = s, d
			}
		}
		b += float64(at) / beatRate
	}
	return round3(a), round3(b)
}

// BedSound says where things are in the file that a page plays.
type BedSound struct {
	From float64 `json:"from"` // the loop
	To   float64 `json:"to"`
	Hit  float64 `json:"hit"` // 0: none
	Long float64 `json:"long"`
}

// Where lays out the file of a bed before it is made. long is that of the track.
func (m BedMarks) Where(long float64) BedSound {
	s := BedSound{From: round3(m.LoopFrom - m.Start), To: round3(m.LoopTo - m.Start)}
	s.Long = s.To
	if m.Hit >= 0 && m.Hit < long {
		s.Hit = round3(s.To + bedGap + bedEarly)
		s.Long = s.Hit + min(BedTail, long-m.Hit)
	}
	return s
}

// Render writes what is needed of a track as one FLAC: from its beginning to the end of the loop, whose two ends already cross over
// each other, a little silence, and the last hit. So every browser goes round without a hole.
func (m BedMarks) Render(ctx context.Context, src, dst string, long, db float64) error {
	const hz = 44100
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	read := func(from, sec float64) ([]float32, error) {
		r, done, err := Part(ctx, src, from, sec, hz)
		if err != nil {
			return nil, err
		}
		defer done()
		b, err := io.ReadAll(r)
		if err == nil && len(b) == 0 {
			err = errors.New("no sound")
		}
		out := make([]float32, len(b)/4)
		for i := range out {
			out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
		}
		return out, err
	}
	at := m.Where(long)
	frames := func(s float64) int { return int(math.Round(s * hz)) }
	all := make([]float32, 2*frames(at.Long))
	body, err := read(m.Start, at.To)
	if err != nil {
		return err
	}
	copy(all, body)
	if seam := min(bedSeam, m.LoopFrom); seam > 0.005 {
		before, err := read(m.LoopFrom-seam, seam)
		if err != nil {
			return err
		}
		n := min(len(before)/2, frames(at.To))
		for i := range n {
			g, k := float32(i)/float32(n), 2*(frames(at.To)-n+i)
			all[k] = all[k]*(1-g) + before[2*i]*g
			all[k+1] = all[k+1]*(1-g) + before[2*i+1]*g
		}
	}
	if at.Hit > 0 {
		early := min(bedEarly, m.Hit)
		hit, err := read(m.Hit-early, at.Long-at.Hit+early)
		if err != nil {
			return err
		}
		first, n, up, down := 2*frames(at.Hit-early), len(hit)/2, frames(0.01), frames(0.08)
		for i := range n {
			g := min(1, float32(i)/float32(up), float32(n-i)/float32(down))
			if k := first + 2*i; k+1 < len(all) {
				all[k], all[k+1] = hit[2*i]*g, hit[2*i+1]*g
			}
		}
	}
	cmd := Command(ctx, "ffmpeg", "-v", "error", "-y", "-f", "f32le", "-ar", strconv.Itoa(hz), "-ac", "2", "-i", "pipe:0", "-af", fmt.Sprintf("volume=%.2fdB,alimiter=limit=0.89:level=false:attack=3:release=60:latency=true", db), "-sample_fmt", "s16", "-c:a", "flac", dst)
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	raw := make([]byte, 4*len(all))
	for i, v := range all {
		binary.LittleEndian.PutUint32(raw[4*i:], math.Float32bits(v))
	}
	_, err = in.Write(raw)
	return errors.Join(err, in.Close(), cmd.Wait())
}
