//go:build unix

package carry

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The sound of the calls. This program sends it, and not OpenRegia, so that a call goes on whatever happens to it: first what OpenRegia
// is saying, then what it prepared, then the spare music, then silence. Who listens receives one stream that never begins again.

// BoothAddress is the door for the programs next to this one. Nobody else can get there.
const BoothAddress = ":8090"

const (
	opusStep = 20 * time.Millisecond
	samples  = 960 // in each, at 48 kHz
	lull     = 350 * time.Millisecond
	aside    = 2                // seconds that who arrives gets at once
	asideTop = 10               // at most, for who asks
	deserted = 90 * time.Second // without a word from OpenRegia, which is here
)

// booking is how OpenRegia begins to send the sound of a station.
type booking struct {
	Station string `json:"station"`
	Key     string `json:"key"` // what comes after /voice/ in the address
}

// A piece of Opus with nothing in it, and one in its other way of coding, which makes every decoder forget what was before: two of
// these go between two sounds that have nothing to do with each other, or the first piece of the second one would be a loud click.
var (
	nothing = []byte{0xFC, 0xFF, 0xFE}
	forget  = []byte{0x00, 0x0B, 0xF1, 0x76, 0x1D, 0x48}
)

type said struct {
	at    time.Time // on air
	b     []byte
	count int64 // samples
	n     int64 // the number of OpenRegia. -1: it is not its sound
}

// turn is who is speaking in a booth.
type turn byte

const (
	silent turn = iota
	live
	prepared
	spareTurn
)

type booth struct {
	p       *Porter
	station string
	key     string

	mu    sync.Mutex
	src   int       // which time OpenRegia is sending. 0: it is not
	came  int       // how many times it began
	wait  []said    // what it sent, when it is not its turn yet
	fed   time.Time // when it sent something, or went away
	turn  turn
	next  time.Time // the moment of the broadcast that comes next
	last  []said    // what went out
	n     int       // of the spare music
	ready int64     // the number of what was prepared, that comes next
	stock *Stock    // what was prepared. It lasts until OpenRegia speaks: its listeners may have gone back before
	ears  map[chan said]struct{}
	wake  chan struct{}
}

// booth finds the one of a key, or makes it.
func (p *Porter) booth(b booking) *booth {
	p.mu.Lock()
	defer p.mu.Unlock()
	if x := p.booths[b.Key]; x != nil {
		return x
	}
	if p.booths == nil {
		p.booths = map[string]*booth{}
	}
	x := &booth{p: p, station: b.Station, key: b.Key, ears: map[chan said]struct{}{}, wake: make(chan struct{}, 1), fed: time.Now()}
	p.booths[b.Key] = x
	go x.run()
	return x
}

// listenTo takes the sound of a station from OpenRegia, until it stops.
func (p *Porter) listenTo(r io.Reader, head []byte) {
	var b booking
	if json.Unmarshal(head, &b) != nil || b.Station == "" || b.Key == "" {
		return
	}
	x := p.booth(b)
	x.mu.Lock()
	x.came++
	me := x.came
	x.src, x.station, x.wait, x.fed = me, b.Station, nil, time.Now()
	x.mu.Unlock()
	for {
		kind, m, err := receive(r)
		if err != nil || kind != piece || len(m) < 17 {
			break
		}
		x.hear(me, said{time.UnixMicro(int64(binary.BigEndian.Uint64(m))), m[16:], samples, int64(binary.BigEndian.Uint64(m[8:]))})
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.src == me {
		x.src = 0
	}
}

// hear takes a piece from OpenRegia.
func (x *booth) hear(me int, s said) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.src != me {
		return
	}
	x.fed = time.Now()
	if x.turn == live {
		switch k := x.early(s.at, s.n); {
		case k == 0:
			x.say(s)
			return
		case k < 0: // it began again from a moment before
			return
		}
		x.turn = silent // something is missing
	}
	if x.wait = append(x.wait, s); len(x.wait) > 250 {
		x.wait = x.wait[1:]
	}
	select {
	case x.wake <- struct{}{}:
	default:
	}
}

// say sends a piece to everybody. With mu held.
func (x *booth) say(s said) {
	x.next = s.at.Add(time.Duration(s.count) * time.Second / 48000)
	if x.last = append(x.last, s); len(x.last) > asideTop*50 {
		x.last = append(x.last[:0], x.last[len(x.last)-asideTop*50:]...)
	}
	for c := range x.ears {
		select {
		case c <- s:
		default: // it does not take it
			delete(x.ears, c)
			close(c)
		}
	}
}

// run looks after a booth until nobody needs it.
func (x *booth) run() {
	for {
		x.mu.Lock()
		if x.src == 0 && time.Since(x.fed) > deserted && x.p.here() {
			for c := range x.ears {
				close(c)
			}
			x.ears = nil
			x.mu.Unlock()
			x.p.mu.Lock()
			if x.p.booths[x.key] == x {
				delete(x.p.booths, x.key)
			}
			x.p.mu.Unlock()
			return
		}
		wait := lull - time.Since(x.fed)
		if x.turn != live || wait <= 0 {
			x.fill()
			wait = opusStep
			if x.next.IsZero() { // nobody has said anything yet
				wait = time.Second
			}
		}
		if x.turn == live {
			wait = max(wait, opusStep)
		}
		x.mu.Unlock()
		select {
		case <-time.After(wait):
		case <-x.wake:
		}
	}
}

