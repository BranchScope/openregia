package stream

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"slices"
	"sync"
	"time"
)

// For the length of a piece of the broadcast, such as an ad, who listens from some places hears another one. Everybody's piece
// and the others begin and end with silence, and there each listener changes from one to the other: between two frames, which
// were encoded once and for all. So it costs nothing, however many they are.

// Local is a piece that is not the same for everybody.
type Local struct {
	Of       func(ear string) int                              // the version for an address, or for a pass. Below zero: that of everybody
	Sound    func(version int, kind string, kbps int) [][]byte // the frames of a version, for a kind of address: see Lazy. The last one is silent
	Versions int                                               // how many
	Long     int64                                             // samples of everybody's piece, without the silence around it
	After    int64                                             // the silence before it is not earlier than this place
	Until    int64                                             // nor later than this: then it stays the same for everybody

	mu         sync.Mutex
	quiet      int64 // samples of silence, one after the other
	from, till int64 // where the versions take the place of it. Zero: not known yet
	over       bool
	zones      map[string]int
}

const (
	silent     = 33              // the loudest a sample of silence can be: -60 dB
	silenceFor = 0.2             // how much of it there must be, in seconds
	localTail  = 0.125           // how far into the silence after it, in seconds, everybody is together again
	localKept  = 2 * time.Minute // who connects later hears a few seconds of the past too
)

// SetLocal says that one is about to begin. nil: none.
func (h *Hub) SetLocal(station uint, x *Local) {
	if x == nil {
		h.locals.Delete(station)
		return
	}
	h.locals.Store(station, x)
}

// forget lets it go, once nobody can hear it any more.
func (h *Hub) forget(station uint, x *Local) { h.locals.CompareAndDelete(station, x) }

func (m *Mount) local() *Local {
	if m.hub == nil {
		return nil
	}
	x, _ := m.hub.locals.Load(m.StationID)
	l, _ := x.(*Local)
	return l
}

// Localized tells whether who listens to this address can hear a version of their own.
func (m *Mount) Localized() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lazy != nil && (m.src == nil || m.awake)
}

// hear looks for the silence in the sound of the station, before anybody gets it.
func (x *Local) hear(c *chunk, hz Hz) (found bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.over || x.till > 0 {
		return false
	}
	at := c.begins()
	for i := 0; i+masterBlock <= len(c.data); i, at = i+masterBlock, at+1 {
		l, r := int16(binary.LittleEndian.Uint16(c.data[i:])), int16(binary.LittleEndian.Uint16(c.data[i+2:]))
		loud := l > silent || l < -silent || r > silent || r < -silent
		switch {
		case x.from > 0:
			if loud {
				x.till = at + x.Long + hz.Of(localTail)
				return true
			}
		case at < x.After:
		case at > x.Until:
			x.over = true
			return false
		case loud:
			x.quiet = 0
		default:
			if x.quiet++; x.quiet == hz.Of(silenceFor) {
				x.from = c.till
				return false
			}
		}
	}
	return false
}

// Stop brings everybody together from a place on, if they are not already.
func (x *Local) Stop(at int64) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.from == 0 {
		x.over = true
	} else if x.till == 0 || x.till > at {
		x.till = at
	}
}

// Began tells whether somebody is hearing something else, or has.
func (x *Local) Began() bool { x.mu.Lock(); defer x.mu.Unlock(); return x.from > 0 }

// Version is the one for a listener. Below zero: that of everybody.
func (x *Local) Version(ip string) int {
	if ip == "" {
		return -1
	}
	x.mu.Lock()
	v, ok := x.zones[ip]
	x.mu.Unlock()
	if ok {
		return v
	}
	v = x.Of(ip)
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.zones == nil {
		x.zones = map[string]int{}
	}
	x.zones[ip] = v
	return v
}

func (x *Local) place() (from, till int64) { x.mu.Lock(); defer x.mu.Unlock(); return x.from, x.till }

