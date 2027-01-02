package core

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/shirou/gopsutil/v4/mem"

	"openregia/internal/audio"
	"openregia/internal/carry"
	"openregia/internal/liq"
	"openregia/internal/model"
	"openregia/internal/storage"
	"openregia/internal/stream"
	"openregia/internal/video"
)

// An update replaces this program, and its listeners must not notice. Before leaving it prepares the next minutes: the rest of the
// track that is on, and those that follow, with the same character as the station and encoded for every address. Then it cuts the
// sound between two frames, and leaves the listeners and the stock to the carrier (see internal/carry), which gives them back to
// the new OpenRegia between two tracks: see comeback.go.

const (
	stockLeast = 4 * time.Minute  // after the cut, up to the end of a track
	stockMost  = 12 * time.Minute // longer tracks change hands in the middle
	leadIn     = 20.0             // seconds prepared before the cut: the processing gets used to the level of the music
)

// meanwhile is what OpenRegia writes to itself.
type meanwhile struct {
	Hz        stream.Hz             `json:"hz,omitempty"` // samples a second
	Station   uint                  `json:"station"`
	Pos       int64                 `json:"pos"`   // place in the broadcast of the first sample that it left in the file
	At        time.Time             `json:"at"`    // when that one is on air
	Cut       int64                 `json:"cut"`   // where the carrier begins
	Songs     []awaySong            `json:"songs"` // the first one was already on
	Turns     []turn                `json:"turns"` // one for each mark of the stock
	Listeners []stream.Guest        `json:"listeners"`
	Begun     int                   `json:"begun"` // the song that was on at the cut
	On        *OnAir                `json:"on"`
	OnID      uint                  `json:"on_id"`
	Visible   *OnAir                `json:"visible"`
	Shift     map[string]int64      `json:"shift"`   // see stream.HLS
	Shelves   map[string]video.Left `json:"shelves"` // the videos in pieces, by output
	Count     uint64                `json:"count"`   // which one Pos belongs to: see video.Engine
	Rates     int                   `json:"rates"`
}

// awaySong is a track that plays meanwhile.
type awaySong struct {
	Item  model.QueueItem `json:"item"`
	Begin int64           `json:"begin"`
}

// turn is a moment when the sound can change hands.
type turn struct {
	Pos    int64   `json:"pos"`
	Song   int     `json:"song"`   // the one that begins
	Offset float64 `json:"offset"` // or goes on from here, in seconds of the file
}

// span is what of a file goes on air.
type span struct {
	in, out float64
	file    string
	media   *model.Media
	long    float64 // how long it plays together with the next one
}

const meanwhileFile = "meanwhile.pcm"

// Leave hands over the stations that somebody is listening to. It takes as long as it takes to prepare the sound, while they are on.
func (a *App) Leave(ctx context.Context) {
	a.tellPages("now")
	if a.doors.Load() == nil {
		return
	}
	var wg sync.WaitGroup
	all := slices.DeleteFunc(a.running(), func(e *Engine) bool {
		n, _ := a.Hub.Count(e.id)
		return n.Total == 0 && !e.sendsVideo() && !e.talks() && !e.Current().AirLog.On
	})
	room := carry.StockRoom // in the carrier, for each of them
	if v, err := mem.VirtualMemory(); err == nil {
		room = min(room, max(int(v.Available/3), 48<<20))
	}
	room /= max(len(all), 1)
	pictures := carry.LivesRoom / max(len(all), 1)
	for _, e := range all {
		wg.Go(func() {
			defer func() {
				if r := recover(); r != nil {
					slog.Error("internal error while leaving", "station", e.id, "err", r)
				}
			}()
			e.settle(ctx)
			began := time.Now()
			if err := e.leave(ctx, room, pictures); err != nil {
				slog.Warn("the listeners of a station have to connect again", "station", e.id, "err", err)
				return
			}
			slog.Info("the listeners of a station go on without OpenRegia", "station", e.id, "prepared_in", time.Since(began).Round(time.Millisecond))
		})
	}
	wg.Wait()
}

// settle waits for a station that has just come back from an update, and has to leave again: first its listeners return, and it is
// known what they hear.
func (e *Engine) settle(ctx context.Context) {
	c := e.away.Load()
	if c == nil {
		return
	}
	select {
	case <-c.open:
	case <-ctx.Done():
		return
	}
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && ctx.Err() == nil; time.Sleep(100 * time.Millisecond) {
		e.mu.Lock()
		ok := e.now != nil && e.now.StartedAt.After(c.since.Add(-time.Second)) || e.now != nil && e.sent[e.now.QID].ID != 0
		e.mu.Unlock()
		if ok || e.isLive() {
			return
		}
	}
}

// sendsVideo tells whether a live video takes the sound from here.
func (e *Engine) sendsVideo() bool {
	v := e.video.Load()
	return v != nil && len(v.Lives()) > 0
}

// prepared is the sound of the next minutes.
type prepared struct {
	pcm    []byte
	songs  []awaySong
	begins []int // of each song, in samples of pcm
	spans  []span
	from   float64 // where the first song begins, in its file
	dir    string  // where the other sounds are: see rendered
}

// rendered is the file with the next minutes in one of the sounds of a station.
func (p *prepared) rendered(id string) string { return filepath.Join(p.dir, "stock-"+id+".pcm") }

