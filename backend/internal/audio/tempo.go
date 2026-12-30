package audio

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"math/cmplx"
	"slices"
	"strconv"
	"time"
)

// Tempo is what a DJ needs to know about a track: how fast it goes, in which key, and where its beats are when it
// starts and when it ends. Times are in seconds from the beginning of the file.
type Tempo struct {
	BPM float64 `json:"bpm"`
	Key string  `json:"key"` // such as "C" or "Am", empty when nobody can tell

	In        float64 `json:"in"`         // the first beat that is easy to hear
	InPeriod  float64 `json:"in_period"`  // time between two beats there
	Out       float64 `json:"out"`        // a beat near the end
	OutPeriod float64 `json:"out_period"` // time between two beats there
	OutEnd    float64 `json:"out_end"`    // until when the beats go on
	Steady    bool    `json:"steady"`     // both ends have beats one can count on
}

const (
	beatRate = 11025
	beatHop  = 128
	beatWin  = 512
)

var perStep = float64(beatHop) / beatRate // seconds

const early = 0.028 // a beat shows up as soon as it enters the window, this long before it is in the middle

// Measure finds the tempo and the key of a track. from and to are where it starts and ends on air.
func Measure(p string, from, to float64) (*Tempo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := quietly(ctx, "ffmpeg", slices.Concat([]string{"-v", "error", "-t", "1200"}, In(p), []string{"-vn", "-ac", "1", "-ar", strconv.Itoa(beatRate), "-f", "s16le", "-"})...)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(pipe, 1200*beatRate*2))
	if e := cmd.Wait(); err == nil {
		err = e
	}
	if err != nil {
		return nil, err
	}
	pcm := make([]float64, len(raw)/2)
	for i := range pcm {
		pcm[i] = float64(int16(binary.LittleEndian.Uint16(raw[i*2:]))) / 32768
	}
	return tempoOf(pcm, from, to)
}

func tempoOf(pcm []float64, from, to float64) (*Tempo, error) {
	long := float64(len(pcm)) / beatRate
	if to <= from || to > long {
		to = long
	}
	if to-from < 20 {
		return nil, errors.New("too short to have a tempo")
	}
	on := onsets(pcm)
	a, b := int(from/perStep), min(int(to/perStep), len(on))
	guess := beatPeriod(on[a:b])
	if guess == 0 {
		return nil, errors.New("no beat")
	}
	t := &Tempo{Key: keyOf(pcm[int(from*beatRate):min(int(to*beatRate), len(pcm))])}
	// Three pieces: the beginning, the end, and the one in the middle that gives the tempo people read.
	half := min(int(30/perStep), (b-a)/2)
	_, mid, _ := grid(on[a+(b-a)/2-half/2:a+(b-a)/2+half/2], guess)
	t.BPM = math.Round(600/mid) / 10
	const step = 4.0 // seconds: how much of an intro without beats can be left out at a time
	piece := int(16 / perStep)
	found := 0
	for skip := 0.0; skip <= 8; skip += step {
		i := a + int(skip/perStep)
		if i+piece > b {
			break
		}
		if first, period, sure := grid(on[i:i+piece], guess); sure > 1.9 && near(period, mid) {
			t.In, t.InPeriod = float64(i)*perStep+first+early, period
			found++
			break
		}
	}
	for skip := 0.0; skip <= 24; skip += step {
		i := b - int(skip/perStep) - piece
		if i < a {
			break
		}
		if first, period, sure := grid(on[i:i+piece], guess); sure > 1.9 && near(period, mid) {
			t.Out, t.OutPeriod, t.OutEnd = float64(i)*perStep+first+early, period, float64(i+piece)*perStep
			found++
			break
		}
	}
	t.Steady = found == 2
	return t, nil
}

func near(a, b float64) bool { return math.Abs(a-b)/b < 0.02 }

