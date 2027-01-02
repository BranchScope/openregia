//go:build unix

package carry

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/gob"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"openregia/internal/guard"
)

// The doors of OpenRegia are here: where the listeners come in. Whoever knocks is handed to OpenRegia together with their
// connection, which from then on does not pass through this program. When OpenRegia is about to be replaced it hands them back, with
// a stock of sound; the new one takes them again. The connections belong to this container, so they survive.

// The doors, as they are called in the messages.
const (
	WebDoor    = 'w' // what comes from nginx
	StreamDoor = 's' // the port of the stream
)

// Addresses of the two doors.
var Addresses = map[byte]string{WebDoor: ":8080", StreamDoor: ":8000"}

// DoorSocket is where the connections change hands.
const DoorSocket = "/carrier/doors.sock"

func doorSocket() string {
	if s := os.Getenv("CARRIER_DOORS"); s != "" {
		return s
	}
	return DoorSocket
}

// The messages between the two: one letter, then JSON.
const (
	attach   = 'A' // OpenRegia is here
	keep     = 'K' // a listener, in either direction
	handBack = 'R' // give me the listeners of a station, at a moment of the stock
	empty    = 'E' // these were all
	onAir    = 'M' // the sound of a station is there, or nobody has to expect it
)

type back struct {
	Station string `json:"station"`
	Mark    int    `json:"mark"` // which one of the stock. Below zero: now
	Held    bool   `json:"held"` // only those who wait in silence, and at once
}

type sounds struct {
	Station string `json:"station"`
	On      bool   `json:"on"`
}

const longest = 128 << 10

// pass sends a message, with a connection if there is one.
func pass(c *net.UnixConn, kind byte, v any, with syscall.Conn) error {
	b := []byte{kind}
	if v != nil {
		j, err := json.Marshal(v)
		if err != nil {
			return err
		}
		b = append(b, j...)
	}
	if len(b) > longest {
		return errors.New("too long")
	}
	_ = c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if with == nil {
		_, _, err := c.WriteMsgUnix(b, nil, nil)
		return err
	}
	raw, err := with.SyscallConn()
	if err != nil {
		return err
	}
	var sent error
	err = raw.Control(func(fd uintptr) { _, _, sent = c.WriteMsgUnix(b, syscall.UnixRights(int(fd)), nil) })
	return errors.Join(err, sent)
}

// take receives a message, and the connection that came with it.
func take(c *net.UnixConn, buf []byte) (kind byte, body []byte, with net.Conn, err error) {
	oob := make([]byte, syscall.CmsgSpace(4*4))
	n, on, _, _, err := c.ReadMsgUnix(buf, oob)
	if err != nil {
		return 0, nil, nil, err
	}
	if on > 0 {
		all, _ := syscall.ParseSocketControlMessage(oob[:on])
		for _, m := range all {
			fds, _ := syscall.ParseUnixRights(&m)
			for _, fd := range fds {
				syscall.CloseOnExec(fd)
				f := os.NewFile(uintptr(fd), "")
				if with == nil {
					with, _ = net.FileConn(f) // a copy
				}
				f.Close()
			}
		}
	}
	if n == 0 {
		if with != nil {
			with.Close()
		}
		return 0, nil, nil, io.EOF
	}
	if with != nil && with.RemoteAddr() == nil { // who was there has left while the connection changed hands: nobody knows who it was
		with.Close()
		with = nil
	}
	return buf[0], buf[1:n], with, nil
}

// ---------------------------------------------------------------- the side of the carrier

// Porter answers at the doors.
type Porter struct {
	mu     sync.Mutex
	app    *net.UnixConn // OpenRegia, when it is here
	stocks map[string]*room
	asleep map[*guest]struct{} // who waits in silence

	spares map[string]*Spare
	on     map[string]bool // the stations that are on air
	lost   map[string]bool // those that were when OpenRegia went away, and are not yet again
	notice *Notice
	news   chan struct{}  // closed when somebody at the door may come in
	line   map[string]int // who waits there, by address
	booths map[string]*booth

	tidying *time.Timer

	waits, reads time.Duration // for the tests: 0 is the usual
}

