package stream

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"slices"
	"syscall"
	"time"

	"openregia/internal/carry"
)

// The listeners change hands while OpenRegia is replaced: see internal/carry. They go between two frames of the sound they are
// receiving, so what comes next can take its place exactly there, and they come back at the beginning of a track.

// Watch follows what an address sends from a moment on.
type Watch struct {
	m    *Mount
	Kind string // the content type
	Head []byte // what comes before the data, in an Ogg stream
	data []byte
	till int64 // where in the broadcast the last piece that went out ends, for what is encoded here

	sync, next int // the first frame, and the first one that has not been measured yet
	cut, done  bool
	over       chan struct{}
}

// Watch starts from what is set aside. It costs memory: it is for the last moments.
func (m *Mount) Watch() *Watch {
	m.mu.Lock()
	defer m.mu.Unlock()
	w := &Watch{m: m, Kind: m.ctype, Head: m.head, over: make(chan struct{})}
	for _, c := range m.ring {
		w.data, w.till = append(w.data, c.data...), c.till
	}
	if !isOgg(w.Kind) {
		w.sync = syncOffset(w.data)
		w.next = w.sync
	}
	m.watch = w
	return w
}

// Heard is the sound that went out up to now, from the first whole frame to the last.
func (w *Watch) Heard() []byte {
	w.m.mu.Lock()
	defer w.m.mu.Unlock()
	return slices.Clone(w.data[w.sync:w.edge(len(w.data), false)])
}

// edge is where the frame that contains a byte begins, or ends with after. Below zero: it is not known yet. With mu held.
func (w *Watch) edge(at int, after bool) int {
	if isOgg(w.Kind) { // what arrives is always made of whole pages
		return at
	}
	last := w.sync
	for i := w.next; ; {
		if i == at || after && i > at {
			return i
		}
		if i > at {
			return last
		}
		last = i
		n := 0
		if i < len(w.data) {
			n = frameSize(w.data[i:])
		}
		if n == 0 { // it has not arrived yet
			if after {
				return -1
			}
			return i
		}
		if n < 0 { // something got lost: from the next frame on
			n = max(syncOffset(w.data[i+1:])+1, 1)
		}
		i += n
		if i <= at {
			w.next = i
		}
	}
}

// add writes down a piece. It returns what goes to the listeners: nil when they must not hear any more.
func (w *Watch) add(c *chunk) *chunk {
	if w.done {
		return nil
	}
	was := len(w.data)
	w.data = append(w.data, c.data...)
	if !w.cut {
		w.till = c.till
		return c
	}
	end := w.edge(was, true)
	if end < 0 || end > len(w.data) {
		w.till = c.till
		return c
	}
	w.end(end)
	if end == was {
		return nil
	}
	x := *c
	x.data = c.data[:end-was]
	if x.till > 0 {
		for b := c.data[end-was:]; len(b) > 0; {
			size, samples := frame(b)
			if size <= 0 {
				break
			}
			x.till, b = x.till-int64(samples), b[size:]
		}
	}
	return &x
}

func (w *Watch) end(at int) {
	w.data, w.done = w.data[:at], true
	close(w.over)
}

// Till is the place of the broadcast up to which the listeners of an address that is encoded here have received it. 0: not known.
func (w *Watch) Till() int64 { w.m.mu.Lock(); defer w.m.mu.Unlock(); return w.till }

// Cut stops the sound of the address at the end of a frame. It returns all that the listeners received since Watch.
func (w *Watch) Cut() []byte {
	w.m.mu.Lock()
	w.cut = true
	w.m.mu.Unlock()
	select {
	case <-w.over:
	case <-time.After(1500 * time.Millisecond): // nothing is arriving
	}
	w.m.mu.Lock()
	defer w.m.mu.Unlock()
	if !w.done {
		w.end(len(w.data))
	}
	return w.data[w.sync:]
}

// Part sends the listeners of an address to who looks after them from now on.
func (m *Mount) Part() {
	m.mu.Lock()
	defer m.mu.Unlock()
	select {
	case <-m.parted:
	default:
		close(m.parted)
	}
}

