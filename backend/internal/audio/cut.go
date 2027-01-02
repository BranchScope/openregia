package audio

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os/exec"
	"slices"
	"strconv"

	"openregia/internal/i18n"
)

// Cut is a piece to take out, from a second to another.
type Cut [2]float64

const (
	melt     = 0.015 // seconds in which the two sides of a cut fade into each other
	nudge    = 0.12  // how far an edge may move to find a quieter point
	loudness = 100   // measures of the sound per second, to find it
)

// Loudness is how many measures a second Loud gives.
const Loudness = loudness

// Loud measures how loud a file is, for the whole of it: each measure goes from 0 to 32768.
func Loud(ctx context.Context, src string) ([]float32, error) {
	return loudAt(ctx, src, func(float64) {})
}

// TidyCuts puts the pieces in order and joins those that touch. What is not a piece of the recording disappears.
func TidyCuts(cuts []Cut, length float64) []Cut {
	out := []Cut{}
	for _, c := range cuts {
		a, b := max(c[0], 0), min(c[1], length)
		if b-a >= 0.02 && !math.IsNaN(a+b) {
			out = append(out, Cut{a, b})
		}
	}
	slices.SortFunc(out, func(x, y Cut) int { return int(math.Copysign(1, x[0]-y[0])) })
	n := 0
	for i, c := range out {
		if i > 0 && c[0] <= out[n-1][1]+0.02 {
			out[n-1][1] = max(out[n-1][1], c[1])
			continue
		}
		out[n] = c
		n++
	}
	return out[:n]
}

// TakeOut writes a copy of a recording without some pieces, in the format it has. Each edge moves a little, to the quietest point
// around it, and the two sides fade into each other: nobody hears where the cut is.
func TakeOut(ctx context.Context, src, dst string, cuts []Cut, progress func(float64)) error {
	f, err := ProbeFormat(src)
	if err != nil {
		return err
	}
	return takeOut(ctx, src, dst, nil, f, f.Encoder(), cuts, progress)
}

// Extract writes a stretch of a recording for everybody, in MP3, without some pieces of it: their seconds are those of the stretch.
func Extract(ctx context.Context, src, dst string, of Cut, cuts []Cut, progress func(float64)) error {
	f, err := ProbeFormat(src)
	if err != nil {
		return err
	}
	kbps := 128
	if f.Channels == 1 {
		kbps = 80
	}
	codec, _, _ := Codec("mp3", kbps)
	return takeOut(ctx, src, dst, []string{"-ss", strconv.FormatFloat(of[0], 'f', 3, 64), "-t", strconv.FormatFloat(of[1]-of[0], 'f', 3, 64)}, f, codec, cuts, progress)
}

// takeOut does it. of says to ffmpeg where to begin and where to end.
func takeOut(ctx context.Context, src, dst string, of []string, f *Format, codec []string, cuts []Cut, progress func(float64)) error {
	loud, err := loudAt(ctx, src, func(p float64) { progress(p * 0.2) }, of...)
	if err != nil {
		return err
	}
	length := float64(len(loud)) / loudness
	cuts = TidyCuts(cuts, length)
	for i := range cuts {
		cuts[i][0], cuts[i][1] = quietest(loud, cuts[i][0]), quietest(loud, cuts[i][1])
	}
	cuts = TidyCuts(cuts, length)
	left := length
	for _, c := range cuts {
		left -= c[1] - c[0]
	}
	if left < 1 {
		return i18n.Err("nothing_would_be_left")
	}
	rate, ch := min(max(f.Rate, 8000), 48000), min(max(f.Channels, 1), 2)
	in := quietly(ctx, "ffmpeg", slices.Concat([]string{"-v", "error"}, of, In(src), []string{"-vn", "-ar", strconv.Itoa(rate), "-ac", strconv.Itoa(ch), "-f", "s16le", "pipe:1"})...)
	r, err := in.StdoutPipe()
	if err != nil {
		return err
	}
	out := quietly(ctx, "ffmpeg", slices.Concat([]string{"-v", "error", "-y", "-f", "s16le", "-ar", strconv.Itoa(rate), "-ac", strconv.Itoa(ch), "-i", "pipe:0"}, codec, []string{arg(dst)})...)
	w, err := out.StdinPipe()
	if err != nil {
		return err
	}
	if err := out.Start(); err != nil {
		return err
	}
	if err := in.Start(); err != nil {
		w.Close()
		return errors.Join(err, out.Wait())
	}
	err = splice(bufio.NewReaderSize(r, 1<<18), bufio.NewWriterSize(w, 1<<18), cuts, rate, ch, func(sec float64) { progress(0.2 + 0.8*sec/length) })
	w.Close()
	if err != nil {
		_ = in.Process.Kill()
	}
	return errors.Join(err, in.Wait(), out.Wait())
}

// Encoder is what ffmpeg needs to write a copy in the same format.
func (f *Format) Encoder() []string { args, _, _ := Codec(f.live(), f.kbps()); return args }

// live is the name of the format for Codec.
func (f *Format) live() string {
	switch f.Codec {
	case "aac", "opus", "flac":
		return f.Codec
	case "vorbis":
		return "ogg"
	}
	return "mp3"
}

// Ext is the extension of what TakeOut writes.
func (f *Format) Ext() string { _, ext, _ := Codec(f.live(), 128); return ext }

// kbps is a little more than the original had: a second encoding always loses something.
func (f *Format) kbps() int { return min(max(f.Kbps*5/4, 128), 320) }

