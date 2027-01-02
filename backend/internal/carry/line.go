package carry

import (
	"bytes"
	"cmp"
	"log/slog"
	"sync"
	"time"

	"openregia/internal/flv"
)

// line is one live. Only run touches what is below the channels.
//
// Its connection never closes and its clock never stops, whoever makes the video. While OpenRegia is there each piece goes out as it
// comes. Before leaving, OpenRegia runs ahead and sends the pictures of the next seconds: they wait here for their moment. When they
// are over and it is not back yet, the last ones repeat; after a while a card says so. The new OpenRegia then takes over from the
// picture that shows the same moment of the broadcast.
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
	usual     float64   // the same, before the pieces had to wait here
	fed       time.Time // the last piece from the source that went on air
	here      known     // where the broadcast is, in the time of the platform
	recent    recent
	beaten    time.Time // the last beat

	ahead  bool      // the source runs: nothing goes before its moment
	held   bool      // the same, until the pieces that wait here are over
	coming []flv.Tag // they have the time of the source

	// The newcomer, while it gets in step.
	there known     // where it is in the broadcast, in its own time
	fresh []flv.Tag // what it sent from the picture it begins with
	turn  int64     // its shift
	slow  float64   // how much later everything has to go, so that it is not late

	resting time.Time // since when pictures repeat
	list    [][]byte  // those
	first   int64     // how many had been sent when this list began
	carded  bool      // they are those of the card
	drawn   int64     // how many were sent, from which moment
	from    int64
	hushed  int64 // the same for the sound that goes with them
	hush    int64
	voice   func() []byte // the sound of the station, in the place of the silence
	asked   bool
	parted  bool // OpenRegia went away, and its video is not on air again yet
	planned bool // OpenRegia said that it was about to go: the sound it left goes on from there
	until   time.Time
}

const patient = 20 * time.Second // for this long the last pictures repeat. Then the card says what is happening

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

// hushed is a piece of silence in AAC, in stereo: for when the card is not there yet.
var hushed = []byte{0xAF, 1, 0x21, 0x00, 0x49, 0x90, 0x02, 0x19, 0x00, 0x23, 0x80}

func (l *line) leave() { l.once.Do(func() { close(l.quit) }) }

func (l *line) fps() int              { return cmp.Or(l.order.FPS, 30) }
func (l *line) step() int64           { return 1000 / int64(l.fps()) }
func (l *line) now() int64            { return time.Since(l.began).Milliseconds() }
func (l *line) picture(n int64) int64 { return n * 1000 / int64(l.fps()) }
func (l *line) sound(n int64) int64   { return n * 1024 * 1000 / int64(cmp.Or(l.order.Rate, 48000)) }

func (l *line) run() {
	defer close(l.gone)
	defer l.server.forget(l)
	beat := time.NewTicker(10 * time.Millisecond)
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
			l.src, l.fed, l.until = c, time.Now(), time.Time{}
			l.stray()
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
				l.src, l.parted = nil, true
				l.stray()
				if l.out == nil || l.last < 0 {
					said = l.goodbye()
					return
				}
				l.until = time.Now().Add(time.Duration(l.order.Hold) * time.Second)
				slog.Info("OpenRegia is away: the live goes on by itself", "live", l.order.ID, "ready_ms", l.left())
				if !l.tend() {
					l.goodbye()
					said = "too slow"
					return
				}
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
			case !l.tend():
				l.goodbye()
				said = "too slow"
				return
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

// stray forgets what the source had begun: another one comes, or none. What is ready here stays.
func (l *line) stray() {
	l.ready, l.on, l.ahead, l.pace, l.there, l.fresh, l.slow = false, false, false, pace{}, known{}, nil, 0
}

// left is how many milliseconds of pictures are ready here.
func (l *line) left() int64 {
	if len(l.coming) == 0 {
		return 0
	}
	return l.coming[len(l.coming)-1].At() - l.coming[0].At()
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
			l.still, l.carded = s, false // if the old one is on air, it goes on with this one
		}
	case ahead:
		l.ahead, l.held, l.planned = true, l.on, true
	case start:
		return l.start(flv.Split(m.body))
	case piece:
		t := flv.Tag(m.body)
		k, moment := ReadMoment(t)
		switch {
		case len(t) < 16 || !l.ready || t.Setup() && !moment:
		case l.on && (l.held || len(l.coming) > 0):
			l.coming, l.fed = append(l.coming, t), time.Now()
		case l.on:
			return l.pass(t)
		case moment:
			l.there = known{t.At(), k}
			if len(l.fresh) > 0 {
				l.fresh = append(l.fresh, t)
			}
		default:
			return l.meet(t)
		}
	}
	return "", true
}