func (e *Engine) leave(ctx context.Context, room, pictures int) error {
	ctx = audio.Behind(ctx) // on a small server the radio needs the processor right now
	st := e.Current()
	master := e.app.Hub.Mount(st.ShortName + "/" + masterMount)
	if master == nil || !master.Online() {
		return errors.New("there is no sound")
	}
	hz := master.Hz()
	second := hz.Num() * 4 // bytes
	live := master.Collect()
	defer live.Stop()
	var mounts []*leavingMount
	for _, m := range e.Mounts() {
		if h := e.app.Hub.Mount(st.ShortName + "/" + m.Name); h != nil && m.RelayURL == "" {
			mounts = append(mounts, &leavingMount{m: m, hub: h, watch: h.Watch(), onDemand: liq.OnDemand(st, &m)})
		}
	}
	base, elapsed := e.alone(ctx)
	owns := e.ownsHeard(st)
	p, err := e.prepare(ctx, base, elapsed, owns)
	if err != nil {
		return err
	}
	defer os.RemoveAll(p.dir)
	for range 30 { // it needs a few seconds of what is on air to compare them
		if pcm, _, _, _ := live.Now(); len(pcm) > 5*second {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	heard, from, till, at := live.Now()
	if len(heard) < second {
		return errors.New("there is no sound")
	}
	x := heard[max(len(heard)-3*second, 0)/4*4:]
	place := int64(-1) // of the first sample of p.pcm, in the count of the broadcast
	left := 0          // samples of what was prepared that are not used
	if base != nil {
		near := int(hz.Of(elapsed.Seconds() + time.Unix(0, at).Sub(base.at).Seconds() + base.span.in - p.from))
		i, alike := stream.Locate(x, p.pcm, near-len(x)/4, 3*hz.Num())
		if alike > 0.6 {
			place = till - int64(len(x)/4) - int64(i)
			asLoudAs(p.pcm, x, i, int(till-place), hz)
		}
		slog.Info("the sound prepared for the listeners", "station", e.id, "alike", math.Round(alike*1000)/1000, "off_ms", (i+len(x)/4-near)*1000/hz.Num())
	}
	if place < 0 { // it cannot go on from what is playing: the next track begins, a moment from now
		skip := 0
		if base != nil {
			if len(p.begins) < 2 {
				return errors.New("nothing to go on with")
			}
			skip = 1
		}
		b := p.begins[skip]
		p.pcm, p.songs, p.spans, p.begins = p.pcm[b*4:], p.songs[skip:], p.spans[skip:], p.begins[skip:]
		for i := range p.begins {
			p.begins[i] -= b
		}
		base, left = nil, b
		place = till + hz.Of(12)
	}
	// All of it, in the count of the broadcast: what has been heard, and what comes.
	end := place + int64(len(p.pcm)/4)
	tape := make([]byte, (end-from)*4, int(end-from)*4+stream.TapeEnd)
	copy(tape[max(place-from, 0)*4:], p.pcm[max(from-place, 0)*4:])
	copy(tape, heard)
	n := meanwhile{Station: e.id, Hz: hz, Songs: p.songs, Count: e.count}
	var titles []string
	var begins []int64
	title := e.saying()
	was := title
	for i, s := range p.songs {
		b := place + int64(p.begins[i])
		n.Songs[i].Begin = b
		if !s.Item.IsJingle && (i > 0 || base == nil) {
			title = songText(s.Item.Artist, s.Item.Title)
		}
		titles, begins = append(titles, title), append(begins, b)
		if i > 0 || base == nil {
			n.Turns = append(n.Turns, turn{Pos: b, Song: i})
		}
	}
	p.pcm = nil
	n.Turns = append(n.Turns, p.middle(place, end, till, hz)...)
	slices.SortFunc(n.Turns, func(x, y turn) int { return cmp.Compare(x.Pos, y.Pos) })
	taped := func(pcm []byte) *stream.Tape {
		return stream.NewTape(pcm, hz, from, time.Unix(0, at).Add(-hz.Time(till-from)), func(pos int64) string {
			now := was
			for i, b := range begins {
				if pos >= b {
					now = titles[i]
				}
			}
			return now
		})
	}
	t := taped(tape)
	e.runVideo(t, n.Songs, till, end, pictures)
	sounds := map[string][]byte{} // of the addresses that have one of their own
	for _, o := range owns {
		if b := e.ownTape(o, tape, p, left, from, place, till, hz); b != nil {
			sounds[o.ID] = b
		}
	}
	for _, m := range mounts {
		if m.tape, m.pcm = t, sounds[mountID(&m.m)]; m.pcm != nil {
			m.tape, m.from = taped(m.pcm), from
			_, err := os.Stat(p.rendered(mountID(&m.m)))
			m.other = err != nil
		}
	}
	lives, made := map[string][][]byte(nil), make(chan struct{})
	go func() { lives = e.encodeLives(ctx, t, till, end); close(made) }()
	err = e.encodeAhead(ctx, st, mounts, n.Turns, till, end)
	if <-made; err != nil {
		return err
	}
	var calls carry.Stock
	e.prepareCalls(ctx, t, till, end, &calls)
	hls, before := e.hls.Load(), stream.HLSPieces(nil)
	var files []carry.File
	now := time.Now()
	if hls != nil {
		before = hls.Ready()
		n.Shift, n.Rates = hls.Shift()
		sound := t
		if b := sounds[liq.OwnHLS]; b != nil {
			sound = taped(b)
		}
		files = bakeLast(ctx, hls, sound, before, till, end, now, "/hls/"+st.ShortName+"/")
	}
	if base == nil {
		if wait := time.Until(t.When(place)); wait > 0 {
			select {
			case <-time.After(wait):
			case <-ctx.Done():
			}
		}
	}
	if v := e.video.Load(); v != nil {
		v.WaitAhead(ctx, 15*time.Second, 8*time.Second) // what a new version and a computer that makes the video need
	}
	// Time to go. From here on everything is ready, and it is a matter of milliseconds.
	n.Shelves = map[string]video.Left{}
	for id, path := range map[string]string{pageVideo: "/hls/" + st.ShortName + "/", callsVideo: e.app.botsVideoPath(e.id)} {
		if s := e.shelf(id); s != nil {
			l, pieces := s.Leave(now, path)
			n.Shelves[id], files = l, append(files, pieces...)
		}
	}
	s := &carry.Stock{Station: st.ShortName, Began: now, Reels: map[string]*carry.Reel{}, Files: files, Lives: lives, Voiced: placeTime(voicesFrom(till, hz), hz), Calls: calls.Calls, CallsN: calls.CallsN, CallsAt: calls.CallsAt}
	for _, x := range n.Turns {
		s.Marks = append(s.Marks, t.When(x.Pos).Sub(now))
	}
	var wg sync.WaitGroup
	for _, m := range mounts {
		wg.Go(func() { m.cut() })
	}
	wg.Wait()
	for _, m := range mounts {
		if r := m.reel(now, n.Turns, e.listenMeta(st, m.m)); r != nil {
			s.Reels[m.hub.Key] = r
			if s.Main == "" {
				s.Main = m.hub.Key
			}
		}
	}
	_, _, n.Cut, _ = live.Now()
	n.Pos = max(n.Cut-hz.Of(10), from)
	n.At = t.When(n.Pos)
	n.Listeners = e.app.Hub.Guests(e.id)
	e.mu.Lock()
	if e.now != nil && base != nil {
		on := *e.now
		n.On, n.OnID = &on, e.now.HistoryID
		n.Begun = max(slices.IndexFunc(p.songs, func(s awaySong) bool { return s.Item.ID == on.QID }), 0) // a track may have ended while the sound was made
	}
	if e.visible != nil {
		v := *e.visible
		n.Visible = &v
	}
	e.mu.Unlock()
	if s.Note, err = json.Marshal(n); err != nil {
		return err
	}
	s.Shorten(room)
	slog.Info("what a station leaves", "station", e.id, "mb", s.Size()>>20, "lasts", s.Length().Round(time.Second))
	if err := carry.Store(s); err != nil {
		for _, m := range mounts { // their players come back by themselves
			m.hub.Part()
		}
		return fmt.Errorf("the carrier: %w", err)
	}
	e.gone.Store(true)
	if k := e.past.Load(); k != nil {
		_ = k.past.Save()
	}
	for _, m := range e.app.Hub.OfStation(e.id) { // those of other radios too: they wait in silence
		m.Part()
	}
	for _, o := range owns {
		if b := sounds[o.ID]; b != nil && o.Rests {
			err = errors.Join(err, os.WriteFile(e.dir(meanwhileFile+"."+o.ID), b[(n.Pos-from)*4:], 0o600))
		}
	}
	return errors.Join(err, os.WriteFile(e.dir(meanwhileFile), tape[(n.Pos-from)*4:], 0o600))
}

// ownsHeard are the sounds of the addresses that somebody is listening to. Who comes to another one meanwhile hears the station.
func (e *Engine) ownsHeard(st *model.Station) []liq.Own {
	heard := map[string]bool{}
	for _, c := range e.app.Hub.Clients(e.id) {
		heard[c.Mount] = true
		heard[liq.OwnHLS] = heard[liq.OwnHLS] || c.Kind == "hls"
	}
	for _, m := range e.Mounts() {
		heard[mountID(&m)] = heard[st.ShortName+"/"+m.Name]
	}
	owns := slices.DeleteFunc(liq.Owns(st, e.Mounts()), func(o liq.Own) bool { return !heard[o.ID] })
	// If there is no time for all: first those that take no work, last those that can go over to the sound of the station little by little.
	turn := func(o liq.Own) int {
		switch {
		case o.Plain:
			return 0
		case !o.Rests:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(owns, func(a, b liq.Own) int { return turn(a) - turn(b) })
	return owns
}

// ownTape is the same minutes as tape, with the sound of an address that has one of its own. nil: there is none.
func (e *Engine) ownTape(own liq.Own, tape []byte, p *prepared, left int, from, place, till int64, hz stream.Hz) []byte {
	out := make([]byte, len(tape), len(tape)+stream.TapeEnd)
	copy(out, tape) // where there is nothing better
	var heard []byte
	var at int64
	if o := e.own(own.ID); o != nil {
		if m := o.Heard(); m != nil {
			heard, at = m.Lay(out, from)
		}
	}
	f, err := os.Open(p.rendered(own.ID))
	if err != nil {
		if heard == nil && own.Rests {
			return nil
		}
	} else {
		defer f.Close()
		_, _ = f.ReadAt(out[max(place-from, 0)*4:], (int64(left)+max(from-place, 0))*4)
	}
	if len(heard) <= hz.Num()*4 {
		return out
	}
	if err != nil { // from here on it is the station: at first as loud as what one was hearing
		ease(out, int(till-from), louder(tape, heard, int(at-from), hz), hz)
		return out
	}
	asLoudAs(out, heard, int(at-from), int(till-from), hz)
	return out
}

// saying is the title the players show now.
func (e *Engine) saying() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.visible == nil {
		return ""
	}
	return songText(e.visible.Artist, e.visible.Title)
}

// louder is by how much some sound is louder than what is at a place of pcm. 0: nobody can tell.
func louder(pcm, x []byte, at int, hz stream.Hz) float64 {
	power := func(b []byte) (e float64) {
		for i := 0; i+1 < len(b); i += 2 {
			v := float64(int16(binary.LittleEndian.Uint16(b[i:])))
			e += v * v
		}
		return e
	}
	last := min(len(x), 2*hz.Num()*4)
	a, b := power(x[len(x)-last:]), power(pcm[(at*4 + len(x) - last):][:last])
	if a == 0 || b == 0 {
		return 0
	}
	return math.Sqrt(a / b)
}

// asLoudAs makes what was prepared as loud as what is on air where one takes the place of the other, and then lets it go back.
func asLoudAs(pcm, x []byte, at, till int, hz stream.Hz) {
	if g := louder(pcm, x, at, hz); g >= 0.5 && g <= 2 && (g <= 0.99 || g >= 1.01) {
		ease(pcm, till, g, hz)
	}
}

// ease makes what comes louder or quieter for a while, and then lets it go back little by little. 0: nobody can tell by how much.
func ease(pcm []byte, till int, g float64, hz stream.Hz) {
	if g == 0 {
		return
	}
	g = max(.2, min(2, g))
	hold, back := 15*hz.Num(), 10*hz.Num()
	for i := till; i < min(till+hold+back, len(pcm)/4); i++ {
		k := g
		if past := i - till - hold; past > 0 {
			k = g + (1-g)*float64(past)/float64(back)
		}
		for c := i * 4; c < i*4+4; c += 2 {
			v := float64(int16(binary.LittleEndian.Uint16(pcm[c:]))) * k
			binary.LittleEndian.PutUint16(pcm[c:], uint16(int16(max(-32768, min(32767, math.Round(v))))))
		}
	}
}

// onItsOwn is the track on air, when nothing else is.
type onItsOwn struct {
	q    model.QueueItem
	span span
	at   time.Time // elapsed was measured then
}

// alone waits for a moment when one track is on air, and will be for as long as it takes to prepare the rest. nil: something else is.
func (e *Engine) alone(ctx context.Context) (*onItsOwn, time.Duration) {
	const need = 16.0 // seconds
	for ctx.Err() == nil {
		e.mu.Lock()
		o := e.now
		var q model.QueueItem
		var s span
		ok := false
		if o != nil && o.QID != 0 && !o.Live && e.remoteOn == 0 {
			if q, ok = e.sent[o.QID]; ok {
				s, ok = e.spans[o.QID]
			}
		}
		cross := e.overlap().Seconds()
		e.mu.Unlock()
		if !ok || e.isLive() || e.SharedOn() != nil {
			return nil, 0
		}
		now := time.Now()
		elapsed := now.Sub(o.StartedAt)
		left := s.out - s.in - elapsed.Seconds() - cross
		if left > need && elapsed.Seconds() > cross+1 {
			return &onItsOwn{q, s, now}, elapsed
		}
		select {
		case <-time.After(300 * time.Millisecond):
		case <-ctx.Done():
		}
	}
	return nil, 0
}

// following are the tracks that come after the one on air, as they are in the queue.
func (e *Engine) following(ctx context.Context, least float64) (out []awaySong, spans []span, uris []string) {
	var rows []model.QueueItem
	e.locked(func() { e.fill(); rows = e.rows() })
	for _, q := range rows {
		if least <= 0 || ctx.Err() != nil {
			return
		}
		var m *model.Media
		var d storage.Driver
		var err error
		e.locked(func() { m, d, err = e.source(&q) })
		if err != nil || m == nil && q.URI != "" { // the address of another radio does not end
			continue
		}
		var file string
		if spoken(&q) {
			if m, file, err = e.said(&q); err == nil {
				q.Duration = m.Length
			}
		} else if d != nil {
			file, err = fetch(d, m.Path, 10*time.Second)
		}
		if err != nil || m == nil {
			continue
		}
		var uri string
		e.locked(func() { uri = e.annotate(&q, m, file) })
		s := e.spanOf(q.ID)
		out, spans, uris = append(out, awaySong{Item: q}), append(spans, s), append(uris, uri)
		least -= s.out - s.in
	}
	return
}

func (e *Engine) spanOf(id uint) span { e.mu.Lock(); defer e.mu.Unlock(); return e.spans[id] }

// goingOn is the address of a track from a place in its file.
func (e *Engine) goingOn(q *model.QueueItem, s span, from float64) string {
	b := e.Current().Broadcast
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) }
	meta := [][2]string{{"openregia_qid", strconv.FormatUint(uint64(q.ID), 10)}, {"title", q.Title}, {"artist", q.Artist}, {"album", q.Album}, {"liq_cue_in", f(from)}, {"liq_fade_in", "0."}}
	if q.IsJingle {
		meta = append(meta, [2]string{"openregia_jingle", "1"})
	}
	if s.media != nil {
		if s.out < s.media.Length {
			meta = append(meta, [2]string{"liq_cue_out", f(s.out)})
		}
		if g, ok := gain(s.media, b); ok {
			meta = append(meta, [2]string{"liq_amplify", strconv.FormatFloat(g, 'f', 2, 64) + " dB"})
		}
	}
	return liq.Annotate(meta, s.file)
}

// prepare plays the next minutes as fast as it can, in every sound of the station.
func (e *Engine) prepare(ctx context.Context, base *onItsOwn, elapsed time.Duration, owns []liq.Own) (p *prepared, err error) {
	p = &prepared{}
	var uris []string
	least := stockLeast.Seconds() + 15
	if base != nil {
		p.from = max(base.span.in+elapsed.Seconds()-leadIn, base.span.in)
		p.songs, p.spans = []awaySong{{Item: base.q}}, []span{base.span}
		uris = []string{e.goingOn(&base.q, base.span, p.from)}
		least -= base.span.out - base.span.in - elapsed.Seconds()
	}
	songs, spans, more := e.following(ctx, least)
	p.songs, p.spans, uris = append(p.songs, songs...), append(p.spans, spans...), append(uris, more...)
	if len(uris) == 0 {
		return nil, errors.New("the queue is empty")
	}
	dir, err := os.MkdirTemp(e.app.Path("tmp"), "leave")
	if err != nil {
		return nil, err
	}
	p.dir = dir
	defer func() {
		if err != nil {
			os.RemoveAll(dir)
		}
	}()
	rctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	octx, stop := context.WithTimeout(ctx, 25*time.Second) // then the encoders need the processor: without them people have to connect again
	defer stop()
	b := e.Station().Broadcast
	hz := e.hz()
	b.SampleRate = hz.Num() // what people hear now, also if another one has been chosen meanwhile
	var wg sync.WaitGroup
	said := ""
	first := make(chan struct{})
	wg.Go(func() { defer close(first); said, err = e.render(rctx, b, uris, p, "") })
	others := make([]string, len(owns))
	free := runtime.GOMAXPROCS(0) - 1
	if free < 1 { // without the sound of the station everybody has to connect again: with one processor it goes before the others
		<-first
	}
	sem := make(chan struct{}, max(free, 1))
	for i, o := range owns {
		sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-sem }()
			if v, err := mem.VirtualMemory(); err == nil && v.Available < 400<<20 {
				slog.Warn("there is not enough memory to prepare the sound of every address", "station", e.id, "sound", o.ID)
				return
			}
			var err error
			if others[i], err = e.render(octx, o.Of(b), uris, p, o.ID); err != nil {
				slog.Warn("an address goes on with the sound of the station", "station", e.id, "sound", o.ID, "err", err)
			}
		})
	}
	wg.Wait()
	if err != nil {
		return nil, err
	}
	for i, o := range owns {
		if !strings.HasPrefix(said, others[i]) && !strings.HasPrefix(others[i], said) { // the same moments, or they are not the same minutes
			slog.Warn("an address goes on with the sound of the station", "station", e.id, "sound", o.ID)
			os.Remove(p.rendered(o.ID))
		}
	}
	if p.pcm, err = os.ReadFile(p.rendered("")); err != nil {
		return nil, err
	}
	p.pcm = p.pcm[:len(p.pcm)/4*4]
	zero := -1.0
	var songsIn []awaySong
	var spansIn []span
	for line := range strings.Lines(said) {
		var at float64
		var id uint
		if n, _ := fmt.Sscanf(line, "BEGINS %f %d", &at, &id); n != 2 {
			continue
		}
		if zero < 0 {
			zero = at
		}
		i := slices.IndexFunc(p.songs, func(s awaySong) bool { return s.Item.ID == id })
		if i < 0 || int(hz.Of(at-zero)) >= len(p.pcm)/4 {
			continue
		}
		songsIn, spansIn = append(songsIn, p.songs[i]), append(spansIn, p.spans[i])
		p.begins = append(p.begins, quietest(p.pcm, int(math.Round((at-zero)*float64(hz.Num()))), hz))
	}
	if len(songsIn) == 0 || base != nil && songsIn[0].Item.ID != base.q.ID {
		return nil, errors.New("no sound was prepared")
	}
	p.songs, p.spans = songsIn, spansIn
	return p, nil
}

