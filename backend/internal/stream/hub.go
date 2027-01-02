// Package stream distributes the audio to the listeners.
//
// Each mount has one source (Liquidsoap or a relay) and many listeners. If the source
// drops, the listeners stay connected and wait: restarting the audio engine does not
// disconnect them.
package stream

import (
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"openregia/internal/carry"
	"openregia/internal/i18n"
	"openregia/internal/rate"
)

const (
	metaInt = carry.TitleEvery
	// pieceLength is how many seconds of sound travel together. The encoder hands them over a few milliseconds at a time:
	// sending those one by one to every listener would cost the processor several times as much, for the same sound.
	pieceLength  = 0.25
	clientBuffer = 128 // pieces: about 30 seconds
	tapBuffer    = 768
	// MaxBurst is how many seconds of recent audio are set aside for whoever connects.
	MaxBurst = 10
	// SourceGrace is how long a listener waits for the source to come back.
	SourceGrace = 90 * time.Second
	hlsTTL      = 40 * time.Second
)

type chunk struct {
	data  []byte
	title string
	at    time.Time
	till  int64             // where it ends in the broadcast, in samples; 0 if nobody counts them
	also  map[string][]byte // the same moment with the sound of other addresses, where it is known already: see Own
}

type Client struct {
	ID        uint64
	RecordID  uint // row in the listeners table
	StationID uint
	Mount     string
	Kind      string
	IP        string
	UserAgent string
	Hash      string
	Started   time.Time
	Bytes     atomic.Int64
	Tag       string // chosen by the player, to ask where it is: see Heard
	Pass      string // whose personal address they listen from. Empty: everybody's

	from     atomic.Int64 // the moment of the broadcast its first second belongs to, in milliseconds
	ch       chan *chunk
	kick     chan struct{}
	kickOnce sync.Once
	lastSeen atomic.Int64
	ready    chan struct{} // closed when RecordID is set
	pretend  bool          // nobody is there: see Meta

	first *Client     // the connection this one belongs with: see group
	many  atomic.Bool // others belong with this one
}

// group is somebody with more than one connection. For one tap Safari opens the address twice, on iPhones and on Macs, and keeps
// both: they are one listener.
type group struct {
	first *Client
	n     int
}

// Ear tells apart who can hear a version of their own: see Local. With a pass it comes first, then a space.
func Ear(pass, ip string) string {
	if pass == "" {
		return ip
	}
	return pass + " " + ip
}

func (c *Client) ear() string { return Ear(c.Pass, c.IP) }

// Hears is the version somebody hears. Below zero: that of everybody.
func (c *Client) Hears(x *Local) int { return x.Version(c.ear()) }

// who is the listener a connection belongs to.
func (c *Client) who() *Client {
	if c.first != nil {
		return c.first
	}
	return c
}

// join puts a connection with the others of the same tap. It tells whether it is the first.
func (h *Hub) join(c *Client) (key string, first bool) {
	if c.Tag == "" {
		return "", true
	}
	key = c.Mount + "|" + c.IP + "|" + c.Tag
	h.groupMu.Lock()
	defer h.groupMu.Unlock()
	if g := h.groups[key]; g != nil {
		g.n++
		c.first = g.first
		g.first.many.Store(true)
		return key, false
	}
	if h.groups == nil {
		h.groups = map[string]*group{}
	}
	h.groups[key] = &group{c, 1}
	return key, true
}

// leave takes a connection away. It tells whether it was the last.
func (h *Hub) leave(key string) (last bool) {
	if key == "" {
		return true
	}
	h.groupMu.Lock()
	defer h.groupMu.Unlock()
	g := h.groups[key]
	if g.n--; g.n > 0 {
		return false
	}
	delete(h.groups, key)
	return true
}