// room is a station while its listeners are here.
type room struct {
	*Stock // nil: it is over
	name   string
	guests map[*guest]struct{}
	long   time.Duration // of a round, when it is the spare music
	mark   int           // when they go back
	to     *net.UnixConn // nil: not yet
	change chan struct{} // closed when these change
	end    *time.Timer   // when it goes, if nobody takes its listeners back. It keeps all of the sound in the memory: whoever ends it stops it
}

type guest struct {
	Listener
	conn net.Conn
	gone chan struct{} // for who waits in silence
}

// stay is how long a stock is kept when nobody comes back.
const stay = 30 * time.Minute

// Serve waits for OpenRegia on a socket (unixpacket) until it is closed.
func (p *Porter) Serve(at *net.UnixListener) error {
	for {
		c, err := at.AcceptUnix()
		if err != nil {
			return err
		}
		go func() {
			defer guard.Catch("OpenRegia", c)
			p.handle(c)
		}()
	}
}

func (p *Porter) handle(c *net.UnixConn) {
	defer c.Close()
	buf := make([]byte, longest)
	for {
		kind, b, with, err := take(c, buf)
		if err != nil {
			break
		}
		switch kind {
		case attach:
			p.mu.Lock()
			p.app = c
			p.tell()
			p.mu.Unlock()
		case keep:
			var l Listener
			if with != nil && json.Unmarshal(b, &l) == nil {
				g := &guest{Listener: l, conn: with, gone: make(chan struct{})}
				go func() {
					defer guard.Catch("a listener", g.conn)
					p.keep(g)
				}()
				with = nil
			}
		case handBack:
			var o back
			if json.Unmarshal(b, &o) == nil {
				p.giveBack(c, o)
			}
		case onAir:
			var o sounds
			if json.Unmarshal(b, &o) == nil {
				p.sounds(c, o)
			}
		}
		if with != nil {
			with.Close()
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.app == c {
		p.app = nil
		p.lose()
	}
	for _, r := range p.stocks {
		if r.to == c { // it went away before taking them
			r.set(0, nil)
		}
	}
}

// Put stores what a station plays meanwhile, in place of what was there. False: there is no room for it.
func (p *Porter) Put(s *Stock) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	all := s.Size()
	for name, r := range p.stocks {
		if name != s.Station && !r.Spare {
			all += r.Size()
		}
	}
	if all > StockRoom {
		return false
	}
	p.put(s)
	return true
}

// tidy gives back to the computer the memory of what has just gone: by itself this program would do it only when it needs some more.
// With mu held.
func (p *Porter) tidy() {
	if p.tidying == nil {
		p.tidying = time.AfterFunc(5*time.Second, debug.FreeOSMemory)
	}
	p.tidying.Reset(5 * time.Second)
}

func (p *Porter) put(s *Stock) *room { // with mu held
	if p.stocks == nil {
		p.stocks = map[string]*room{}
	}
	if was := p.stocks[s.Station]; was != nil && len(was.guests) == 0 {
		p.drop(was)
	}
	r := &room{Stock: s, name: s.Station, guests: map[*guest]struct{}{}, change: make(chan struct{})}
	p.stocks[r.name] = r
	r.end = time.AfterFunc(stay, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.app == nil && len(r.guests) > 0 { // OpenRegia is not back yet, and there is somebody to keep company
			r.end.Reset(stay)
			return
		}
		if p.stocks[r.name] == r {
			delete(p.stocks, r.name)
		}
		for g := range r.guests { // the last one who leaves drops it
			g.conn.Close()
		}
		if len(r.guests) == 0 {
			p.drop(r)
		}
	})
	p.tell()
	p.tidy()
	return r
}