// render plays some tracks with a sound, into a file. It returns when each begins. What is ready in time is enough, if it is some minutes.
func (e *Engine) render(ctx context.Context, b model.BroadcastConfig, uris []string, p *prepared, id string) (begins string, err error) {
	script, file := filepath.Join(p.dir, "stock-"+id+".liq"), p.rendered(id)
	if err := os.WriteFile(script, []byte(liq.Stock(b, uris, file, stockMost.Seconds()+leadIn+60)), 0o600); err != nil {
		return "", err
	}
	cmd := audio.Command(ctx, "liquidsoap", script)
	cmd.Dir = p.dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	out, err := cmd.Output()
	if err != nil {
		enough := stream.Hz(b.Hz()).Of(leadIn+150) * 4
		if fi, bad := os.Stat(file); ctx.Err() == nil || bad != nil || fi.Size() < enough {
			os.Remove(file)
			e.logf("The sound of the update could not be prepared: %s", bytes.TrimSpace(out[max(0, len(out)-2000):]))
			return "", fmt.Errorf("liquidsoap: %w: %s", err, bytes.TrimSpace(out[max(0, len(out)-300):]))
		}
	}
	for l := range strings.Lines(string(out)) {
		if strings.HasPrefix(l, "BEGINS ") {
			begins += l
		}
	}
	return begins, nil
}

