package audio

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"openregia/internal/fourier"
	"openregia/internal/xray"
)

// Wish is what else to find out about a file while it is open: decoding is what takes time, looking at the sound is not.
type Wish struct {
	Analysis bool // loudness and silence, as Analyze does
	Print    bool // the fingerprint, as Print does, and how high the sound goes
	Points   int  // of the waveform, as Waveform does
}

// Examined is what came out.
type Examined struct {
	Format   *Format
	Faults   []xray.Fault
	Analysis *Analysis
	Print    []byte
	Top      float64
	Wave     []int
}

var (
	reSays = regexp.MustCompile(`Duration: (\d+):(\d\d):(\d\d\.\d+)`)
	reHole = regexp.MustCompile(`\[error\].*(?:submitting packet to decoder|Decoding error|CRC mismatch)`)
)

// Examine decodes a file once and looks for what is wrong with it.
func Examine(ctx context.Context, p string, length float64, w Wish) (*Examined, error) {
	f, err := ProbeFormat(p)
	if err != nil {
		return nil, err
	}
	if f.Rate < 8000 || f.Channels < 1 {
		return nil, errors.New("unknown format")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute+time.Duration(length/10)*time.Second)
	defer cancel()
	ch := min(f.Channels, 2)
	args := slices.Concat([]string{"-hide_banner", "-nostats", "-loglevel", "repeat+level+info", "-threads", "1"}, In(p), []string{"-map", "0:a:0", "-ac", strconv.Itoa(ch), "-f", "f32le", "pipe:1"})
	if w.Analysis {
		args = append(args, "-map", "0:a:0", "-af", analysis, "-f", "null", "-")
	}
	if w.Print {
		args = append(args, "-map", "0:a:0", "-t", strconv.Itoa(Listened), "-ac", "1", "-ar", "11025", "-f", "chromaprint", "-fp_format", "raw", "pipe:3")
	}
	cmd := quietly(ctx, "ffmpeg", args...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	said, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	x := &Examined{Format: f}
	var others sync.WaitGroup
	if w.Print {
		r, pw, err := os.Pipe()
		if err != nil {
			return nil, err
		}
		defer r.Close()
		cmd.ExtraFiles = []*os.File{pw}
		defer pw.Close()
		others.Go(func() { x.Print, _ = io.ReadAll(r) })
		defer others.Wait()
		defer pw.Close() // before waiting: it is what ends the reading
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	defer standsAside(ctx, cmd.Process)()
	for _, e := range cmd.ExtraFiles {
		e.Close()
	}
	var at atomic.Int64
	var holes []float64
	var log strings.Builder
	says, guess, last := 0.0, false, ""
	others.Go(func() {
		s := bufio.NewScanner(said)
		s.Buffer(nil, 1<<20)
		for s.Scan() {
			l := s.Text()
			if log.Len() < 4<<20 {
				log.WriteString(l + "\n")
			}
			if m := reSays.FindStringSubmatch(l); m != nil && says == 0 {
				h, _ := strconv.ParseFloat(m[1], 64)
				mi, _ := strconv.ParseFloat(m[2], 64)
				sec, _ := strconv.ParseFloat(m[3], 64)
				says = h*3600 + mi*60 + sec
			}
			guess = guess || strings.Contains(l, "Estimating duration")
			if strings.Contains(l, "[error]") || strings.Contains(l, "[fatal]") {
				last = l
			}
			if reHole.MatchString(l) && len(holes) < 100000 {
				holes = append(holes, float64(at.Load())/float64(f.Rate))
			}
		}
		_, _ = io.Copy(io.Discard, said)
	})
	scan := xray.New(xray.File{Codec: f.Codec, Kbps: f.Kbps, Lossless: f.Lossless, Rate: f.Rate, Channels: ch, Length: length})
	var wave *waver
	if w.Points > 0 {
		wave = &waver{per: max(1, int(length*float64(f.Rate))/w.Points), wide: max(1, f.Rate/8000)}
	}
	var high *topper
	if w.Print {
		high = newTopper(f.Rate, length)
	}
	raw, pcm := make([]byte, 4*ch*4096), make([]float32, ch*4096)
	n := 0
	for {
		k, err := io.ReadFull(out, raw)
		l := pcm[:k/4/ch*ch]
		for i := range l {
			v := math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:]))
			if v != v || v > 8 || v < -8 { // a damaged file can say anything
				v = 0
			}
			l[i] = v
		}
		scan.Add(l)
		for i := 0; i < len(l); i += ch {
			mono := (l[i] + l[i+ch-1]) / 2
			if wave != nil {
				wave.add(mono)
			}
			if high != nil {
				high.add(mono)
			}
		}
		n += len(l) / ch
		at.Store(int64(n))
		if err != nil {
			break
		}
	}
	others.Wait()
	err = cmd.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil && n == 0 && last != "" {
		err = fmt.Errorf("ffmpeg: %.300s", last)
	}
	if guess {
		says = 0
	}
	x.Faults = scan.End(says, holes)
	if w.Analysis && n > 0 {
		x.Analysis = parseAnalysis(log.String(), length)
	}
	if wave != nil {
		x.Wave = wave.end()
	}
	if high != nil {
		x.Top = high.top()
	}
	return x, nil
}

// waver keeps the peaks of each piece, without the highest notes: a cymbal would hide everything else.
type waver struct {
	per, n    int
	wide      int // samples that count as one
	sum, peak float32
	out       []int
}

func (w *waver) add(v float32) {
	if w.sum += v; w.n%w.wide == w.wide-1 {
		v, w.sum = w.sum/float32(w.wide), 0
		w.peak = max(w.peak, v, -v)
	}
	if w.n++; w.n == w.per {
		w.push()
	}
}

func (w *waver) push() { w.out, w.n, w.sum, w.peak = append(w.out, int(min(w.peak, 1)*100)), 0, 0, 0 }

func (w *waver) end() []int {
	if w.n > 0 {
		w.push()
	}
	return w.out
}

// topper looks at twenty seconds in the middle of a file, to tell how high its sound goes.
type topper struct {
	rate, from, to, n, k int
	hann, sum            []float64
	buf                  []complex128
}

func newTopper(rate int, length float64) *topper {
	const size, long = 4096, 20
	from := int(max(0, length/2-long/2) * float64(rate))
	return &topper{rate: rate, from: from, to: from + long*rate, hann: fourier.Hann(size), sum: make([]float64, size/2), buf: make([]complex128, size)}
}

func (t *topper) add(v float32) {
	if t.n++; t.n <= t.from || t.n > t.to {
		return
	}
	t.buf[t.k] = complex(float64(v)*t.hann[t.k], 0)
	if t.k++; t.k < len(t.buf) {
		return
	}
	t.k = 0
	fourier.Transform(t.buf)
	for i := range t.sum {
		t.sum[i] += fourier.Power(t.buf[i])
	}
}

func (t *topper) top() float64 { return topOf(t.sum, float64(t.rate)/2) }