// serve takes something from OpenRegia, or tells what is here.
func (p *Porter) serve(c net.Conn, r io.Reader, kind byte, head []byte) {
	defer c.Close()
	if kind == voiceIn {
		p.listenTo(r, head)
		return
	}
	_ = c.SetDeadline(time.Now().Add(15 * time.Second))
	done := false
	switch kind {
	case stockOut:
		to := gob.NewEncoder(c)
		for _, s := range p.Stocks() {
			if s.send(to) != nil {
				return
			}
		}
		_ = to.Encode(&Stock{})
	case spareOut:
		_ = gob.NewEncoder(c).Encode(p.stamps())
	case stockIn:
		s, err := receiveStock(gob.NewDecoder(r))
		done = err == nil && s.Station != "" && p.Put(s)
	case spareIn:
		s := &Spare{}
		done = gob.NewDecoder(r).Decode(s) == nil && s.Station != "" && p.PutSpare(s)
	case noticeIn:
		n := &Notice{}
		if done = gob.NewDecoder(r).Decode(n) == nil; done {
			p.mu.Lock()
			p.notice = n
			p.mu.Unlock()
		}
	}
	if done {
		_, _ = c.Write([]byte{1})
	}
}

// Stocks are the stations that are here.
func (p *Porter) Stocks() (out []*Stock) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, r := range p.stocks {
		if !r.Spare { // OpenRegia did not make it: there is nothing to go on from
			out = append(out, r.Stock)
		}
	}
	return out
}

func (r *room) set(mark int, to *net.UnixConn) { // with mu held
	r.mark, r.to = mark, to
	close(r.change)
	r.change = make(chan struct{})
}

func (p *Porter) giveBack(c *net.UnixConn, o back) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if o.Held {
		for g := range p.asleep {
			if g.Station == o.Station {
				close(g.gone)
				delete(p.asleep, g)
				g.hand(c)
			}
		}
		return
	}
	r := p.stocks[o.Station]
	if r == nil {
		_ = pass(c, empty, o, nil)
		return
	}
	r.set(o.Mark, c)
	if len(r.guests) == 0 {
		p.over(r)
	}
}

// over ends a stock whose listeners went back. With mu held.
func (p *Porter) over(r *room) {
	_ = pass(r.to, empty, back{Station: r.name}, nil)
	p.drop(r)
}

// Bye tells OpenRegia that this program is about to end, while who listens through it can still be told.
func (p *Porter) Bye() {
	p.mu.Lock()
	app := p.app
	p.mu.Unlock()
	if app != nil {
		app.Close()
		time.Sleep(300 * time.Millisecond)
	}
}

// drop forgets a stock that nobody is hearing. With mu held.
func (p *Porter) drop(r *room) {
	if p.stocks[r.name] == r {
		delete(p.stocks, r.name)
	}
	r.end.Stop()
	r.Stock = nil // a timer that was stopped may go on holding the room, until its time comes
	p.tidy()
}

// hand gives a listener to OpenRegia.
func (g *guest) hand(to *net.UnixConn) {
	if t, ok := g.conn.(syscall.Conn); ok {
		_ = g.conn.SetDeadline(time.Time{})
		_ = pass(to, keep, g.Listener, t)
	}
	g.conn.Close()
}

// keep looks after a listener until OpenRegia takes them back, or they leave.
func (p *Porter) keep(g *guest) {
	p.mu.Lock()
	r := p.stocks[g.Station]
	var reel *Reel
	if r != nil {
		reel = r.Reels[g.Mount]
	}
	if reel == nil || g.Held || len(reel.Pieces) == 0 {
		g.Held = true
		if p.asleep == nil {
			p.asleep = map[*guest]struct{}{}
		}
		p.asleep[g] = struct{}{}
		p.mu.Unlock()
		p.hold(g)
		return
	}
	r.guests[g] = struct{}{}
	p.mu.Unlock()
	back := r.play(p, g, reel)
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(r.guests, g)
	if back && r.to != nil {
		g.hand(r.to)
	} else {
		g.conn.Close()
	}
	switch {
	case len(r.guests) > 0 || r.Stock == nil:
	case r.to != nil:
		p.over(r)
	case p.stocks[r.name] != r: // another one has its place already
		p.drop(r)
	}
}

// hold waits in silence.
func (p *Porter) hold(g *guest) {
	select {
	case <-g.gone:
	case <-time.After(3 * time.Minute):
		p.mu.Lock()
		defer p.mu.Unlock()
		if _, ok := p.asleep[g]; ok {
			delete(p.asleep, g)
			g.conn.Close()
		}
	}
}

// early is how much before its time each piece leaves: it makes up for the moment in which the sound changes hands.
const early = 300 * time.Millisecond

