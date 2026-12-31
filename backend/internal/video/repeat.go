package video

import (
	"encoding/binary"
	"math"
	"sync"

	"openregia/internal/flv"
)

// The picture of a card changes 15 times per second, and the platforms want 30: half of them, at any speed. Encoding each one twice would cost as
// much as encoding two of them, so the encoder receives only those that changed. In between goes a picture written here,
// which says "the same as before" for every square of the image: a few bytes, and no work for anybody.

// repeats knows which pictures the encoder did not receive, and puts them back in the stream that comes out of it.
type repeats struct {
	fps     int
	mu      sync.Mutex
	missing map[int64]bool // by their number

	begun bool
	base  int64  // the time of picture 0, in milliseconds
	next  []byte // a repeated picture, waiting for its turn
	at    int64  // its time
	h264  h264
}

// h264 is what must be known of a stream to add a picture to it.
type h264 struct {
	ok      bool
	numBits int // of the number that every picture has
	squares int
	quality int  // the one a picture starts from
	weights bool // pictures may get lighter or darker
	filter  bool // it can be turned off
}

func (r *repeats) skip(n int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.missing == nil {
		r.missing = map[int64]bool{}
	}
	r.missing[n] = true
}

func (r *repeats) skipped(n int64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	was := r.missing[n]
	delete(r.missing, n)
	return was
}

func tagTime(tag []byte) int64 {
	return int64(binary.BigEndian.Uint32([]byte{tag[7], tag[4], tag[5], tag[6]}))
}

// pass hands over a piece of the stream, and the repeated pictures that go before it.
func (r *repeats) pass(tag flv.Tag, out func(flv.Tag)) {
	picture := tag.Kind() == flv.Picture && len(tag) > 11+5+4
	if picture && tag[12] == 0 {
		r.h264 = readSetup(tag[16 : len(tag)-4])
		out(tag)
		return
	}
	at := tagTime(tag)
	if r.next != nil && (picture || at >= r.at) {
		out(r.next)
		r.next = nil
	}
	out(tag)
	if !picture || tag[12] != 1 {
		return
	}
	if !r.begun {
		r.begun, r.base = true, at
	}
	fps := float64(r.fps)
	n := int64(math.Round(float64(at-r.base)*fps/1000)) + 1
	if !r.skipped(n) || !r.h264.ok {
		return
	}
	if p := r.h264.repeat(tag[16 : len(tag)-4]); p != nil {
		r.at = r.base + int64(math.Round(float64(n)*1000/fps))
		r.next = newTag(0x27, 1, r.at, p)
	}
}

// newTag writes a picture as FLV wants it.
func newTag(kind, packet byte, at int64, data []byte) []byte {
	n := 5 + len(data)
	b := make([]byte, 0, 11+n+4)
	b = append(b, flv.Picture, byte(n>>16), byte(n>>8), byte(n), byte(at>>16), byte(at>>8), byte(at), byte(at>>24), 0, 0, 0)
	b = append(b, kind, packet, 0, 0, 0)
	b = append(b, data...)
	return binary.BigEndian.AppendUint32(b, uint32(11+n))
}

// readSetup reads the description of a stream. Anything that the encoder does not do today makes it give up.
func readSetup(b []byte) (h h264) {
	defer func() {
		if recover() != nil { // it ends before it should
			h = h264{}
		}
	}()
	if b[0] != 1 || b[4]&3 != 3 || b[5]&31 != 1 {
		return h
	}
	n := int(b[6])<<8 | int(b[7])
	sps := &bits{b: plain(b[9 : 8+n])}
	b = b[8+n:]
	if b[0] != 1 {
		return h
	}
	n = int(b[1])<<8 | int(b[2])
	pps := &bits{b: plain(b[4 : 3+n])}

	profile := sps.u(8)
	sps.u(16)
	sps.ue()
	if profile == 100 {
		colors, _, _ := sps.ue(), sps.ue(), sps.ue()
		if sps.u(1); colors != 1 || sps.u(1) != 0 {
			return h
		}
	} else if profile != 77 {
		return h
	}
	h.numBits = sps.ue() + 4
	if sps.ue() != 2 { // they are shown as they come
		return h
	}
	sps.ue()
	sps.u(1)
	h.squares = (sps.ue() + 1) * (sps.ue() + 1)
	whole := sps.u(1) == 1

	if pps.ue() != 0 || pps.ue() != 0 || pps.u(1) != 1 { // arithmetic coding
		return h
	}
	pps.u(1)
	groups := pps.ue()
	pps.ue()
	pps.ue()
	h.weights = pps.u(1) == 1
	pps.u(2)
	h.quality = 26 + pps.se()
	pps.se()
	pps.se()
	h.filter = pps.u(1) == 1
	pps.u(1)
	h.ok = whole && groups == 0 && pps.u(1) == 0
	return h
}

