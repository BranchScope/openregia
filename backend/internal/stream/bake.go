package stream

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openregia/internal/audio"
	"openregia/internal/carry"
)

// What people hear while OpenRegia is replaced is encoded before it is time, as fast as the processor can.

// Tape is sound that is already known: what Lazy and HLS take their sound from when it does not come from a station.
type Tape struct {
	m     *Mount
	began int64
	at    time.Time // when its first sample is on air
}

// TapeEnd is how many bytes of silence are after a tape: they push the last frames out of the encoders.
const TapeEnd = 2 * masterRate * masterBlock

// NewTape puts some samples at a place of the broadcast. They are not copied, if there is room after them for a little silence: what
// changes in them changes in the tape. titles tells what is playing at a sample.
func NewTape(pcm []byte, hz Hz, pos int64, at time.Time, titles func(pos int64) string) *Tape {
	t := &Tape{m: &Mount{ctype: Master, pos: pos, lastData: time.Now().Add(time.Hour), src: &source{close: func() {}}}, began: pos, at: at}
	t.m.hz.Store(int64(hz))
	const step = TapeEnd / 20
	for b := range slices.Chunk(append(pcm, make([]byte, TapeEnd)...), step) {
		title := titles(t.m.pos)
		t.m.pos += int64(len(b) / masterBlock)
		t.m.ring = append(t.m.ring, &chunk{data: b, title: title, till: t.m.pos, at: t.When(t.m.pos)})
	}
	return t
}

// Hz is the rate of its samples.
func (t *Tape) Hz() Hz { return t.m.Hz() }

// When tells when a sample is on air.
func (t *Tape) When(pos int64) time.Time {
	return t.at.Add(t.Hz().Time(pos - t.began))
}

// Place is the sample that is on air at a moment.
func (t *Tape) Place(at time.Time) int64 {
	return t.began + t.Hz().Of(at.Sub(t.at).Seconds())
}

// Samples is a piece of it.
func (t *Tape) Samples(from, to int64) (out []byte) {
	for _, c := range t.m.ring {
		if b := c.begins(); c.till > from && b < to {
			out = append(out, c.data[max(from-b, 0)*masterBlock:(min(to, c.till)-b)*masterBlock]...)
		}
	}
	return out
}

// Page is a part of an Ogg stream that stands on its own.
type Page struct {
	Data []byte
	Till time.Duration // the sound up to here
}

// Pages encodes some samples as an Ogg stream. The first one is the headers.
// lead: how many samples of pcm have been heard already. Opus needs them to begin in the middle of a sound without a click, and who
// listens does not hear them again.
func Pages(ctx context.Context, format string, kbps int, hz Hz, pcm []byte, lead int) ([]Page, error) {
	codec, rate := []string{"libvorbis", "-b:a", strconv.Itoa(kbps) + "k"}, OggRate(format, hz)
	switch format {
	case "opus":
		codec = []string{"libopus", "-b:a", strconv.Itoa(kbps) + "k", "-vbr", "on"}
	case "flac":
		codec = []string{"flac"}
	}
	args := slices.Concat([]string{"-v", "error", "-f", "s16le", "-ar", hz.String(), "-ac", "2", "-i", "pipe:0", "-c:a"}, codec, []string{"-page_duration", "200000", "-f", "ogg", "pipe:1"})
	cmd := audio.Command(ctx, "ffmpeg", args...)
	cmd.Stdin = bytes.NewReader(pcm)
	b, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	out := []Page{{}}
	chain := opusChain{lead: int64(lead) * rate / int64(hz.Num())}
	for r := bytes.NewReader(b); ; {
		p, err := readPage(r)
		if err != nil {
			break
		}
		at := int64(binary.LittleEndian.Uint64(p[6:]))
		p = chain.page(p)
		if at == 0 && len(out) == 1 {
			out[0].Data = append(out[0].Data, p...)
			continue
		}
		out = append(out, Page{p, time.Duration(max(at-chain.lead, 0)) * time.Second / time.Duration(rate)})
	}
	if len(out) < 2 {
		return nil, errors.New("no sound came out")
	}
	return out, nil
}