// play sends the sound when it is due. True: it is time to go back.
func (r *room) play(p *Porter, g *guest, reel *Reel) bool {
	turns := uint32(0) // how many times the sound began again
	write := func(b []byte) (int, error) {
		_ = g.conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
		return g.conn.Write(b)
	}
	send := func(x Piece) bool {
		if turns > 0 && len(reel.Opens) > 0 {
			x.Data = another(x.Data, turns)
		}
		var k int
		var err error
		if g.Titled {
			k, err = g.Titles.Write(write, x.Data, x.Title)
		} else {
			k, err = write(x.Data)
		}
		g.Bytes += int64(k)
		return err == nil
	}
	n := 0
	if g.New {
		head := reel.Head
		if g.Titled = g.Titled && reel.Titled != ""; g.Titled {
			head = reel.Titled
			g.Titles = Titles{Left: TitleEvery}
		}
		from := time.Since(r.Began) - Reserve
		n = min(reel.at(from), len(reel.Pieces)-1)
		if _, err := write(append([]byte(head), reel.opening(n)...)); err != nil {
			return false
		}
		for _, x := range reel.Before {
			if x.At >= from && !send(x) {
				return false
			}
		}
	}
	length, turn := r.Length(), time.Duration(0)
	if r.Spare {
		length = r.long
	}
	for ; ; n++ {
		if n >= len(reel.Pieces) { // nobody came back yet
			turns++
			if s := p.spare(g.Station); s != nil && s.Reels[g.Mount] != nil && s.Reels[g.Mount] != reel && !r.Spare {
				turn, length, reel, n = turn+length, s.Long, s.Reels[g.Mount], 0
			} else { // better the same music again than silence
				again := time.Duration(0)
				if len(r.Marks) > 0 && len(reel.Marks) > 0 {
					again = r.Marks[0]
				}
				if length-again < 10*time.Second {
					return false
				}
				turn += length - again
				n = reel.at(again)
			}
		}
		x := reel.Pieces[n]
		for {
			p.mu.Lock()
			mark, to, change := r.mark, r.to, r.change
			p.mu.Unlock()
			if to != nil && (mark < 0 || mark >= len(reel.Marks) || n >= reel.Marks[mark]) {
				return true
			}
			wait := time.Until(r.Began.Add(x.At + turn - early))
			if wait <= 0 {
				break
			}
			select {
			case <-time.After(wait):
			case <-change:
				continue
			}
			break
		}
		if !send(x) {
			return false
		}
	}
}

// Answer looks after a door until it is closed.
func (p *Porter) Answer(door byte, at net.Listener) error {
	for {
		c, err := at.Accept()
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				continue
			}
			if errors.Is(err, syscall.EMFILE) || errors.Is(err, syscall.ENFILE) || errors.Is(err, syscall.ECONNABORTED) {
				time.Sleep(50 * time.Millisecond)
				continue
			}
			return err
		}
		p.mu.Lock()
		app, alone := p.app, len(p.stocks) == 0 && len(p.lost) == 0
		p.mu.Unlock()
		if app != nil && alone { // as always: a word, and they are in
			if pass(app, door, nil, c.(syscall.Conn)) == nil {
				c.Close()
				continue
			}
		}
		go func() {
			defer guard.Catch("the door", c)
			p.meet(door, c)
		}()
	}
}

// request is the head of a request, still to be read by who will answer.
type request struct {
	*http.Request
	head []byte
}

// peek returns nil if it is not the request of a player or of a page.
func peek(c net.Conn) *request {
	raw, err := c.(syscall.Conn).SyscallConn()
	if err != nil {
		return nil
	}
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	defer c.SetReadDeadline(time.Time{})
	buf := make([]byte, 16<<10)
	had, n := 0, 0
	var bad error
	err = raw.Read(func(fd uintptr) bool {
		n, _, bad = syscall.Recvfrom(int(fd), buf, syscall.MSG_PEEK)
		if bad == syscall.EAGAIN || bad == syscall.EINTR {
			return false
		}
		if bad != nil || n == 0 || n == len(buf) || n >= 4 && string(buf[:4]) != "GET " || bytes.Contains(buf[:n], []byte("\r\n\r\n")) {
			return true
		}
		same := n == had
		had = n
		return same // the other side said all it had to say
	})
	end := bytes.Index(buf[:max(n, 0)], []byte("\r\n\r\n"))
	if err != nil || bad != nil || end < 0 {
		return nil
	}
	head := buf[:end+4]
	q, err := http.ReadRequest(bufio.NewReader(bytes.NewReader(head)))
	if err != nil {
		return nil
	}
	return &request{q, head}
}