// onsets tells, step by step, how much new sound begins: the beats are where it does.
func onsets(pcm []float64) []float64 {
	n := max(0, (len(pcm)-beatWin)/beatHop)
	all, bass := make([]float64, n), make([]float64, n)
	win := hann(beatWin)
	buf := make([]complex128, beatWin)
	last, now := make([]float64, beatWin/2), make([]float64, beatWin/2)
	for i := range n {
		for j := range beatWin {
			buf[j] = complex(pcm[i*beatHop+j]*win[j], 0)
		}
		fft(buf)
		for k := 1; k < beatWin/2; k++ {
			now[k] = math.Log1p(200 * cmplx.Abs(buf[k]) / beatWin)
			if d := now[k] - last[k]; d > 0 && i > 0 {
				if all[i] += d; k < 8 { // up to 160 Hz
					bass[i] += d
				}
			}
		}
		last, now = now, last
	}
	// The bass drum decides where the beat is, more than what plays between a beat and the next.
	all, bass = standsOut(all), standsOut(bass)
	x, y := sumOf(all), sumOf(bass)
	for i := range all {
		if x > 0 {
			all[i] /= x / float64(n)
		}
		if y > 0 {
			all[i] += 2.5 * bass[i] / (y / float64(n))
		}
	}
	return all
}

func sumOf(l []float64) (s float64) {
	for _, v := range l {
		s += v
	}
	return
}

// standsOut leaves only what is above its surroundings.
func standsOut(out []float64) []float64 {
	n := len(out)
	const around = 43
	flat, sum := make([]float64, n), 0.0
	for i := range n {
		sum += out[i]
		if i >= 2*around {
			sum -= out[i-2*around]
		}
		if j := i - around; j >= 0 {
			flat[j] = max(0, out[j]-sum/float64(min(i+1, 2*around)))
		}
	}
	return flat
}

// beatPeriod finds the time between two beats, in seconds, from how the sound repeats itself.
func beatPeriod(on []float64) float64 {
	lo, hi := int(60/185.0/perStep), int(60/62.0/perStep)
	if len(on) < hi*8 {
		return 0
	}
	score := make([]float64, hi*4+2)
	for lag := lo; lag < len(score); lag++ {
		s := 0.0
		for i := lag; i < len(on); i++ {
			s += on[i] * on[i-lag]
		}
		score[lag] = s / float64(len(on)-lag)
	}
	best, most := 0, 0.0
	for lag := lo; lag <= hi; lag++ {
		v := score[lag] + 0.5*max(score[2*lag-1], score[2*lag], score[2*lag+1]) + 0.25*max(score[4*lag-2], score[4*lag-1], score[4*lag], score[4*lag+1])
		bpm := 60 / (float64(lag) * perStep)
		d := math.Log2(bpm / 122)
		if v *= math.Exp(-0.5 * d * d / (0.65 * 0.65)); v > most {
			best, most = lag, v
		}
	}
	return float64(best) * perStep
}

// grid lays evenly spaced beats over a piece of a track. sure is how much more happens on the beats than elsewhere.
func grid(on []float64, guess float64) (first, period, sure float64) {
	mean := 0.0
	for _, v := range on {
		mean += v
	}
	mean /= float64(max(len(on), 1))
	if mean == 0 || guess == 0 {
		return 0, guess, 0
	}
	at := func(x float64) float64 { // seconds
		x /= perStep
		i := int(x)
		if i < 0 || i+1 >= len(on) {
			return 0
		}
		f := x - float64(i)
		return on[i]*(1-f) + on[i+1]*f
	}
	long := float64(len(on)) * perStep
	try := func(from, to, step, pFrom, pTo, pStep float64) {
		for p := from; p <= to; p += step {
			a, b := pFrom, pTo
			if pTo < 0 {
				a, b = 0, p
			}
			for ph := a; ph < b; ph += pStep {
				s, n := 0.0, 0
				for x := ph; x < long; x += p {
					s += at(x) + 0.5*(at(x-perStep)+at(x+perStep))
					n++
				}
				if v := s / float64(max(n, 1)) / 2 / mean; v > sure {
					first, period, sure = ph, p, v
				}
			}
		}
	}
	try(guess*0.975, guess*1.025, guess*0.0015, 0, -1, perStep)
	f, p := first, period
	try(p*0.9985, p*1.0015, p*0.00015, max(0, f-perStep*1.5), f+perStep*1.5, perStep/4)
	return
}

