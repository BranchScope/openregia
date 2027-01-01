package stream

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"slices"
	"strconv"
	"sync"
	"time"

	"openregia/internal/audio"
)

// To go on from a sound with another copy of the same one, one has to know where it is in the copy, to the sample.

// mono makes one side of two, and keeps a sample every step, each the mean of those it stands for.
func mono(pcm []byte, step int) []float32 {
	out := make([]float32, len(pcm)/masterBlock/step)
	for i := range out {
		sum := 0
		for k := i * step * masterBlock; k < (i+1)*step*masterBlock; k += 2 {
			sum += int(int16(binary.LittleEndian.Uint16(pcm[k:])))
		}
		out[i] = float32(sum) / float32(2*step)
	}
	return out
}

// best slides a piece of sound over a longer one, from a place to another, and returns where they are most alike: from -1 to 1.
func best(x, in []float32, from, to int, near func(at int) float64) (at int, alike float64) {
	from, to = max(from, 0), min(to, len(in)-len(x))
	var ex, e float64
	for _, v := range x {
		ex += float64(v) * float64(v)
	}
	top := math.Inf(-1)
	for i := from; i <= to; i++ {
		if i == from {
			for _, v := range in[i : i+len(x)] {
				e += float64(v) * float64(v)
			}
		} else {
			e += float64(in[i+len(x)-1])*float64(in[i+len(x)-1]) - float64(in[i-1])*float64(in[i-1])
		}
		var s float32
		y := in[i : i+len(x)]
		for k, v := range x {
			s += v * y[k]
		}
		c := float64(s) / math.Sqrt(max(ex*e, 1))
		if w := c * near(i); w > top {
			top, at, alike = w, i, c
		}
	}
	return at, alike
}

// Locate finds a piece of sound in another, near a place: both in samples. Music repeats itself, so between two places that sound
// the same the nearest wins. alike goes from -1 to 1: below 0.5 it is not there.
func Locate(x, in []byte, near, within int) (at int, alike float64) {
	const step = 16
	from := max(near-within, 0) / step * step
	part := in[min(from*masterBlock, len(in)):min(max(near+within+len(x)/masterBlock, 0)*masterBlock, len(in))]
	a, b := mono(x, step), mono(part, step)
	if len(a) == 0 || len(b) < len(a) {
		return 0, 0
	}
	rough, _ := best(a, b, 0, len(b), func(i int) float64 { return 1 - 0.03*math.Abs(float64(from+i*step-near))/masterRate })
	// Then to the sample, with the second of it that is loudest.
	fine, size := 0, min(masterRate, len(x)/masterBlock)
	loud := -1.0
	for i := 0; i+size <= len(x)/masterBlock; i += size / 2 {
		e := 0.0
		for _, v := range mono(x[i*masterBlock:(i+size)*masterBlock], 8) {
			e += float64(v) * float64(v)
		}
		if e > loud {
			loud, fine = e, i
		}
	}
	y, whole := mono(x[fine*masterBlock:(fine+size)*masterBlock], 1), mono(part, 1)
	i, alike := best(y, whole, rough*step+fine-3*step, rough*step+fine+3*step, func(int) float64 { return 1 })
	return from + i - fine, alike
}

// Decode turns a piece of a stream into samples like those of the master. The frames that depend on others that are
// missing may not be there: what counts is where it ends.
func Decode(ctx context.Context, format string, b []byte) ([]byte, error) {
	kind := "aac"
	switch {
	case format == "mp3":
		kind = "mp3"
	case LazyFormats[format] == "":
		kind = "ogg"
	}
	cmd := audio.Command(ctx, "ffmpeg", "-v", "fatal", "-f", kind, "-i", "pipe:0", "-f", "s16le", "-ar", strconv.Itoa(masterRate), "-ac", "2", "pipe:1")
	cmd.Stdin = bytes.NewReader(b)
	return cmd.Output()
}

// Tail is the end of an Ogg stream, with its headers, so that it can be opened. Its pages say how many samples come before their
// end, counted from the beginning of the track: last is that of the last one.
func (w *Watch) Tail(rate int64, most time.Duration) (b []byte, serial uint32, last int64) {
	w.m.mu.Lock()
	data, head := w.data[:len(w.data):len(w.data)], w.m.head
	w.m.mu.Unlock()
	type page struct {
		data   []byte
		serial uint32
		pos    int64
	}
	var all []page
	for r := bytes.NewReader(data); ; {
		p, err := readPage(r)
		if err != nil {
			break
		}
		all = append(all, page{p, binary.LittleEndian.Uint32(p[14:]), int64(binary.LittleEndian.Uint64(p[6:]))})
	}
	if len(all) == 0 || len(head) < 27 {
		return nil, 0, 0
	}
	end := all[len(all)-1]
	if end.serial != binary.LittleEndian.Uint32(head[14:]) || end.pos <= 0 {
		return nil, 0, 0
	}
	from := len(all) - 1
	for from > 0 && all[from-1].serial == end.serial && end.pos-all[from-1].pos < int64(most.Seconds()*float64(rate)) {
		from--
	}
	b = slices.Clone(head)
	for _, p := range all[from:] {
		b = append(b, p.data...)
	}
	return b, end.serial, end.pos
}