// quietest looks around a place for the moment between two tracks: what is known of it is only in which fiftieth of a second it is.
func quietest(pcm []byte, at int, hz stream.Hz) int {
	around, size := hz.Num()/50, hz.Num()/500
	best, least := at, math.Inf(1)
	for i := max(at-around, 0); i+size <= len(pcm)/4 && i <= at+around; i += size / 2 {
		sum := 0.0
		for k := i * 4; k < (i+size)*4; k += 2 {
			v := float64(int16(binary.LittleEndian.Uint16(pcm[k:])))
			sum += v * v
		}
		if sum < least { // the first, among those that are all the same
			best, least = i, sum
		}
	}
	return best
}

// middle finds other moments to change hands, where a track is so long that its end is far away.
func (p *prepared) middle(place, end, till int64, hz stream.Hz) (out []turn) {
	minute := hz.Of(60)
	for i := range p.songs {
		b, stop := place+int64(p.begins[i]), end
		if i+1 < len(p.begins) {
			stop = place + int64(p.begins[i+1])
		}
		if stop-max(b, till) < 6*minute {
			continue
		}
		in := p.spans[i].in
		if i == 0 && p.from > in {
			in = p.from
		}
		for at := max(b, till) + minute; at < stop-minute/2; at += minute {
			out = append(out, turn{Pos: at, Song: i, Offset: in + hz.Sec(at-b)})
		}
	}
	return out
}

