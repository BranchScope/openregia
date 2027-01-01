package core

import (
	"context"
	"encoding/binary"
	"errors"
	"log/slog"
	"math"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openregia/internal/audio"
	"openregia/internal/carry"
	"openregia/internal/model"
	"openregia/internal/stream"
)

// A station that sleeps. When nobody has listened for the time it chose, its Liquidsoap ends, and this answers in its place: it asks
// for a track when the one before would be over. So the queue, the history and what people read are those of a station that is on,
// and whoever arrives finds the track at the point it would have got to.

type nap struct {
	e     *Engine
	since time.Time

	mu            sync.Mutex
	was, on, next *dream // the track before, the one that would be on air, and the one that is ready
	relay         bool   // a stream from outside is in the place of the music
	asking, stale bool
}

// dream is a track nobody hears.
type dream struct {
	q  model.QueueItem
	s  span
	at time.Time // when it begins
}

// ends is when the next one begins.
func (d *dream) ends(e *Engine) time.Time {
	long := d.q.Duration
	if d.s.media != nil {
		long = d.s.out - d.s.in - d.s.long
	} else if long > 0 {
		long -= e.crossing(d.q.IsJingle, long).Seconds()
	} else { // the address of a file somewhere else: nobody knows how long it is
		long = 180
	}
	return d.at.Add(time.Duration(max(long, 1) * float64(time.Second)))
}

var errAsleep = errors.New("the station is asleep")

// command does what Liquidsoap would.
func (n *nap) command(c string) (string, error) {
	c = strings.TrimPrefix(c, "openregia.")
	switch {
	case c == "refresh":
		n.mu.Lock()
		n.next, n.stale = nil, n.asking
		n.mu.Unlock()
		n.ask()
	case c == "prepared":
		n.mu.Lock()
		defer n.mu.Unlock()
		if n.next == nil {
			return "0", nil
		}
		return "1", nil
	case c == "skip":
		n.begin(time.Now())
	case strings.HasPrefix(c, "remote_"):
		id, on := strings.CutSuffix(strings.TrimPrefix(c, "remote_"), "_on")
		n.mu.Lock()
		n.relay = on
		n.mu.Unlock()
		var pl model.Playlist
		if on && n.e.app.DB.Select("name").Where("station_id = ? AND id = ?", n.e.id, id).First(&pl).Error == nil {
			n.e.feedback([]byte(`{"title":` + strconv.Quote(pl.Name) + `}`))
		}
	default:
		return "", errAsleep
	}
	return "OK", nil
}

var qidIn = regexp.MustCompile(`openregia_qid="(\d+)"`)

// ask prepares the next track.
func (n *nap) ask() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.asking || n.next != nil {
		return
	}
	n.asking = true
	go n.e.safely(func() {
		var d *dream
		defer func() {
			n.mu.Lock()
			again := n.stale
			if n.asking, n.stale = false, false; !again {
				n.next = d
			}
			n.mu.Unlock()
			if again {
				n.ask()
			}
		}()
		if m := qidIn.FindStringSubmatch(n.e.next()); m != nil {
			id, _ := strconv.ParseUint(m[1], 10, 64)
			n.e.locked(func() { d = &dream{q: n.e.sent[uint(id)], s: n.e.spans[uint(id)]} })
		}
	})
}

func (n *nap) begin(at time.Time) {
	n.mu.Lock()
	d := n.next
	if d == nil {
		n.mu.Unlock()
		return
	}
	d.at = at
	n.was, n.on, n.next = n.on, d, nil
	n.mu.Unlock()
	n.e.locked(func() {
		n.e.held, n.e.paused = 0, nil
		n.e.airs(d.q, at)
		n.e.fill()
	})
	n.e.announceSong()
	n.ask()
}

// goOn runs every second.
func (n *nap) goOn() {
	n.mu.Lock()
	on, ready, relay := n.on, n.next != nil, n.relay
	n.mu.Unlock()
	now := time.Now()
	switch {
	case relay:
	case !ready:
		n.ask()
	case on == nil:
		n.begin(now)
	default:
		if end := on.ends(n.e); !now.Before(end) {
			if now.Sub(end) > 5*time.Second { // it was not ready in time
				end = now
			}
			n.begin(end)
		}
	}
}

// ---------------------------------------------------------------- falling asleep