// start hears how to read the video of a source, and gets its first complete picture.
func (l *line) start(tags []flv.Tag) (why string, ok bool) {
	heads := map[byte][]byte{}
	first := []byte(flv.Opening)
	for i, t := range tags {
		if k, ok := ReadMoment(t); ok {
			l.there = known{t.At(), k}
		} else if i < len(tags)-1 {
			heads[t.Kind()] = t.Content()
			first = append(first, t.Moved(0)...)
		}
	}
	if len(tags) == 0 || !tags[len(tags)-1].Whole() {
		return "", true
	}
	t := tags[len(tags)-1]
	if l.out == nil {
		open := l.server.open
		if open == nil {
			open = connect
		}
		out, err := open(l.order.To, t.Codec())
		if err != nil {
			return err.Error(), false
		}
		l.out, l.codec = out, t.Codec()
		l.heads, l.began, l.last, l.lastSound = heads, time.Now(), -l.step(), -1
		if !l.out.write(first) {
			return "too slow", false
		}
		l.ready = true
		return l.join(t)
	}
	if !bytes.Equal(heads[flv.Picture], l.heads[flv.Picture]) || !bytes.Equal(heads[flv.Sound], l.heads[flv.Sound]) {
		return "", false // another kind of video: the platform has to start over
	}
	l.ready, l.on, l.pace, l.fresh = true, false, pace{}, nil // what is ready here goes on until the newcomer is in step
	return l.meet(t)
}

// meet looks at the pieces of a source that is not on air yet, and finds the picture from which it can go on.
func (l *line) meet(t flv.Tag) (why string, ok bool) {
	if len(l.fresh) > 0 {
		l.fresh = append(l.fresh, t)
		return "", true
	}
	if t.Kind() != flv.Picture {
		return "", true
	}
	steady := l.pace.steady(l.now() - t.At())
	if at, same := l.here.place(l.there.Moment); same && !l.carded {
		// Both are in the same broadcast: it goes on from the picture that shows the next moment.
		at += t.At() - l.there.at
		late := l.now() - at - int64(l.lag)
		if t.Whole() && at > l.last && at < l.last+most {
			l.fresh, l.turn = []flv.Tag{{}, t}, at-t.At()
			l.fresh[0] = l.there.Tag(l.there.at)
			return "", true
		}
		if late < most {
			if steady && late > -50 { // it is a little late, and always will be: what is on air waits for it, without anybody noticing
				if l.slow == 0 {
					slog.Info("the newcomer is late", "live", l.order.ID, "ms", late, "lag", int(l.lag), "ready", l.left())
				}
				l.slow = float64(late) + 60
			}
			return "", true
		}
	}
	if t.Whole() && steady {
		return l.join(t)
	}
	return "", true
}

// most is how far apart two videos may be, in milliseconds, and still meet at the same moment of the broadcast.
const most = 4000

// join starts from a complete picture, where the platform would expect it now.
func (l *line) join(t flv.Tag) (string, bool) {
	at := max(l.last+l.step(), l.now()-int64(l.lag))
	if !l.resting.IsZero() && !l.fill(at+l.sound(unripe)) {
		return "too slow", false
	}
	if l.src != nil && l.last >= 0 {
		slog.Info("the live goes on from another moment", "live", l.order.ID, "resting", !l.resting.IsZero(), "ready", l.left(), "was", l.here.when(at), "of", l.here.Of, "is", l.there.when(t.At()), "now", l.there.Of)
	}
	l.shift = at - t.At()
	l.settle(l.there)
	return l.pass(t)
}