// ---------------------------------------------------------------- the addresses

type leavingMount struct {
	m        model.Mount
	hub      *stream.Mount
	watch    *stream.Watch
	onDemand bool

	heard  int // frames that had gone out when the encoder of the next ones began
	frames []stream.Frame
	delay  int // samples between what an encoder gets and what one hears
	tape   *stream.Tape
	pcm    []byte // what it is made of, from this place on, when the address has a sound of its own
	from   int64
	other  bool  // it could not be prepared: what comes is the sound of the station
	end    int64 // of the tape
	first  int   // the frame that comes after the cut
	cutAt  time.Time
	before []byte // the last seconds that went out
	turns  []turn

	// Of an Ogg stream.
	serial uint32 // of the track that is on
	begins int64  // where it does
	bridge int64  // from here on it is ready
	parts  []oggPart
	ready  [][]stream.Page
}

// aheadEncoder is the one of every day, except that no MP3 frame keeps something for the next ones: the first one that somebody
// hears comes after those of another encoder.
func aheadEncoder(ctx context.Context, format string, kbps int, hz stream.Hz) (w io.WriteCloser, r io.ReadCloser, err error) {
	if format == "mp3" {
		format = "mp3 alone"
	}
	return stream.Encode(ctx, format, kbps, hz)
}