// The keys as they sound to people, from the experiments of Krumhansl and Kessler.
var (
	major = [12]float64{6.35, 2.23, 3.48, 2.33, 4.38, 4.09, 2.52, 5.19, 2.39, 3.66, 2.29, 2.88}
	minor = [12]float64{6.33, 2.68, 3.52, 5.38, 2.60, 3.53, 2.54, 4.75, 3.98, 2.69, 3.34, 3.17}
	notes = [12]string{"C", "C#", "D", "Eb", "E", "F", "F#", "G", "Ab", "A", "Bb", "B"}
)

func keyOf(pcm []float64) string {
	const size = 4096
	win, buf := hann(size), make([]complex128, size)
	var chroma [12]float64
	for i := 0; i+size <= len(pcm); i += size * 2 {
		for j := range size {
			buf[j] = complex(pcm[i+j]*win[j], 0)
		}
		fft(buf)
		var here [12]float64
		for k := 40; k < 740; k++ { // 108 to 2000 Hz
			hz := float64(k) * beatRate / size
			note := 12 * math.Log2(hz/261.6256)
			if off := math.Abs(note - math.Round(note)); off < 0.35 {
				here[((int(math.Round(note))%12)+12)%12] += cmplx.Abs(buf[k])
			}
		}
		if s := sumOf(here[:]); s > 0.5 { // a quiet moment counts as much as a loud one, silence doesn't
			for n := range here {
				chroma[n] += here[n] / s
			}
		}
	}
	best, second, name := -2.0, -2.0, ""
	for r := range 12 {
		for m, profile := range [2][12]float64{major, minor} {
			c := alike(chroma, profile, r)
			if c > best {
				second = best
				if best, name = c, notes[r]; m == 1 {
					name += "m"
				}
			} else if c > second {
				second = c
			}
		}
	}
	if best < 0.35 {
		return ""
	}
	return name
}

func alike(chroma, profile [12]float64, root int) float64 {
	var ma, mb float64
	for i := range 12 {
		ma += chroma[i] / 12
		mb += profile[i] / 12
	}
	var ab, aa, bb float64
	for i := range 12 {
		x, y := chroma[(i+root)%12]-ma, profile[i]-mb
		ab, aa, bb = ab+x*y, aa+x*x, bb+y*y
	}
	if aa == 0 {
		return -1
	}
	return ab / math.Sqrt(aa*bb)
}

// Near tells how well two keys go together: 0 the same, 1 a neighbor, 2 far apart or unknown.
func Near(a, b string) int {
	x, y := wheel(a), wheel(b)
	if x < 0 || y < 0 {
		return 2
	}
	if x == y {
		return 0
	}
	h := (x%12 - y%12 + 12) % 12
	if x%12 == y%12 || x/12 == y/12 && (h == 1 || h == 11) { // relative, or one fifth away
		return 1
	}
	return 2
}

// wheel is the place of a key on the circle of fifths: minors sit next to the major with the same notes.
func wheel(k string) int {
	low := 0
	if n := len(k); n > 1 && k[n-1] == 'm' {
		k, low = k[:n-1], 1
	}
	i := slices.Index(notes[:], k)
	if i < 0 {
		return -1
	}
	if low == 1 {
		i = (i + 3) % 12
	}
	return i*7%12 + 12*low
}

func hann(n int) []float64 {
	w := make([]float64, n)
	for i := range w {
		w[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(n))
	}
	return w
}

// fft works in place; the length is a power of two.
func fft(x []complex128) {
	n := len(x)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		if j ^= bit; i < j {
			x[i], x[j] = x[j], x[i]
		}
	}
	for l := 2; l <= n; l <<= 1 {
		step := cmplx.Rect(1, -2*math.Pi/float64(l))
		for i := 0; i < n; i += l {
			w := complex(1, 0)
			for k := range l / 2 {
				u, v := x[i+k], x[i+k+l/2]*w
				x[i+k], x[i+k+l/2] = u+v, u-v
				w *= step
			}
		}
	}
}