// keepsAwake tells why a station cannot sleep now. Empty: nothing stops it.
func (e *Engine) keepsAwake() (why []string) {
	if e.app.Hub.Anybody(e.id) || e.watchers.Load() > 0 {
		why = append(why, "listeners")
	}
	if e.isLive() {
		why = append(why, "live")
	}
	st := e.Current()
	if len(e.Lives()) > 0 || st.Video.FromServer() && st.EnablePublicPage {
		why = append(why, "video")
	}
	if len(e.Calls()) > 0 {
		why = append(why, "calls")
	}
	if st.AirLog.On {
		why = append(why, "recording")
	}
	now := time.Now()
	for _, t := range e.taken.get(5*time.Minute, e.readTaken) {
		if slices.ContainsFunc(t.Times, func(s model.SharedTime) bool {
			return now.After(s.Start.Add(-time.Minute)) && now.Before(s.End.Add(sharedEarly))
		}) {
			why = append(why, "shared_show")
			break
		}
	}
	return append(why, e.duties.get(time.Minute, e.readDuties)...)
}

// readDuties are the reasons that last: somebody who is not among our listeners counts on the sound.
func (e *Engine) readDuties() (why []string, err error) {
	var n int64
	if err = e.app.DB.Model(&model.Relay{}).Where("station_id = ? AND enable_autodj AND source_host <> ''", e.id).Count(&n).Error; err != nil {
		return
	}
	if n > 0 {
		why = append(why, "relays")
	}
	if e.app.StandbyAddress() != "" {
		why = append(why, "standby")
	}
	for _, c := range e.campaigns() {
		hours, on := hoursAt(c.StartTime, c.EndTime, c.Days, c.StartDate, c.EndDate, time.Now().In(e.Loc()))
		if len(c.spots) == 0 || !on {
			continue
		}
		var played int64
		if err = e.app.DB.Model(&model.SongHistory{}).Where("campaign_id = ? AND started_at >= ?", c.ID, hours.Start).Count(&played).Error; err != nil {
			return
		}
		if played < int64(max(c.PerDay, 1)) { // plays are promised for today
			why = append(why, "sponsors")
			break
		}
	}
	return
}

// mayDoze lets the station sleep when nobody has needed it for long enough. It runs every few seconds, in the loop of the station.
func (e *Engine) mayDoze() {
	most := time.Duration(e.Current().Broadcast.SleepMinutes) * time.Minute
	now := time.Now()
	if most <= 0 || e.needed.IsZero() || e.away.Load() != nil || e.rising.Load() != nil || len(e.keepsAwake()) > 0 {
		e.needed = now
		return
	}
	if now.Sub(e.needed) >= most {
		e.needed = now
		e.doze()
	}
}

func (e *Engine) doze() {
	e.napping.Lock()
	defer e.napping.Unlock()
	e.pmu.Lock()
	cmd, done, want := e.cmd, e.exited, e.want
	e.pmu.Unlock()
	if cmd == nil || !want || e.leaving() {
		return
	}
	n := &nap{e: e, since: time.Now()}
	e.locked(func() {
		n.relay = e.remoteOn != 0
		if o := e.now; o != nil && o.QID != 0 {
			if q, ok := e.sent[o.QID]; ok {
				n.on = &dream{q, e.spans[o.QID], o.StartedAt}
			}
		}
		for _, r := range e.rows() { // what Liquidsoap had ready
			if q, ok := e.sent[r.ID]; ok && r.Sent && (e.now == nil || r.ID != e.now.QID) {
				n.next = &dream{q: q, s: e.spans[r.ID]}
				break
			}
		}
	})
	e.nap.Store(n)
	if e.isLive() || e.app.Hub.Anybody(e.id) { // in this very moment
		e.nap.Store(nil)
		return
	}
	e.resting((*stream.Mount).Rest)
	if h := e.hls.Load(); h != nil {
		h.Stop()
	}
	e.end(cmd, done)
	for e.on.Load() {
		time.Sleep(20 * time.Millisecond)
	}
	slog.Info("nobody listens: the station sleeps", "station", e.id)
	e.app.Bus.Publish(e.id, "status", e.Status(), false)
}

// resting does something to each address of the station that gets its sound from here.
func (e *Engine) resting(do func(*stream.Mount)) {
	st := e.Current()
	names := []string{masterMount}
	for _, m := range e.Mounts() {
		if m.RelayURL == "" {
			names = append(names, m.Name)
		}
	}
	for _, x := range names {
		if m := e.app.Hub.Mount(st.ShortName + "/" + x); m != nil {
			do(m)
		}
	}
}

// ---------------------------------------------------------------- waking up