// Drop sends a listener away, with all their connections.
func (h *Hub) Drop(station uint, id uint64) (found bool) {
	for _, m := range h.stationMounts(station) {
		m.mu.Lock()
		for c := range m.clients {
			if c.who().ID == id {
				c.Kick()
				found = true
			}
		}
		m.mu.Unlock()
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, c := range h.hls {
		if c.StationID == station && c.ID == id {
			c.Kick()
			found = true
		}
	}
	return found
}

// DropAll closes the connections of everybody. Who listens by pieces has none.
func (h *Hub) DropAll() {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, m := range h.mounts {
		m.mu.Lock()
		for c := range m.clients {
			c.Kick()
		}
		m.mu.Unlock()
	}
}

func (c *Client) Kick() { c.kickOnce.Do(func() { close(c.kick) }) }

// SetRecord links the listener to their statistics row.
func (c *Client) SetRecord(id uint) { c.RecordID = id; close(c.ready) }
func (c *Client) Record() uint {
	select {
	case <-c.ready:
		return c.RecordID
	case <-time.After(10 * time.Second):
		return 0
	}
}

type Mount struct {
	hub       *Hub
	StationID uint
	Key       string // station/mount
	Bitrate   int
	hz        atomic.Int64 // see Hz

	mu       sync.Mutex
	ctype    string
	gone     bool // deleted: nobody comes in any more
	title    string
	src      *source
	ring     []*chunk
	ringSize int
	head     []byte
	clients  map[*Client]struct{}
	pretend  int // how many of them are not people
	taps     map[chan []byte]struct{}
	lastData time.Time
	in, out  rate.Meter

	keep      float64                  // seconds set aside, when MaxBurst is not enough
	pos       int64                    // of the master: the samples of the broadcast up to now
	sounded   time.Time                // the last sound of the master, whoever sent it
	stopped   bool                     // on purpose: the silence until the next source is not a fault
	followers map[chan *chunk]struct{} // who encodes the master, or keeps the last minutes
	lazy      *Lazy                    // nil: always on
	leaving   bool                     // from now on it is always on, once its sound arrives
	awake     bool
	quiet     time.Time // the last time somebody was there
	begun     time.Time // when the headers of an Ogg stream arrived

	past atomic.Pointer[Past] // the last minutes, if one can go back

	watch   *Watch        // OpenRegia is about to leave: see Cut
	parted  chan struct{} // closed when the listeners have to go with somebody else
	standin *StandIn      // what plays in place of the master
	resting bool          // the station sleeps: see Rest
}

// Master is the content type of the sound as it comes out of the station, before any encoder: samples of 16 bits, in
// stereo, as many per second as the station has (see Hz). It stays inside this server.
const Master = "audio/wav"

// MasterHead is what a WAV file without an end starts with.
func MasterHead(hz Hz) []byte {
	rate := uint32(hz.Num())
	b := append([]byte("RIFF"), 0xff, 0xff, 0xff, 0xff)
	b = append(b, "WAVEfmt "...)
	for _, v := range []uint32{16, 1 | 2<<16, rate, rate * masterBlock, 4 | 16<<16} {
		b = binary.LittleEndian.AppendUint32(b, v)
	}
	return append(append(b, "data"...), 0xff, 0xff, 0xff, 0xff)
}

type source struct {
	close func()
	since time.Time
	got   int64 // samples of the master that have arrived from it
}

type Hub struct {
	mu        sync.RWMutex
	mounts    map[string]*Mount
	hls       map[string]*Client
	elsewhere map[uint][]*Client // who is coming back after an update: see Elsewhere
	hlsOut    sync.Map           // station -> *rate.Meter
	nextID    atomic.Uint64

	holes, silent, dropped atomic.Int64 // see Trouble

	changes atomic.Uint64 // goes up every time somebody comes or goes
	counted sync.Map      // station -> *count, good until then

	locals sync.Map // station -> *Local

	groupMu sync.Mutex
	groups  map[string]*group

	OnConnect    func(*Client)
	OnDisconnect func(*Client)
	// Hand gives the connection of a listener to who looks after them while OpenRegia is away.
	Hand func(station uint, l carry.Listener, c syscall.Conn) error
	// Allow decides whether a listener may join (blocks, limits).
	Allow func(stationID uint, ip, ua string) error
}

func NewHub() *Hub {
	h := &Hub{mounts: map[string]*Mount{}, hls: map[string]*Client{}}
	go h.expireHLS()
	return h
}

func Hash(ip, ua string) string {
	s := sha1.Sum([]byte(ip + "\x00" + ua))
	return hex.EncodeToString(s[:])
}

// Sync brings the mounts of a station in line with the configuration. Whoever listens to a
// mount that still exists is left alone.
func (h *Hub) Sync(stationID uint, want map[string]int, lazy ...map[string]*Lazy) {
	h.mu.Lock()
	var gone []*Mount
	for k, m := range h.mounts {
		if m.StationID == stationID {
			if _, ok := want[k]; !ok {
				gone = append(gone, m)
				delete(h.mounts, k)
			}
		}
	}
	for k, br := range want {
		if m, ok := h.mounts[k]; ok {
			m.mu.Lock()
			changed := m.Bitrate != br
			m.Bitrate = br
			m.StationID = stationID
			m.setLazy(lazyOf(lazy, k), changed)
			m.mu.Unlock()
		} else {
			h.mounts[k] = &Mount{hub: h, StationID: stationID, Key: k, Bitrate: br, clients: map[*Client]struct{}{}, lazy: lazyOf(lazy, k), parted: make(chan struct{})}
		}
	}
	h.mu.Unlock()
	h.changes.Add(1)
	for _, m := range gone {
		m.mu.Lock()
		m.gone = true
		if m.src != nil {
			m.src.close()
		}
		for c := range m.clients {
			c.Kick()
		}
		m.mu.Unlock()
	}
}

func lazyOf(l []map[string]*Lazy, k string) *Lazy {
	if len(l) == 0 {
		return nil
	}
	return l[0][k]
}

func (m *Mount) setLazy(l *Lazy, changed bool) { // with mu held
	if l == nil { // it goes on as it is until the sound arrives already encoded: see Publish
		m.leaving = m.lazy != nil
		return
	}
	if m.awake && (changed || l.Format != m.lazy.Format || l.Own != m.lazy.Own || l.Over != m.lazy.Over) {
		m.sleep()
		if len(m.clients) > 0 || len(m.followers) > 0 {
			go m.wake(0) // with the new settings
		}
	}
	m.lazy, m.leaving = l, false
}

// Keep sets aside more seconds than usual.
func (m *Mount) Keep(sec float64) { m.mu.Lock(); m.keep = sec; m.mu.Unlock() }

// Speaks tells whether who opens this address gets sound: one that was just added has none until the changes are applied.
func (h *Hub) Speaks(key string) bool {
	m := h.Mount(key)
	return m != nil && m.kind() != "" && m.speaks()
}

func (m *Mount) speaks() bool {
	from := m // who the sound comes from
	if x := m.sleeper(); x != nil {
		from = x
	}
	from.mu.Lock()
	online := from.src != nil || from.resting
	from.mu.Unlock()
	return online || time.Since(from.last()) <= SourceGrace
}

func (h *Hub) Mount(key string) *Mount {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.mounts[key]
}

func (h *Hub) stationMounts(id uint) []*Mount {
	h.mu.RLock()
	defer h.mu.RUnlock()
	var out []*Mount
	for _, m := range h.mounts {
		if m.StationID == id {
			out = append(out, m)
		}
	}
	return out
}

// Clients lists the listeners connected to a station (0 = all).
func (h *Hub) Clients(stationID uint) []*Client {
	h.mu.RLock()
	defer h.mu.RUnlock()
	var out []*Client
	seen := map[*Client]bool{}
	for _, m := range h.mounts {
		if stationID == 0 || m.StationID == stationID {
			m.mu.Lock()
			for c := range m.clients {
				if c.pretend {
					continue
				}
				if c = c.who(); c.many.Load() {
					if seen[c] {
						continue
					}
					seen[c] = true
				}
				out = append(out, c)
			}
			m.mu.Unlock()
		}
	}
	for _, c := range h.hls {
		if stationID == 0 || c.StationID == stationID {
			out = append(out, c)
		}
	}
	for id, l := range h.elsewhere {
		if stationID == 0 || id == stationID {
			out = append(out, l...)
		}
	}
	return out
}

type Counts struct{ Total, Unique int }

type count struct {
	changes uint64
	all     Counts
	per     map[string]Counts
}

// Count returns the total of the station and the breakdown by mount, only to be read. It counts again only after
// somebody came or went.
func (h *Hub) Count(stationID uint) (Counts, map[string]Counts) {
	changes := h.changes.Load()
	if c, ok := h.counted.Load(stationID); ok && c.(*count).changes == changes {
		return c.(*count).all, c.(*count).per
	}
	c := &count{changes: changes}
	c.all, c.per = h.count(stationID)
	h.counted.Store(stationID, c)
	return c.all, c.per
}

func (h *Hub) count(stationID uint) (Counts, map[string]Counts) {
	all := map[string]bool{}
	per := map[string]map[string]int{}
	total := 0
	for _, c := range h.Clients(stationID) {
		total++
		all[c.Hash] = true
		if per[c.Mount] == nil {
			per[c.Mount] = map[string]int{}
		}
		per[c.Mount][c.Hash]++
	}
	out := map[string]Counts{}
	for m, hs := range per {
		n := 0
		for _, v := range hs {
			n += v
		}
		out[m] = Counts{n, len(hs)}
	}
	return Counts{total, len(all)}, out
}

// ---------------------------------------------------------------- sources

// Online tells whether there is sound, or there would be as soon as somebody listens.
func (m *Mount) Online() bool {
	if x := m.sleeper(); x != nil {
		return x.Online()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.resting || (m.src != nil || m.standin != nil) && time.Since(m.lastData) < 15*time.Second
}

// Tap hands the sound of an address to a part of OpenRegia, which does not count as a listener.
// The channel closes if whoever reads it falls behind.
func (m *Mount) Tap() (sound <-chan []byte, stop func()) { return m.TapFrom(0) }

// TapFrom starts with the last seconds that went out.
func (m *Mount) TapFrom(sec float64) (sound <-chan []byte, stop func()) {
	m.wake(sec)
	ch := make(chan []byte, tapBuffer)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.taps == nil {
		m.taps = map[chan []byte]struct{}{}
	}
	m.taps[ch] = struct{}{}
	if len(m.head) > 0 {
		ch <- m.head
	}
	if sec > 0 {
		for _, c := range m.tail(sec) {
			select {
			case ch <- c.data:
			default:
			}
		}
	}
	return ch, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if _, ok := m.taps[ch]; ok {
			delete(m.taps, ch)
			close(ch)
		}
	}
}

func (m *Mount) SetTitle(t string) {
	m.mu.Lock()
	m.title = t
	m.mu.Unlock()
}

// Title is what is playing, also while the address sleeps.
func (m *Mount) Title() string {
	if x := m.sleeper(); x != nil {
		m = x
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.title
}

func isOgg(ct string) bool { return strings.Contains(ct, "ogg") || strings.Contains(ct, "opus") }

// Publish reads the audio from the source until it closes. A new source replaces the
// previous one: it avoids getting stuck on a dead connection.
func (h *Hub) Publish(m *Mount, ctype string, r io.Reader, closeFn func()) error {
	s := &source{close: closeFn, since: time.Now()}
	ctype, hz := masterHz(ctype)
	m.mu.Lock()
	if m.src != nil {
		m.src.close()
	}
	if ctype == Master && hz != m.Hz() {
		if m.standin != nil { // what plays in its place cannot go on into it
			m.standin.over <- time.Now()
			m.standin = nil
		}
		m.tune(hz)
	}
	m.src, m.ctype, m.lastData, m.awake, m.resting = s, ctype, time.Now(), false, false
	if m.leaving {
		m.lazy, m.leaving = nil, false
	}
	if m.standin == nil {
		m.ring, m.ringSize = nil, 0
	}
	if m.standin != nil { // the count is theirs
	} else if ctype == Master { // it never goes back: the pieces of the automatic quality take their numbers from here
		m.pos = max(m.pos, hz.now())
	}
	if m.stopped {
		m.sounded, m.stopped = time.Time{}, false
	}
	if !isOgg(ctype) {
		m.head = nil
	}
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		if m.src == s {
			m.src = nil
			if m.lazy != nil && len(m.clients) > 0 { // the station restarted, and leaves this address to whoever listens
				go m.wake(0)
			}
		}
		m.mu.Unlock()
	}()
	if isOgg(ctype) {
		return m.readOgg(s, r)
	}
	buf := make([]byte, 4096)
	if ctype != Master {
		buf = make([]byte, max(m.piece()*2, 4096))
	}
	for {
		var n int
		var err error
		if ctype == Master { // samples must not be split
			n, err = io.ReadFull(r, buf)
		} else {
			n, err = io.ReadAtLeast(r, buf, min(m.piece(), len(buf)))
		}
		if n > 0 {
			d := make([]byte, n)
			copy(d, buf[:n])
			if !m.push(s, d, false) {
				return nil
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil
			}
			return err
		}
	}
}

// Stopped says that somebody is stopping the station, or starting it again: see Trouble.
func (m *Mount) Stopped() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopped = true
}

