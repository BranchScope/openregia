//go:build unix

package carry

import (
	"bufio"
	"bytes"
	"context"
	"encoding/gob"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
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
)

type back struct {
	Station string `json:"station"`
	Mark    int    `json:"mark"` // which one of the stock. Below zero: now
	Held    bool   `json:"held"` // only those who wait in silence, and at once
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
	return buf[0], buf[1:n], with, nil
}

// ---------------------------------------------------------------- the side of the carrier

// Porter answers at the doors.
type Porter struct {
	mu     sync.Mutex
	app    *net.UnixConn // OpenRegia, when it is here
	stocks map[string]*room
	asleep map[*guest]struct{} // who waits in silence
}

// room is a station while its listeners are here.
type room struct {
	*Stock
	guests map[*guest]struct{}
	mark   int           // when they go back
	to     *net.UnixConn // nil: not yet
	change chan struct{} // closed when these change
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
		go p.handle(c)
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
			p.mu.Unlock()
		case keep:
			var l Listener
			if with != nil && json.Unmarshal(b, &l) == nil {
				go p.keep(&guest{Listener: l, conn: with, gone: make(chan struct{})})
				with = nil
			}
		case handBack:
			var o back
			if json.Unmarshal(b, &o) == nil {
				p.giveBack(c, o)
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
	}
	for _, r := range p.stocks {
		if r.to == c { // it went away before taking them
			r.set(0, nil)
		}
	}
}

// Put stores what a station plays meanwhile, in place of what was there.
func (p *Porter) Put(s *Stock) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stocks == nil {
		p.stocks = map[string]*room{}
	}
	r := &room{Stock: s, guests: map[*guest]struct{}{}, change: make(chan struct{})}
	p.stocks[s.Station] = r
	time.AfterFunc(stay, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.stocks[s.Station] == r {
			delete(p.stocks, s.Station)
		}
		for g := range r.guests {
			g.conn.Close()
		}
	})
}

// stock takes one from OpenRegia, or gives all of them.
func (p *Porter) stock(c net.Conn, r io.Reader, kind byte) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(15 * time.Second))
	if kind == stockOut {
		_ = gob.NewEncoder(c).Encode(p.Stocks())
		return
	}
	s := &Stock{}
	if gob.NewDecoder(r).Decode(s) == nil && s.Station != "" {
		p.Put(s)
		_, _ = c.Write([]byte{1})
	}
}

// Stocks are the stations that are here.
func (p *Porter) Stocks() (out []*Stock) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, r := range p.stocks {
		out = append(out, r.Stock)
	}
	return out
}

// voice is what a live video says while OpenRegia is away. nil: nothing.
func (p *Porter) voice(id string, rate int, at time.Time) [][]byte {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, r := range p.stocks {
		if v := r.voice(id, rate, at); v != nil {
			return v
		}
	}
	return nil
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
	if p.stocks[r.Station] == r {
		delete(p.stocks, r.Station)
	}
	_ = pass(r.to, empty, back{Station: r.Station}, nil)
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
	if r.to != nil && len(r.guests) == 0 {
		p.over(r)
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
	write := func(b []byte) (int, error) {
		_ = g.conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
		return g.conn.Write(b)
	}
	send := func(x Piece) bool {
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
	for ; ; n++ {
		if n >= len(reel.Pieces) { // nobody came back yet: better the same music again than silence
			again := time.Duration(0)
			if len(r.Marks) > 0 {
				again = r.Marks[0]
			}
			if length-again < 10*time.Second {
				return false
			}
			turn += length - again
			n = reel.at(again)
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
		app, alone := p.app, len(p.stocks) == 0
		p.mu.Unlock()
		if app != nil && alone { // as always: a word, and they are in
			if pass(app, door, nil, c.(syscall.Conn)) == nil {
				c.Close()
				continue
			}
		}
		go p.meet(door, c)
	}
}

// waiting is how long somebody can wait at the door for OpenRegia to come back.
const waiting = 20 * time.Second

// meet reads what somebody wants without taking it from the connection, and sees who can answer.
func (p *Porter) meet(door byte, c net.Conn) {
	raw := c.(syscall.Conn)
	r := peek(c)
	for end := time.Now().Add(waiting); ; time.Sleep(100 * time.Millisecond) {
		p.mu.Lock()
		app := p.app
		var stock *Stock
		if r != nil {
			for _, x := range p.stocks {
				if x.About(r.URL.Path) {
					stock = x.Stock
				}
			}
		}
		p.mu.Unlock()
		if stock != nil {
			p.answer(stock, c, r)
			return
		}
		if app != nil && pass(app, door, nil, raw) == nil {
			c.Close()
			return
		}
		listens := r != nil && (door == StreamDoor || strings.HasPrefix(r.URL.Path, "/listen/"))
		if time.Now().After(end) || !listens && time.Now().After(end.Add(-waiting+2*time.Second)) { // nginx shows a page that says so
			c.Close()
			return
		}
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
	defer c.Close()
	b, kind := s.Ask(context.Background(), r.URL)
	_ = c.SetWriteDeadline(time.Now().Add(30 * time.Second))
	if b == nil {
		_, _ = io.WriteString(c, "HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		return
	}
	_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Type: "+kind+"\r\nContent-Length: "+strconv.Itoa(len(b))+
		"\r\nAccess-Control-Allow-Origin: *\r\nCache-Control: no-cache\r\nX-Content-Type-Options: nosniff\r\nConnection: close\r\n\r\n")
	_, _ = c.Write(b)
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
func Store(s *Stock) error {
	c, err := net.DialTimeout("unix", socket(), time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(15 * time.Second))
	if err := send(c, stockIn, nil); err != nil {
		return err
	}
	if err := gob.NewEncoder(c).Encode(s); err != nil {
		return err
	}
	_, err = io.ReadFull(c, make([]byte, 1)) // it has it
	return err
}

// Stored are the stocks that the program has: what people are hearing now.
func Stored() (all []*Stock, err error) {
	c, err := net.DialTimeout("unix", socket(), time.Second)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(15 * time.Second))
	if err := send(c, stockOut, nil); err != nil {
		return nil, err
	}
	err = gob.NewDecoder(c).Decode(&all)
	return all, err
}