// Guest is what has to be remembered of a listener.
type Guest struct {
	Record  uint      `json:"record"` // in the listeners table
	Tag     string    `json:"tag"`
	IP      string    `json:"ip"`
	Agent   string    `json:"agent"`
	Started time.Time `json:"started"`
	From    int64     `json:"from"` // the moment of the broadcast they heard first, or where they are in the past
	Bytes   int64     `json:"bytes"`
	Mount   string    `json:"mount"`
	Pass    string    `json:"pass,omitempty"`
	Pieces  bool      `json:"pieces"` // they listen by pieces: there is no connection to hand over, only the memory of them
}

func (c *Client) guest() Guest {
	w := c.who()
	g := Guest{Tag: c.Tag, Pass: c.Pass, IP: c.IP, Agent: c.UserAgent, Started: c.Started, From: c.from.Load(), Mount: c.Mount, Bytes: w.Bytes.Load(), Pieces: c.Kind == "hls"}
	select {
	case <-w.ready:
		g.Record = w.RecordID
	case <-time.After(time.Second):
	}
	return g
}

// plain is a connection that another program can take as it is. nil: it is encrypted here, or was changed.
func plain(c net.Conn) syscall.Conn {
	if p, ok := c.(interface{ Plain() net.Conn }); ok {
		c = p.Plain()
	}
	if t, ok := c.(*net.TCPConn); ok {
		return t
	}
	return nil
}

// hand gives the connection of a listener away. False: they have to connect again.
func (h *Hub) hand(m *Mount, c *Client, rc *http.ResponseController, titled bool, said carry.Titles, held bool, from int64) bool {
	if h.Hand == nil {
		return false
	}
	conn, rw, err := rc.Hijack()
	if err != nil {
		return false
	}
	defer conn.Close()
	t := plain(conn)
	if t == nil || rw.Flush() != nil {
		return false
	}
	g := c.guest()
	g.From = from
	note, _ := json.Marshal(g)
	return h.Hand(m.StationID, carry.Listener{Mount: m.Key, Titled: titled, Titles: said, Held: held, Note: note}, t) == nil
}

// Guests are the listeners of a station, to be remembered.
func (h *Hub) Guests(station uint) (out []Guest) {
	for _, c := range h.Clients(station) {
		out = append(out, c.guest())
	}
	return out
}

// Elsewhere are the listeners of a station who are still with somebody else. They count as if they were here.
func (h *Hub) Elsewhere(station uint, all []Guest) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.elsewhere == nil {
		h.elsewhere = map[uint][]*Client{}
	}
	delete(h.elsewhere, station)
	for _, g := range all {
		kind := "stream"
		if g.Pieces {
			kind = "hls"
		}
		h.elsewhere[station] = append(h.elsewhere[station], h.back(station, kind, g))
	}
	h.changes.Add(1)
}

// Records are the rows of the statistics of who is listening now.
func (h *Hub) Records(station uint) (out []uint) {
	for _, c := range h.Clients(station) {
		if id := c.Record(); id > 0 {
			out = append(out, id)
		}
	}
	return out
}

// Remember puts back who listens by pieces, as if they had asked for one at that moment.
func (h *Hub) Remember(station uint, all []Guest, at time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, g := range all {
		c := h.back(station, "hls", g)
		c.lastSeen.Store(at.UnixNano())
		h.hls[hlsKey(station, g.IP, g.Agent, g.Pass)] = c
	}
	h.changes.Add(1)
}

func (h *Hub) back(station uint, kind string, g Guest) *Client {
	c := h.newClient(station, g.Mount, kind, g.IP, g.Agent)
	c.Started, c.Tag, c.Pass = g.Started, g.Tag, g.Pass
	c.Bytes.Store(g.Bytes)
	c.from.Store(g.From)
	if g.Record > 0 {
		c.SetRecord(g.Record)
	}
	return c
}

// Return is the moment the listeners come back to the sound of this program.
type Return struct {
	Start int64     // in the count of the master
	Since time.Time // the same, by the clock
	Most  time.Duration
	// Joined is called once they count among the listeners.
	Joined func()
}