// piece is the size of what travels together, at the quality of the mount.
func (m *Mount) piece() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.bytes(pieceLength)
}

func (m *Mount) push(s *source, d []byte, header bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.send(s, &chunk{data: d, title: m.title, at: time.Now()}, header)
}

func (m *Mount) send(s *source, c *chunk, header bool) bool { // with mu held
	if m.src != s {
		return false
	}
	if m.ctype == Master {
		s.got += int64(len(c.data) / masterBlock)
	}
	if x := m.standin; x != nil {
		if c = x.instead(c); c == nil { // not yet
			return true
		}
	}
	m.deliver(c, header)
	return true
}

func (m *Mount) deliver(c *chunk, header bool) { // with mu held
	d := c.data
	m.lastData = time.Now()
	m.in.Add(len(d))
	m.out.Add(len(d) * (len(m.clients) - m.pretend))
	if m.ctype == Master {
		if gap := m.lastData.Sub(m.sounded); gap >= time.Second && gap < SourceGrace && !m.sounded.IsZero() { // longer than that, the station was off
			m.hub.holes.Add(1)
			m.hub.silent.Add(int64(gap))
		}
		if m.sounded = m.lastData; m.resting { // the last words of who falls asleep
			m.sounded = time.Time{}
		}
		m.pos += int64(len(d) / masterBlock)
		c.till = m.pos
		if x := m.local(); x != nil && x.hear(c, m.Hz()) {
			time.AfterFunc(m.Hz().Time(x.Long)+localKept, func() { m.hub.forget(m.StationID, x) })
		}
	}
	m.lead(c)
	if !header { // whoever joins gets the headers of an Ogg stream separately
		m.aside(c)
	}
	for t := range m.taps {
		select {
		case t <- d:
		default: // stuck: it will come back by itself
			delete(m.taps, t)
			close(t)
		}
	}
	if m.watch != nil && !header {
		if c = m.watch.add(c); c == nil { // the listeners stop here
			return
		}
	}
	var own map[int]*chunk
	local := m.local()
	if m.lazy == nil || header {
		local = nil
	}
	for cl := range m.clients {
		if cl.ch == nil { // listening to the past
			continue
		}
		c := c
		if local != nil {
			if v := local.Version(cl.ear()); v >= 0 {
				if own[v] == nil {
					if own == nil {
						own = map[int]*chunk{}
					}
					own[v] = local.instead(v, m.lazy.Kind(), m.Bitrate, c)
				}
				c = own[v]
			}
		}
		select {
		case cl.ch <- c:
		default: // too slow: better to have it reconnect than to eat up memory
			m.exit(cl)
			if !cl.pretend {
				m.hub.dropped.Add(1)
			}
			cl.Kick()
		}
	}
}

