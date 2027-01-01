package core

import (
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"openregia/internal/carry"
	"openregia/internal/guard"
	"openregia/internal/model"
	"openregia/internal/stream"
)

// OpenRegia is back after an update: people are still hearing what the one before prepared. Until the station is ready this program
// plays the same sound to its own videos, calls and automatic quality; then, where a track ends and the next one begins, the
// station takes the place of the stock and its listeners come back.

// comeback is a station whose listeners are still with the carrier.
type comeback struct {
	e       *Engine
	stock   *carry.Stock
	note    meanwhile
	lastRow uint // in the listeners table, when this program started

	mu     sync.Mutex
	asked  bool          // Liquidsoap wants its first track: it is ready
	hurry  bool          // somebody does not want to wait for the end of the track
	chosen int           // the turn. Below zero: now
	sure   bool          // it has been chosen
	change chan struct{} // closed when these change
	song   int           // how many of the songs have begun
	over   bool

	in       *stream.StandIn
	start    int64 // the place in the broadcast where the station begins
	since    time.Time
	open     chan struct{} // closed when it does
	waking   bool          // no update: the station slept. See nap.go
	caught   chan struct{} // closed when it has gone through what was heard before
	arriving sync.WaitGroup
}

// takeStock looks at what was left by the program before this one.
func (a *App) takeStock() {
	a.stored = map[string]*comeback{}
	all, err := carry.Stored()
	if err != nil {
		return
	}
	for _, s := range all {
		c := &comeback{stock: s, change: make(chan struct{}), open: make(chan struct{})}
		if json.Unmarshal(s.Note, &c.note) != nil {
			continue
		}
		a.stored[s.Station] = c
	}
}

// awayListeners finds who must not be considered gone, and the tracks that are still on.
func (a *App) awayListeners() (stations, songs []uint) {
	for name, c := range a.stored {
		var id uint
		a.DB.Model(&model.Station{}).Where("short_name = ? AND is_enabled", name).Pluck("id", &id)
		if id == 0 {
			continue
		}
		stations = append(stations, id)
		if c.note.OnID > 0 {
			songs = append(songs, c.note.OnID)
		}
		a.DB.Model(&model.Listener{}).Select("coalesce(max(id), 0)").Scan(&c.lastRow)
	}
	return
}

// resume starts a station from where the one before left it.
func (e *Engine) resume() {
	st := e.Current()
	c := e.app.stored[st.ShortName]
	// Somebody can give a new station the name of one that was deleted.
	if c == nil || c.e != nil || c.note.Station != e.id || !st.IsEnabled || e.app.Cfg.DisableEngines {
		return
	}
	c.e = e
	e.away.Store(c)
	if c.note.Count != 0 {
		e.count = c.note.Count
	}
	e.app.Hub.Elsewhere(e.id, c.note.Listeners)
	if c.note.On != nil {
		on := *c.note.On
		on.HistoryID = c.note.OnID
		if len(c.note.Songs) > 0 {
			c.song = min(c.note.Begun, len(c.note.Songs)-1) + 1
			on.QID = c.note.Songs[c.song-1].Item.ID
		}
		e.now = &on
	}
	e.visible = c.note.Visible
	if e.visible != nil && e.now != nil && e.visible.HistoryID == e.now.HistoryID {
		e.visible = e.now
	}
	go e.safely(c.play)
}

func (c *comeback) when(pos int64) time.Time {
	return c.note.At.Add(c.note.Hz.Time(pos - c.note.Pos))
}

func (c *comeback) place(at time.Time) int64 {
	return c.note.Pos + c.note.Hz.Of(at.Sub(c.note.At).Seconds())
}

func (c *comeback) changed() { close(c.change); c.change = make(chan struct{}) } // with mu held

// stops is where the station takes over. ok is false while nobody knows.
func (c *comeback) stops() (pos int64, ok bool, change <-chan struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case !c.sure:
		return 0, false, c.change
	case c.chosen < 0:
		return 0, true, c.change
	}
	return c.note.Turns[c.chosen].Pos, true, c.change
}

const (
	aheadOfTime = 300 * time.Millisecond // how early the sound goes to who works on it
	prepares    = 4 * time.Second        // what Liquidsoap needs to open a track
)

