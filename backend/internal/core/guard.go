package core

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/safety"
)

// The change of the guard. Who comes next is connected already while somebody else is on air, and what they say is thrown away. When
// their turn comes the audio engine goes on over the connection it has: the last words of one, then the first of the other, with
// nothing in between. In everything else the two shows stay two.

const (
	guardLag   = 0.25                    // seconds in hand, since a line is not always on time
	guardSoft  = 0.03                    // how the first sound comes in
	guardGrace = 1500 * time.Millisecond // for the desk of who leaves to fade away by itself
	guardEarly = shiftMinutes * time.Minute
)

// Relief is who comes next.
type Relief struct {
	DJ   uint
	Name string

	d     *cushion
	told  func()                    // their turn has come
	at    atomic.Pointer[time.Time] // who is on air said that the line may pass by itself, at this time
	open  atomic.Bool               // what they say is kept from now on
	soft  int                       // frames of it so far, while it comes in
	once  sync.Once
	turn  chan struct{} // the last words of who was there have gone out
	hb    net.Conn      // the connection to go on with. nil: it takes a new one
	from  *Live
	taken chan struct{}
	gone  chan struct{}
	over  <-chan struct{} // nothing else comes from them
}

// Passes is when the line passes by itself. nil: when somebody gives it.
func (x *Relief) Passes() *time.Time { return x.at.Load() }

// Next is who is ready to take the place of who is live. nil: nobody.
func (e *Engine) Next() *Relief { return e.relief.Load() }

// wake says that the turn has come. From here on somebody else can get ready.
func (e *Engine) wake(x *Relief, from *Live, hb net.Conn) {
	x.once.Do(func() {
		e.relief.CompareAndSwap(x, nil)
		x.from, x.hb = from, hb
		close(x.turn)
	})
}

func (x *Relief) opens() {
	if !x.open.Swap(true) {
		x.told()
	}
}

// Relieve gets somebody ready, and when their turn comes it is their show. It blocks until it ends. waits is called when they are
// ready, told when what they say begins to count, ready when they are on air.
func (e *Engine) Relieve(s *model.Streamer, after string, late float64, r io.Reader, closeFn func(), waits, told func(), ready func(*Live) error) error {
	r, leave, here := e.awaits(r, "audio/webm")
	defer leave()
	if !here {
		return nil
	}
	if !e.Running() {
		return i18n.Err("the_station_is_off")
	}
	if err := e.mayRelieve(s); err != nil {
		return err
	}
	if l := e.Live(); l != nil && l.StreamerID == s.ID {
		return i18n.Err("name_is_already_live", "name", l.Name)
	}
	n := Lateness(e.Current(), late)
	x := &Relief{DJ: s.ID, Name: djName(s), told: told, turn: make(chan struct{}), taken: make(chan struct{}), gone: make(chan struct{})}
	x.d = &cushion{Delay: safety.New(max(n, guardLag), e.hz().Num(), e.filmMoves), hang: closeFn, poured: make(chan struct{}), relief: x}
	x.over = x.d.poured
	e.lmu.Lock()
	if was := e.relief.Load(); was != nil && was.DJ != s.ID {
		e.lmu.Unlock()
		return i18n.Err("name_is_ready_already", "name", was.Name)
	} else if was != nil { // their line dropped, and they are back
		defer was.leave()
	}
	e.relief.Store(x)
	e.lmu.Unlock()
	defer func() {
		close(x.gone)
		if e.relief.CompareAndSwap(x, nil) {
			e.app.Bus.Publish(e.id, "live", nil, false)
		}
	}()
	waits()
	e.app.Bus.Publish(e.id, "live", nil, false)
	go e.safely(func() { e.watchGuard(x) })
	return e.airsLate(x.d, audio.Pipe(), s, i18n.Note("browser_studio"), after, r, ready)
}

func (x *Relief) leave() { x.d.fold() }

// fold leaves who is sending: what they said until now still goes out.
func (d *cushion) fold() {
	d.mu.Lock()
	hang := d.hang
	d.mu.Unlock()
	hang()
}