// answer serves somebody from the stock.
func (p *Porter) answer(s *Stock, c net.Conn, r *request) {
	if _, err := io.ReadFull(c, make([]byte, len(r.head))); err != nil { // now it is ours
		c.Close()
		return
	}
	if name, ok := strings.CutPrefix(r.URL.Path, "/listen/"); ok || s.direct(r.URL.Path) {
		name = strings.TrimPrefix(name, "/")
		if !strings.Contains(name, "/") || s.Reels[name] == nil {
			name = s.Main
		}
		p.keep(&guest{Listener: Listener{Station: s.Station, Mount: name, Titled: r.Header.Get("Icy-MetaData") == "1", New: true, Since: time.Now(), Asked: r.head}, conn: c, gone: make(chan struct{})})
		return
	}
	b, kind := s.Ask(context.Background(), r.URL)
	if b == nil {
		say(c, "404 Not Found", nil)
		return
	}
	say(c, "200 OK", b, "Content-Type: "+kind, "Access-Control-Allow-Origin: *", "Cache-Control: no-cache", "X-Content-Type-Options: nosniff")
}

// say answers a request whose head has been read, and hangs up.
func say(c net.Conn, status string, body []byte, heads ...string) {
	defer c.Close()
	_ = c.SetWriteDeadline(time.Now().Add(30 * time.Second))
	head := "HTTP/1.1 " + status + "\r\n"
	for _, h := range heads {
		head += h + "\r\n"
	}
	if _, err := c.Write(append([]byte(head+"Content-Length: "+strconv.Itoa(len(body))+"\r\nConnection: close\r\n\r\n"), body...)); err != nil {
		return
	}
	if t, ok := c.(*net.TCPConn); ok && t.CloseWrite() == nil { // what it was still sending would tear the answer away
		_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, _ = io.CopyN(io.Discard, c, 1<<20)
	}
}

// Ask finds a file, waiting for it if it is about to be there. nil: there is none.
func (s *Stock) Ask(ctx context.Context, u *url.URL) ([]byte, string) {
	mark := int64(0)
	if n, err := strconv.ParseInt(u.Query().Get("_HLS_msn"), 10, 64); err == nil {
		part, err := strconv.ParseInt(u.Query().Get("_HLS_part"), 10, 64)
		if err != nil {
			part = 999
		}
		mark = n*1000 + part
	}
	f, wait := s.Find(u.Path, mark)
	if f == nil {
		return nil, ""
	}
	if wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return nil, ""
		}
	}
	return f.Data, f.Type
}

// ---------------------------------------------------------------- the side of OpenRegia

// Doors is how OpenRegia talks with the porter.
type Doors struct {
	c  *net.UnixConn
	mu sync.Mutex
}

// Knock finds the porter. It fails where the separate program is not installed, or is an older one.
func Knock() (*Doors, error) {
	c, err := net.DialUnix("unixpacket", nil, &net.UnixAddr{Name: doorSocket(), Net: "unixpacket"})
	if err != nil {
		return nil, err
	}
	return &Doors{c: c}, nil
}

func (d *Doors) Close() { d.c.Close() }

// Attach asks for who comes in from now on.
func (d *Doors) Attach() error { return d.pass(attach, nil, nil) }

func (d *Doors) pass(kind byte, v any, with syscall.Conn) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return pass(d.c, kind, v, with)
}

// Keep entrusts a listener. The connection can be closed on this side afterwards.
func (d *Doors) Keep(l Listener, c syscall.Conn) error { return d.pass(keep, l, c) }

// GiveBack asks for the listeners of a station at one of the marks of its stock, or now if it is below zero. They arrive one by
// one: see Run.
func (d *Doors) GiveBack(station string, mark int) error {
	return d.pass(handBack, back{Station: station, Mark: mark}, nil)
}