// settle is what both ways to go on air have in common. k is where the newcomer is in the broadcast.
func (l *line) settle(k known) {
	l.on, l.resting, l.coming, l.fresh, l.slow, l.voice, l.asked, l.planned, l.parted, l.fed = true, time.Time{}, nil, nil, 0, nil, false, false, false, time.Now()
	l.here = known{k.at + l.shift, k.Moment}
}

// change gives the turn to the newcomer, when its first picture is the next one.
func (l *line) change() bool {
	at := l.fresh[1].At() + l.turn
	if l.last+l.step()/2 < at-l.step() && l.now()-int64(l.lag) < at {
		return true
	}
	if !l.fill(at) {
		return false
	}
	fresh := l.fresh
	k, _ := ReadMoment(fresh[0])
	l.shift = l.turn
	l.settle(known{fresh[0].At(), k})
	l.coming, l.held = fresh[1:], true
	slog.Info("the live is in the hands of OpenRegia again", "live", l.order.ID, "lag", int(l.lag), "fresh", len(fresh))
	return true
}

// unripe is how many pieces of sound of the newcomer stay out: an encoder that has just begun does not know what came before, and
// where they follow those of another one there would be a click.
const unripe = 3

// starts is when the sound of the newcomer takes its turn. What is on air goes on until then, if there is enough of it.
func (l *line) starts() int64 {
	at := l.fresh[1].At() + l.turn
	for _, t := range l.fresh[1:] {
		if t.Kind() == flv.Sound {
			at = t.At() + l.turn
			break
		}
	}
	later := at + l.sound(unripe)
	if l.resting.IsZero() {
		for i := len(l.coming) - 1; ; i-- {
			if i < 0 || l.coming[i].At()+l.shift < later-l.sound(3)/2 {
				return at
			}
			if l.coming[i].Kind() == flv.Sound {
				break
			}
		}
	}
	return later
}

// fill makes the sound that is on air arrive up to the newcomer, whose first picture goes at that time.
func (l *line) fill(at int64) bool {
	if len(l.fresh) > 0 {
		at = l.starts()
	}
	for len(l.coming) > 0 {
		t := l.coming[0]
		l.coming = l.coming[1:]
		if t.Kind() == flv.Sound && t.At()+l.shift < at-l.sound(1)/2 {
			if _, ok := l.pass(t); !ok {
				return false
			}
		}
	}
	if l.resting.IsZero() {
		return true
	}
	for to := l.hush + l.sound(l.hushed); to < at-l.sound(1)/2; to = l.hush + l.sound(l.hushed) {
		if !l.say(to) {
			return false
		}
	}
	return true
}