// lastTurn is for what comes after everything else: all the time that is left, and a few seconds also when it is over. They still fit in
// what Docker gives to the whole farewell.
func lastTurn(ctx context.Context) (context.Context, context.CancelFunc) {
	least := time.Now().Add(8 * time.Second)
	if end, ok := ctx.Deadline(); ctx.Err() == nil && (!ok || end.After(least)) {
		return context.WithCancel(ctx)
	}
	return context.WithDeadline(context.WithoutCancel(ctx), least)
}

// bakeLast does it for the automatic quality. With one processor the time to leave may be over when its turn comes: without its pieces
// who listens there hears nothing until the station is back.
func bakeLast(ctx context.Context, h *stream.HLS, t *stream.Tape, before stream.HLSPieces, till, end int64, began time.Time, path string) []carry.File {
	ctx, cancel := lastTurn(ctx)
	defer cancel()
	return h.Bake(ctx, t, before, till, end, aheadEncoder, began, path)
}

// encodeAhead does it for every address, a few at a time.
func (e *Engine) encodeAhead(ctx context.Context, st *model.Station, mounts []*leavingMount, turns []turn, till, end int64) error {
	sem := make(chan struct{}, max(runtime.NumCPU()-1, 1))
	var wg sync.WaitGroup
	var mu sync.Mutex
	var bad error
	for _, m := range mounts {
		m.end, m.turns = end, turns
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			if err := m.encode(ctx, till); err != nil {
				mu.Lock()
				bad = errors.Join(bad, fmt.Errorf("%s: %w", m.m.Name, err))
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if bad != nil {
		slog.Warn("some addresses have no sound prepared", "station", st.ID, "err", bad)
	}
	if len(mounts) > 0 && !slices.ContainsFunc(mounts, func(m *leavingMount) bool { return len(m.frames) > 0 || m.ogg() }) && bad != nil {
		return bad
	}
	return nil
}

// encodeLives is the same for the live videos: the platforms hear this when the video that was ready is over.
func (e *Engine) encodeLives(ctx context.Context, t *stream.Tape, till, end int64) map[string][][]byte {
	v := e.video.Load()
	if v == nil {
		return nil
	}
	out, made := map[string][][]byte{}, map[int][][]byte{}
	for id, rate := range v.Lives() {
		if made[rate] == nil {
			b, err := stream.Raw(ctx, rate, 128, t.Hz(), t.Samples(voicesFrom(till, t.Hz()), end))
			if err != nil {
				slog.Warn("the live videos will be silent for a moment", "station", e.id, "err", err)
				return nil
			}
			made[rate] = b
		}
		out[id] = made[rate]
	}
	return out
}

func (m *leavingMount) ogg() bool { return stream.LazyFormats[m.m.Format] == "" }

func (m *leavingMount) kbps() int { return max(m.m.Bitrate, 32) }

func (m *leavingMount) encode(ctx context.Context, till int64) error {
	if m.ogg() { // there the tracks are separate
		return m.encodeOgg(ctx, till)
	}
	from := till
	heard := m.watch.Heard()
	m.heard = stream.CountFrames(heard)
	switch {
	case m.onDemand: // it is encoded here: the count is the same
		from, m.heard = cmp.Or(m.hub.Until(), till), -1
	case m.heard > 0:
		d, err := stream.Delay(ctx, m.m.Format, m.m.Bitrate, m.tape.Hz(), aheadEncoder)
		if err != nil {
			return err
		}
		last := heard[max(len(heard)-5*m.kbps()*125, 0):]
		at, alike, err := m.tape.End(ctx, m.m.Format, last, till-m.tape.Hz().Of(.5))
		if err != nil {
			return err
		}
		if alike > 0.5 {
			from = at + int64(d)
			m.level(ctx, last, at, till)
		} else { // at least it is about there
			slog.Warn("an address does not sound like the station", "mount", m.hub.Key, "alike", alike)
		}
		m.delay = d
	}
	var err error
	m.frames, err = m.tape.Frames(ctx, m.m.Format, m.m.Bitrate, aheadEncoder, from, m.end)
	if len(m.frames) > 0 {
		err = nil
	}
	return err
}

// level makes what comes as loud as what has just gone out, where the address has a sound of its own. heard ends at a place of the tape.
func (m *leavingMount) level(ctx context.Context, heard []byte, at, till int64) {
	if m.pcm == nil {
		return
	}
	hz := m.tape.Hz()
	pcm, err := stream.Decode(ctx, m.m.Format, heard, hz)
	if pcm = pcm[max(len(pcm)-2*hz.Num()*4, 0)/4*4:]; err == nil && at-int64(len(pcm)/4) >= m.from {
		was, next := int(at-m.from)-len(pcm)/4, int(max(at, till-hz.Of(1))-m.from)
		if m.other {
			ease(m.pcm, next, louder(m.pcm, pcm, was, hz), hz)
		} else {
			asLoudAs(m.pcm, pcm, was, next, hz)
		}
	}
}

// cut stops the sound of the address, and finds what comes after it.
func (m *leavingMount) cut() {
	all := m.watch.Cut()
	m.cutAt = time.Now()
	m.before = all[max(len(all)-int(carry.Reserve.Seconds()*float64(m.kbps()*125)), 0):]
	switch {
	case m.ogg():
		return
	case m.heard < 0:
		at := cmp.Or(m.watch.Till(), m.tape.Place(m.cutAt))
		for m.first < len(m.frames) && m.frames[m.first].Pos < at-100 {
			m.first++
		}
	default:
		m.first = min(max(stream.CountFrames(all)-m.heard, 0), len(m.frames))
	}
}

// reel puts in order what the carrier sends.
func (m *leavingMount) reel(began time.Time, turns []turn, meta stream.Meta) *carry.Reel {
	r := &carry.Reel{}
	hz := m.tape.Hz()
	late := m.cutAt.Sub(began)
	if m.ogg() {
		if !m.pagesFrom(r, began) {
			return nil
		}
	} else {
		left := m.frames[m.first:]
		if len(left) == 0 {
			return nil
		}
		start := left[0].Pos
		var p carry.Piece
		var size int64
		next := 0
		for next < len(turns) && turns[next].Pos+int64(m.delay) < start {
			r.Marks = append(r.Marks, 0)
			next++
		}
		flush := func(end int64) {
			if len(p.Data) > 0 {
				p.At = late + hz.Time(end-start)
				r.Pieces = append(r.Pieces, p)
				p, size = carry.Piece{}, 0
			}
		}
		for _, f := range left {
			for next < len(turns) && f.Pos >= turns[next].Pos+int64(m.delay) {
				flush(f.Pos)
				r.Marks = append(r.Marks, len(r.Pieces))
				next++
			}
			if len(p.Data) > 0 && p.Title != f.Title {
				flush(f.Pos)
			}
			p.Title = f.Title
			p.Data = append(p.Data, f.Data...)
			if size += f.Last - f.Pos; size >= hz.Of(.25) {
				flush(f.Last)
			}
		}
		flush(left[len(left)-1].Last)
		rest := len(m.before)
		for _, b := range stream.Bits(m.before, m.kbps()*125/4) { // who arrives now gets the last seconds too, as always
			rest -= len(b)
			r.Before = append(r.Before, carry.Piece{At: late - time.Duration(rest)*time.Second/time.Duration(m.kbps()*125), Data: b, Title: left[0].Title})
		}
		for ; next < len(turns); next++ {
			r.Marks = append(r.Marks, len(r.Pieces))
		}
	}
	if m.watch.Kind == "" { // it was asleep
		m.watch.Kind = stream.LazyFormats[m.m.Format]
	}
	r.Head = listenHead(meta, m.watch.Kind, m.m.Bitrate, false)
	if !m.ogg() {
		r.Titled = listenHead(meta, m.watch.Kind, m.m.Bitrate, true)
	}
	return r
}

// oggPart is a piece of the tape that becomes an Ogg stream of its own.
type oggPart struct {
	from, to int64
	turn     bool // the stations can take over where it begins
}

// bridge is how much of an Ogg stream is encoded after the cut, in seconds, when it is known where it begins. The rest is ready before.
const bridge = 30

// partsFrom divides what comes after a place where the tracks begin, as Liquidsoap does.
func (m *leavingMount) partsFrom(from int64, turn bool) (out []oggPart) {
	for _, x := range m.turns {
		if x.Pos > from && x.Pos < m.end {
			out = append(out, oggPart{from, x.Pos, turn})
			from, turn = x.Pos, true
		}
	}
	if from < m.end {
		out = append(out, oggPart{from, m.end, turn})
	}
	return out
}

// pages encodes them. heard is the sound that the first one comes after, if it is not the same.
func (m *leavingMount) pages(ctx context.Context, parts []oggPart, heard []byte) [][]stream.Page {
	done := make([][]stream.Page, len(parts))
	var wg sync.WaitGroup
	for i, x := range parts {
		wg.Go(func() {
			lead := 0
			if m.m.Format == "opus" && !x.turn {
				lead = m.tape.Hz().Num() / 10
			}
			pcm := m.tape.Samples(x.from-int64(lead), x.to)
			if i == 0 {
				goOn(pcm, heard, lead, m.tape.Hz())
			}
			done[i], _ = stream.Pages(ctx, m.m.Format, m.m.Bitrate, m.tape.Hz(), pcm, lead)
		})
	}
	wg.Wait()
	return done
}

// goOn makes some samples follow others that are not the same sound, without a click: for a moment the wave that was there goes on, as it
// was the last time that it looked like its end, and it gives way to the new one. lead: how many of pcm are where heard already was.
func goOn(pcm, heard []byte, lead int, hz stream.Hz) {
	at := func(b []byte, i int) float64 { return float64(int16(binary.LittleEndian.Uint16(b[i*2:]))) }
	n, long, probe := len(heard)/4, int(hz.Of(.02)), int(hz.Of(.005))
	least, most := int(hz.Of(.0025)), int(hz.Of(.05))
	if n < max(lead, most+probe) || len(pcm)/4 < lead+long {
		return
	}
	back, best := least, -1.0
	for d := least; d <= most; d++ {
		var ab, aa, bb float64
		for i := (n - probe) * 2; i < n*2; i++ {
			a, b := at(heard, i), at(heard, i-d*2)
			ab, aa, bb = ab+a*b, aa+a*a, bb+b*b
		}
		if aa > 0 && bb > 0 && ab/math.Sqrt(aa*bb) > best {
			back, best = d, ab/math.Sqrt(aa*bb)
		}
	}
	copy(pcm, heard[(n-lead)*4:n*4])
	for i := range long * 2 {
		k := float64(i/2) / float64(long)
		v := at(heard, (n-back+i/2%back)*2+i%2)*(1-k) + at(pcm, lead*2+i)*k
		binary.LittleEndian.PutUint16(pcm[lead*4+i*2:], uint16(int16(v)))
	}
}

// encodeOgg prepares all but the first seconds, and finds out how far the listeners are.
func (m *leavingMount) encodeOgg(ctx context.Context, till int64) error {
	hz := m.tape.Hz()
	rate := stream.OggRate(m.m.Format, hz)
	if b, serial, last := m.watch.Tail(rate, 6*time.Second); b != nil {
		if at, alike, err := m.tape.End(ctx, m.m.Format, b, till-m.tape.Hz().Of(.5)); err == nil && alike > 0.5 {
			m.serial, m.begins = serial, at-last*int64(hz.Num())/rate
			m.level(ctx, b, at, till)
		}
	}
	m.bridge = till + m.tape.Hz().Of(bridge)
	for _, x := range m.turns {
		if x.Pos > till && x.Pos < m.bridge {
			m.bridge = x.Pos
		}
	}
	m.parts = m.partsFrom(m.bridge, slices.ContainsFunc(m.turns, func(x turn) bool { return x.Pos == m.bridge }))
	m.ready = m.pages(ctx, m.parts, nil)
	return nil
}

// pagesFrom puts together an Ogg stream: a new one for every track.
func (m *leavingMount) pagesFrom(r *carry.Reel, began time.Time) bool {
	from := m.tape.Place(m.cutAt)
	hz := m.tape.Hz()
	rate := stream.OggRate(m.m.Format, hz)
	if _, serial, last := m.watch.Tail(rate, 0); last > 0 && serial == m.serial {
		from = m.begins + last*int64(hz.Num())/rate
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var heard []byte
	if m.other { // an Ogg stream begins at once, without melting into the one before as the others do
		if b, _, _ := m.watch.Tail(rate, time.Second); b != nil {
			heard, _ = stream.Decode(ctx, m.m.Format, b, hz)
		}
	}
	parts, done := m.parts, m.ready
	if from < m.bridge {
		first := []oggPart{{from, m.bridge, false}}
		parts, done = append(first, parts...), append(m.pages(ctx, first, heard), done...)
	} else {
		parts = m.partsFrom(from, false)
		done = m.pages(ctx, parts, heard)
	}
	for _, x := range m.turns {
		if x.Pos <= from {
			r.Marks = append(r.Marks, 0)
		}
	}
	r.Opens = map[int][]byte{}
	for i, pages := range done {
		if len(pages) == 0 {
			return false
		}
		n := len(r.Pieces)
		if parts[i].turn {
			r.Marks = append(r.Marks, n)
		}
		r.Opens[n] = pages[0].Data
		for k, p := range pages[1:] {
			if k == 0 {
				p.Data = append(slices.Clone(pages[0].Data), p.Data...)
			}
			r.Pieces = append(r.Pieces, carry.Piece{At: m.tape.When(parts[i].from).Add(p.Till).Sub(began), Data: p.Data})
		}
	}
	for len(r.Marks) < len(m.turns) {
		r.Marks = append(r.Marks, len(r.Pieces))
	}
	return true
}

// listenMeta is what the players are told of an address.
func (e *Engine) listenMeta(st *model.Station, m model.Mount) stream.Meta {
	return stream.Meta{Name: st.Name, Genre: st.Genre, Description: st.Description, URL: st.URL}
}
