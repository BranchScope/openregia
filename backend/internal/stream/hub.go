// Package stream distribuisce l'audio agli ascoltatori.
//
// Ogni mount ha una sorgente (Liquidsoap o un relay) e molti ascoltatori.
// Se la sorgente cade, gli ascoltatori restano collegati in attesa: un riavvio
// della regia non li disconnette.
package stream

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	metaInt      = 16000
	clientBuffer = 768
	// SourceGrace è quanto un ascoltatore aspetta il ritorno della sorgente.
	SourceGrace = 90 * time.Second
	hlsTTL      = 40 * time.Second
)

type chunk struct {
	data  []byte
	title string
	head  []byte // intestazioni Ogg da inviare a chi entra da qui
}

type Client struct {
	ID        uint64
	RecordID  uint // riga nella tabella listeners
	StationID uint
	Mount     string
	Kind      string
	IP        string
	UserAgent string
	Hash      string
	Started   time.Time
	Bytes     atomic.Int64

	ch       chan chunk
	kick     chan struct{}
	kickOnce sync.Once
	lastSeen atomic.Int64
	ready    chan struct{} // chiuso quando RecordID è valorizzato
}

func (c *Client) Kick() { c.kickOnce.Do(func() { close(c.kick) }) }

// SetRecord collega l'ascoltatore alla sua riga di statistica.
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
	StationID uint
	Key       string // stazione/mount
	Bitrate   int

	mu       sync.Mutex
	ctype    string
	title    string
	src      *source
	ring     []chunk
	ringSize int
	head     []byte
	clients  map[*Client]struct{}
	lastData time.Time
}

type source struct {
	close func()
	since time.Time
}

type Hub struct {
	mu     sync.RWMutex
	mounts map[string]*Mount
	hls    map[string]*Client
	nextID atomic.Uint64

	OnConnect    func(*Client)
	OnDisconnect func(*Client)
	// Allow decide se un ascoltatore può entrare (blocchi, limiti).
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

// Sync allinea i mount di una stazione alla configurazione. Chi ascolta un mount
// ancora esistente non viene toccato.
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
			h.mounts[k] = &Mount{StationID: stationID, Key: k, Bitrate: br, clients: map[*Client]struct{}{}}
		}
	}
	h.mu.Unlock()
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

// Clients elenca gli ascoltatori collegati a una stazione (0 = tutte).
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

// Count restituisce il totale della stazione e il dettaglio per mount.
func (h *Hub) Count(stationID uint) (Counts, map[string]Counts) {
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

// ---------------------------------------------------------------- sorgenti

func (m *Mount) Online() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.src != nil && time.Since(m.lastData) < 15*time.Second
}

func (m *Mount) SetTitle(t string) {
	m.mu.Lock()
	m.title = t
	m.mu.Unlock()
}

func (m *Mount) Title() string { m.mu.Lock(); defer m.mu.Unlock(); return m.title }

func isOgg(ct string) bool { return strings.Contains(ct, "ogg") || strings.Contains(ct, "opus") }