// Adopt takes back a listener with their connection, and looks after them until they leave.
func (h *Hub) Adopt(m *Mount, g Guest, l carry.Listener, conn net.Conn, at Return) {
	defer conn.Close()
	g.Mount, g.Bytes = m.Key, g.Bytes+l.Bytes
	c := h.back(m.StationID, "stream", g)
	key, first := h.join(c)
	defer at.Joined()
	if first && g.Record == 0 && h.OnConnect != nil {
		h.OnConnect(c)
	}
	no := false
	v := &visit{c: c, kind: m.kind(), flush: func() error { return nil }, leave: h.leaver(m, c, key, &no)}
	defer v.leave()
	gone := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _, _ = io.Copy(io.Discard, conn); close(gone); cancel() }()
	said := l.Titles
	write := func(b []byte) (int, error) {
		_ = conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
		return conn.Write(b)
	}
	v.send = func(b []byte, title string) bool {
		var n int
		var err error
		if l.Titled {
			n, err = said.Write(write, b, title)
		} else {
			n, err = write(b)
		}
		c.who().Bytes.Add(int64(n))
		return err == nil
	}
	if !isOgg(v.kind) {
		v.send = fromFrame(v.send)
	}
	v.give = func(held bool, from int64) { // another update, right after this one
		t := plain(conn)
		if h.Hand == nil || t == nil {
			return
		}
		g := c.guest()
		g.From = from
		note, _ := json.Marshal(g)
		no = h.Hand(m.StationID, carry.Listener{Mount: m.Key, Titled: l.Titled, Titles: said, Held: held, Note: note}, t) == nil
	}
	if p := m.past.Load(); p != nil && l.Held && g.From > 0 {
		m.mu.Lock()
		m.clients[c] = struct{}{}
		m.mu.Unlock()
		h.changes.Add(1)
		at.Joined()
		p.play(ctx, m, v, Meta{From: time.UnixMilli(g.From)})
		return
	}
	c.ch = make(chan *chunk, clientBuffer)
	lazy := m.wake(time.Since(at.Since).Seconds() + pieceLength)
	if isOgg(v.kind) {
		m.begins(at.Since)
	}
	m.mu.Lock()
	ready := slices.DeleteFunc(slices.Clone(m.ring), func(b *chunk) bool {
		if b.till > 0 {
			return b.till <= at.Start
		}
		return b.at.Before(at.Since)
	})
	ready = m.own(c, ready)
	head := m.head
	m.clients[c] = struct{}{}
	m.mu.Unlock()
	h.changes.Add(1)
	at.Joined()
	if lazy > 0 {
		lazy = at.Start
	}
	if len(head) > 0 && !v.send(head, "") {
		return
	}
	for _, b := range ready {
		if !v.send(b.data, b.title) {
			return
		}
	}
	h.flow(gone, m, v, at.Most, lazy, true, nil)
}