// Asleep tells since when the station sleeps.
func (e *Engine) Asleep() (since time.Time, ok bool) {
	if n := e.nap.Load(); n != nil {
		return n.since, true
	}
	return since, false
}

// Sleep is what the page about it shows.
type Sleep struct {
	Minutes int        `json:"minutes"`
	Since   *time.Time `json:"since"` // nil: it is awake
	Awake   []string   `json:"awake"` // what does not let it sleep
}

func (e *Engine) Sleep() Sleep {
	s := Sleep{Minutes: e.Current().Broadcast.SleepMinutes, Awake: []string{}}
	if at, ok := e.Asleep(); ok {
		s.Since = &at
	} else if why := e.keepsAwake(); why != nil {
		s.Awake = why
	}
	return s
}

const wakesWithin = 25 * time.Second

// Arouse wakes the station if it sleeps, and waits until there is something to hear. soon: the sound of the next seconds can come
// from here while Liquidsoap gets ready. Otherwise one waits for it, which takes a couple of seconds.
func (e *Engine) Arouse(ctx context.Context, soon bool) {
	if e.nap.Load() == nil && e.rising.Load() == nil {
		return
	}
	e.napping.Lock()
	if n := e.nap.Load(); n != nil {
		e.wakeUp(n, soon)
	}
	up := e.rising.Load()
	e.napping.Unlock()
	if up == nil {
		return
	}
	select {
	case <-*up:
	case <-ctx.Done():
	case <-time.After(wakesWithin):
	}
}

func (e *Engine) wakeUp(n *nap, soon bool) { // with napping held
	began := time.Now()
	up := make(chan struct{})
	e.rising.Store(&up)
	e.first.Store(nil)
	var c *comeback
	if soon {
		if c = n.standIn(); c != nil {
			e.away.Store(c)
			go e.safely(c.play)
		}
	}
	if c == nil {
		n.mu.Lock()
		e.first.Store(n.on)
		n.mu.Unlock()
	}
	start := func() (err error) {
		e.pmu.Lock()
		defer e.pmu.Unlock()
		if e.want && e.cmd == nil {
			err = e.spawn()
		}
		return err
	}
	err := start()
	e.nap.Store(nil)
	e.app.Bus.Publish(e.id, "status", e.Status(), false)
	go e.safely(func() {
		defer func() {
			e.resting((*stream.Mount).Rise)
			e.rising.Store(nil)
			close(up)
			slog.Info("somebody has come: the station is awake", "station", e.id, "after", time.Since(n.since).Round(time.Second), "ready_in", time.Since(began).Round(time.Millisecond))
		}()
		for ; err != nil; err = start() {
			slog.Error("the station does not wake up", "station", e.id, "err", err)
			select {
			case <-time.After(2 * time.Second):
			case <-e.quit:
				return
			}
		}
		if c != nil {
			select {
			case <-c.caught:
			case <-time.After(wakesWithin):
			}
			return
		}
		for end := time.Now().Add(wakesWithin); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if m := e.master(); m != nil && !m.Resting() {
				return
			}
		}
	})
}

// firstTrack is the one that would be on air, from where it has got to. Empty: it is almost over, and the next one begins.
func (e *Engine) firstTrack() string {
	d := e.first.Swap(nil)
	if d == nil || d.s.media == nil {
		return ""
	}
	from := d.s.in + time.Since(d.at).Seconds() + .3 // what it takes to open it
	if from > d.s.out-d.s.long-5 {
		return ""
	}
	return e.fromHere(d.q, d.s, from)
}

// fromHere hands over a track that is already on, from a point of it.
func (e *Engine) fromHere(q model.QueueItem, s span, from float64) (uri string) {
	uri = e.goingOn(&q, s, from)
	e.locked(func() {
		q.Sent = true
		e.sent[q.ID] = q
		if e.spans == nil {
			e.spans = map[uint]span{}
		}
		e.spans[q.ID] = s
	})
	return uri
}

const (
	wakeFirst = 4500 * time.Millisecond // the first moment when Liquidsoap can take over, and the last one
	wakeLast  = 24 * time.Second
)