// OggRate is how many samples a second the pages count.
func OggRate(format string) int64 {
	if format == "opus" {
		return 48000
	}
	return masterRate
}

var delays sync.Map // format and bitrate -> how many samples late a decoder gives back what the encoder got

// Delay measures it, once for each encoder. It uses a whistle that rises: in what is on air there can be a silence just now.
func Delay(ctx context.Context, format string, kbps int, encode Encoder) (int, error) {
	key := format + strconv.Itoa(kbps)
	if v, ok := delays.Load(key); ok {
		return v.(int), nil
	}
	t := whistle((preroll*2048)/masterRate + 9)
	from := t.began + preroll*2048 + masterRate
	fs, err := t.Frames(ctx, format, kbps, encode, from, from+6*masterRate)
	if err != nil || len(fs) == 0 {
		return 0, errors.Join(err, errors.New("no frames"))
	}
	end, alike, err := t.End(ctx, format, join(fs), fs[len(fs)-1].Last)
	if err != nil {
		return 0, err
	}
	if alike < 0.8 {
		return 0, errors.New("the encoder changes the sound too much to find it again")
	}
	d := int(fs[len(fs)-1].Last - end)
	delays.Store(key, d)
	return d, nil
}

func whistle(seconds int) *Tape {
	b := make([]byte, 0, seconds*masterRate*masterBlock)
	for i := range seconds * masterRate {
		t := float64(i) / masterRate
		v := uint16(int16(11000 * math.Sin(2*math.Pi*(300*t+20*t*t))))
		b = binary.LittleEndian.AppendUint16(binary.LittleEndian.AppendUint16(b, v), v)
	}
	return NewTape(b, 0, time.Now(), func(int64) string { return "" })
}

func join(fs []Frame) (b []byte) {
	for _, f := range fs {
		b = append(b, f.Data...)
	}
	return b
}

// End tells up to which place of the tape one hears, decoding a piece of a stream. near is about where.
func (t *Tape) End(ctx context.Context, format string, b []byte, near int64) (end int64, alike float64, err error) {
	pcm, err := Decode(ctx, format, b)
	if err != nil {
		return 0, 0, err
	}
	const most = 3 * masterRate * masterBlock
	if len(pcm) < masterRate*masterBlock {
		return 0, 0, errors.New("there is not enough of it")
	}
	pcm = pcm[max(len(pcm)-most, 0)/masterBlock*masterBlock:]
	n := int64(len(pcm) / masterBlock)
	at, alike := t.find(pcm, near-n, 2*masterRate)
	return at + n, alike, nil
}

// find is Locate in the count of the master.
func (t *Tape) find(pcm []byte, near int64, within int) (int64, float64) {
	from := near - int64(within)
	var in []byte
	start := int64(-1)
	for _, c := range t.m.ring {
		if c.till > from && c.begins() < near+int64(within+len(pcm)/masterBlock) {
			if start < 0 {
				start = c.begins()
			}
			in = append(in, c.data...)
		}
	}
	at, alike := Locate(pcm, in, int(near-start), within)
	return start + int64(at), alike
}

// Collect keeps the sound of the master from now on, for a while.
type Collect struct {
	mu   sync.Mutex
	pcm  []byte
	from int64
	last *chunk
	stop func()
}

func (m *Mount) Collect() *Collect {
	sound, stop := m.follow(0)
	c := &Collect{stop: stop}
	go func() {
		for x := range sound {
			c.mu.Lock()
			if c.last == nil {
				c.from = x.begins()
			}
			c.pcm, c.last = append(c.pcm, x.data...), x
			c.mu.Unlock()
		}
	}()
	return c
}

func (c *Collect) Stop() { c.stop() }

// Now returns what it has, the place where it begins, and that of the last sample with the moment it arrived.
func (c *Collect) Now() (pcm []byte, from, till int64, at int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.last == nil {
		return nil, 0, 0, 0
	}
	return c.pcm[:len(c.pcm):len(c.pcm)], c.from, c.last.till, c.last.at.UnixNano()
}