// loudAt measures how loud a file is, a hundred times a second.
func loudAt(ctx context.Context, src string, progress func(float64), of ...string) ([]float32, error) {
	const rate = 8000
	total := 0.
	if inf, err := Probe(src); err == nil {
		total = inf.Duration
	}
	cmd := quietly(ctx, "ffmpeg", slices.Concat([]string{"-v", "error"}, of, In(src), []string{"-vn", "-ar", strconv.Itoa(rate), "-ac", "1", "-f", "s16le", "pipe:1"})...)
	r, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	var out []float32
	b, in := make([]byte, rate/loudness*2), bufio.NewReaderSize(r, 1<<16)
	for {
		if _, err := io.ReadFull(in, b); err != nil {
			break
		}
		e := 0.
		for i := 0; i < len(b); i += 2 {
			v := float64(int16(binary.LittleEndian.Uint16(b[i:])))
			e += v * v
		}
		out = append(out, float32(math.Sqrt(e/float64(len(b)/2))))
		if len(out)%6000 == 0 && total > 0 {
			progress(min(1, float64(len(out))/loudness/total))
		}
	}
	if err := cmd.Wait(); err != nil {
		var x *exec.ExitError
		if !errors.As(err, &x) || len(out) == 0 {
			return nil, err
		}
	}
	if len(out) == 0 {
		return nil, i18n.Err("the_file_has_no_audio")
	}
	return out, nil
}

// quietest moves a point to where it is quieter, if there is such a place close by. Between two that are alike, the closer one.
func quietest(loud []float32, at float64) float64 {
	i := int(at * loudness)
	if i <= 0 || i >= len(loud)-1 {
		return at
	}
	best, score := at, math.Inf(1)
	for j := max(i-int(nudge*loudness), 1); j <= min(i+int(nudge*loudness), len(loud)-2); j++ {
		around := float64(loud[j-1]+loud[j]+loud[j+1]) / 3
		if s := around + 20 + math.Abs(float64(j-i))*around*0.02; s < score {
			best, score = float64(j)/loudness, s
		}
	}
	return best
}

// splice copies samples of 16 bits, without the pieces.
func splice(r *bufio.Reader, w *bufio.Writer, cuts []Cut, rate, ch int, progress func(float64)) error {
	size := 2 * ch // of a frame
	frames := func(sec float64) int64 { return int64(math.Round(sec * float64(rate))) }
	pos := int64(0)
	copyTo := func(end int64) error {
		for pos < end {
			n := min(end-pos, int64(rate*10))
			if _, err := io.CopyN(w, r, n*int64(size)); err != nil {
				return err
			}
			pos += n
			progress(float64(pos) / float64(rate))
		}
		return nil
	}
	short := func(err error) error { // it ends a little sooner than it said
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return w.Flush()
		}
		return err
	}
	for _, c := range cuts {
		a, b := frames(c[0]), frames(c[1])
		if err := copyTo(a); err != nil {
			return short(err)
		}
		n := min(frames(melt), b-a)
		tail := make([]byte, n*int64(size))
		if _, err := io.ReadFull(r, tail); err != nil {
			return short(err)
		}
		if _, err := io.CopyN(io.Discard, r, (b-a-n)*int64(size)); err != nil {
			fade(tail, nil, ch)
			_, _ = w.Write(tail)
			return short(err)
		}
		pos = b
		head := make([]byte, len(tail))
		k, err := io.ReadFull(r, head)
		pos += int64(k / size)
		fade(tail, head[:k], ch)
		if _, werr := w.Write(tail); werr != nil {
			return werr
		}
		if err != nil {
			return short(err)
		}
	}
	if err := copyTo(math.MaxInt64); err != nil {
		return short(err)
	}
	return nil
}

// fade melts what comes before into what comes after.
func fade(before, after []byte, ch int) {
	n := len(before) / 2 / ch
	for i := range n {
		k := (float64(i) + 0.5) / float64(n)
		for c := range ch {
			at := (i*ch + c) * 2
			v := float64(int16(binary.LittleEndian.Uint16(before[at:]))) * math.Cos(k*math.Pi/2)
			if at+2 <= len(after) {
				v += float64(int16(binary.LittleEndian.Uint16(after[at:]))) * math.Sin(k*math.Pi/2)
			}
			binary.LittleEndian.PutUint16(before[at:], uint16(int16(max(-32768, min(32767, v)))))
		}
	}
}

func (c Cut) String() string { return fmt.Sprintf("%.2f-%.2f", c[0], c[1]) }

// Play writes a piece of a file somewhere, and tells how many bytes: 16 bits, in stereo, hz a second.
func Play(ctx context.Context, p string, hz int, from, long float64, w io.Writer) (int64, error) {
	cmd := Command(ctx, "ffmpeg", slices.Concat([]string{"-v", "error", "-ss", strconv.FormatFloat(from, 'f', 3, 64), "-t", strconv.FormatFloat(long, 'f', 3, 64)}, In(p), []string{"-vn", "-ar", strconv.Itoa(hz), "-ac", "2", "-f", "s16le", "pipe:1"})...)
	out, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(w, out)
	out.Close()
	return n, errors.Join(err, cmd.Wait())
}

// Samples gives a piece of a file as it goes on air: 16 bits, in stereo, hz a second. Somebody is waiting for it.
func Samples(ctx context.Context, p string, hz int, from, long float64) ([]byte, error) {
	var b bytes.Buffer
	_, err := Play(ctx, p, hz, from, long, &b)
	return b.Bytes(), err
}
