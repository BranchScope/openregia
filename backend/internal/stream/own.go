package stream

import (
	"context"
	"encoding/binary"
	"io"
	"slices"
	"sync"
	"time"
)

// Own is the sound of an address that does not sound like its station. Liquidsoap makes it only while somebody listens, from the
// same music at the same moment, so each of its samples has the place in the broadcast of one of the station: the one can go on from
// the other and nobody hears a jump. Until it comes, and if it stops, what one hears is the station.
type Own struct {
	Name string // it tells it apart from the others of the station
	// On asks for it, Off says that nobody needs it any more. After tells how many samples later than that of the station its
	// connection began.
	On    func() bool
	Off   func()
	After func() (samples int64, ok bool)

	calls sync.Mutex // who turns it on and off: one at a time
	mu    sync.Mutex
	users int
	end   context.CancelFunc
	m     *Mount // what one hears
	come  *coming
	news  chan struct{}
}

// coming is a connection that brings it.
type coming struct {
	hang  func()
	pcm   []byte
	first int64 // the number of its first sample, from the beginning of the connection
	after int64
	of    *source // the connection of the station that after counts from. nil: it is not known yet
	last  time.Time
	lost  bool // it is not where it should be
}

const (
	ownKept = 3                       // seconds of it that wait for their moment
	ownLate = 500 * time.Millisecond  // how long a piece of the station waits for the same piece of this sound
	ownJoin = 0.03                    // seconds in which one takes the place of the other
	ownWarm = 0.25                    // seconds that the filters need to settle, at its beginning
	ownGone = 1500 * time.Millisecond // without anything new, it has stopped
)

// Open gives something that can be followed like the master, until close.
func (o *Own) Open(master *Mount) (m *Mount, close func()) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.users++; o.users == 1 {
		ctx, cancel := context.WithCancel(context.Background())
		o.end, o.news = cancel, make(chan struct{}, 1)
		master.mu.Lock()
		o.m = &Mount{ctype: Master, Bitrate: master.Bitrate, keep: master.keep, pos: master.pos, ringSize: master.ringSize}
		o.m.hz.Store(int64(master.Hz()))
		for _, c := range master.ring {
			if b := c.also[o.Name]; len(b) == len(c.data) {
				x := *c
				x.data = b
				c = &x
			}
			o.m.ring = append(o.m.ring, c)
		}
		master.mu.Unlock()
		go o.play(ctx, master, o.m, o.news)
		go o.ask(ctx, master)
	}
	return o.m, sync.OnceFunc(func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		if o.users--; o.users == 0 {
			o.end()
			o.m = nil
		}
	})
}

// Heard is what one hears now. nil: nobody listens.
func (o *Own) Heard() *Mount { o.mu.Lock(); defer o.mu.Unlock(); return o.m }

// Lay puts what was heard last in its place, among samples that begin at a place of the broadcast. It returns that piece.
func (m *Mount) Lay(pcm []byte, from int64) (heard []byte, at int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range m.ring {
		if i := (c.begins() - from) * masterBlock; i >= 0 && i+int64(len(c.data)) <= int64(len(pcm)) {
			if heard == nil {
				at = c.begins()
			}
			copy(pcm[i:], c.data)
			heard = append(heard, c.data...)
		}
	}
	return heard, at
}