// mayRelieve lets who has fixed times come a little before theirs: it is who is on air that gives them the line.
func (e *Engine) mayRelieve(s *model.Streamer) error {
	err := e.app.streamerAllowed(e, s)
	if err != nil && s.EnforceSchedule && (s.BlockedUntil == nil || s.BlockedUntil.Before(time.Now())) && e.app.OnShift(e, s, time.Now().Add(guardEarly)) {
		return nil
	}
	return err
}

// waits holds who is ready until their turn. false: they left.
func (x *Relief) waits() bool {
	select {
	case <-x.turn:
		return true
	case <-x.over:
		return isClosed(x.turn)
	}
}

// watchGuard passes the line at the time that both agreed on.
func (e *Engine) watchGuard(x *Relief) {
	t := time.NewTicker(200 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-x.gone:
			return
		case <-x.turn:
			return
		case <-t.C:
		}
		if at := x.at.Load(); at == nil || time.Now().Before(*at) {
			continue
		}
		if l := e.Live(); l == nil {
			e.Take(x.DJ)
		} else {
			_ = e.Give(l)
		}
		return
	}
}

// Agree is the yes of who is on air: the line passes by itself at that time. nil: they changed their mind.
func (e *Engine) Agree(l *Live, at *time.Time) {
	if x := e.relief.Load(); x != nil && l != nil && e.Live() == l {
		x.at.Store(at)
		e.app.Bus.Publish(e.id, "live", nil, false)
	}
}

// Give passes the line to who is ready.
func (e *Engine) Give(l *Live) error {
	x := e.relief.Load()
	if l == nil || e.Live() != l {
		return i18n.Err("no_dj_is_live")
	}
	if x == nil {
		return i18n.Err("nobody_is_ready_to_take_over")
	}
	if !l.to.CompareAndSwap(nil, x) { // pressed twice
		return nil
	}
	x.opens()
	wait := time.Duration(0)
	if e.TellDesk(map[string]any{"type": "relieved", "name": x.Name}) {
		wait = guardGrace
	}
	time.AfterFunc(wait, l.over) // a desk that does not answer, or another program
	return nil
}

// Ends is for a show that its host ends by hand: with somebody ready, the line is theirs.
func (e *Engine) Ends(dj uint) {
	if l, x := e.Live(), e.relief.Load(); l != nil && x != nil && l.StreamerID == dj && l.to.CompareAndSwap(nil, x) {
		x.opens()
	}
}

// Take puts who is ready on air when nobody is there any more.
func (e *Engine) Take(dj uint) {
	if x := e.relief.Load(); x != nil && x.DJ == dj && e.Live() == nil {
		x.opens()
		e.wake(x, nil, nil)
	}
}

// handsOn gives the connection with the audio engine to who comes next. false: it has to be closed, and if somebody is ready they
// take another one.
func (e *Engine) handsOn(l *Live, hb net.Conn, away, asked bool) bool {
	x := l.to.Load()
	if x == nil && !asked && l.Client != i18n.Note("browser_studio") { // another program says that it is over by going away
		if x = e.relief.Load(); x != nil {
			x.opens()
		}
	}
	if x == nil {
		return false
	}
	good := !away && l.mp3.fits(e.hz().Num())
	if !good {
		e.wake(x, l, nil)
		return false
	}
	e.wake(x, l, hb)
	select {
	case <-x.taken:
		return true
	case <-x.gone:
	case <-time.After(3 * time.Second):
	}
	return false
}

// takes is the other side: who comes next has the line, and is who is live. nil: there is nothing to go on with.
func (e *Engine) takes(l *Live) net.Conn {
	if l.late == nil || l.late.relief == nil || l.late.relief.hb == nil {
		return nil
	}
	x := l.late.relief
	e.lmu.Lock()
	e.live = l
	e.lmu.Unlock()
	close(x.taken)
	x.from.mu.Lock()
	left := x.from.left
	x.from.mu.Unlock()
	l.mu.Lock()
	l.left = left // the track that the first one interrupted is the same
	l.mu.Unlock()
	e.AfterLive(l, l.resume)
	return x.hb
}