func (l *line) pass(t flv.Tag) (string, bool) {
	at := t.At() + l.shift
	if k, ok := ReadMoment(t); ok {
		l.here = known{at, k}
		return "", true
	}
	l.fed = time.Now()
	if t.Kind() == flv.Sound {
		if at < l.lastSound+l.sound(1)/2 {
			return "", true
		}
		l.lastSound = at
	} else {
		if at <= l.last {
			return "", true
		}
		l.last = at
		l.recent.add(t, 2*l.fps())
		if !l.held {
			l.lag += (float64(l.now()-at) - l.lag) / 60
			l.usual = l.lag
		}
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

// tend is the beat of the line: it sends what is due by now. False: the platform cannot keep up.
func (l *line) tend() bool {
	beat := time.Since(l.beaten)
	l.beaten = time.Now()
	if d := min(l.slow, float64(min(beat, 100*time.Millisecond).Milliseconds())/12); d > 0 {
		l.lag, l.slow = l.lag+d, l.slow-d
	}
	if len(l.fresh) > 0 && !l.change() {
		return false
	}
	now := l.now() - int64(l.lag)
	for len(l.coming) > 0 && l.coming[0].At()+l.shift <= now {
		t := l.coming[0]
		if len(l.fresh) > 0 && !l.before(t) {
			break
		}
		l.coming = l.coming[1:]
		if _, ok := l.pass(t); !ok {
			return false
		}
		if t.Kind() == flv.Picture && l.on && !l.ahead && len(l.coming) > 2 && l.lag > l.usual { // it had waited for the newcomer: little by little it makes up for it
			l.lag--
		}
	}
	if len(l.coming) == 0 && !l.ahead {
		l.held = false
	}
	if !l.resting.IsZero() {
		return l.show()
	}
	waits := quiet
	if l.ahead { // nothing is late any more: it is over
		waits = 150 * time.Millisecond
	}
	if len(l.coming) > 0 || l.on && time.Since(l.fed) < waits || l.src != nil && !l.on && !l.ready && time.Since(l.fed) < quiet {
		return true
	}
	l.on, l.pace = false, pace{} // when it is back it will first run after the lost time
	return l.rest()
}

// before tells whether a piece goes out before the turn of the newcomer.
func (l *line) before(t flv.Tag) bool {
	if t.Kind() == flv.Sound {
		return t.At()+l.shift < l.starts()-l.sound(1)/2
	}
	return t.At()+l.shift < l.fresh[1].At()+l.turn-l.step()/2
}

// rest goes on with what was on air a moment ago, from the next picture on.
func (l *line) rest() bool {
	l.list, l.carded = l.recent.again(l.fps()), false
	if len(l.list) == 0 {
		if l.still == nil {
			return false
		}
		l.list, l.carded = l.still.pictures, true
	}
	l.resting, l.held, l.ahead = time.Now(), false, false
	l.from = l.last + l.step()
	l.hush = max(l.lastSound+l.sound(1), 0)
	l.drawn, l.hushed, l.first = 0, 0, 0
	l.voice, l.asked = nil, false
	slog.Info("nothing new to show: the last pictures repeat", "live", l.order.ID, "away", l.src == nil)
	return l.show()
}

// show sends the pictures that repeat, and the sound that goes with them, as they are due.
func (l *line) show() bool {
	now := l.now() - int64(l.lag)
	picture := func(n int64) int64 { return l.from + l.picture(n) }
	end := now + 1
	if len(l.fresh) > 0 {
		end = min(end, l.fresh[1].At()+l.turn-l.step()/2)
	}
	for at := picture(l.drawn); at < end; at = picture(l.drawn) {
		if !l.carded && l.still != nil && time.Since(l.resting) > patient {
			l.list, l.first, l.carded = l.still.pictures, l.drawn, true
			slog.Info("OpenRegia is not back: the card is on air", "live", l.order.ID)
		}
		if !l.out.write(tag(flv.Picture, at, l.list[(l.drawn-l.first)%int64(len(l.list))])) {
			return false
		}
		l.last = at
		l.drawn++
	}
	end = now + 1
	if len(l.fresh) > 0 {
		end = min(end, l.starts()-l.sound(1)/2)
	}
	for at := l.hush + l.sound(l.hushed); at < end; at = l.hush + l.sound(l.hushed) {
		if !l.say(at) {
			return false
		}
	}
	return true
}

// moment is the one of the broadcast at a time of the platform. When nobody said it, that of the clock.
func (l *line) moment(at int64) time.Time {
	if l.here.Of == 0 {
		return l.began.Add(time.Duration(at+int64(l.lag)) * time.Millisecond)
	}
	return time.Unix(0, int64(l.here.when(at)))
}

// say sends the piece of sound that goes at that time: the sound prepared for it, or silence. When OpenRegia did not say that it was going
// the first one is silence: what comes next is another music, and cut there it would click.
func (l *line) say(at int64) bool {
	b := hushed
	if l.still != nil {
		b = l.still.silence
	}
	if !l.asked && l.parted {
		l.asked, l.voice = true, l.server.Porter.voice(l.order, l.moment(at))
	}
	if l.voice != nil && (l.planned || l.hushed > 0) {
		if v := l.voice(); v != nil {
			b = v
		}
	}
	if !l.out.write(tag(flv.Sound, at, b)) {
		return false
	}
	l.lastSound = at
	l.hushed++
	return true
}
