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
	"time"

	"openregia/internal/i18n"
	"openregia/internal/rate"
)

const (
	metaInt = 16000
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

	from     atomic.Int64 // the moment of the broadcast its first second belongs to, in milliseconds
	ch       chan *chunk
	kick     chan struct{}
	kickOnce sync.Once
	lastSeen atomic.Int64
	ready    chan struct{} // closed when RecordID is set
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

	mu       sync.Mutex
	ctype    string
	title    string
	src      *source
	ring     []*chunk
	ringSize int
	head     []byte
	clients  map[*Client]struct{}
	taps     map[chan []byte]struct{}
	lastData time.Time
	in, out  rate.Meter
}

// Master is the content type of the sound as it comes out of the station, before any encoder: samples of 16 bits, in
// stereo, 44100 per second. It stays inside this server.
const Master = "audio/wav"

// MasterHead is what a WAV file without an end starts with.
func MasterHead() []byte {
	b := append([]byte("RIFF"), 0xff, 0xff, 0xff, 0xff)
	b = append(b, "WAVEfmt "...)
	for _, v := range []uint32{16, 1 | 2<<16, 44100, 44100 * 4, 4 | 16<<16} {
		b = binary.LittleEndian.AppendUint32(b, v)
	}
	return append(append(b, "data"...), 0xff, 0xff, 0xff, 0xff)
}

type source struct {
	close func()
	since time.Time
}