// Write throws away what who comes next says before their turn.
func (d *cushion) Write(b []byte) (int, error) {
	x := d.relief
	if x == nil {
		return d.Delay.Write(b)
	}
	if !x.open.Load() {
		return len(b), nil
	}
	if most := int(guardSoft * float64(d.Rate())); x.soft < most {
		b = slices.Clone(b)
		for i := 0; i+3 < len(b) && x.soft < most; i, x.soft = i+4, x.soft+1 {
			for c := i; c < i+4; c += 2 {
				v := int16(binary.LittleEndian.Uint16(b[c:]))
				binary.LittleEndian.PutUint16(b[c:], uint16(int16(int(v)*x.soft/most)))
			}
		}
	}
	return d.Delay.Write(b)
}

// Read waits until the last words of who was there have gone out.
func (d *cushion) Read(b []byte) (int, error) {
	if x := d.relief; x != nil && !x.waits() {
		return 0, io.EOF
	}
	return d.Delay.Read(b)
}

// ShiftEnds is when the time of who is live ends: by their own shift, or because the one of somebody else begins.
func (e *Engine) ShiftEnds(l *Live) *time.Time {
	now := time.Now()
	list := e.app.Turns(e.id, 0, now, now.Add(12*time.Hour))
	var end time.Time
	for _, t := range list { // in order: one shift after another is one time
		if t.DJ == l.StreamerID && (!t.Start.After(now) || sameShift(t.Start, end)) && t.End.After(end) {
			end = t.End
		}
	}
	if end.IsZero() {
		i := slices.IndexFunc(list, func(t Turn) bool { return t.DJ != l.StreamerID && t.Start.After(now) })
		if i < 0 {
			return nil
		}
		end = list[i].Start
	}
	return &end
}

// ---------------------------------------------------------------- where the sound can be joined

// wholes lets only whole frames of MP3 through: two shows can be joined between one and the next.
type wholes struct {
	rest []byte
	sure bool // it knows where they begin
	hz   int
	two  bool // channels
}

func (w *wholes) fits(hz int) bool { return w != nil && w.sure && w.two && w.hz == hz }

// whole is what of a show can go to the audio engine now. Only with somebody ready it has to look.
func (l *Live) whole(ready bool, b []byte) []byte {
	if l.mp3 == nil {
		if !ready {
			return b
		}
		l.mp3 = &wholes{}
	}
	return l.mp3.cut(b)
}

func (w *wholes) cut(b []byte) []byte {
	w.rest = append(w.rest, b...)
	i := 0
	for i+4 <= len(w.rest) {
		n, hz, two := mp3Frame(w.rest[i:])
		if !w.sure && n > 0 { // four bytes may look like the head of a frame by chance: another one has to follow
			if i+n+4 > len(w.rest) {
				break
			}
			if next, _, _ := mp3Frame(w.rest[i+n:]); next == 0 {
				n = 0
			}
		}
		if w.sure = n > 0; !w.sure {
			i++
			continue
		}
		if i+n > len(w.rest) {
			break
		}
		w.hz, w.two = hz, two
		i += n
	}
	out := w.rest[:i]
	w.rest = bytes.Clone(w.rest[i:])
	return out
}

var (
	mp3Kbps = [2][15]int{{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}, {0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}}
	mp3Hz   = [4][3]int{{11025, 12000, 8000}, {}, {22050, 24000, 16000}, {44100, 48000, 32000}}
)

// mp3Frame reads the head of a frame: how many bytes it has, how many samples there are in a second, whether the channels are two.
// 0 bytes: it is not one.
func mp3Frame(b []byte) (size, hz int, two bool) {
	kind, rate, kbps := b[1]>>3&3, b[2]>>2&3, b[2]>>4
	if b[0] != 0xff || b[1]&0xe0 != 0xe0 || b[1]>>1&3 != 1 || kind == 1 || rate == 3 || kbps == 0 || kbps == 15 {
		return 0, 0, false
	}
	new, samples := 0, 72
	if kind == 3 {
		new, samples = 1, 144
	}
	hz = mp3Hz[kind][rate]
	return samples*1000*mp3Kbps[new][kbps]/hz + int(b[2]>>1&1), hz, b[3]>>6 != 3
}
