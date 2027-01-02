package carry

import (
	"bufio"
	"encoding/json"
	"net"
	"strings"
	"sync"
	"time"

	"openregia/internal/flv"
	"openregia/internal/guard"
)

const (
	quiet   = 3 * time.Second  // without news from OpenRegia for this long, the live goes on by itself
	claimed = 90 * time.Second // how long OpenRegia has to ask for its lives, once it is back
	queue   = 1536             // pieces waiting for the platform: 20 seconds
)

// Server holds the lives.
type Server struct {
	mu    sync.Mutex
	lines map[string]*line
	open  func(to, codec string) (platform, error) // for the tests; empty is ffmpeg

	Porter *Porter // who looks after the listeners; only in the separate program
}

// Serve answers OpenRegia until the listener is closed.
func (s *Server) Serve(at net.Listener) error {
	for {
		c, err := at.Accept()
		if err != nil {
			return err
		}
		go func() {
			defer guard.Catch("the lives", c)
			s.handle(c)
		}()
	}
}

// Close says goodbye to every platform.
func (s *Server) Close() {
	s.mu.Lock()
	all := make([]*line, 0, len(s.lines))
	for _, l := range s.lines {
		all = append(all, l)
	}
	s.mu.Unlock()
	for _, l := range all {
		l.leave()
	}
	for _, l := range all {
		<-l.gone
	}
}

// source is a connection from OpenRegia.
type source struct {
	conn   net.Conn
	pieces chan message
	mu     sync.Mutex
}

type message struct {
	kind byte
	body []byte
}

func (c *source) tell(e Event) {
	b, _ := json.Marshal(e)
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	_, _ = c.conn.Write(append(b, '\n'))
}

func (s *Server) handle(conn net.Conn) {
	r := bufio.NewReaderSize(conn, 1<<16)
	kind, b, err := receive(r)
	if err == nil && s.Porter != nil && strings.IndexByte(forPorter, kind) >= 0 {
		s.Porter.serve(conn, r, kind, b)
		return
	}
	var o Order
	if err != nil || kind != order || json.Unmarshal(b, &o) != nil {
		conn.Close()
		return
	}
	if o.ID == "" {
		conn.Close()
		s.back()
		return
	}
	c := &source{conn: conn, pieces: make(chan message, 64)}
	for !s.give(o, c) { // the live that was there before is saying goodbye
	}
	defer close(c.pieces)
	for {
		kind, b, err := receive(r)
		if err != nil {
			return
		}
		c.pieces <- message{kind, b} // the line empties it until the end, even when it no longer needs it
	}
}

// give hands the connection to the line of that live, or starts one. False when it has to be tried again.
func (s *Server) give(o Order, c *source) bool {
	s.mu.Lock()
	l := s.lines[o.ID]
	if l == nil {
		l = &line{order: o, server: s, attach: make(chan *source), quit: make(chan struct{}), gone: make(chan struct{}), claim: make(chan struct{}, 1)}
		if s.lines == nil {
			s.lines = map[string]*line{}
		}
		s.lines[o.ID] = l
		go l.run()
	}
	s.mu.Unlock()
	if l.order.To != o.To || l.order.Rate != o.Rate {
		l.leave()
		<-l.gone
		return false
	}
	select {
	case l.attach <- c:
		return true
	case <-l.gone:
		return false
	}
}

// back is called when OpenRegia started again.
func (s *Server) back() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.lines {
		select {
		case l.claim <- struct{}{}:
		default:
		}
	}
}

func (s *Server) forget(l *line) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lines[l.order.ID] == l {
		delete(s.lines, l.order.ID)
	}
}

func tag(kind byte, at int64, content []byte) flv.Tag {
	n := len(content)
	t := make(flv.Tag, 0, n+15)
	t = append(t, kind, byte(n>>16), byte(n>>8), byte(n), byte(at>>16), byte(at>>8), byte(at), byte(at>>24), 0, 0, 0)
	t = append(t, content...)
	n += 11
	return append(t, byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
}