// Raw encodes some sound in AAC for a live video, and returns each piece as it goes in there.
func Raw(ctx context.Context, rate, kbps int, hz Hz, pcm []byte) (out [][]byte, err error) {
	cmd := audio.Command(ctx, "ffmpeg", "-v", "error", "-f", "s16le", "-ar", hz.String(), "-ac", "2", "-i", "pipe:0", "-c:a", "aac", "-b:a", strconv.Itoa(kbps)+"k", "-ar", strconv.Itoa(rate), "-f", "adts", "pipe:1")
	cmd.Stdin = bytes.NewReader(pcm)
	b, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	for {
		n := frameSize(b)
		if n <= 0 || n > len(b) {
			break
		}
		head := 7
		if b[1]&1 == 0 {
			head = 9
		}
		out, b = append(out, append([]byte{0xAF, 1}, b[head:n]...)), b[n:]
	}
	if len(out) < 2 {
		return nil, errors.New("no sound came out")
	}
	return out[1:], nil // the first one is there only for the decoder to warm up
}

// Frame is one of the sound of an address.
type Frame struct {
	Data  []byte
	Pos   int64 // in the count of the master
	Last  int64 // one after its last sample
	Title string
}

// Frames encodes the tape between two places.
func (t *Tape) Frames(ctx context.Context, format string, kbps int, encode Encoder, from, to int64) (out []Frame, err error) {
	l := &Lazy{Format: format, Encode: encode, Master: func() *Mount { return t.m }}
	err = l.pour(ctx, kbps, from, func(b []byte, samples int, p place) bool {
		if p.pos >= to {
			return false
		}
		out = append(out, Frame{b, p.pos, p.pos + int64(samples), p.title})
		return true
	})
	return out, err
}

// HLSPieces are the last pieces of every quality, by name, and the number of the last one.
type HLSPieces map[string][]*hlsPiece

// Ready returns the pieces that are ready now. Empty: it is asleep.
func (h *HLS) Ready() HLSPieces {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := HLSPieces{}
	for q, l := range h.pieces {
		out[q] = slices.Clone(l)
	}
	return out
}

// Shift is how far the next piece of each quality begins from where its number says, and how many times the rate has changed.
func (h *HLS) Shift() (shift map[string]int64, turn int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return maps.Clone(h.shift), h.turn
}

// Seed gives the pieces that were made by somebody else: the next ones go on from there.
func (h *HLS) Seed(p HLSPieces, shift map[string]int64, turn int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cancel == nil && len(p) > 0 {
		h.pieces, h.shift, h.turn = p, maps.Clone(shift), turn
		for q, l := range p {
			for _, x := range l {
				x.pos, x.hz, x.turn = x.number*h.Long()+shift[q], h.Lazy.hz(), turn
			}
		}
	}
}