// fill says what is due by now, when OpenRegia does not. With mu held.
func (x *booth) fill() {
	if x.next.IsZero() {
		if len(x.wait) > 0 {
			x.next = x.wait[0].at
		}
		return
	}
	for now := time.Now().Add(-lull); ; {
		x.skip()
		if len(x.wait) > 0 && x.early(x.wait[0].at, x.wait[0].n) == 0 { // OpenRegia is back
			x.change(live)
			x.skip() // the change took some room
			for _, s := range x.wait {
				x.say(s)
			}
			x.wait = nil
			return
		}
		if !x.next.Before(now) {
			return
		}
		switch b, who := x.instead(); {
		case who == x.turn || who == prepared && x.turn == live: // the same sound, from the same point
			x.turn = who
			x.say(said{x.next, b, samples, x.number(who)})
		default:
			x.change(who)
		}
	}
}

// skip forgets what should have gone out already. With mu held.
func (x *booth) skip() {
	for len(x.wait) > 0 && x.early(x.wait[0].at, x.wait[0].n) < 0 {
		x.wait = x.wait[1:]
	}
}

// early tells how many pieces there are between what comes next and another one, which is on air at a moment. With mu held.
func (x *booth) early(at time.Time, n int64) int {
	if len(x.last) > 0 && x.last[len(x.last)-1].n >= 0 { // the same music: the number says it better than the clock
		if d := n - x.last[len(x.last)-1].n - 1; d > -500 && d < 500 {
			return int(d)
		}
	}
	return int(math.Round(float64(at.Sub(x.next)) / float64(opusStep)))
}

func (x *booth) number(who turn) int64 {
	if who != prepared {
		return -1
	}
	return x.ready
}

// change lets somebody else speak. With mu held.
func (x *booth) change(who turn) {
	if was := x.turn; was != who && (was == live || was == prepared || was == spareTurn) && !(was == prepared && who == live) {
		for range 2 {
			x.say(said{x.next, forget, samples / 2, -1})
		}
	}
	if x.turn, x.n = who, 0; who == live {
		x.stock = nil
	}
}

// instead is what there is to say at a moment, without OpenRegia. With mu held.
func (x *booth) instead() ([]byte, turn) {
	p := x.p
	p.mu.Lock()
	defer p.mu.Unlock()
	if r := p.stocks[x.station]; r != nil && !r.Spare && len(r.Calls) > 0 {
		x.stock = r.Stock
	}
	if r := x.stock; r != nil {
		if n := -x.early(r.CallsAt, r.CallsN); n >= 0 && n < len(r.Calls) {
			x.ready = r.CallsN + int64(n)
			return r.Calls[n], prepared
		}
	}
	if s := p.spares[x.station]; s != nil && len(s.Calls) > 0 && (p.app == nil || p.lost[x.station] || x.turn == spareTurn && p.on[x.station]) {
		b := s.Calls[0]
		if x.turn == spareTurn {
			b = s.Calls[x.n%len(s.Calls)]
			x.n++
		}
		return b, spareTurn
	}
	return nothing, silent
}

// here tells whether OpenRegia is.
func (p *Porter) here() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.app != nil }

// Voices answers at the door for the programs next to this one: GET /voice/KEY, and how many seconds to have at once in "back".
func (p *Porter) Voices() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key, ok := strings.CutPrefix(r.URL.Path, "/voice/")
		if !ok || key == "" || r.Header.Get("X-Real-IP")+r.Header.Get("X-Forwarded-For") != "" {
			http.NotFound(w, r)
			return
		}
		back := float64(aside)
		if v, err := strconv.ParseFloat(r.URL.Query().Get("back"), 64); err == nil {
			back = max(0, min(asideTop, v))
		}
		var x *booth
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(200 * time.Millisecond) {
			p.mu.Lock()
			x = p.booths[key]
			p.mu.Unlock()
			if x != nil && x.spoken() {
				break
			}
			if time.Now().After(end) || r.Context().Err() != nil {
				http.NotFound(w, r)
				return
			}
		}
		x.serve(w, r, int(back*50))
	})
}

func (x *booth) spoken() bool { x.mu.Lock(); defer x.mu.Unlock(); return len(x.last) > 0 }

func (x *booth) serve(w http.ResponseWriter, r *http.Request, back int) {
	c := make(chan said, 10*50)
	x.mu.Lock()
	if x.ears == nil {
		x.mu.Unlock()
		http.NotFound(w, r)
		return
	}
	first := append([]said(nil), x.last[max(len(x.last)-max(back, 1), 0):]...)
	x.ears[c] = struct{}{}
	x.mu.Unlock()
	defer func() {
		x.mu.Lock()
		defer x.mu.Unlock()
		delete(x.ears, c)
	}()
	h := w.Header()
	h.Set("Content-Type", "audio/ogg")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Zero", strconv.FormatInt(first[0].at.UnixMilli(), 10))
	serial, number, granule := uint32(time.Now().UnixNano()), uint32(2), int64(0)
	id := append([]byte("OpusHead\x01\x02"), 0, 0, 0x80, 0xBB, 0, 0, 0, 0, 0)
	tags := append([]byte("OpusTags\x09\x00\x00\x00OpenRegia"), 0, 0, 0, 0)
	out := append(oggPage(2, 0, serial, 0, id), oggPage(0, 0, serial, 1, tags)...)
	add := func(s said) {
		granule += s.count
		out = append(out, oggPage(0, granule, serial, number, s.b)...)
		number++
	}
	for _, s := range first {
		add(s)
	}
	rc := http.NewResponseController(w)
	for {
		_ = rc.SetWriteDeadline(time.Now().Add(20 * time.Second))
		if _, err := w.Write(out); err != nil || rc.Flush() != nil {
			return
		}
		out = out[:0]
		select {
		case s, ok := <-c:
			if !ok {
				return
			}
			add(s)
		case <-r.Context().Done():
			return
		}
	}
}