// unlikely is how much of the range goes to "this square is different", for each step of confidence from the 42nd on.
var unlikely = [...][4]int{{16, 20, 23, 27}, {15, 19, 22, 25}, {14, 18, 21, 24}, {14, 17, 20, 23}, {13, 16, 19, 22}, {12, 15, 18, 21}, {12, 14, 17, 20}, {11, 14, 16, 19}, {11, 13, 15, 18}, {10, 12, 15, 17}, {10, 12, 14, 16},
	{9, 11, 13, 15}, {9, 11, 12, 14}, {8, 10, 12, 14}, {8, 9, 11, 13}, {7, 9, 11, 12}, {7, 9, 10, 12}, {7, 8, 10, 11}, {6, 8, 9, 11}, {6, 7, 9, 10}, {6, 7, 8, 9}}

// repeat writes the picture after this one, the same as this one.
func (h *h264) repeat(b []byte) (out []byte) {
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()
	for len(b) > 4 {
		n := int(binary.BigEndian.Uint32(b))
		unit := b[4 : 4+n]
		b = b[4+n:]
		if kind := unit[0] & 31; kind != 1 && kind != 5 {
			continue
		}
		r := &bits{b: plain(unit[1:min(len(unit), 24)])}
		r.ue()
		r.ue()
		r.ue()
		num := r.u(h.numBits)
		w := &pen{}
		w.ue(0) // from the first square
		w.ue(5) // it looks back
		w.ue(0)
		w.u((num+1)&(1<<h.numBits-1), h.numBits)
		w.u(1, 1) // to one picture only
		w.ue(0)
		w.u(0, 1)
		if h.weights { // as bright as it is
			w.ue(0)
			w.ue(0)
			w.u(0, 2)
		}
		w.ue(0)
		w.ue(max(0, 2*(51-h.quality)-1)) // the worst quality is where "the same as before" is the most likely
		if h.filter {
			w.ue(1) // no filter
		}
		for w.n&7 != 0 {
			w.u(1, 1)
		}
		w.same(h.squares)
		p := w.end(0x01) // nobody looks back at it
		return append(binary.BigEndian.AppendUint32(nil, uint32(len(p))), p...)
	}
	return nil
}

// same writes "as before" for so many squares, in arithmetic coding. It is always the likely answer, so the lower end
// of the range stays at zero until the end, and so do the bits that come out.
func (w *pen) same(squares int) {
	size, sure, zeros := 510, 0, -1 // the first bit is not written
	narrow := func(by int) {
		if size -= by; size < 256 {
			size *= 2
			zeros++
		}
	}
	for i := range squares {
		narrow(unlikely[sure][size>>6&3])
		sure = min(sure+1, len(unlikely)-1)
		if i < squares-1 {
			narrow(2) // it goes on
		}
	}
	w.u(0, zeros)
	w.u((size-2)|1, 10) // it ends here: the last bit is the one that closes every unit
}

// bits reads numbers of any length.
type bits struct {
	b  []byte
	at int
}

func (r *bits) u(n int) (v int) {
	for range n {
		v = v<<1 | int(r.b[r.at>>3]>>(7-r.at&7)&1)
		r.at++
	}
	return v
}

// se reads a number that may be negative.
func (r *bits) se() int {
	v := r.ue()
	if v&1 == 0 {
		return -v / 2
	}
	return (v + 1) / 2
}

func (r *bits) ue() int {
	n := 0
	for r.u(1) == 0 {
		n++
	}
	return 1<<n - 1 + r.u(n)
}

// plain takes away the bytes that keep the content from looking like the beginning of something else.
func plain(b []byte) []byte {
	out := make([]byte, 0, len(b))
	zeros := 0
	for _, v := range b {
		if zeros >= 2 && v == 3 {
			zeros = 0
			continue
		}
		if out = append(out, v); v == 0 {
			zeros++
		} else {
			zeros = 0
		}
	}
	return out
}

// pen writes them.
type pen struct {
	b []byte
	n int
}

func (w *pen) u(v, n int) {
	for i := n - 1; i >= 0; i-- {
		if w.n&7 == 0 {
			w.b = append(w.b, 0)
		}
		w.b[w.n>>3] |= byte(v>>i&1) << (7 - w.n&7)
		w.n++
	}
}

func (w *pen) ue(v int) {
	n := 0
	for (v+1)>>(n+1) > 0 {
		n++
	}
	w.u(0, n)
	w.u(v+1, n+1)
}

func (w *pen) end(head byte) []byte {
	out := []byte{head}
	zeros := 0
	for _, v := range w.b {
		if zeros >= 2 && v <= 3 {
			out, zeros = append(out, 3), 0
		}
		if out = append(out, v); v == 0 {
			zeros++
		} else {
			zeros = 0
		}
	}
	return out
}
