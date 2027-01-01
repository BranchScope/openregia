package carry

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"log/slog"
	"net"
	"sync"
	"time"

	"openregia/internal/flv"
)

const (
	quiet   = 3 * time.Second  // without news from OpenRegia for this long, the card goes on air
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
		go s.handle(c)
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
	if err == nil && s.Porter != nil && (kind == stockIn || kind == stockOut) {
		s.Porter.stock(conn, r, kind)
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

// line is one live. Only run touches what is below the channels.
type line struct {
	order  Order
	server *Server
	attach chan *source
	claim  chan struct{}
	quit   chan struct{}
	gone   chan struct{}
	once   sync.Once

	out   platform
	codec string
	heads map[byte][]byte // how to read the video, by type
	src   *source
	ready bool // the source said how to read its video
	on    bool // what it sends is on air
	pace  pace
	still *still
	since time.Time // on air

	began     time.Time // the moment zero of what the platform receives
	shift     int64     // from the time of the source to that of the platform
	last      int64     // the last picture sent, and the last piece of sound
	lastSound int64
	lag       float64   // how late a picture leaves, usually: the time of the platform must neither slow down nor run
	fed       time.Time // the last piece from the source that went on air

	resting time.Time // since when the card is on air
	drawn   int64     // how many of its pictures were sent, from which moment
	from    int64
	hushed  int64 // the same for the silence
	hush    int64
	voice   [][]byte // the sound of the station, in the place of the silence: what is still to be sent
	until   time.Time
}

// still is the card: a couple of seconds that repeat, and one piece of silence.
type still struct {
	pictures [][]byte
	silence  []byte
}

func readStill(b []byte) *still {
	s := &still{}
	for _, t := range flv.Split(b) {
		switch {
		case t.Setup():
		case t.Kind() == flv.Picture && (len(s.pictures) > 0 || t.Whole()):
			s.pictures = append(s.pictures, t.Content())
		case t.Kind() == flv.Sound:
			s.silence = t.Content() // the last one: the first ones may still carry the noise of the start
		}
	}
	if len(s.pictures) == 0 || s.silence == nil {
		return nil
	}
	return s
}

func (l *line) leave() { l.once.Do(func() { close(l.quit) }) }

func (l *line) step() int64           { return 1000 / int64(cmp.Or(l.order.FPS, 30)) }
func (l *line) now() int64            { return time.Since(l.began).Milliseconds() }
func (l *line) picture(n int64) int64 { return n * 1000 / int64(cmp.Or(l.order.FPS, 30)) }
func (l *line) sound(n int64) int64   { return n * 1024 * 1000 / int64(cmp.Or(l.order.Rate, 48000)) }

func (l *line) run() {
	defer close(l.gone)
	defer l.server.forget(l)
	beat := time.NewTicker(15 * time.Millisecond)
	defer beat.Stop()
	said := ""
	defer func() {
		if l.src != nil {
			l.src.tell(Event{Closed: true, Said: said})
			l.drop()
		}
	}()
	for {
		var pieces chan message
		var ended <-chan string
		var onAir <-chan struct{}
		if l.src != nil {
			pieces = l.src.pieces
		}
		if l.out != nil {
			ended = l.out.ended()
			if l.since.IsZero() {
				onAir = l.out.onAir()
			}
		}
		select {
		case <-l.quit:
			said = l.goodbye()
			return
		case c := <-l.attach:
			l.drop()
			l.src, l.ready, l.on, l.fed, l.until = c, false, false, time.Now(), time.Time{}
			c.tell(Event{Here: true, Codec: l.codec, OnAir: !l.since.IsZero(), Since: l.since})
		case <-l.claim:
			if l.src == nil {
				l.until = sooner(l.until, time.Now().Add(claimed))
			}
		case said = <-ended:
			l.out.close(0)
			return
		case <-onAir:
			l.since = time.Now()
			if l.src != nil {
				l.src.tell(Event{OnAir: true, Since: l.since})
			}
		case m, ok := <-pieces:
			if !ok { // OpenRegia went away without a word: it is coming back
				l.src.conn.Close()
				l.src = nil
				if l.out == nil || l.still == nil || !l.rest() {
					said = l.goodbye()
					return
				}
				l.until = time.Now().Add(time.Duration(l.order.Hold) * time.Second)
				slog.Info("OpenRegia is away: the card is on air", "live", l.order.ID)
				continue
			}
			if m.kind == bye {
				said = l.goodbye()
				return
			}
			if why, ok := l.take(m); !ok {
				l.goodbye()
				said = why
				return
			}
		case <-beat.C:
			switch {
			case l.out == nil:
				if l.src == nil {
					return
				}
			case !l.until.IsZero() && time.Now().After(l.until):
				slog.Info("OpenRegia did not come back: the live ends", "live", l.order.ID)
				said = l.goodbye()
				return
			case !l.resting.IsZero():
				if !l.show() {
					l.goodbye()
					said = "too slow"
					return
				}
			case l.still != nil && time.Since(l.fed) > quiet:
				l.on, l.pace = false, pace{} // when it is back it will first run after the lost time
				l.rest()
			}
		}
	}
}

func sooner(a, b time.Time) time.Time {
	if a.IsZero() || b.Before(a) {
		return b
	}
	return a
}

// drop lets a source go, and empties what it was still sending.
func (l *line) drop() {
	if l.src == nil {
		return
	}
	c := l.src
	l.src = nil
	c.conn.Close()
	go func() {
		for range c.pieces {
		}
	}()
}

func (l *line) goodbye() string {
	if l.out == nil {
		return ""
	}
	return l.out.close(4 * time.Second)
}

// take puts on air what comes from OpenRegia.
func (l *line) take(m message) (why string, ok bool) {
	switch m.kind {
	case card:
		if s := readStill(m.body); s != nil {
			l.still = s
		}
	case start:
		tags := flv.Split(m.body)
		if len(tags) == 0 || !tags[len(tags)-1].Whole() {
			return "", true
		}
		heads := map[byte][]byte{}
		for _, t := range tags[:len(tags)-1] {
			heads[t.Kind()] = t.Content()
		}
		if l.out == nil {
			open := l.server.open
			if open == nil {
				open = connect
			}
			codec := tags[len(tags)-1].Codec()
			out, err := open(l.order.To, codec)
			if err != nil {
				return err.Error(), false
			}
			l.out, l.codec = out, codec
			l.heads, l.began, l.last, l.lastSound = heads, time.Now(), -l.step(), -1
			first := []byte(flv.Opening)
			for _, t := range tags[:len(tags)-1] {
				first = append(first, t.Moved(0)...)
			}
			if !l.out.write(first) {
				return "too slow", false
			}
		} else if !bytes.Equal(heads[flv.Picture], l.heads[flv.Picture]) || !bytes.Equal(heads[flv.Sound], l.heads[flv.Sound]) {
			return "", false // another kind of video: the platform has to start over
		}
		l.ready, l.on, l.pace = true, l.last < 0, pace{}
		if l.on {
			return l.join(tags[len(tags)-1])
		}
	case piece:
		t := flv.Tag(m.body)
		if len(t) < 16 || !l.ready || t.Setup() {
			return "", true
		}
		if l.on {
			return l.pass(t)
		}
		if t.Kind() == flv.Picture && l.pace.steady(l.now()-t.At()) && t.Whole() {
			return l.join(t)
		}
	}
	return "", true
}

// join starts from a complete picture, where the platform would expect it now.
func (l *line) join(t flv.Tag) (string, bool) {
	l.shift = max(l.last+l.step(), l.now()-int64(l.lag)) - t.At()
	l.on, l.resting = true, time.Time{}
	return l.pass(t)
}

func (l *line) pass(t flv.Tag) (string, bool) {
	l.fed = time.Now()
	at := t.At() + l.shift
	if t.Kind() == flv.Sound {
		if at <= l.lastSound {
			return "", true
		}
		l.lastSound = at
	} else {
		if at <= l.last {
			return "", true
		}
		l.last = at
		l.lag += (float64(l.now()-at) - l.lag) / 60
	}
	if !l.out.write(t.Moved(at)) {
		return "too slow", false
	}
	return "", true
}

// pace tells when a video that has just started comes at its own speed. At first it runs, to make up for the time it took to
// start: joining it then would push the live further and further from the moment it shows.
type pace struct {
	low   int64
	since time.Time
}

func (p *pace) steady(late int64) bool {
	if p.since.IsZero() || late < p.low-50 {
		p.low, p.since = late, time.Now()
	}
	return time.Since(p.since) > time.Second
}

// rest puts the card on air, from the next picture on.
func (l *line) rest() bool {
	l.resting = time.Now()
	l.from = max(l.last+l.step(), l.now()-int64(l.lag))
	l.hush = max(l.lastSound+l.sound(1), l.from)
	l.drawn, l.hushed = 0, 0
	l.voice = l.server.Porter.voice(l.order.ID, cmp.Or(l.order.Rate, 48000), l.began.Add(time.Duration(l.hush+int64(l.lag))*time.Millisecond))
	return l.show()
}

// show sends the pictures of the card, and the silence, that are due by now.
func (l *line) show() bool {
	now := l.now() - int64(l.lag)
	for at := l.from + l.picture(l.drawn); at <= now; at = l.from + l.picture(l.drawn) {
		if !l.out.write(tag(flv.Picture, at, l.still.pictures[l.drawn%int64(len(l.still.pictures))])) {
			return false
		}
		l.last = at
		l.drawn++
	}
	for at := l.hush + l.sound(l.hushed); at <= now; at = l.hush + l.sound(l.hushed) {
		sound := l.still.silence
		if len(l.voice) > 0 {
			sound, l.voice = l.voice[0], l.voice[1:]
		}
		if !l.out.write(tag(flv.Sound, at, sound)) {
			return false
		}
		l.lastSound = at
		l.hushed++
	}
	return true
}

func tag(kind byte, at int64, content []byte) flv.Tag {
	n := len(content)
	t := make(flv.Tag, 0, n+15)
	t = append(t, kind, byte(n>>16), byte(n>>8), byte(n), byte(at>>16), byte(at>>8), byte(at), byte(at>>24), 0, 0, 0)
	t = append(t, content...)
	n += 11
	return append(t, byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
}
