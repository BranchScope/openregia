// Package clean makes the recording of a show sound better: no hiss, less room, every voice as loud as the others, the music lower
// under who talks. It works on files, in more than one pass: to decide what to do at a moment it knows what comes after.
//
// With the voices one by one, each is cleaned on its own and put back in the place of the one in the recording. Without them there is
// only the recording, where everything is already mixed: then it does less, so as not to do harm.
package clean

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"

	"openregia/internal/audio"
	"openregia/internal/fourier"
)

const (
	rate = 44100
	size = 2048 // samples looked at together
	hop  = size / 2
	bins = size/2 + 1

	speech = -20.0 // dB: how loud a voice is made, before the whole is brought to its loudness
	music  = -22.0 // dB: how loud music is made when it is alone
	under  = 16.0  // dB: how much lower than a voice the music stays
)

// Job is a recording to clean. Files are on this disk.
type Job struct {
	Mix     string   `json:"mix"`
	Voices  []string `json:"voices"`
	Length  float64  `json:"length"` // seconds
	Out     string   `json:"out"`
	Encoder []string `json:"encoder"` // how to write it, for ffmpeg
	Dir     string   `json:"dir"`     // for what is needed in the meantime
}

// Report is what was done.
type Report struct {
	Way    string  `json:"way"`    // voices or mix
	Used   int     `json:"used"`   // voices that were found in the recording
	Talk   float64 `json:"talk"`   // seconds of talk that were worked on
	Ducked float64 `json:"ducked"` // dB: how much the music was lowered under who talks, on average
}

// Run does it. said is called with the progress, from 0 to 1.
func Run(ctx context.Context, j Job, said func(float64)) (r Report, err error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	n := int(j.Length * rate / hop)
	if n < 100 {
		return r, errors.New("too short")
	}
	said(0)
	var vs []*voice
	if len(j.Voices) > 0 {
		if vs, err = find(ctx, j, n, func(p float64) { said(p * 0.3) }); err != nil {
			return r, err
		}
	}
	r.Way, r.Used = "voices", len(vs)
	if len(vs) == 0 {
		r.Way = "mix"
	}
	p, err := survey(ctx, j, vs, n, func(p float64) { said(0.3 + p*0.3) })
	if err != nil {
		return r, err
	}
	r.Talk, r.Ducked = p.decide(vs)
	if err := render(ctx, j, vs, p, func(p float64) { said(0.6 + p*0.3) }); err != nil {
		return r, err
	}
	_, err = finish(ctx, j, "")
	return r, err
}

// stream is a file decoded as it goes: samples can be taken again for a while after they have been read.
type stream struct {
	r    *bufio.Reader
	cmd  *exec.Cmd
	ch   int
	from int // the first sample in buf
	buf  []float32
	over bool
	raw  []byte
}