// lead gives a piece to who follows the address, and aside keeps it for who comes later. With mu held.
func (m *Mount) lead(c *chunk) {
	for f := range m.followers {
		select {
		case f <- c:
		default:
			delete(m.followers, f)
			close(f)
		}
	}
}

func (m *Mount) aside(c *chunk) {
	m.ring = append(m.ring, c)
	m.ringSize += len(c.data)
	for limit := m.bytes(max(MaxBurst, m.keep)); m.ringSize-len(m.ring[0].data) > limit; m.ring = m.ring[1:] {
		m.ringSize -= len(m.ring[0].data)
		m.ring[0] = nil
	}
}

const maxHead = 8 << 20 // of an Ogg stream: covers can be in there

// readOgg splits the stream into pages and sets the headers aside, so whoever connects
// halfway through a track can decode right away (Vorbis, Opus and FLAC).
func (m *Mount) readOgg(s *source, r io.Reader) error {
	var head, pages []byte
	var chain opusChain
	inHead := false
	send := func() bool {
		if len(pages) == 0 {
			return true
		}
		b := pages
		pages = nil
		return m.push(s, b, false)
	}
	for {
		page, err := readPage(r)
		if err != nil {
			send()
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil
			}
			return err
		}
		page = chain.page(page)
		bos := page[5]&2 != 0
		zero := true
		for _, b := range page[6:14] {
			if b != 0 {
				zero = false
			}
		}
		if bos && !inHead {
			if !send() { // the end of the track before
				return nil
			}
			head, inHead = nil, true
		}
		if inHead && zero {
			if head = append(head, page...); len(head) > maxHead {
				return errors.New("the headers never end")
			}
			m.mu.Lock()
			m.head = head[:len(head):len(head)] // what comes next is written after it, never over it
			m.ring, m.ringSize = nil, 0         // a new track has new headers
			m.begun = time.Now()
			m.mu.Unlock()
			if !m.push(s, page, true) {
				return nil
			}
			continue
		}
		inHead = false
		if pages = append(pages, page...); len(pages) >= m.piece() && !send() {
			return nil
		}
	}
}

