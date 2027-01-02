// Package carry keeps the connections with the video platforms open while OpenRegia is restarted. A small program of its own does
// it: OpenRegia hands it the video, and when OpenRegia goes away for a moment the platforms keep receiving a card that says so.
package carry

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"sync"
	"time"
)

// Protocol goes in the name of the image. An update replaces the program only when this number changes, so change it only
// when something in this package, or in the image, really has to change: that update interrupts the lives.
// TestTheNumberOfTheCarrierNeverChangesByChance explains when.
const Protocol = 3

// Socket is where the program waits. Only the containers with that volume can get there.
const Socket = "/carrier/lives.sock"

// Order says where a video goes.
type Order struct {
	ID   string `json:"id"`
	To   string `json:"to"`   // rtmp:// or rtmps://, key included: it stays in memory
	Hold int    `json:"hold"` // for how many seconds the card may stay on air
	FPS  int    `json:"fps"`
	Rate int    `json:"rate"` // samples of sound per second

	Station string `json:"station"` // the short name: it says what people hear if nothing was prepared. Empty: silence
}

// Event is what OpenRegia gets to know.
type Event struct {
	// The answer to Open, before anything else: the codec of what the platform was already receiving. Empty when nothing was.
	Here  bool   `json:"here,omitempty"`
	Codec string `json:"codec,omitempty"`

	OnAir  bool      `json:"on_air,omitempty"`
	Since  time.Time `json:"since,omitzero"`
	Closed bool      `json:"closed,omitempty"`
	Said   string    `json:"said,omitempty"` // by the platform, or by ffmpeg

	Moment int64 `json:"moment,omitempty"`
}

const (
	order = 'O'
	start = 'S' // how to read the video, then its first complete picture
	piece = 'T'
	card  = 'C'
	bye   = 'B'

	stockIn  = 'P' // what the listeners hear meanwhile: see Porter
	stockOut = 'G'

	spareIn  = 'W' // what a station plays when nothing was prepared: see Spare
	spareOut = 'X' // which ones are here
	noticeIn = 'N' // what the pages show meanwhile: see Notice
	voiceIn  = 'V' // the sound of a station for the calls: see Voice

	ahead = 'F' // what follows is ahead of its time: each picture leaves when it is due
)

// forPorter are the messages for who looks after the doors.
const forPorter = string(stockIn) + string(stockOut) + string(spareIn) + string(spareOut) + string(noticeIn) + string(voiceIn)

const biggest = 32 << 20

func send(w io.Writer, kind byte, b []byte) error {
	h := binary.BigEndian.AppendUint32([]byte{kind}, uint32(len(b)))
	if len(b) < 1<<16 { // one step instead of two
		_, err := w.Write(append(h, b...))
		return err
	}
	if _, err := w.Write(h); err != nil {
		return err
	}
	_, err := w.Write(b)
	return err
}

func receive(r io.Reader) (kind byte, b []byte, err error) {
	var h [5]byte
	if _, err = io.ReadFull(r, h[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(h[1:])
	if n > biggest {
		return 0, nil, errors.New("too long")
	}
	b = make([]byte, n)
	_, err = io.ReadFull(r, b)
	return h[0], b, err
}

// Line is one video on its way to a platform, seen from OpenRegia.
type Line struct {
	Events <-chan Event // closed when the program is gone
	Apart  bool         // the separate program has it, so it outlives OpenRegia
	conn   net.Conn
	mu     sync.Mutex
}

// local does the same work inside OpenRegia, where the separate program is not installed.
var local = sync.OnceValue(func() *Server { return &Server{} })

// Apart tells whether the separate program is there: only then a live outlives OpenRegia.
func Apart() bool {
	c, err := net.DialTimeout("unix", socket(), time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func socket() string {
	if s := os.Getenv("CARRIER"); s != "" {
		return s
	}
	return Socket
}

// Hello tells the program that OpenRegia is back: what nobody asks for within a couple of minutes ends.
func Hello() {
	if c, err := net.DialTimeout("unix", socket(), time.Second); err == nil {
		_ = send(c, order, []byte("{}"))
		c.Close()
	}
}

// Open starts, or picks up again, a video.
func Open(o Order) (*Line, error) {
	c, err := net.DialTimeout("unix", socket(), time.Second)
	apart := err == nil
	if !apart {
		var there net.Conn
		c, there = net.Pipe()
		go local().handle(there)
	}
	b, err := json.Marshal(o)
	if err == nil {
		err = send(c, order, b)
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	events := make(chan Event, 8)
	go func() {
		defer close(events)
		for r := bufio.NewScanner(c); r.Scan(); {
			var e Event
			if json.Unmarshal(r.Bytes(), &e) == nil {
				events <- e
			}
		}
	}()
	return &Line{Events: events, Apart: apart, conn: c}, nil
}

func (l *Line) send(kind byte, b []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return send(l.conn, kind, b)
}

func (l *Line) Start(tags []byte) error { return l.send(start, tags) }
func (l *Line) Piece(tag []byte) error  { return l.send(piece, tag) }
func (l *Line) Card(tags []byte) error  { return l.send(card, tags) }

// Bye ends the live. Leave leaves the platform with the card: OpenRegia is coming back.
func (l *Line) Bye() error { return l.send(bye, nil) }
func (l *Line) Leave()     { l.conn.Close() }

// Ahead says that from now on the video runs: what comes is to be kept until its moment.
func (l *Line) Ahead() error { return l.send(ahead, nil) }