// play is the sound of the station until it is ready.
func (c *comeback) play() {
	e := c.e
	master := e.app.Hub.Mount(e.Current().ShortName + "/" + masterMount)
	f, err := os.Open(e.dir(meanwhileFile))
	if master == nil || err != nil {
		slog.Warn("the sound left before the update is not there", "station", e.id, "err", err)
		c.Hurry()
		f = nil
	} else {
		defer f.Close()
	}
	pos := max(c.note.Pos, c.place(time.Now())-c.note.Hz.Of(12))
	if c.waking {
		pos = c.note.Pos
	}
	caughtUp := sync.OnceFunc(func() {
		if c.waking {
			close(c.caught)
		}
	})
	defer caughtUp()
	var others map[string]*os.File
	if f != nil {
		_, _ = f.Seek((pos-c.note.Pos)*4, io.SeekStart)
		c.in = master.StandIn(pos, c.note.Hz)
		others = c.others(pos)
		defer func() {
			for _, f := range others {
				f.Close()
			}
		}()
		c.seed()
		defer c.keepOwns(master)()
	}
	buf := make([]byte, c.note.Hz.Of(.1)*4)
	for f != nil {
		stop, ok, change := c.stops()
		if c.left() {
			return
		}
		if wait := time.Until(c.when(pos)) - aheadOfTime; wait > 0 {
			caughtUp()
			select {
			case <-time.After(wait):
			case <-change:
				continue
			case <-e.quit:
				return
			}
		}
		if ok && pos >= stop {
			break
		}
		n := int64(len(buf) / 4)
		if ok {
			n = min(n, stop-pos)
		}
		k, err := io.ReadFull(f, buf[:n*4])
		if k > 0 {
			also := map[string][]byte{}
			for id, f := range others {
				b := make([]byte, k)
				if _, err := io.ReadFull(f, b); err == nil {
					also[id] = b
				}
			}
			c.in.Play(slices.Clone(buf[:k]), also, c.title(pos), c.when(pos+int64(k/4)))
			pos += int64(k / 4)
			c.begins(pos)
		}
		if err != nil { // it is over, and the station is not ready yet
			c.Hurry()
			break
		}
	}
	for { // nothing else to play
		_, ok, change := c.stops()
		if c.left() {
			return
		}
		if ok {
			break
		}
		select {
		case <-change:
		case <-e.quit:
			return
		}
	}
	if wait := time.Until(c.when(pos)) - 120*time.Millisecond; wait > 0 {
		time.Sleep(wait)
	}
	c.begin(pos)
}

// others opens what was left for the addresses with a sound of their own, where pos is.
func (c *comeback) others(pos int64) map[string]*os.File {
	out := map[string]*os.File{}
	if l := c.e.owns.Load(); l != nil {
		for id := range *l {
			if f, err := os.Open(c.e.dir(meanwhileFile + "." + id)); err == nil {
				_, _ = f.Seek((pos-c.note.Pos)*4, io.SeekStart)
				out[id] = f
			}
		}
	}
	return out
}

// keepOwns has the sounds of the addresses ready for the moment their listeners come back. It returns what lets them rest again.
func (c *comeback) keepOwns(master *stream.Mount) func() {
	var done []func()
	e := c.e
	for _, m := range e.Mounts() {
		key := e.Current().ShortName + "/" + m.Name
		if o := e.own(mountID(&m)); o != nil && slices.ContainsFunc(c.note.Listeners, func(g stream.Guest) bool { return g.Mount == key }) {
			_, close := o.Open(master)
			done = append(done, close)
		}
	}
	return func() {
		time.AfterFunc(20*time.Second, func() {
			for _, f := range done {
				f()
			}
		})
	}
}