// ffmpeg runs it so that it ends with us.
func ffmpeg(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "ffmpeg", append([]string{"-nostdin", "-hide_banner", "-v", "error"}, args...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	return cmd
}

func open(ctx context.Context, file string, ch int) (*stream, error) {
	cmd := ffmpeg(ctx, slices.Concat(audio.In(file), []string{"-vn", "-ac", strconv.Itoa(ch), "-ar", strconv.Itoa(rate), "-f", "f32le", "-"})...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &stream{r: bufio.NewReaderSize(out, 1<<18), cmd: cmd, ch: ch, raw: make([]byte, 4*ch*hop*8)}, nil
}

// frame gives the samples around a moment, windowed: the first channel in the real part, the second in the imaginary one.
func (s *stream) frame(at int, win []float64, to []complex128) {
	for !s.over && s.from+len(s.buf)/s.ch < at+size {
		n, err := io.ReadFull(s.r, s.raw)
		for i := 0; i+4 <= n; i += 4 {
			s.buf = append(s.buf, math.Float32frombits(binary.LittleEndian.Uint32(s.raw[i:])))
		}
		s.over = err != nil
		if old := min(at-3*rate-s.from, len(s.buf)/s.ch); old > rate { // the delay of a voice may step back a little
			s.buf, s.from = s.buf[:copy(s.buf, s.buf[old*s.ch:])], s.from+old
		}
	}
	for i := range to {
		k := (at + i - s.from) * s.ch
		if k < 0 || k+s.ch > len(s.buf) {
			to[i] = 0
			continue
		}
		im := 0.0
		if s.ch == 2 {
			im = float64(s.buf[k+1])
		}
		to[i] = complex(float64(s.buf[k])*win[i], im*win[i])
	}
}

func (s *stream) close() { s.cmd.Process.Kill(); s.cmd.Wait() }

// window is the one that added to itself half a length later gives one, when it is used twice.
func window() []float64 {
	w := fourier.Hann(size)
	for i := range w {
		w[i] = math.Sqrt(w[i])
	}
	return w
}

// The bins are put together in bands, narrow at the bottom and wide at the top, as people hear them.
var bands, bandOf, weight = func() (from []int, of []int, w []float64) {
	of, w = make([]int, bins), make([]float64, bins)
	for i, next := 0, 0.0; i < bins; i++ {
		if float64(i) >= next {
			from = append(from, i)
			next = float64(i) + max(2, float64(i)*0.12)
		}
		of[i] = len(from) - 1
		hz := float64(i) * rate / size
		w[i] = (1 + 1.5*hz*hz/(hz*hz+1700*1700)) * math.Pow(hz*hz/(hz*hz+60*60), 2) / (size * size / 4) // as loud as it seems, more or less as in BS.1770
	}
	return append(from, bins), of, w
}()

func dB(p float64) float64  { return 10 * math.Log10(p+1e-12) }
func amp(d float64) float64 { return math.Pow(10, d/20) }

// writer encodes what is made.
type writer struct {
	cmd  *exec.Cmd
	w    *bufio.Writer
	in   io.Closer
	errs *os.File
}

func create(ctx context.Context, file, errs string) (*writer, error) {
	cmd := ffmpeg(ctx, "-y", "-f", "f32le", "-ar", strconv.Itoa(rate), "-ac", "2", "-i", "-", "-c:a", "flac", "-compression_level", "2", "file:"+file)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	e, err := os.Create(errs)
	if err != nil {
		return nil, err
	}
	cmd.Stderr = e
	return &writer{cmd, bufio.NewWriterSize(in, 1<<18), in, e}, cmd.Start()
}

func (w *writer) put(l, r float64) {
	var b [8]byte
	binary.LittleEndian.PutUint32(b[:], math.Float32bits(float32(l)))
	binary.LittleEndian.PutUint32(b[4:], math.Float32bits(float32(r)))
	w.w.Write(b[:])
}

func (w *writer) close() error {
	err := errors.Join(w.w.Flush(), w.in.Close(), w.cmd.Wait())
	w.errs.Close()
	if err != nil {
		b, _ := os.ReadFile(w.errs.Name())
		return fmt.Errorf("%w: %.300s", err, b)
	}
	return nil
}

// small is a copy of a file good for finding things: mono, 11025 samples a second, without the lowest notes.
type small struct {
	f   *os.File
	len int
}

const smallRate = 11025

func shrink(ctx context.Context, file, dir string) (*small, error) {
	f, err := os.CreateTemp(dir, "small-*")
	if err != nil {
		return nil, err
	}
	cmd := ffmpeg(ctx, slices.Concat(audio.In(file), []string{"-vn", "-ac", "1", "-ar", strconv.Itoa(smallRate), "-af", "highpass=f=150", "-f", "s16le", "-"})...)
	cmd.Stdout = f
	if err := cmd.Run(); err != nil {
		f.Close()
		return nil, fmt.Errorf("%s: %w", filepath.Base(file), err)
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	return &small{f, int(fi.Size() / 2)}, nil
}

func (s *small) read(at int, to []float64) {
	b := make([]byte, len(to)*2)
	skip := 0
	if at < 0 {
		skip = min(-at, len(to))
	}
	n, _ := s.f.ReadAt(b[skip*2:], int64(at+skip)*2)
	clear(b[skip*2+n:])
	for i := range to {
		to[i] = float64(int16(binary.LittleEndian.Uint16(b[i*2:]))) / 32768
	}
}

func (s *small) close() { s.f.Close(); os.Remove(s.f.Name()) }

// at is the value below which a share of a list stays.
func share(l []float64, of float64) float64 {
	if len(l) == 0 {
		return 0
	}
	l = slices.Sorted(slices.Values(l))
	return l[min(int(of*float64(len(l))), len(l)-1)]
}