type Hub struct {
	mu     sync.RWMutex
	mounts map[string]*Mount
	hls    map[string]*Client
	hlsOut sync.Map // station -> *rate.Meter
	nextID atomic.Uint64

	changes atomic.Uint64 // goes up every time somebody comes or goes
	counted sync.Map      // station -> *count, good until then

	OnConnect    func(*Client)
	OnDisconnect func(*Client)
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
func (h *Hub) Sync(stationID uint, want map[string]int) {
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
			m.Bitrate = br
			m.StationID = stationID
			m.mu.Unlock()
		} else {
			h.mounts[k] = &Mount{hub: h, StationID: stationID, Key: k, Bitrate: br, clients: map[*Client]struct{}{}}
		}
	}
	h.mu.Unlock()
	h.changes.Add(1)
	for _, m := range gone {
		m.mu.Lock()
		if m.src != nil {
			m.src.close()
		}
		for c := range m.clients {
			c.Kick()
		}
		m.mu.Unlock()
	}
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
	for _, m := range h.mounts {
		if stationID == 0 || m.StationID == stationID {
			m.mu.Lock()
			for c := range m.clients {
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

func (m *Mount) Online() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.src != nil && time.Since(m.lastData) < 15*time.Second
}

// Tap hands the sound of an address to a part of OpenRegia, which does not count as a listener.
// The channel closes if whoever reads it falls behind.
func (m *Mount) Tap() (sound <-chan []byte, stop func()) { return m.TapFrom(0) }

// TapFrom starts with the last seconds that went out.
func (m *Mount) TapFrom(sec float64) (sound <-chan []byte, stop func()) {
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

func (m *Mount) Title() string { m.mu.Lock(); defer m.mu.Unlock(); return m.title }

func isOgg(ct string) bool { return strings.Contains(ct, "ogg") || strings.Contains(ct, "opus") }

// Publish reads the audio from the source until it closes. A new source replaces the
// previous one: it avoids getting stuck on a dead connection.
func (h *Hub) Publish(m *Mount, ctype string, r io.Reader, closeFn func()) error {
	s := &source{closeFn, time.Now()}
	m.mu.Lock()
	if m.src != nil {
		m.src.close()
	}
	m.src, m.ctype, m.lastData = s, ctype, time.Now()
	m.ring, m.ringSize = nil, 0
	if !isOgg(ctype) {
		m.head = nil
	}
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		if m.src == s {
			m.src = nil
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

// piece is the size of what travels together, at the quality of the mount.
func (m *Mount) piece() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.bytes(pieceLength)
}

func (m *Mount) push(s *source, d []byte, header bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.src != s {
		return false
	}
	m.lastData = time.Now()
	m.in.Add(len(d))
	m.out.Add(len(d) * len(m.clients))
	c := &chunk{data: d, title: m.title, at: m.lastData}
	if !header { // whoever joins gets the headers of an Ogg stream separately
		m.ring = append(m.ring, c)
		m.ringSize += len(d)
		for limit := m.bytes(MaxBurst); m.ringSize-len(m.ring[0].data) > limit; m.ring = m.ring[1:] {
			m.ringSize -= len(m.ring[0].data)
			m.ring[0] = nil
		}
	}
	for t := range m.taps {
		select {
		case t <- d:
		default: // stuck: it will come back by itself
			delete(m.taps, t)
			close(t)
		}
	}
	for cl := range m.clients {
		select {
		case cl.ch <- c:
		default: // too slow: better to have it reconnect than to eat up memory
			delete(m.clients, cl)
			m.hub.changes.Add(1)
			cl.Kick()
		}
	}
	return true
}

const maxHead = 8 << 20 // of an Ogg stream: covers can be in there

// readOgg splits the stream into pages and sets the headers aside, so whoever connects
// halfway through a track can decode right away (Vorbis, Opus and FLAC).
func (m *Mount) readOgg(s *source, r io.Reader) error {
	var head, pages []byte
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

// syncOffset finds the start of the first MP3/AAC frame, so the player does not start in
// the middle of a frame.
func syncOffset(b []byte) int {
	for i := 0; i+1 < len(b); i++ {
		if b[i] == 0xFF && b[i+1]&0xE0 == 0xE0 {
			return i
		}
	}
	return 0
}

// Serve sends the audio to a listener for as long as they stay connected.
func (h *Hub) Serve(w http.ResponseWriter, r *http.Request, m *Mount, ip string, meta Meta) {
	ua := r.UserAgent()
	if h.Allow != nil {
		if err := h.Allow(m.StationID, ip, ua); err != nil {
			http.Error(w, i18n.Error(i18n.Lang(r), err), http.StatusForbidden)
			return
		}
	}
	m.mu.Lock()
	ct := m.ctype
	online := m.src != nil
	m.mu.Unlock()
	if ct == "" || (!online && time.Since(m.last()) > SourceGrace) {
		w.Header().Set("Retry-After", "5")
		http.Error(w, i18n.T(i18n.Lang(r), "the_station_isnt_broadcasting"), http.StatusServiceUnavailable)
		return
	}
	icy := r.Header.Get("Icy-MetaData") == "1" && !isOgg(ct)
	hd := w.Header()
	hd.Set("Content-Type", ct)
	hd.Set("Cache-Control", "no-cache, no-store")
	hd.Set("Access-Control-Allow-Origin", "*")
	hd.Set("Access-Control-Expose-Headers", "Icy-MetaInt, Icy-Name, Icy-Br")
	hd.Set("X-Accel-Buffering", "no")
	hd.Set("Accept-Ranges", "none")
	hd["icy-name"] = []string{oneLine(meta.Name)}
	hd["icy-genre"] = []string{oneLine(meta.Genre)}
	hd["icy-description"] = []string{oneLine(meta.Description)}
	hd["icy-url"] = []string{oneLine(meta.URL)}
	hd["icy-br"] = []string{strconv.Itoa(m.Bitrate)}
	if icy {
		hd["icy-metaint"] = []string{strconv.Itoa(metaInt)}
	}
	if r.Method == http.MethodHead {
		return
	}
	hd.Set("Transfer-Encoding", "identity") // neither a length nor chunks, as every radio does: each piece leaves in one go
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	out := &icyWriter{w: w, icy: icy, left: metaInt, rc: rc}

	c := h.newClient(m.StationID, m.Key, "stream", ip, ua)
	c.ch, c.Tag = make(chan *chunk, clientBuffer), meta.Tag
	if h.OnConnect != nil {
		h.OnConnect(c)
	}
	defer func() {
		m.mu.Lock()
		delete(m.clients, c)
		m.mu.Unlock()
		h.changes.Add(1)
		if h.OnDisconnect != nil {
			h.OnDisconnect(c)
		}
	}()
	send := func(b []byte, title string) bool {
		out.title = title
		n, err := out.Write(b)
		c.Bytes.Add(int64(n))
		return err == nil
	}
	if len(meta.Intro) > 0 && !isOgg(ct) && !h.playIntro(r, c, send, meta.Intro, m.Bitrate, meta.Burst) {
		// The intro uses the client already registered: it joins the mount only afterwards.
		return
	}
	m.mu.Lock()
	burst := m.tail(meta.Burst)
	head := m.head
	m.clients[c] = struct{}{}
	h.changes.Add(1)
	rate := float64(max(m.Bitrate, 64) * 125)
	first := time.Now()
	if len(burst) > 0 { // a piece arrives when its last sample is ready
		first = burst[0].at.Add(-time.Duration(float64(len(burst[0].data)) / rate * float64(time.Second)))
	}
	c.from.Store(first.Add(-time.Duration(float64(len(meta.Intro)) / rate * float64(time.Second))).UnixMilli())
	m.mu.Unlock()
	if isOgg(ct) && len(head) > 0 && !send(head, "") {
		return
	}
	for i, b := range burst {
		d := b.data
		if i == 0 && !isOgg(ct) {
			d = d[syncOffset(d):]
		}
		if !send(d, b.title) {
			return
		}
	}
	if rc.Flush() != nil {
		return
	}
	var deadline <-chan time.Time
	if meta.MaxDuration > 0 {
		t := time.NewTimer(meta.MaxDuration)
		defer t.Stop()
		deadline = t.C
	}
	idle := time.NewTimer(SourceGrace)
	defer idle.Stop()
	for {
		select {
		case b := <-c.ch:
			if !send(b.data, b.title) || rc.Flush() != nil {
				return
			}
			idle.Reset(SourceGrace)
		case <-c.kick:
			return
		case <-r.Context().Done():
			return
		case <-deadline:
			return
		case <-idle.C:
			return
		}
	}
}

// Flow is how an address is doing right now.
type Flow struct {
	Online bool         `json:"online"`
	Since  *time.Time   `json:"since"`
	In     rate.Reading `json:"in"`  // what the encoder produces
	Out    rate.Reading `json:"out"` // what goes to the listeners
}

func (m *Mount) Flow() Flow {
	f := Flow{Online: m.Online(), In: m.in.Read(), Out: m.out.Read()}
	m.mu.Lock()
	defer m.mu.Unlock()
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

func (m *Mount) last() time.Time { m.mu.Lock(); defer m.mu.Unlock(); return m.lastData }

func (h *Hub) playIntro(r *http.Request, c *Client, send func([]byte, string) bool, intro []byte, bitrate int, burst float64) bool {
	per := max(bitrate, 64) * 125 // bytes per second
	for off, first := 0, true; off < len(intro); first = false {
		n := per
		if first {
			n = int(float64(per) * max(burst, 1))
		}
		end := min(off+n, len(intro))
		if !send(intro[off:end], "") {
			return false
		}
		off = end
		if off < len(intro) {
			select {
			case <-time.After(time.Second):
			case <-r.Context().Done():
				return false
			case <-c.kick:
				return false
			}
		}
	}
	return true
}

func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 32 {
			return ' '
		}
		return r
	}, s)
}

type icyWriter struct {
	w     io.Writer
	rc    *http.ResponseController
	icy   bool
	left  int
	title string
	sent  string
	begun bool
}

func (o *icyWriter) Write(b []byte) (int, error) {
	_ = o.rc.SetWriteDeadline(time.Now().Add(30 * time.Second))
	if !o.icy {
		return o.w.Write(b)
	}
	total := 0
	for len(b) > 0 {
		n := min(o.left, len(b))
		k, err := o.w.Write(b[:n])
		total += k
		if err != nil {
			return total, err
		}
		b = b[n:]
		o.left -= n
		if o.left == 0 {
			if _, err := o.w.Write(o.block()); err != nil {
				return total, err
			}
			o.left = metaInt
		}
	}
	return total, nil
}

func (o *icyWriter) block() []byte {
	if o.begun && o.title == o.sent {
		return []byte{0}
	}
	o.begun, o.sent = true, o.title
	return icyBlock(o.title)
}

func icyBlock(title string) []byte {
	t := strings.ReplaceAll(oneLine(title), "';", "’;")
	s := "StreamTitle='" + t + "';"
	if len(s) > 255*16 {
		s = "StreamTitle='';"
	}
	n := (len(s) + 15) / 16
	b := make([]byte, 1+n*16)
	b[0] = byte(n)
	copy(b[1:], s)
	return b
}

// ---------------------------------------------------------------- HLS

const hlsPerIP = 60 // listeners behind the same address: a school, an office

// TouchHLS records the activity of HLS listeners, where there is no permanent connection.
func (h *Hub) TouchHLS(station uint, name, ip, ua string, bytes int64) error {
	k := fmt.Sprintf("%d|%s", station, Hash(ip, ua))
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