// ask keeps it on.
func (o *Own) ask(ctx context.Context, master *Mount) {
	o.calls.Lock()
	defer o.calls.Unlock()
	defer o.Off()
	for asked := (time.Time{}); ctx.Err() == nil; {
		_, src, _ := master.zero()
		o.mu.Lock()
		c := o.come
		gone := c == nil || c.lost || time.Since(c.last) > ownGone
		unknown := c != nil && len(c.pcm) > 0 && src != nil && c.of != src
		o.mu.Unlock()
		wait := 50 * time.Millisecond
		switch {
		case gone && time.Since(asked) > ownGone:
			if !asked.IsZero() {
				o.Off()
			}
			if asked = time.Now(); !o.On() { // the station is not on, or has to start again before it knows about this sound
				wait = 2 * time.Second
			}
		case unknown:
			if n, ok := o.After(); ok {
				if _, now, _ := master.zero(); now == src {
					o.mu.Lock()
					c.after, c.of = n, src
					o.mu.Unlock()
				}
			}
		case !gone:
			wait = 250 * time.Millisecond
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
}

// Receive reads it from Liquidsoap.
func (o *Own) Receive(r io.Reader, hang func()) {
	c := &coming{hang: hang, last: time.Now()}
	o.mu.Lock()
	if o.come != nil {
		o.come.hang()
	}
	o.come = c
	kept := int(Hz(0).Of(ownKept))
	if o.m != nil {
		kept = int(o.m.Hz().Of(ownKept))
	}
	o.mu.Unlock()
	buf := make([]byte, 4096)
	for {
		n, err := io.ReadFull(r, buf)
		o.mu.Lock()
		if o.come != c {
			o.mu.Unlock()
			return
		}
		c.pcm, c.last = append(c.pcm, buf[:n/masterBlock*masterBlock]...), time.Now()
		if old := len(c.pcm)/masterBlock - kept; old > 0 {
			c.pcm, c.first = append([]byte(nil), c.pcm[old*masterBlock:]...), c.first+int64(old)
		}
		if err != nil {
			o.come = nil
		}
		news := o.news
		o.mu.Unlock()
		select {
		case news <- struct{}{}:
		default:
		}
		if err != nil {
			return
		}
	}
}

// play goes along with the station, and puts this sound in the place of its own.
func (o *Own) play(ctx context.Context, master, out *Mount, news <-chan struct{}) {
	var wait []*chunk
	own := true // what went out last. At the beginning there is nothing to join to
	from := out.position()
	for ctx.Err() == nil {
		out.mu.Lock()
		out.tune(master.Hz())
		out.mu.Unlock()
		sound, stop := master.follow(from)
		for open := true; open; {
			select {
			case <-ctx.Done():
				open = false
				continue
			case c, ok := <-sound:
				if open = ok; !ok { // too far behind: from here on
					continue
				}
				wait = append(wait, c)
			case <-news:
			case <-time.After(ownLate):
			}
			for len(wait) > 0 {
				b, mine, ok := o.instead(master, wait[0])
				if !ok {
					break
				}
				c := *wait[0]
				if c.data = b; mine && !own {
					c.data = joined(wait[0].data, b, int(master.Hz().Of(ownJoin)))
				}
				own, from, wait = mine, c.till, wait[1:]
				out.mu.Lock()
				out.pos = c.till
				out.lead(&c)
				out.aside(&c)
				out.mu.Unlock()
			}
		}
		stop()
	}
}

// instead finds what to hear in the place of a piece of the station. ok is false when it is about to come.
func (o *Own) instead(master *Mount, c *chunk) (b []byte, mine, ok bool) {
	if b = c.also[o.Name]; len(b) == len(c.data) {
		return b, true, true
	}
	zero, src, sure := master.zero()
	o.mu.Lock()
	defer o.mu.Unlock()
	x := o.come
	if x == nil || !sure || x.of != src || x.lost {
		return c.data, false, true
	}
	from, till := c.begins(), c.till
	hz := master.Hz()
	kept, warm := hz.Of(ownKept), hz.Of(ownWarm)
	first := zero + x.after + x.first
	last := first + int64(len(x.pcm)/masterBlock)
	switch {
	case from < zero+x.after+warm && last >= from:
	case first <= from && last >= till:
		at := (from - first) * masterBlock
		b = slices.Clone(x.pcm[at : at+int64(len(c.data))])
		x.pcm, x.first = x.pcm[at+int64(len(c.data)):], x.first+till-first
		return b, true, true
	case last < till-kept || first > till+kept:
		x.lost = true
	case first <= from && time.Since(c.at) < ownLate:
		return nil, false, false
	}
	return c.data, false, true
}

// zero is the place in the broadcast of the first sample that the source of the master sent, and that source: nil while it has not sent
// anything. The place is not sure while something else plays instead.
func (m *Mount) zero() (pos int64, src *source, sure bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.src == nil || m.src.got == 0 {
		return 0, nil, false
	}
	return m.pos - m.src.got, m.src, m.standin == nil
}

// joined begins with a sound and ends with another.
func joined(a, b []byte, long int) []byte {
	b = slices.Clone(b)
	n := min(long, len(b)/masterBlock)
	for i := range n {
		k := float64(i) / float64(n)
		for x := i * masterBlock; x < (i+1)*masterBlock; x += 2 {
			v := float64(int16(binary.LittleEndian.Uint16(a[x:])))*(1-k) + float64(int16(binary.LittleEndian.Uint16(b[x:])))*k
			binary.LittleEndian.PutUint16(b[x:], uint16(int16(v)))
		}
	}
	return b
}