// standIn prepares what is heard until Liquidsoap is ready: the last seconds, as the reserve of who arrives, and the next ones. The
// music is taken from its files, as loud as the station plays it and without the processing. nil: there is nothing to take.
func (n *nap) standIn() *comeback {
	n.mu.Lock()
	was, on, next := n.was, n.on, n.next
	relay := n.relay
	n.mu.Unlock()
	e := n.e
	if relay || on == nil || on.s.media == nil {
		return nil
	}
	now := time.Now()
	back := 6.0
	if h := e.hls.Load(); h != nil {
		back = max(back, h.Reserve()+1)
	}
	from := now.Add(-time.Duration(back * float64(time.Second)))
	tracks := []*dream{on}
	if next != nil && next.s.media != nil {
		next = &dream{next.q, next.s, on.ends(e)}
		tracks = append(tracks, next)
	}
	hz := e.hz()
	c := &comeback{e: e, song: 1, waking: true, change: make(chan struct{}), open: make(chan struct{}), caught: make(chan struct{}),
		stock: &carry.Stock{Station: e.Current().ShortName, Began: now},
		note:  meanwhile{Station: e.id, Hz: hz, Pos: from.UnixMilli() * int64(hz.Num()) / 1000, At: from}}
	e.locked(func() {
		if e.visible != nil {
			v := *e.visible
			c.note.Visible = &v
		}
	})
	for i, d := range tracks {
		c.note.Songs = append(c.note.Songs, awaySong{d.q, c.place(d.at)})
		before := 0.0
		if i > 0 {
			before = tracks[i-1].s.long
		} else if was != nil {
			before = was.s.long
		}
		for at := now.Add(wakeFirst); at.Before(now.Add(wakeLast)); at = at.Add(time.Second) {
			if in := at.Sub(d.at).Seconds(); in > before+.5 && at.Before(d.ends(e).Add(-6*time.Second)) {
				c.note.Turns = append(c.note.Turns, turn{Pos: c.place(at), Song: i, Offset: d.s.in + in})
			}
		}
	}
	if len(c.note.Turns) == 0 {
		return nil
	}
	slices.SortFunc(c.note.Turns, func(a, b turn) int { return int(a.Pos - b.Pos) })
	to := c.when(c.note.Turns[len(c.note.Turns)-1].Pos).Add(time.Second)
	if was != nil && was.s.media != nil {
		tracks = append([]*dream{was}, tracks...)
	}
	pcm, err := e.soundOf(tracks, hz, from, to)
	if err == nil {
		err = os.WriteFile(e.dir(meanwhileFile), pcm, 0o600)
	}
	if err != nil {
		slog.Warn("the music of a station that wakes up cannot be read", "station", e.id, "err", err)
		return nil
	}
	return c
}

// soundOf puts together what plays between two moments.
func (e *Engine) soundOf(tracks []*dream, hz stream.Hz, from, to time.Time) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	b := e.Current().Broadcast
	mix := make([]float32, hz.Of(to.Sub(from).Seconds())*2)
	sounds, errs := make([][]byte, len(tracks)), make([]error, len(tracks))
	var wg sync.WaitGroup
	for i, d := range tracks {
		start, end := from, to
		if d.at.After(start) {
			start = d.at
		}
		if over := d.at.Add(time.Duration((d.s.out - d.s.in) * float64(time.Second))); over.Before(end) {
			end = over
		}
		if !start.Before(end) {
			continue
		}
		wg.Go(func() {
			sounds[i], errs[i] = audio.Samples(ctx, d.s.file, hz.Num(), d.s.in+start.Sub(d.at).Seconds(), end.Sub(start).Seconds())
		})
	}
	wg.Wait()
	for i, d := range tracks {
		if errs[i] != nil && !d.at.After(time.Now()) {
			return nil, errs[i]
		}
		k := 1.0
		if g, ok := gain(d.s.media, b); ok {
			k = math.Pow(10, g/20)
		}
		in, out := 0.0, d.s.long // how long it takes to come and to go
		if i > 0 {
			in = tracks[i-1].s.long
		}
		if d.q.IsJingle {
			in, out = 0, 0
		}
		began, long := max(from.Sub(d.at).Seconds(), 0), d.s.out-d.s.in
		first := int(hz.Of(max(d.at.Sub(from).Seconds(), 0)))
		for j := 0; j+1 < len(sounds[i])/2 && (first+j/2)*2+1 < len(mix); j += 2 {
			at := began + hz.Sec(int64(j/2))
			v := k
			if at < in {
				v *= at / in
			}
			if left := long - at; left < out {
				v *= max(left, 0) / out
			}
			for s := range 2 {
				mix[(first+j/2)*2+s] += float32(v * float64(int16(binary.LittleEndian.Uint16(sounds[i][(j+s)*2:]))))
			}
		}
	}
	pcm := make([]byte, len(mix)*2)
	for i, v := range mix {
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(int16(max(-32768, min(32767, v)))))
	}
	return pcm, nil
}