// frame is what a version has in the place of a frame. nil: the same.
func (x *Local) frame(version int, kind string, kbps int, pos int64, samples int) []byte {
	from, till := x.place()
	if from == 0 || pos < from || till > 0 && pos >= till {
		return nil
	}
	l := x.Sound(version, kind, kbps)
	if len(l) == 0 {
		return nil
	}
	return l[min(int((pos-from)/int64(samples)), len(l)-1)]
}

// instead is a piece of the sound of an address, as a version has it.
func (x *Local) instead(version int, kind string, kbps int, c *chunk) *chunk {
	from, till := x.place()
	if from == 0 || c.till == 0 || c.till <= from {
		return c
	}
	type bit struct {
		b       []byte
		samples int
	}
	var all []bit
	pos := c.till
	for b := c.data; len(b) > 0; {
		size, samples := frame(b)
		if size <= 0 {
			return c
		}
		all = append(all, bit{b[:size], samples})
		pos -= int64(samples)
		b = b[size:]
	}
	if till > 0 && pos >= till {
		return c
	}
	out := *c
	out.data = make([]byte, 0, len(c.data)+64)
	for _, f := range all {
		b := x.frame(version, kind, kbps, pos, f.samples)
		if b == nil {
			b = f.b
		}
		out.data = append(out.data, b...)
		pos += int64(f.samples)
	}
	return &out
}

// own returns what a listener hears in the place of some sound that is set aside. With mu held.
func (m *Mount) own(c *Client, l []*chunk) []*chunk {
	x := m.local()
	if x == nil || m.lazy == nil {
		return l
	}
	v := x.Version(c.ear())
	if v < 0 {
		return l
	}
	l = slices.Clone(l)
	for i := range l {
		l[i] = x.instead(v, m.lazy.Kind(), m.Bitrate, l[i])
	}
	return l
}

// Prepare encodes a version: samples like those of the master, with silence at the end.
func Prepare(ctx context.Context, format string, kbps int, hz Hz, pcm []byte) (out [][]byte, err error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	in, sound, err := Encode(ctx, format, kbps, hz)
	if err != nil {
		return nil, err
	}
	defer sound.Close()
	go func() {
		_, _ = io.Copy(in, io.MultiReader(bytes.NewReader(pcm), bytes.NewReader(make([]byte, hz.Num()*masterBlock/2))))
		in.Close()
	}()
	b, err := io.ReadAll(sound)
	if err != nil {
		return nil, err
	}
	return Split(b)
}

// Split finds the frames of a sound.
func Split(b []byte) (out [][]byte, err error) {
	for len(b) > 0 {
		size, _ := frame(b)
		if size <= 0 {
			break
		}
		out = append(out, b[:size:size])
		b = b[size:]
	}
	if len(out) == 0 {
		return nil, errors.New("no sound came out")
	}
	return out, nil
}

// ---------------------------------------------------------------- automatic quality

// bits are the frames of the versions while a piece of the automatic quality is being made.
type bits map[int][][]byte

// add puts a frame in each version: its own, or that of everybody. before are the frames that came before it.
func (v *bits) add(x *Local, versions int, kind string, kbps int, before [][]byte, b []byte, pos int64, samples int) {
	for i := range versions {
		own := x.frame(i, kind, kbps, pos, samples)
		l, ok := (*v)[i]
		if own == nil && !ok {
			continue
		}
		if !ok {
			if *v == nil {
				*v = bits{}
			}
			l = slices.Clone(before)
		}
		if own == nil {
			own = b
		}
		(*v)[i] = append(l, own)
	}
}

// of is a piece as a listener hears it, and whether it is not the same for everybody.
func (p *hlsPiece) of(ip string) (*hlsPiece, bool) {
	if p.local == nil {
		return p, false
	}
	if o := p.others[p.local.Version(ip)]; o != nil {
		return o, true
	}
	return p, true
}

// other begins the version of a piece from what everybody has of it.
func (p *hlsPiece) other(x *Local, version int) *hlsPiece {
	if p.local != x {
		p.local, p.others = x, map[int]*hlsPiece{}
	}
	o := p.others[version]
	if o == nil {
		o = &hlsPiece{number: p.number, began: p.began, bits: slices.Clone(p.bits), data: bytes.Clone(p.data)}
		p.others[version] = o
	}
	return o
}