func readPage(r io.Reader) ([]byte, error) {
	h := make([]byte, 27, 4096)
	if _, err := io.ReadFull(r, h); err != nil {
		return nil, err
	}
	for skipped := 0; string(h[:4]) != "OggS"; skipped++ { // resynchronizes after stray data
		if skipped > 1<<17 {
			return nil, errors.New("unrecognized Ogg stream")
		}
		copy(h, h[1:])
		if _, err := io.ReadFull(r, h[26:27]); err != nil {
			return nil, err
		}
	}
	segs := int(h[26])
	h = append(h, make([]byte, segs)...)
	if _, err := io.ReadFull(r, h[27:]); err != nil {
		return nil, err
	}
	n := 0
	for _, b := range h[27 : 27+segs] {
		n += int(b)
	}
	off := len(h)
	h = append(h, make([]byte, n)...)
	_, err := io.ReadFull(r, h[off:])
	return h, err
}

// ---------------------------------------------------------------- listeners

func (h *Hub) newClient(station uint, mount, kind, ip, ua string) *Client {
	c := &Client{ID: h.nextID.Add(1), StationID: station, Mount: mount, Kind: kind, IP: ip, UserAgent: ua, Hash: Hash(ip, ua),
		Started: time.Now(), kick: make(chan struct{}), ready: make(chan struct{})}
	return c
}

type Meta struct {
	Name, Genre, Description, URL string
	Intro                         []byte
	MaxDuration                   time.Duration
	// Burst is how many seconds of audio are sent right away to whoever connects. They get the player
	// going and protect it from network gaps, but they are also the delay with which everything else is heard.
	Burst float64
	Tag   string
	Pass  string      // of who has an address of their own
	More  [][2]string // other names of the head: see core.FoundHeads
	Who   string      // the same device, whatever line it comes from: see core.shopAgent
	// From is the moment of the broadcast to start from. Zero is live.
	From time.Time
	// Part, when there is one, is all they receive: from a moment to another, zero until it comes. No beginning: it is over.
	Part func() (from, to time.Time)
	// Pretend is for the ones OpenRegia makes up to see how many the server can take: they get the same sound with the same work,
	// and nobody counts them.
	Pretend bool
	// Unseen is for who only looks whether the station is there: it has to be let in like everybody, and nobody counts it.
	Unseen bool
}

// Reserve is how many seconds a player needs to start at once, never less than those the station chose. Browsers read blocks of
// 32 KB, and with less than one they wait for the rest at the pace of the music: at 64 kbps that is four seconds. Apple's player
// wants more, or it waits by itself.
func (m *Mount) Reserve(chosen float64, userAgent string) float64 {
	most := chosen
	if !isOgg(m.kind()) {
		most = max(most, float64(40<<10)/float64(m.bytes(1)))
	}
	if apple(userAgent) {
		most = max(most, 5)
	}
	return min(most, max(MaxBurst, chosen))
}

func apple(ua string) bool {
	return strings.Contains(ua, "AppleCoreMedia") || strings.Contains(ua, "iPhone") || strings.Contains(ua, "iPad") ||
		strings.Contains(ua, "Macintosh") && strings.Contains(ua, "Safari/") && !strings.Contains(ua, "Chrome/")
}

// bytes converts seconds of audio to bytes, at the quality of the mount.
func (m *Mount) bytes(sec float64) int { return int(float64(max(m.Bitrate, 64)*125) * sec) }

// tail takes from the end the chunks needed to cover sec seconds.
func (m *Mount) tail(sec float64) []*chunk { // with mu held
	i, n, want := len(m.ring), 0, m.bytes(sec)
	for i > 0 && n < want {
		i--
		n += len(m.ring[i].data)
	}
	return slices.Clone(m.ring[i:])
}