// Publish legge l'audio dalla sorgente fino alla sua chiusura. Una nuova sorgente
// sostituisce la precedente: evita di restare bloccati su una connessione morta.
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
	for {
		n, err := r.Read(buf)
		if n > 0 {
			d := make([]byte, n)
			copy(d, buf[:n])
			if !m.push(s, d, false) {
				return nil
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

func (m *Mount) push(s *source, d []byte, header bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.src != s {
		return false
	}
	m.lastData = time.Now()
	c := chunk{data: d, title: m.title}
	if header {
		c.head = nil
	} else {
		c.head = m.head
	}
	limit := max(m.Bitrate, 64) * 125 * 5 // circa 5 secondi di audio per partire subito
	if header {
		// le intestazioni Ogg non vanno nel buffer iniziale: chi entra le riceve a parte
	} else {
		m.ring = append(m.ring, c)
		m.ringSize += len(d)
		for m.ringSize-len(m.ring[0].data) > limit {
			m.ringSize -= len(m.ring[0].data)
			m.ring[0] = chunk{}
			m.ring = m.ring[1:]
		}
	}
	for cl := range m.clients {
		select {
		case cl.ch <- c:
		default: // troppo lento: meglio farlo ricollegare che consumare memoria
			delete(m.clients, cl)
			cl.Kick()
		}
	}
	return true
}

// readOgg spezza il flusso in pagine e tiene da parte le intestazioni, così chi si
// collega a metà brano può decodificare subito (Vorbis, Opus e FLAC).
func (m *Mount) readOgg(s *source, r io.Reader) error {
	var head []byte
	inHead := false
	for {
		page, err := readPage(r)
		if err != nil {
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
			head, inHead = nil, true
		}
		if inHead && zero {
			head = append(head, page...)
			m.mu.Lock()
			m.head = append([]byte(nil), head...)
			m.ring, m.ringSize = nil, 0 // un nuovo brano ha nuove intestazioni
			m.mu.Unlock()
			if !m.push(s, page, true) {
				return nil
			}
			continue
		}
		inHead = false
		if !m.push(s, page, false) {
			return nil
		}
	}
}

func readPage(r io.Reader) ([]byte, error) {
	h := make([]byte, 27, 4096)
	if _, err := io.ReadFull(r, h); err != nil {
		return nil, err
	}
	for skipped := 0; string(h[:4]) != "OggS"; skipped++ { // risincronizza dopo dati spuri
		if skipped > 1<<17 {
			return nil, errors.New("flusso Ogg non riconosciuto")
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

// ---------------------------------------------------------------- ascoltatori

func (h *Hub) newClient(station uint, mount, kind, ip, ua string) *Client {
	c := &Client{ID: h.nextID.Add(1), StationID: station, Mount: mount, Kind: kind, IP: ip, UserAgent: ua, Hash: Hash(ip, ua),
		Started: time.Now(), kick: make(chan struct{}), ready: make(chan struct{})}
	return c
}

type Meta struct {
	Name, Genre, Description, URL string
	Intro                         []byte
	MaxDuration                   time.Duration
}

// syncOffset trova l'inizio del primo frame MP3/AAC, per non far partire il
// lettore a metà di un frame.
func syncOffset(b []byte) int {
	for i := 0; i+1 < len(b); i++ {
		if b[i] == 0xFF && b[i+1]&0xE0 == 0xE0 {
			return i
		}
	}
	return 0
}

// Serve manda l'audio a un ascoltatore finché resta collegato.
func (h *Hub) Serve(w http.ResponseWriter, r *http.Request, m *Mount, ip string, meta Meta) {
	ua := r.UserAgent()
	if h.Allow != nil {
		if err := h.Allow(m.StationID, ip, ua); err != nil {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
	}
	m.mu.Lock()
	ct := m.ctype
	online := m.src != nil
	m.mu.Unlock()
	if ct == "" || (!online && time.Since(m.last()) > SourceGrace) {
		w.Header().Set("Retry-After", "5")
		http.Error(w, "La stazione non sta trasmettendo", http.StatusServiceUnavailable)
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
	w.WriteHeader(200)
	rc := http.NewResponseController(w)
	out := &icyWriter{w: w, icy: icy, left: metaInt, rc: rc}

	c := h.newClient(m.StationID, m.Key, "stream", ip, ua)
	c.ch = make(chan chunk, clientBuffer)
	if h.OnConnect != nil {
		h.OnConnect(c)
	}
	defer func() {
		m.mu.Lock()
		delete(m.clients, c)
		m.mu.Unlock()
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
	if len(meta.Intro) > 0 && !isOgg(ct) && !h.playIntro(r, c, send, meta.Intro, m.Bitrate) {
		// L'introduzione usa il client già registrato: entra nel mount solo dopo.
		return
	}
	m.mu.Lock()
	burst := append([]chunk(nil), m.ring...)
	head := m.head
	m.clients[c] = struct{}{}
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

func (m *Mount) last() time.Time { m.mu.Lock(); defer m.mu.Unlock(); return m.lastData }

func (h *Hub) playIntro(r *http.Request, c *Client, send func([]byte, string) bool, intro []byte, bitrate int) bool {
	per := max(bitrate, 64) * 125 // byte al secondo
	for off, first := 0, true; off < len(intro); first = false {
		n := per
		if first {
			n = per * 4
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

// TouchHLS registra l'attività di chi ascolta in HLS, dove non esiste una connessione fissa.
func (h *Hub) TouchHLS(station uint, name, ip, ua string, bytes int64) error {
	k := fmt.Sprintf("%d|%s", station, Hash(ip, ua))
	h.mu.RLock()
	c := h.hls[k]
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
			if h.OnConnect != nil {
				h.OnConnect(c)
			}
		}
	}
	select {
	case <-c.kick:
		return errors.New("accesso revocato")
	default:
	}
	c.lastSeen.Store(time.Now().UnixNano())
	c.Bytes.Add(bytes)
	return nil
}

func (h *Hub) expireHLS() {
	for range time.Tick(5 * time.Second) {
		var gone []*Client
		h.mu.Lock()
		for k, c := range h.hls {
			if time.Since(time.Unix(0, c.lastSeen.Load())) > hlsTTL {
				gone = append(gone, c)
				delete(h.hls, k)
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