// begins waits for the track that an Ogg stream begins with after a moment: its encoder may be a little behind the others, and what it
// still sends of its waiting is seconds of silence in a single page.
func (m *Mount) begins(after time.Time) {
	for range 60 {
		m.mu.Lock()
		ok := !m.begun.Before(after)
		m.mu.Unlock()
		if ok {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// fromFrame leaves out what comes before the first whole frame, and the silence that the encoder had before the station came back.
func fromFrame(send func([]byte, string) bool) func([]byte, string) bool {
	const most = 20 // frames of silence: from half a second to one
	var first []byte
	found, done, quiet := false, false, 0
	return func(b []byte, title string) bool {
		if done {
			return send(b, title)
		}
		first = append(first, b...)
		if !found {
			at, sure := syncPoint(first)
			if !sure && len(first) < 16<<10 {
				return true
			}
			first, found = first[at:], true
		}
		at, last := 0, 0
		for quiet < most {
			n := frameSize(first[at:])
			if n == 0 || n > len(first)-at {
				first = first[last:]
				return true
			}
			if n < 0 || !mute(first[at:at+n]) {
				break
			}
			last, at, quiet = at, at+n, quiet+1
		}
		if leans(first[at:]) { // on the bytes of the one before
			at = last
		}
		b, first, done = first[at:], nil, true
		return send(b, title)
	}
}

// mute tells whether a frame is digital silence, as Liquidsoap's encoders write it.
func mute(f []byte) bool {
	if f[1]&6 == 0 { // AAC
		if f[1]&1 == 0 {
			f = f[2:]
		}
		return len(f) > 15 && f[7] == 0x21 && f[8]&15 == 1 && bytes.Equal(f[9:15], []byte{0x45, 0x00, 0x14, 0x50, 0x01, 0x46})
	}
	info, at, each, parts := f[4:], 20, 59, 4 // in bits
	mono := f[3]>>6 == 3
	if f[1]&1 == 0 {
		info = f[6:]
	}
	if full := f[1]>>3&3 == 3; full && mono {
		at, parts = 18, 2
	} else if !full {
		at, each, parts = 10, 63, 2
		if mono {
			at, parts = 9, 1
		}
	}
	if len(info)*8 < at+each*parts {
		return false
	}
	for i := range parts { // how long the sound of each part is
		for k := range 12 {
			if x := at + i*each + k; info[x/8]>>(7-x%8)&1 != 0 {
				return false
			}
		}
	}
	return true
}

// leans tells whether an MP3 frame has a piece of its sound in the ones before.
func leans(f []byte) bool {
	if len(f) < 8 || f[1]&6 == 0 {
		return false
	}
	info := f[4:]
	if f[1]&1 == 0 {
		info = f[6:]
	}
	return info[0] != 0 || f[1]>>3&3 == 3 && info[1]&0x80 != 0
}

// StandIn plays in the place of a station that is not ready yet, and gives way at a moment that is right for both.
type StandIn struct {
	m      *Mount
	yields time.Time // from when on the sound of the station takes the place. Zero: not yet
	over   chan time.Time
}

// StandIn begins from a place in the broadcast, which goes on from there when the station takes over.
func (m *Mount) StandIn(pos int64, hz Hz) *StandIn {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tune(hz)
	m.standin, m.resting = &StandIn{m: m, over: make(chan time.Time, 1)}, false
	m.ctype, m.pos = Master, pos
	m.ring, m.ringSize = nil, 0
	return m.standin
}

// Play sends some samples. also is the same for the addresses with a sound of their own.
func (x *StandIn) Play(b []byte, also map[string][]byte, title string, at time.Time) {
	x.m.mu.Lock()
	defer x.m.mu.Unlock()
	if x.m.standin == x && len(b) >= masterBlock {
		x.m.title = title
		x.m.deliver(&chunk{data: b[:len(b)/masterBlock*masterBlock], title: title, at: at, also: also}, false)
	}
}

// Yield leaves the place to the first sound of the station that arrives. It returns the moment that happened.
func (x *StandIn) Yield() time.Time {
	x.m.mu.Lock()
	x.yields = time.Now()
	x.m.mu.Unlock()
	select {
	case at := <-x.over:
		return at
	case <-time.After(1500 * time.Millisecond):
		return x.yields
	}
}

// Quit leaves at once, whatever the station is doing.
func (x *StandIn) Quit() {
	x.m.mu.Lock()
	defer x.m.mu.Unlock()
	if x.m.standin == x {
		x.m.standin = nil
	}
}

// instead looks at the sound of the station. nil: it is not its turn. With mu held.
func (x *StandIn) instead(c *chunk) *chunk {
	if x.yields.IsZero() {
		return nil
	}
	quiet := 0
	for quiet < len(c.data) && c.data[quiet] == 0 {
		quiet++
	}
	quiet = quiet / masterBlock * masterBlock
	if quiet == len(c.data) && time.Since(x.yields) < time.Second { // it has not begun
		return nil
	}
	x.m.standin = nil
	if quiet < len(c.data) {
		c.data = c.data[quiet:]
	}
	x.over <- time.Now()
	return c
}

// Bits cuts some frames, one after the other, into pieces of at least size bytes.
func Bits(b []byte, size int) (out [][]byte) {
	b = b[syncOffset(b):]
	for n := 0; n < len(b); {
		k := frameSize(b[n:])
		if k <= 0 || n+k > len(b) {
			break
		}
		if n += k; n >= size || n == len(b) {
			out = append(out, b[:n:n])
			b, n = b[n:], 0
		}
	}
	return out
}

// CountFrames tells how many frames there are in a piece that begins with one.
func CountFrames(b []byte) (n int) {
	for len(b) > 0 {
		size := frameSize(b)
		if size == 0 || size > len(b) {
			break
		}
		if size < 0 {
			b = b[syncOffset(b[1:])+1:]
			continue
		}
		b = b[size:]
		n++
	}
	return n
}

// Until is the place of the broadcast up to which an address that is encoded here has gone. 0: it is asleep, or is not encoded here.
func (m *Mount) Until() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.ring) == 0 {
		return 0
	}
	return m.ring[len(m.ring)-1].till
}

// OfStation are the addresses of a station.
func (h *Hub) OfStation(id uint) []*Mount { return h.stationMounts(id) }