// aligned joins the first pieces, and cuts them where the first MP3 or AAC frame begins. The bytes that open a frame turn up by
// chance in the middle of one too: a browser that starts from there does not understand what it is reading, and waits for 256 KB
// more before it plays, which is six seconds at 320 kbps and sixteen at 128. So each frame must lead to the next.
func aligned(first []*chunk) []byte {
	var b []byte
	for _, c := range first {
		b = append(b, c.data...)
	}
	return Aligned(b)
}

// Aligned cuts what comes before the first frame.
func Aligned(b []byte) []byte { return b[syncOffset(b):] }

// syncOffset finds the first frame.
func syncOffset(b []byte) int { at, _ := syncPoint(b); return at }

// syncPoint also tells whether there is enough to be sure.
func syncPoint(b []byte) (int, bool) {
	const row = 4 // frames, one after the other
	best, most := 0, 0
	for i := 0; i+1 < len(b) && i < 16<<10; i++ {
		if b[i] != 0xFF || b[i+1]&0xE0 != 0xE0 {
			continue
		}
		n, at := 0, i
		for n < row && at < len(b) {
			size := frameSize(b[at:])
			if size <= 0 {
				if size < 0 {
					n = 0
				}
				break
			}
			n, at = n+1, at+size
		}
		if n == row {
			return i, true
		}
		if n > most { // there is not enough of it to be sure
			best, most = i, n
		}
	}
	return best, false
}

// visit is a listener who has just come in.
type visit struct {
	c     *Client
	kind  string // of the sound
	rc    *http.ResponseController
	send  func(b []byte, title string) bool
	flush func() error
	give  func(held bool, from int64) // to who looks after the listeners while OpenRegia is away
	leave func()
}

// welcome answers a listener and writes them down. nil: they may not stay, or only asked what there is.
func (h *Hub) welcome(w http.ResponseWriter, r *http.Request, m *Mount, ip string, meta Meta) *visit {
	ua := r.UserAgent()
	if h.Allow != nil && !meta.Pretend {
		if err := h.Allow(m.StationID, ip, ua); err != nil {
			http.Error(w, i18n.Error(i18n.Lang(r), err), http.StatusForbidden)
			return nil
		}
	}
	ct := m.kind()
	if ct == "" || !m.speaks() {
		w.Header().Set("Retry-After", "5")
		http.Error(w, i18n.T(i18n.Lang(r), "the_station_isnt_broadcasting"), http.StatusServiceUnavailable)
		return nil
	}
	icy := r.Header.Get("Icy-MetaData") == "1" && !isOgg(ct)
	ListenHead(w.Header(), meta, ct, m.Bitrate, icy)
	if r.Method == http.MethodHead {
		return nil
	}
	w.Header().Set("Transfer-Encoding", "identity") // neither a length nor chunks, as every radio does: each piece leaves in one go
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	out := &icyWriter{w: w, icy: icy, said: carry.Titles{Left: metaInt}, rc: rc}

	c := h.newClient(m.StationID, m.Key, "stream", ip, ua)
	c.Tag, c.Pass, c.pretend = meta.Tag, meta.Pass, meta.Pretend || meta.Unseen
	if meta.Who != "" {
		c.Hash = Hash("", meta.Who)
	}
	key, first := "", false
	if !c.pretend {
		key, first = h.join(c)
	}
	if first && h.OnConnect != nil {
		h.OnConnect(c)
	}
	v := &visit{c: c, kind: ct, rc: rc, flush: rc.Flush}
	given := false
	v.leave = h.leaver(m, c, key, &given)
	v.send = func(b []byte, title string) bool {
		out.title = title
		n, err := out.Write(b)
		c.who().Bytes.Add(int64(n))
		return err == nil
	}
	v.give = func(held bool, from int64) { given = !c.pretend && h.hand(m, c, rc, icy, out.said, held, from) }
	return v
}

// ListenHead writes what a player gets before the sound.
func ListenHead(hd http.Header, meta Meta, ct string, kbps int, icy bool) {
	hd.Set("Content-Type", ct)
	hd.Set("Cache-Control", "no-cache, no-store")
	hd.Set("Access-Control-Allow-Origin", "*")
	hd.Set("Access-Control-Expose-Headers", "Icy-MetaInt, Icy-Name, Icy-Br")
	hd.Set("X-Accel-Buffering", "no")
	hd.Set("Accept-Ranges", "none")
	hd["icy-name"] = []string{carry.OneLine(meta.Name)}
	hd["icy-genre"] = []string{carry.OneLine(meta.Genre)}
	hd["icy-description"] = []string{carry.OneLine(meta.Description)}
	hd["icy-url"] = []string{carry.OneLine(meta.URL)}
	hd["icy-br"] = []string{strconv.Itoa(kbps)}
	for _, x := range meta.More {
		hd[x[0]] = []string{carry.OneLine(x[1])}
	}
	if icy {
		hd["icy-metaint"] = []string{strconv.Itoa(metaInt)}
	}
}

// enter and exit put a listener among the others of a mount, and take them away. With mu held.
func (m *Mount) enter(c *Client) {
	m.clients[c] = struct{}{}
	if c.pretend {
		m.pretend++
	} else {
		m.hub.changes.Add(1)
	}
}