// GiveHeld asks for those who wait in silence.
func (d *Doors) GiveHeld(station string) error {
	return d.pass(handBack, back{Station: station, Held: true}, nil)
}

// Sounds tells that a station is on air, and takes back who was hearing the spare music meanwhile. Off: nobody has to expect it.
func (d *Doors) Sounds(station string, on bool) error {
	return d.pass(onAir, sounds{station, on}, nil)
}

// Visitors is what arrives from the porter.
type Visitors struct {
	In   func(door byte, c net.Conn)
	Back func(l Listener, c net.Conn)
	All  func(station string) // nobody of that station is left there
}

// Run receives until the porter goes away.
func (d *Doors) Run(v Visitors) error {
	buf := make([]byte, longest)
	for {
		kind, b, with, err := take(d.c, buf)
		if err != nil {
			return err
		}
		switch {
		case (kind == WebDoor || kind == StreamDoor) && with != nil:
			v.In(kind, with)
			continue
		case kind == keep && with != nil:
			var l Listener
			if json.Unmarshal(b, &l) == nil {
				v.Back(l, with)
				continue
			}
		case kind == empty:
			var o back
			if json.Unmarshal(b, &o) == nil {
				v.All(o.Station)
			}
		}
		if with != nil {
			with.Close()
		}
	}
}

// Store leaves a stock with the program, before the listeners.
func Store(s *Stock) error { return give(stockIn, s.send) }

// StoreSpare leaves what a station plays when nothing was prepared.
func StoreSpare(s *Spare) error { return leave(spareIn, s) }

// Tell leaves the page that people see meanwhile.
func Tell(n *Notice) error { return leave(noticeIn, n) }

// Stored are the stocks that the program has: what people are hearing now.
func Stored() (all []*Stock, err error) {
	err = ask(stockOut, func(from *gob.Decoder) error {
		for {
			s, err := receiveStock(from)
			if err != nil || s.Station == "" {
				return err
			}
			all = append(all, s)
		}
	})
	return
}

// Stamps says what the spare sounds it has were made from, by station. The page has no name.
func Stamps() (all map[string]string, err error) {
	err = ask(spareOut, func(from *gob.Decoder) error { return from.Decode(&all) })
	return
}

func leave(kind byte, v any) error {
	return give(kind, func(to *gob.Encoder) error { return to.Encode(v) })
}

func give(kind byte, write func(*gob.Encoder) error) error {
	c, err := net.DialTimeout("unix", socket(), time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(15 * time.Second))
	if err := send(c, kind, nil); err != nil {
		return err
	}
	w := bufio.NewWriterSize(c, 1<<16)
	if err := errors.Join(write(gob.NewEncoder(w)), w.Flush()); err != nil {
		return err
	}
	_, err = io.ReadFull(c, make([]byte, 1)) // it has it
	return err
}

func ask(kind byte, read func(*gob.Decoder) error) error {
	c, err := net.DialTimeout("unix", socket(), time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(15 * time.Second))
	if err := send(c, kind, nil); err != nil {
		return err
	}
	return read(gob.NewDecoder(c))
}

// Voice is the sound of a station on its way to the calls.
type Voice struct{ c net.Conn }

// Speak begins to send it. The calls find it at the door for the programs next to us, at /voice/ and the key.
func Speak(station, key string) (*Voice, error) {
	c, err := net.DialTimeout("unix", socket(), time.Second)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(booking{station, key})
	if err == nil {
		err = send(c, voiceIn, b)
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	return &Voice{c}, nil
}

// Say sends a piece of Opus, 20 milliseconds long. at is when it is on air, and n its number in the broadcast: the count goes on after
// an update, so that what comes later takes the place of what was prepared at the same point of the music.
func (v *Voice) Say(at time.Time, n int64, packet []byte) error {
	_ = v.c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	b := binary.BigEndian.AppendUint64(make([]byte, 0, 16+len(packet)), uint64(at.UnixMicro()))
	return send(v.c, piece, append(binary.BigEndian.AppendUint64(b, uint64(n)), packet...))
}

func (v *Voice) Close() { v.c.Close() }
