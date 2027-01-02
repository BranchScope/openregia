package video

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"openregia/internal/flv"
)

// When a computer somewhere else makes the video (see Far), the work is divided: the sound is made here, the pictures by that computer,
// and here the two go together. If the computer disappears, this server draws the pictures from the very next one on, so who
// receives the video only sees it wait for a moment. When the computer is back it takes over from one of its complete pictures.

// lead is the moment of the first picture, in milliseconds: the sound begins a little before it.
const lead = 200

const (
	patience = 1200 * time.Millisecond // without pictures for this long, the computer is gone
	opening  = 8 * time.Second         // the same, for the first one
	lasting  = 8 * FPS                 // the last moments of the video: what this server needs to go on from where the computer stopped
	behind   = 4                       // seconds: a computer that is later than this cannot keep up
	retry    = 20 * time.Second        // before giving the work again to a computer that did not manage
	soon     = 15 * time.Second        // how long a heavy video waits for it after an update
)

// trail are the last moments of the video, for more than one who draws them.
type trail struct {
	mu    sync.Mutex
	list  []tick
	first int64 // the number of the oldest
	more  chan struct{}
	over  bool
}

func newTrail() *trail { return &trail{more: make(chan struct{})} }

func (l *trail) add(t tick) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.over {
		return
	}
	if l.list = append(l.list, t); len(l.list) > lasting {
		l.list, l.first = l.list[1:], l.first+1
	}
	close(l.more)
	l.more = make(chan struct{})
}

func (l *trail) end() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.over {
		l.over = true
		close(l.more)
	}
}

// next is the number of the moment that has not come yet.
func (l *trail) next() int64 { l.mu.Lock(); defer l.mu.Unlock(); return l.first + int64(len(l.list)) }

func (l *trail) oldest() int64 { l.mu.Lock(); defer l.mu.Unlock(); return l.first }

// follow hands out every moment from that one on. It stops when take does not want any more, or one is no longer there.
func (l *trail) follow(ctx context.Context, from int64, take func(int64, tick) bool) {
	for n := from; ; {
		l.mu.Lock()
		if n < l.first || l.over {
			l.mu.Unlock()
			return
		}
		more := l.more
		var t tick
		ok := n < l.first+int64(len(l.list))
		if ok {
			t = l.list[n-l.first]
		}
		l.mu.Unlock()
		if ok {
			if !take(n, t) {
				return
			}
			n++
			continue
		}
		select {
		case <-more:
		case <-ctx.Done():
			return
		}
	}
}

// maker is who makes the pictures: this server or a computer.
type maker struct {
	far   *Far // nil: this server
	pics  <-chan pic
	stop  func()
	setup []byte
	since time.Time
	last  time.Time // of its last picture
	whole int       // complete pictures received
}

// here makes the pictures on this server.
func (x *encoder) here(ctx context.Context, l *trail, first int64) *maker {
	ctx, cancel := context.WithCancel(ctx)
	pics, ticks := make(chan pic, 16*FPS), make(chan tick, FPS)
	q := x.q
	q.Steady = false // the pictures that are the same as the one before cost nothing this way
	go func() {
		defer close(ticks)
		l.follow(ctx, q.step(first), func(_ int64, t tick) bool {
			select {
			case ticks <- t:
				return true
			case <-ctx.Done():
				return false
			}
		})
	}()
	go func() {
		defer close(pics)
		defer cancel()
		var said tail
		err := q.make(ctx, software, q.Size.W*q.Size.H > 1920*1080, first, ticks, &said, func(p pic) bool {
			select {
			case pics <- p:
				return true
			case <-ctx.Done():
				return false
			}
		})
		if err != nil && ctx.Err() == nil {
			x.log.Error("video encoder", "error", err, "said", said.String())
		}
	}()
	return &maker{pics: pics, stop: cancel, since: time.Now(), last: time.Now()}
}

// hollow tells whether it should say how to read the sound, and does not: ffmpeg begins with one like this, and writes the true
// one when the first sound arrives. Who gets only this takes the sound for 44.1 kHz, and plays it slowed down.
func hollow(t flv.Tag) bool { return t.Kind() == flv.Sound && len(t.Content()) < 4 }