func (m *Mount) exit(c *Client) {
	_, there := m.clients[c]
	delete(m.clients, c)
	if c.pretend && there {
		m.pretend--
	} else if !c.pretend {
		m.hub.changes.Add(1)
	}
}

// leaver forgets a listener. Who is given to somebody else is still listening.
func (h *Hub) leaver(m *Mount, c *Client, key string, given *bool) func() {
	return func() {
		m.mu.Lock()
		m.exit(c)
		m.mu.Unlock()
		if c.pretend {
			return
		}
		if h.leave(key) && h.OnDisconnect != nil && !*given {
			h.OnDisconnect(c.who())
		}
	}
}

// Serve sends the audio to a listener for as long as they stay connected.
func (h *Hub) Serve(w http.ResponseWriter, r *http.Request, m *Mount, ip string, meta Meta) {
	v := h.welcome(w, r, m, ip, meta)
	if v == nil {
		return
	}
	defer v.leave()
	if meta.Part != nil {
		h.part(r.Context(), m, v, meta)
		return
	}
	if p := m.past.Load(); p != nil && !meta.From.IsZero() {
		m.mu.Lock()
		m.enter(v.c)
		m.mu.Unlock()
		p.play(r.Context(), m, v, meta)
		return
	}
	c, ct, send := v.c, v.kind, v.send
	c.ch = make(chan *chunk, clientBuffer)
	if len(meta.Intro) > 0 && !isOgg(ct) && !h.playIntro(r, m, v, meta.Intro, meta.Burst) {
		// The intro uses the client already registered: it joins the mount only afterwards.
		return
	}
	start := m.wake(meta.Burst)
	m.mu.Lock()
	if m.gone { // while the greeting was playing
		m.mu.Unlock()
		return
	}
	burst := m.tail(meta.Burst)
	if start > 0 { // its encoder may still be catching up: the rest of the reserve comes in a moment
		burst = slices.DeleteFunc(slices.Clone(m.ring), func(b *chunk) bool { return b.till <= start })
	}
	burst = m.own(c, burst)
	head := m.head
	m.enter(c)
	rate := float64(max(m.Bitrate, 64) * 125)
	begins := func(b *chunk) { // a piece arrives when its last sample is ready
		c.from.Store(b.at.Add(-time.Duration(float64(len(b.data)+len(meta.Intro)) / rate * float64(time.Second))).UnixMilli())
	}
	if len(burst) > 0 {
		begins(burst[0])
	} else {
		c.from.Store(time.Now().UnixMilli())
	}
	m.mu.Unlock()
	if isOgg(ct) && len(head) > 0 && !send(head, "") {
		return
	}
	if n := min(len(burst), 4); n > 0 && !isOgg(ct) {
		if !send(aligned(burst[:n]), burst[n-1].title) {
			return
		}
		burst = burst[n:]
	}
	for _, b := range burst {
		if !send(b.data, b.title) {
			return
		}
	}
	if v.flush() != nil {
		return
	}
	h.flow(r.Context().Done(), m, v, meta.MaxDuration, start, len(burst) > 0, begins)
}

// flow passes on the sound as it comes, until somebody has had enough.
func (h *Hub) flow(gone <-chan struct{}, m *Mount, v *visit, most time.Duration, start int64, heard bool, begins func(*chunk)) {
	c := v.c
	var deadline <-chan time.Time
	if most > 0 {
		t := time.NewTimer(most)
		defer t.Stop()
		deadline = t.C
	}
	idle := time.NewTimer(SourceGrace)
	defer idle.Stop()
	next := func(b *chunk) bool {
		if b.till > 0 && b.till <= start { // older than the reserve that was asked
			return true
		}
		if !heard { // the encoder has just started: this is its first piece, and comes from before
			begins(b)
			heard = true
		}
		idle.Reset(SourceGrace)
		return v.send(b.data, b.title) && v.flush() == nil
	}
	for {
		select {
		case b := <-c.ch:
			if !next(b) {
				return
			}
		case <-m.parted:
			for len(c.ch) > 0 {
				if !next(<-c.ch) {
					return
				}
			}
			v.give(false, c.from.Load())
			return
		case <-c.kick:
			return
		case <-gone:
			return
		case <-deadline:
			return
		case <-idle.C:
			return
		}
	}
}

// Trouble tells how many times the sound of a station stopped for a second or more, how long in all, and how many listeners were
// disconnected because their connection could not keep up.
func (h *Hub) Trouble() (holes int64, silent time.Duration, dropped int64) {
	return h.holes.Load(), time.Duration(h.silent.Load()), h.dropped.Load()
}

// Flow is how an address is doing right now.
type Flow struct {
	Online bool         `json:"online"`
	Asleep bool         `json:"asleep"` // nobody listens: it starts with the first one
	Since  *time.Time   `json:"since"`
	In     rate.Reading `json:"in"`  // what the encoder produces
	Out    rate.Reading `json:"out"` // what goes to the listeners
}