// begin lets the station be heard.
func (c *comeback) begin(pos int64) {
	e := c.e
	c.start = pos
	if h := e.hls.Load(); h != nil {
		c.seed()
	}
	for n := 0; ; n++ {
		if s, err := e.command("openregia.go"); err == nil && strings.Contains(s, "OK") || n > 100 || c.left() {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	c.since = time.Now()
	if c.in != nil {
		c.since = c.in.Yield()
		c.in.Quit()
	}
	c.since = c.since.Add(-15 * time.Millisecond) // what was encoded in the same moment, and arrived before
	c.release()
	slog.Info("the station goes on by itself", "station", e.id, "away", time.Since(c.stock.Began).Round(time.Second))
}

// release lets the listeners in.
func (c *comeback) release() {
	c.mu.Lock()
	if c.over {
		c.mu.Unlock()
		return
	}
	c.over = true
	c.changed()
	c.mu.Unlock()
	e := c.e
	e.away.Store(nil)
	e.app.Hub.Elsewhere(e.id, nil)
	e.app.Hub.Remember(e.id, slices.DeleteFunc(slices.Clone(c.note.Listeners), func(g stream.Guest) bool { return !g.Pieces }), time.Now())
	if k := e.past.Load(); k != nil {
		c.fillPast(k)
	}
	if c.since.IsZero() {
		c.since = time.Now()
	}
	close(c.open)
	e.crowdChanged("")
	time.AfterFunc(time.Minute, c.finish) // the carrier says when it is over: this is in case it cannot
}

func (c *comeback) left() bool { c.mu.Lock(); defer c.mu.Unlock(); return c.over }

// fillPast adds what people heard meanwhile to the last minutes one can go back to.
func (c *comeback) fillPast(k *keeping) {
	r := c.stock.Reels[k.mount.Key]
	if r == nil {
		k.past.Go()
		return
	}
	for _, x := range r.Pieces {
		if at := c.stock.Began.Add(x.At); at.Before(c.since) {
			k.past.Insert(x.Data, at, x.Title)
		}
	}
	k.past.Go()
}

// seed gives the automatic quality the pieces that people have already: the next ones follow.
func (c *comeback) seed() {
	if h := c.e.hls.Load(); h != nil {
		h.Seed(h.Pieces(c.stock.Files, "/hls/"+c.stock.Station+"/", c.stock.Began, time.Now()), c.note.Shift, c.note.Rates)
		h.StayAwake()
	}
}

func (c *comeback) title(pos int64) string {
	t := ""
	if c.note.Visible != nil {
		t = songText(c.note.Visible.Artist, c.note.Visible.Title)
	}
	for _, s := range c.note.Songs {
		if pos >= s.Begin && !s.Item.IsJingle {
			t = songText(s.Item.Artist, s.Item.Title)
		}
	}
	return t
}

// begins writes down the tracks that have begun.
func (c *comeback) begins(pos int64) {
	for c.song < len(c.note.Songs) && c.note.Songs[c.song].Begin < pos {
		s := c.note.Songs[c.song]
		c.song++
		e := c.e
		if e.isLive() {
			continue
		}
		e.locked(func() { e.airs(s.Item, c.when(s.Begin)); e.fill() })
		e.announceSong()
	}
}

// Hurry is for who wants to hear something else now.
func (c *comeback) Hurry() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.hurry = true
	if c.asked && !(c.sure && c.chosen < 0) {
		c.choose(-1)
	}
}

func (c *comeback) choose(turn int) { // with mu held
	c.chosen, c.sure = turn, true
	c.changed()
	if d := c.e.app.doors.Load(); d != nil && !c.waking {
		_ = d.GiveBack(c.stock.Station, turn)
	}
}

// first answers Liquidsoap the first time it asks for a track: from now on it is ready, and the moment can be chosen. Empty: it is
// the next one in the queue.
func (c *comeback) first() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.asked {
		return ""
	}
	c.asked = true
	e := c.e
	n := -1
	if !c.hurry {
		n = slices.IndexFunc(c.note.Turns, func(t turn) bool { return time.Until(c.when(t.Pos)) > prepares })
	}
	if n < 0 {
		// The ones that have begun are not in the queue any more.
		c.choose(-1)
		return ""
	}
	c.choose(n)
	t := c.note.Turns[n]
	e.locked(func() { // these play before it
		for i := c.song; i < t.Song; i++ {
			e.app.DB.Delete(&model.QueueItem{}, c.note.Songs[i].Item.ID)
		}
		e.fill()
	})
	if t.Offset == 0 {
		return ""
	}
	q := c.note.Songs[t.Song].Item
	m, d, err := e.source(&q)
	if err != nil || m == nil || d == nil {
		return ""
	}
	file, err := fetch(d, m.Path, 10*time.Second)
	if err != nil {
		return ""
	}
	_, out := cues(m, e.Current().Broadcast)
	e.app.DB.Model(&model.QueueItem{}).Where("id = ?", q.ID).Updates(map[string]any{"sent": true, "sent_at": time.Now()}) // it may not have begun yet
	return e.fromHere(q, span{in: t.Offset, out: out, file: file, media: m}, t.Offset)
}

// finish forgets everything, once the listeners are back. Who did not come back has left.
func (c *comeback) finish() {
	e := c.e
	c.mu.Lock()
	done := c.stock == nil
	c.stock = nil
	c.mu.Unlock()
	if done {
		return
	}
	c.arriving.Wait()
	l, _ := filepath.Glob(e.dir(meanwhileFile + "*"))
	for _, f := range l {
		os.Remove(f)
	}
	here := append(e.app.Hub.Records(e.id), 0)
	e.app.DB.Model(&model.Listener{}).Where("station_id = ? AND ended_at IS NULL AND id <= ? AND id NOT IN ?", e.id, c.lastRow, here).Update("ended_at", time.Now())
}

// Surrender gives up: the station was turned off.
func (c *comeback) Surrender() {
	c.mu.Lock()
	c.choose(-1)
	c.mu.Unlock()
	if c.in != nil {
		c.in.Quit()
	}
	c.release()
}