// headings are what a video of a quality says of itself before the first picture. They never change for the same quality, and the
// platforms want them to stay the same also when somebody else makes the pictures.
var headings sync.Map

type heading struct {
	setup   []flv.Tag
	silence flv.Tag // a piece of sound with nothing in it
}

// heading prepares it, once. For a newer codec the setup of the pictures is missing: the computer that makes them sends it.
func (q Quality) heading(ctx context.Context) (heading, error) {
	if h, ok := headings.Load(q); ok {
		return h.(heading), nil
	}
	var out heading
	if q.Codec != "" {
		h, err := q.plain().heading(ctx)
		if err != nil {
			return out, err
		}
		out = heading{slices.DeleteFunc(slices.Clone(h.setup), func(t flv.Tag) bool { return t.Kind() == flv.Picture }), h.silence}
		headings.Store(q, out)
		return out, nil
	}
	b, err := q.still(ctx, newFrame(q.Size.W, q.Size.H))
	if err != nil {
		return out, err
	}
	have := map[byte]bool{}
	for _, t := range flv.Split(b) {
		switch {
		case t.Setup() && !hollow(t) && !have[t.Kind()]:
			out.setup, have[t.Kind()] = append(out.setup, t.Moved(0)), true
		case t.Kind() == flv.Sound && !t.Setup():
			out.silence = t
		}
	}
	if !have[flv.Picture] || !have[flv.Sound] {
		return out, errors.New("the video could not be prepared")
	}
	headings.Store(q, out)
	return out, nil
}