func (m *Mount) Flow() Flow {
	f := Flow{Online: m.Online(), In: m.in.Read(), Out: m.out.Read()}
	m.mu.Lock()
	defer m.mu.Unlock()
	f.Asleep = m.src == nil && (m.lazy != nil || m.resting)
	if m.src != nil {
		at := m.src.since
		f.Since = &at
	}
	return f
}

// Heard tells which moment of the broadcast the player with this tag heard first. The others follow from there.
func (h *Hub) Heard(station uint, tag string) (time.Time, bool) {
	if tag == "" {
		return time.Time{}, false
	}
	for _, m := range h.stationMounts(station) {
		m.mu.Lock()
		for c := range m.clients {
			if c.Tag == tag {
				m.mu.Unlock()
				return time.UnixMilli(c.from.Load()), true
			}
		}
		m.mu.Unlock()
	}
	return time.Time{}, false
}

// sleeper returns the master of an address that is encoded on demand, or nil.
func (m *Mount) sleeper() *Mount {
	m.mu.Lock()
	l, already := m.lazy, m.src != nil && !m.awake
	m.mu.Unlock()
	if l == nil || already {
		return nil
	}
	if x := l.Master(); x != nil {
		return x
	}
	return &Mount{} // it never had any sound
}

func (m *Mount) last() time.Time { m.mu.Lock(); defer m.mu.Unlock(); return m.lastData }

func (h *Hub) playIntro(r *http.Request, m *Mount, v *visit, intro []byte, burst float64) bool {
	per := max(m.Bitrate, 64) * 125 // bytes per second
	for off, first := 0, true; off < len(intro); first = false {
		n := per
		if first {
			n = int(float64(per) * max(burst, 1))
		}
		end := min(off+n, len(intro))
		if !v.send(intro[off:end], "") {
			return false
		}
		off = end
		if off < len(intro) {
			select {
			case <-time.After(time.Second):
			case <-m.parted: // the music is already elsewhere
				v.give(false, time.Now().UnixMilli())
				return false
			case <-r.Context().Done():
				return false
			case <-v.c.kick:
				return false
			}
		}
	}
	return true
}

type icyWriter struct {
	w     io.Writer
	rc    *http.ResponseController
	icy   bool
	title string
	said  carry.Titles
}

func (o *icyWriter) Write(b []byte) (int, error) {
	_ = o.rc.SetWriteDeadline(time.Now().Add(30 * time.Second))
	if !o.icy {
		return o.w.Write(b)
	}
	return o.said.Write(o.w.Write, b, o.title)
}

// ---------------------------------------------------------------- HLS

const hlsPerIP = 60 // listeners behind the same address: a school, an office

func hlsKey(station uint, ip, ua, pass string) string {
	return fmt.Sprintf("%d|%s%s", station, Hash(ip, ua), pass)
}

// TouchHLS records the activity of HLS listeners, where there is no permanent connection.
func (h *Hub) TouchHLS(station uint, name, ip, ua, pass string, bytes int64) error {
	k := hlsKey(station, ip, ua, pass)
	h.mu.RLock()
	c := h.hls[k]
	if at, err := netip.ParseAddr(ip); c == nil && err == nil && !at.Unmap().IsPrivate() && !at.Unmap().IsLoopback() { // whoever changes the name of the player at every request would look like a crowd
		n, one := 0, (*Client)(nil)
		for _, x := range h.hls {
			if x.StationID == station && x.IP == ip {
				n, one = n+1, x
			}
		}
		if n >= hlsPerIP {
			c = one
		}
	}
	h.mu.RUnlock()
	if c == nil {
		if h.Allow != nil {
			if err := h.Allow(station, ip, ua); err != nil {
				return err
			}
		}
		c = h.newClient(station, name, "hls", ip, ua)
		c.Pass = pass
		c.lastSeen.Store(time.Now().UnixNano())
		h.mu.Lock()
		if old := h.hls[k]; old != nil {
			c = old
			h.mu.Unlock()
		} else {
			h.hls[k] = c
			h.mu.Unlock()
			h.changes.Add(1)
			if h.OnConnect != nil {
				h.OnConnect(c)
			}
		}
	}
	select {
	case <-c.kick:
		return errors.New("access revoked")
	default:
	}
	c.lastSeen.Store(time.Now().UnixNano())
	c.Bytes.Add(bytes)
	m, _ := h.hlsOut.LoadOrStore(station, &rate.Meter{})
	m.(*rate.Meter).Add(int(bytes))
	return nil
}

// HLSOut measures what goes to the HLS listeners of a station.
func (h *Hub) HLSOut(station uint) rate.Reading {
	if m, ok := h.hlsOut.Load(station); ok {
		return m.(*rate.Meter).Read()
	}
	return rate.Reading{}
}

func (h *Hub) expireHLS() {
	for range time.Tick(5 * time.Second) {
		var gone []*Client
		h.mu.Lock()
		for k, c := range h.hls {
			if time.Since(time.Unix(0, c.lastSeen.Load())) > hlsTTL {
				gone = append(gone, c)
				delete(h.hls, k)
				h.changes.Add(1)
			}
		}
		h.mu.Unlock()
		for _, c := range gone {
			if h.OnDisconnect != nil {
				h.OnDisconnect(c)
			}
		}
	}
}