// ---------------------------------------------------------------- the doors

// Door is where connections come in from the carrier, as if they had knocked here.
type Door struct {
	in   chan net.Conn
	done chan struct{}
	once sync.Once
	addr net.Addr
}

func NewDoor(addr net.Addr) *Door {
	return &Door{in: make(chan net.Conn, 1024), done: make(chan struct{}), addr: addr}
}

func (d *Door) Accept() (net.Conn, error) {
	select {
	case c := <-d.in:
		return c, nil
	case <-d.done:
		return nil, net.ErrClosed
	}
}

func (d *Door) Close() error   { d.once.Do(func() { close(d.done) }); return nil }
func (d *Door) Addr() net.Addr { return d.addr }

func (d *Door) put(c net.Conn) {
	select {
	case d.in <- c:
	case <-d.done:
		c.Close()
	}
}

// OpenDoors receives who knocks at the carrier. Where there is none, everybody comes in from our own ports.
func (a *App) OpenDoors(web, stream *Door) {
	gone := make(chan struct{}, 1)
	connect := func() bool {
		d, err := carry.Knock()
		if err != nil {
			return false
		}
		a.doors.Store(d)
		a.Hub.Hand = a.entrust
		go func() {
			_ = d.Run(carry.Visitors{
				In: func(door byte, c net.Conn) {
					if door == carry.WebDoor {
						web.put(c)
					} else {
						stream.put(c)
					}
				},
				Back: a.welcomeBack,
				All: func(station string) {
					if c := a.stored[station]; c != nil && c.e != nil {
						go func() { <-c.open; time.Sleep(time.Second); c.finish() }()
					}
				},
			})
			a.doors.CompareAndSwap(d, nil)
			a.carrierGone()
			select {
			case gone <- struct{}{}:
			default:
			}
		}()
		if err := d.Attach(); err != nil {
			return false
		}
		a.RenewSpares() // this carrier may be another one, with nothing in its memory
		return true
	}
	if connect() {
		slog.Info("listeners come in through the carrier")
	}
	go func() {
		for since := time.Now(); ; {
			wait := 3 * time.Second
			if a.doors.Load() == nil && time.Since(since) < 30*time.Second { // it is being replaced: who listens is waiting
				wait = 200 * time.Millisecond
			}
			select {
			case <-a.ctx.Done():
				return
			case <-gone:
				since = time.Now()
			case <-time.After(wait):
				if a.doors.Load() == nil {
					connect()
				}
			}
		}
	}()
}

// carrierGone is for when the carrier is replaced, or falls, and this program stays. The connections that came through it are still
// here but lead nowhere, and a player would wait in silence for a minute: once they are closed it comes back at once.
func (a *App) carrierGone() {
	if a.ctx.Err() == nil {
		a.Hub.DropAll()
	}
}

func (a *App) entrust(_ uint, l carry.Listener, c syscall.Conn) error {
	d := a.doors.Load()
	if d == nil {
		return net.ErrClosed
	}
	l.Station, _, _ = strings.Cut(l.Mount, "/")
	return d.Keep(l, c)
}

// callBack asks for the listeners of the stations that are not coming back, and for those who were waiting in silence.
func (a *App) callBack() {
	d := a.doors.Load()
	if d == nil {
		return
	}
	for name, c := range a.stored {
		_ = d.GiveHeld(name)
		if c.e == nil {
			_ = d.GiveBack(name, -1)
		}
	}
}

// welcomeBack looks after a listener who comes from the carrier.
func (a *App) welcomeBack(l carry.Listener, conn net.Conn) {
	defer guard.Catch("a listener who comes back", conn)
	c := a.stored[l.Station]
	m := a.Hub.Mount(l.Mount)
	if c == nil {
		a.welcomeSpare(l, conn)
		return
	}
	if c.e == nil || m == nil {
		conn.Close()
		return
	}
	var g stream.Guest
	if l.New {
		x := a.asks(c.e.id, l, conn)
		if x == nil {
			conn.Close()
			return
		}
		g = *x
	} else if json.Unmarshal(l.Note, &g) != nil {
		conn.Close()
		return
	}
	most := longest(c.e.Mount(strings.TrimPrefix(l.Mount, l.Station+"/")), g.Started)
	c.arriving.Add(1)
	once := sync.OnceFunc(c.arriving.Done)
	go func() {
		defer guard.Catch("a listener who comes back", conn)
		defer once()
		if !l.Held {
			select {
			case <-c.open:
			case <-a.ctx.Done():
				conn.Close()
				return
			}
		}
		a.Hub.Adopt(m, g, l, conn, stream.Return{Start: c.start, Since: c.since, Most: most, Joined: once})
	}()
}