// encodeApart is encode when a computer may make the pictures.
func (x *encoder) encodeApart(outer context.Context) error {
	ctx, cancel := context.WithCancel(outer)
	defer cancel()
	go x.doze(ctx, cancel)
	h, err := x.q.heading(ctx)
	if err != nil {
		return err
	}
	var said tail
	var t tick // the one that says where the video begins in the broadcast
	select {
	case t = <-x.ticks:
	case <-ctx.Done():
		return nil
	}
	q := x.q.padded(t.place)
	in, sound, err := q.aacOf(ctx, &said)
	if err != nil {
		return err
	}
	now := &heard{base: lead}
	x.mu.Lock()
	x.heard = now
	clear(x.head)
	x.mu.Unlock()
	for _, t := range h.setup {
		x.share(t)
	}
	l := newTrail()
	defer l.end()
	pcm := make(chan []byte, 4*FPS)
	go func() {
		defer in.Close()
		_, _ = in.Write(make([]byte, 4*q.pad))
		for {
			select {
			case b := <-pcm:
				if _, err := in.Write(b); err != nil {
					cancel()
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		for t := t; ; {
			x.keepsUp(ctx, l.next())
			x.remember(now, t) // before anybody can make the picture
			l.add(t)
			select {
			case pcm <- t.pcm:
			case <-ctx.Done():
				return
			}
			select {
			case t = <-x.ticks:
			case <-ctx.Done():
				return
			}
		}
	}()
	m := &mix{x: x, l: l, last: -1, turn: -1}
	defer m.close()
	err = m.run(ctx, sound)
	if outer.Err() != nil || x.asleep.Load() {
		return nil
	}
	return err
}

// errAway says that there is no computer to make a video that this server cannot make.
var errAway = errors.New("no computer makes this video")

// mix puts sound and pictures together, and decides who makes the pictures.
type mix struct {
	x       *encoder
	l       *trail
	now     *maker
	next    *maker    // the computer, while it gets in step
	last    int64     // the number of the last picture that left
	waiting []flv.Tag // sound of pictures that are not here yet
	turn    int64     // from this picture on the computer takes over. -1: not decided yet
	held    []pic     // pictures of now from the turn on, in case the computer lets us down
	ahead   []pic     // pictures of next from the turn on
	since   time.Time // when everything before the turn had left
	again   time.Time // not before this the computer is asked again
	left    *Far      // the one that went away
	falls   int       // how many times one did
	over    error     // nobody can go on
}

func (m *mix) run(ctx context.Context, sound <-chan flv.Tag) error {
	from := int64(0)
	// After an update the computer that was making it comes back in a few seconds, and meanwhile the platform has something to show: a
	// video that would keep this server busy can wait for it.
	for end := m.x.back.Add(soon); m.x.expects.Load() && m.x.q.heavy() && time.Now().Before(end) && m.x.helper() == nil && ctx.Err() == nil; from = max(0, m.l.next()-FPS) {
		time.Sleep(50 * time.Millisecond)
	}
	if f := m.x.helper(); f != nil && f.makesIt(m.x.q) {
		m.now = f.makes(ctx, m.x.q, m.l, from, false)
	} else if m.x.q.Codec != "" {
		return errAway
	} else {
		m.now = m.x.here(ctx, m.l, m.x.q.pictureAt(from))
	}
	beat := time.NewTicker(100 * time.Millisecond)
	defer beat.Stop()
	for m.over == nil {
		var next <-chan pic
		if m.next != nil {
			next = m.next.pics
		}
		select {
		case <-ctx.Done():
			return nil
		case t, ok := <-sound:
			if !ok {
				return errors.New("the sound of the video stopped")
			}
			if m.waiting = append(m.waiting, t); len(m.waiting) > 1500 { // half a minute: who would want it
				m.waiting = m.waiting[500:]
			}
		case p, ok := <-m.now.pics:
			if !ok {
				if m.now.far == nil {
					return errors.New("the pictures of the video stopped")
				}
				m.takeOver(ctx, "it went away")
				continue
			}
			m.take(p)
		case p, ok := <-next:
			if !ok {
				m.giveUp("it went away")
				continue
			}
			m.prepare(p)
		case <-beat.C:
			m.look(ctx)
		}
	}
	return m.over
}

func (m *mix) close() {
	for _, k := range []*maker{m.now, m.next} {
		if k != nil {
			k.stop()
		}
	}
}

// heavy tells whether it asks a lot of this server.
func (q Quality) heavy() bool { return q.Size.W*q.Size.H*q.fps() > 1920*1080*FPS }

// due is the number of the picture that should be ready at about now.
func (m *mix) due() int64 { return m.x.q.pictureAt(m.l.next()) }

// take handles a picture of who is making them.
func (m *mix) take(p pic) {
	if p.number < 0 {
		if m.x.q.Codec == "" {
			m.now.setup = inside(p.tag)
		} else { // it comes from who makes them: see heading
			m.x.share(p.tag.Moved(0))
		}
		return
	}
	m.now.last = time.Now()
	if m.turn >= 0 && p.number >= m.turn {
		if len(m.held) == 0 {
			m.since = time.Now()
		}
		m.held = append(m.held, p)
		return
	}
	m.leave(p)
	m.cross()
}

// leave hands a picture to who receives the video, after the sound that goes before it.
func (m *mix) leave(p pic) {
	if p.number <= m.last {
		return
	}
	at := lead + p.number*1000/int64(m.x.q.fps())
	i := 0
	for ; i < len(m.waiting) && m.waiting[i].At() <= at; i++ {
		m.x.share(m.waiting[i])
	}
	m.waiting = m.waiting[i:]
	m.x.share(dressed(p.tag, at, m.now.setup))
	m.last = p.number
	m.x.made.Store(m.x.q.step(p.number))
}

// prepare handles a picture of the computer before its turn has come.
func (m *mix) prepare(p pic) {
	k := m.next
	if p.number < 0 {
		k.setup = inside(p.tag)
		return
	}
	k.last = time.Now()
	whole := p.tag.Whole()
	if m.turn < 0 {
		if !whole {
			return
		}
		if k.whole++; k.whole < 2 || m.due()-p.number > int64(2*m.x.q.fps()) {
			return
		}
		m.turn = p.number // in step: from here on, or from the first of its complete pictures that has not left yet
		for m.turn <= m.last {
			m.turn += int64(m.x.q.gop())
		}
	}
	if p.number < m.turn {
		return
	}
	if p.number == m.turn && !whole {
		m.giveUp("its pictures are not in order")
		return
	}
	m.ahead = append(m.ahead, p)
	m.cross()
}

// cross gives the turn to the computer, once everything before it has left and its first picture is here.
func (m *mix) cross() {
	if m.turn < 0 || m.last < m.turn-1 || len(m.ahead) == 0 {
		return
	}
	m.now.stop()
	m.now, m.next = m.next, nil
	ahead := m.ahead
	m.ahead, m.held, m.turn = nil, nil, -1
	for _, p := range ahead {
		m.leave(p)
	}
	m.x.by.Store(m.now.far)
	m.x.log.Info("a computer makes the video now", "computer", m.now.far.Name, "lines", m.x.q.Size.H)
}

// giveUp goes on without the computer, for a while.
func (m *mix) giveUp(why string) {
	if m.next == nil {
		return
	}
	m.x.log.Warn("the computer does not make the video", "computer", m.next.far.Name, "why", why)
	m.next.stop()
	m.left, m.next = m.next.far, nil
	m.rest()
	held := m.held
	m.ahead, m.held, m.turn = nil, nil, -1
	for _, p := range held {
		m.leave(p)
	}
}

// rest leaves the computer alone for a while, longer every time.
func (m *mix) rest() {
	if m.left.sent.Load() { // not its fault
		return
	}
	m.falls++
	m.again = time.Now().Add(time.Duration(min(m.falls, 6)) * retry)
}

// takeOver makes the pictures here, from the one after the last that left.
func (m *mix) takeOver(ctx context.Context, why string) {
	m.now.stop()
	if m.x.q.Codec != "" { // this server cannot: who receives it goes on with another one, see choice.lost
		m.x.log.Warn("the computer does not make the video any more", "codec", m.x.q.Codec, "computer", m.now.far.Name, "why", why)
		m.over = errAway
		return
	}
	m.x.log.Warn("the server makes the video in place of the computer", "computer", m.now.far.Name, "why", why)
	first := m.last + 1
	if next, from := m.l.next(), m.x.q.step(first); next-from > 6*FPS || from < m.l.oldest() { // too much to catch up with
		first = m.x.q.pictureAt(next - FPS)
	}
	m.now, m.left = m.x.here(ctx, m.l, first), m.now.far
	m.rest()
	m.x.by.Store(nil)
}

// look checks that nobody is late.
func (m *mix) look(ctx context.Context) {
	late := func(k *maker) bool {
		if k.whole == 0 && k.last.Equal(k.since) {
			return time.Since(k.since) > opening
		}
		return time.Since(k.last) > patience
	}
	fps := int64(m.x.q.fps())
	if m.now.far != nil {
		if late(m.now) {
			m.takeOver(ctx, "no pictures arrive")
		} else if m.last >= 0 && m.due()-m.last > behind*fps && time.Since(m.now.since) > 2*opening {
			m.takeOver(ctx, "it cannot keep up")
		} else if m.last >= 0 && m.x.by.Load() == nil {
			m.x.by.Store(m.now.far)
		} else if m.falls > 0 && time.Since(m.now.since) > 10*time.Minute {
			m.falls = 0
		}
		return
	}
	switch {
	case m.next != nil:
		if late(m.next) || len(m.held) > 0 && time.Since(m.since) > 2*time.Second {
			m.giveUp("no pictures arrive")
		} else if m.turn < 0 && time.Since(m.next.since) > 2*opening {
			m.giveUp("it cannot keep up")
		}
	case m.last >= 0:
		f := m.x.helper()
		if f != nil && (time.Now().After(m.again) || f != m.left && m.falls < 4) && f.fits(m.x.q) { // it is another one, or it just came back
			m.next = f.makes(ctx, m.x.q, m.l, m.l.next(), false)
		}
	}
}

// withHeads puts what is needed to read it before every complete picture of a card: the last pictures the platform received may
// have been made by a computer.
func withHeads(b []byte) []byte {
	var out bytes.Buffer
	var setup []byte
	w := bufio.NewWriter(&out)
	for _, t := range flv.Split(b) {
		switch {
		case t.Kind() == flv.Picture && t.Setup():
			setup = inside(t)
		case t.Whole():
			t = dressed(t, t.At(), setup)
		}
		_, _ = w.Write(t)
	}
	_ = w.Flush()
	return out.Bytes()
}