// Bake makes the pieces of a tape from a place to another, and everything a player asks for meanwhile. before is what it has already.
func (h *HLS) Bake(ctx context.Context, t *Tape, before HLSPieces, from, to int64, encode Encoder, began time.Time, path string) []carry.File {
	hz := t.Hz()
	long := h.frames() * 1024
	shift, turn := h.Shift()
	x := &HLS{Key: h.Key, Seconds: h.Seconds, List: h.List, Low: h.Low, Qualities: h.Qualities, end: to, turn: turn,
		Lazy: &Lazy{Format: "aac", Encode: encode, Master: func() *Mount { return t.m }}, pieces: map[string][]*hlsPiece{}, open: map[string]*hlsPiece{}, heads: map[string][]byte{}, news: make(chan struct{}), shift: map[string]int64{}, reach: map[string]int64{}}
	var wg sync.WaitGroup
	for _, q := range h.Qualities {
		first := (from-preroll*2048)/long + 1
		if l := before[q.Name]; len(l) > 0 {
			if l[len(l)-1].turn != turn { // the rate has just changed, and nothing has come yet
				continue
			}
			first = l[len(l)-1].number + 1
		} else {
			first = max(first-int64(h.List), (t.began+preroll*2048)/long+1) // as if somebody had been listening
		}
		if at := first*long + shift[q.Name]; at+long <= to {
			wg.Go(func() { x.encode(ctx, q, hz, turn, first, at) })
		}
	}
	wg.Wait()
	var out []carry.File
	file := func(name, kind string, from, until time.Time, mark int64, b []byte) {
		f := carry.File{Path: path + name, Type: kind, From: max(from.Sub(began), 0), Mark: mark, Data: b}
		if !until.IsZero() {
			if f.Until = until.Sub(began); f.Until <= 0 {
				return
			}
		}
		out = append(out, f)
	}
	const list = "application/vnd.apple.mpegurl"
	file("live.m3u8", list, began, time.Time{}, 0, h.master(false))
	h.mu.Lock()
	maps.Copy(x.heads, h.heads)
	h.mu.Unlock()
	for _, q := range h.Qualities {
		type step struct {
			at   time.Time
			mark int64
			list []byte
		}
		var steps []step
		view := &HLS{Key: h.Key, Seconds: h.Seconds, List: h.List, Low: h.Low, Lazy: x.Lazy, turn: turn, pieces: map[string][]*hlsPiece{q.Name: before[q.Name]}, open: map[string]*hlsPiece{}}
		say := func(at time.Time, mark int64) {
			if b := view.write(q.Name, false); b != nil {
				steps = append(steps, step{at, mark, b})
			}
		}
		for name, b := range x.heads {
			if strings.HasPrefix(name, q.Name+"_init") {
				file(name, "video/mp4", began, time.Time{}, 0, b)
			}
		}
		for _, p := range before[q.Name] {
			piece(q.Name, p, h.Low, func(name, kind string, _ int, b []byte) { file(name, kind, began, time.Time{}, 0, b) })
		}
		say(began, 0)
		for _, p := range x.pieces[q.Name] {
			bit := hz.Time(bitFrames * 1024)
			whole := p.began.Add(hz.Time(long))
			piece(q.Name, p, h.Low, func(name, kind string, k int, b []byte) {
				if k < 0 {
					file(name, kind, whole, time.Time{}, 0, b)
					return
				}
				at := p.began.Add(time.Duration(k+1) * bit)
				file(name, kind, at, time.Time{}, 0, b)
				if k < len(p.bits)-1 {
					view.open[q.Name] = &hlsPiece{number: p.number, began: p.began, hz: p.hz, turn: p.turn, bits: p.bits[:k+1]}
					say(at, p.number*1000+int64(k))
				}
			})
			delete(view.open, q.Name)
			view.pieces[q.Name] = append(view.pieces[q.Name], p)
			say(whole, p.number*1000+999)
		}
		for i, s := range steps {
			until := time.Time{}
			if i+1 < len(steps) {
				until = steps[i+1].at
			}
			file(q.Name+".m3u8", list, s.at, until, s.mark, s.list)
		}
	}
	return out
}

// piece names everything a piece is made of. The number of a bit is below zero for the whole piece.
func piece(quality string, p *hlsPiece, low bool, each func(name, kind string, bit int, b []byte)) {
	if !low {
		each(fmt.Sprintf("%s_%d.aac", quality, p.number), "audio/aac", -1, p.data)
		return
	}
	for i, b := range p.bits {
		each(fmt.Sprintf("%s_%d.%d.m4s", quality, p.number, i), "video/iso.segment", i, b)
	}
	each(fmt.Sprintf("%s_%d.m4s", quality, p.number), "video/iso.segment", -1, p.data)
}

// Pieces finds in what was baked the pieces that are ready at a moment: what Seed needs.
func (h *HLS) Pieces(files []carry.File, path string, began, now time.Time) HLSPieces {
	out := HLSPieces{}
	byName := map[string]*hlsPiece{}
	bits := int(h.frames() / bitFrames)
	long := h.Lazy.hz().Time(h.frames() * 1024)
	var known time.Time // when the piece number zero would have begun
	for i := range files {
		f := &files[i]
		name, ok := strings.CutPrefix(f.Path, path)
		if !ok || strings.HasSuffix(name, ".m3u8") || strings.Contains(name, "_init") || began.Add(f.From).After(now) {
			continue
		}
		base, ext, _ := strings.Cut(name, ".")
		i := strings.LastIndex(base, "_")
		if i < 0 {
			continue
		}
		p := byName[base]
		if p == nil {
			p = &hlsPiece{}
			_, _ = fmt.Sscan(base[i+1:], &p.number)
			byName[base] = p
		}
		k := 0
		if n, _ := fmt.Sscanf(ext, "%d.m4s", &k); n == 1 && h.Low {
			if p.bits == nil {
				p.bits = make([][]byte, bits)
			}
			if k < bits {
				p.bits[k] = f.Data
			}
			continue
		}
		p.data = f.Data
		if f.From > 0 && known.IsZero() {
			known = began.Add(f.From).Add(-time.Duration(p.number+1) * long)
		}
		out[base[:i]] = append(out[base[:i]], p)
	}
	for _, l := range out {
		for _, p := range l {
			p.began = known.Add(time.Duration(p.number) * long)
		}
	}
	return out
}
