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
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"openregia/internal/audio"
	"openregia/internal/carry"
	"openregia/internal/liq"
	"openregia/internal/model"
	"openregia/internal/storage"
	"openregia/internal/stream"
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
	Station   uint             `json:"station"`
	Pos       int64            `json:"pos"`   // place in the broadcast of the first sample that it left in the file
	At        time.Time        `json:"at"`    // when that one is on air
	Cut       int64            `json:"cut"`   // where the carrier begins
	Songs     []awaySong       `json:"songs"` // the first one was already on
	Turns     []turn           `json:"turns"` // one for each mark of the stock
	Listeners []stream.Guest   `json:"listeners"`
	Begun     int              `json:"begun"` // the song that was on at the cut
	On        *OnAir           `json:"on"`
	OnID      uint             `json:"on_id"`
	Visible   *OnAir           `json:"visible"`
	Shift     map[string]int64 `json:"shift"` // see stream.HLS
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
	if a.doors.Load() == nil {
		return
	}
	var wg sync.WaitGroup
	for _, e := range a.running() {
		if n, _ := a.Hub.Count(e.id); n.Total == 0 && !e.sendsVideo() {
			continue
		}
		wg.Go(func() {
			defer func() {
				if r := recover(); r != nil {
					slog.Error("internal error while leaving", "station", e.id, "err", r)
				}
			}()
			e.settle(ctx)
			began := time.Now()
			if err := e.leave(ctx); err != nil {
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
}

func (e *Engine) leave(ctx context.Context) error {
	ctx = audio.Behind(ctx) // on a small server the radio needs the processor right now
	st := e.Current()
	master := e.app.Hub.Mount(st.ShortName + "/" + masterMount)
	if master == nil || !master.Online() {
		return errors.New("there is no sound")
	}
	live := master.Collect()
	defer live.Stop()
	var mounts []*leavingMount
	for _, m := range e.Mounts() {
		if h := e.app.Hub.Mount(st.ShortName + "/" + m.Name); h != nil && m.RelayURL == "" {
			mounts = append(mounts, &leavingMount{m: m, hub: h, watch: h.Watch(), onDemand: liq.OnDemand(st, &m)})
		}
	}
	base, elapsed := e.alone(ctx)
	p, err := e.prepare(ctx, base, elapsed)
	if err != nil {
		return err
	}
	for range 30 { // it needs a few seconds of what is on air to compare them
		if pcm, _, _, _ := live.Now(); len(pcm) > 5*sampleRate*4 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	heard, from, till, at := live.Now()
	if len(heard) < sampleRate*4 {
		return errors.New("there is no sound")
	}
	const part = 3 * sampleRate * 4
	x := heard[max(len(heard)-part, 0)/4*4:]
	place := int64(-1) // of the first sample of p.pcm, in the count of the broadcast
	if base != nil {
		near := int((elapsed.Seconds() + time.Unix(0, at).Sub(base.at).Seconds() + base.span.in - p.from) * sampleRate)
		i, alike := stream.Locate(x, p.pcm, near-len(x)/4, 3*sampleRate)
		if alike > 0.6 {
			place = till - int64(len(x)/4) - int64(i)
			asLoudAs(p.pcm, x, i, int(till-place))
		}
		slog.Info("the sound prepared for the listeners", "station", e.id, "alike", math.Round(alike*1000)/1000, "off_ms", (i+len(x)/4-near)*1000/sampleRate)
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
		base = nil
		place = till + int64(12*sampleRate)
	}
	// All of it, in the count of the broadcast: what has been heard, and what comes.
	var tape []byte
	if place > till {
		tape = append(append(slices.Clone(heard), make([]byte, (place-till)*4)...), p.pcm...)
	} else {
		tape = append(slices.Clone(heard), p.pcm[(till-place)*4:]...)
	}
	n := meanwhile{Station: e.id, Songs: p.songs}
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
	end := place + int64(len(p.pcm)/4)
	n.Turns = append(n.Turns, p.middle(place, end, till)...)
	slices.SortFunc(n.Turns, func(x, y turn) int { return cmp.Compare(x.Pos, y.Pos) })
	t := stream.NewTape(tape, from, time.Unix(0, at).Add(-time.Duration(till-from)*time.Second/sampleRate), func(pos int64) string {
		now := was
		for i, b := range begins {
			if pos >= b {
				now = titles[i]
			}
		}
		return now
	})
	if err := e.encodeAhead(ctx, st, mounts, t, n.Turns, till, end); err != nil {
		return err
	}
	lives := e.encodeLives(ctx, t, till, end)
	hls, before := e.hls.Load(), stream.HLSPieces(nil)
	var files []carry.File
	now := time.Now()
	for id, v := range lives { // they count from there
		rate := e.video.Load().Lives()[id]
		if rate > 0 {
			lives[id] = v[min(max(int(now.Sub(t.When(till))*time.Duration(rate)/1024/time.Second), 0), len(v)):]
		}
	}
	if hls != nil {
		before, n.Shift = hls.Ready(), hls.Shift()
		files = hls.Bake(ctx, t, before, till, end, aheadEncoder, now, "/hls/"+st.ShortName+"/")
	}
	if base == nil {
		if wait := time.Until(t.When(place)); wait > 0 {
			select {
			case <-time.After(wait):
			case <-ctx.Done():
			}
		}
	}
	// Time to go. From here on everything is ready, and it is a matter of milliseconds.
	s := &carry.Stock{Station: st.ShortName, Began: now, Reels: map[string]*carry.Reel{}, Files: files, Lives: lives}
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
	n.Pos = max(n.Cut-10*sampleRate, from)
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
	return os.WriteFile(e.dir(meanwhileFile), tape[(n.Pos-from)*4:], 0o600)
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

const sampleRate = 44100

// asLoudAs makes what was prepared as loud as what is on air where one takes the place of the other, and then lets it go back.
func asLoudAs(pcm, x []byte, at, till int) {
	power := func(b []byte) (e float64) {
		for i := 0; i+1 < len(b); i += 2 {
			v := float64(int16(binary.LittleEndian.Uint16(b[i:])))
			e += v * v
		}
		return e
	}
	last := min(len(x), 2*sampleRate*4)
	a, b := power(x[len(x)-last:]), power(pcm[(at*4 + len(x) - last):][:last])
	if a == 0 || b == 0 {
		return
	}
	g := math.Sqrt(a / b)
	if g > 0.99 && g < 1.01 || g < 0.5 || g > 2 {
		return
	}
	const hold, ease = 15 * sampleRate, 10 * sampleRate
	for i := till; i < min(till+hold+ease, len(pcm)/4); i++ {
		k := g
		if past := i - till - hold; past > 0 {
			k = g + (1-g)*float64(past)/ease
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

// prepare plays the next minutes as fast as it can.
func (e *Engine) prepare(ctx context.Context, base *onItsOwn, elapsed time.Duration) (*prepared, error) {
	p := &prepared{}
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
	defer os.RemoveAll(dir)
	script, file := filepath.Join(dir, "stock.liq"), filepath.Join(dir, "stock.pcm")
	b := e.Station().Broadcast
	if err := os.WriteFile(script, []byte(liq.Stock(b, uris, file, stockMost.Seconds()+leadIn+60)), 0o600); err != nil {
		return nil, err
	}
	rctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	cmd := audio.Command(rctx, "liquidsoap", script)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	said, err := cmd.Output()
	if err != nil {
		e.logf("The sound of the update could not be prepared: %s", bytes.TrimSpace(said[max(0, len(said)-2000):]))
		return nil, fmt.Errorf("liquidsoap: %w: %s", err, bytes.TrimSpace(said[max(0, len(said)-300):]))
	}
	if p.pcm, err = os.ReadFile(file); err != nil {
		return nil, err
	}
	p.pcm = p.pcm[:len(p.pcm)/4*4]
	zero := -1.0
	var songsIn []awaySong
	var spansIn []span
	for line := range strings.Lines(string(said)) {
		var at float64
		var id uint
		if n, _ := fmt.Sscanf(line, "BEGINS %f %d", &at, &id); n != 2 {
			continue
		}
		if zero < 0 {
			zero = at
		}
		i := slices.IndexFunc(p.songs, func(s awaySong) bool { return s.Item.ID == id })
		if i < 0 || (at-zero)*sampleRate >= float64(len(p.pcm)/4) {
			continue
		}
		songsIn, spansIn = append(songsIn, p.songs[i]), append(spansIn, p.spans[i])
		p.begins = append(p.begins, quietest(p.pcm, int(math.Round((at-zero)*sampleRate))))
	}
	if len(songsIn) == 0 || base != nil && songsIn[0].Item.ID != base.q.ID {
		return nil, errors.New("no sound was prepared")
	}
	p.songs, p.spans = songsIn, spansIn
	return p, nil
}

// quietest looks around a place for the moment between two tracks: what is known of it is only in which fiftieth of a second it is.
func quietest(pcm []byte, at int) int {
	const around, size = sampleRate / 50, sampleRate / 500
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
func (p *prepared) middle(place, end, till int64) (out []turn) {
	const far = 6 * 60 * sampleRate
	for i := range p.songs {
		b, stop := place+int64(p.begins[i]), end
		if i+1 < len(p.begins) {
			stop = place + int64(p.begins[i+1])
		}
		if stop-max(b, till) < far {
			continue
		}
		in := p.spans[i].in
		if i == 0 && p.from > in {
			in = p.from
		}
		for at := max(b, till) + 60*sampleRate; at < stop-30*sampleRate; at += 60 * sampleRate {
			out = append(out, turn{Pos: at, Song: i, Offset: in + float64(at-b)/sampleRate})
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
func aheadEncoder(ctx context.Context, format string, kbps int) (w io.WriteCloser, r io.ReadCloser, err error) {
	if format == "mp3" {
		format = "mp3 alone"
	}
	return stream.Encode(ctx, format, kbps)
}

// encodeAhead does it for every address, a few at a time.
func (e *Engine) encodeAhead(ctx context.Context, st *model.Station, mounts []*leavingMount, t *stream.Tape, turns []turn, till, end int64) error {
	sem := make(chan struct{}, max(runtime.NumCPU()-1, 1))
	var wg sync.WaitGroup
	var mu sync.Mutex
	var bad error
	for _, m := range mounts {
		m.tape, m.end, m.turns = t, end, turns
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

// encodeLives is the same for the live videos: meanwhile the platforms see a card, and hear this.
func (e *Engine) encodeLives(ctx context.Context, t *stream.Tape, till, end int64) map[string][][]byte {
	v := e.video.Load()
	if v == nil {
		return nil
	}
	out, made := map[string][][]byte{}, map[int][][]byte{}
	for id, rate := range v.Lives() {
		if made[rate] == nil {
			b, err := stream.Raw(ctx, rate, 128, t.Samples(till, end))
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
		d, err := stream.Delay(ctx, m.m.Format, m.m.Bitrate, aheadEncoder)
		if err != nil {
			return err
		}
		last := heard[max(len(heard)-5*m.kbps()*125, 0):]
		at, alike, err := m.tape.End(ctx, m.m.Format, last, till-sampleRate/2)
		if err != nil {
			return err
		}
		if alike > 0.5 {
			from = at + int64(d)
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

const reelPiece = sampleRate / 4

// reel puts in order what the carrier sends.
func (m *leavingMount) reel(began time.Time, turns []turn, meta stream.Meta) *carry.Reel {
	r := &carry.Reel{}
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
				p.At = late + time.Duration(end-start)*time.Second/sampleRate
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
			if size += f.Last - f.Pos; size >= reelPiece {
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
	head := func(titled bool) string {
		h := http.Header{}
		stream.ListenHead(h, meta, m.watch.Kind, m.m.Bitrate, titled)
		var b strings.Builder
		b.WriteString("HTTP/1.1 200 OK\r\n")
		_ = h.Write(&b)
		b.WriteString("Connection: close\r\n\r\n")
		return b.String()
	}
	if m.watch.Kind == "" { // it was asleep
		m.watch.Kind = stream.LazyFormats[m.m.Format]
	}
	r.Head = head(false)
	if !m.ogg() {
		r.Titled = head(true)
	}
	return r
}

// oggPart is a piece of the tape that becomes an Ogg stream of its own.
type oggPart struct {
	from, to int64
	turn     bool // the stations can take over where it begins
}

// bridge is how much of an Ogg stream is encoded after the cut, when it is known where it begins. The rest is ready before.
const bridge = 30 * sampleRate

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

func (m *leavingMount) pages(ctx context.Context, parts []oggPart) [][]stream.Page {
	done := make([][]stream.Page, len(parts))
	var wg sync.WaitGroup
	for i, x := range parts {
		wg.Go(func() {
			lead := 0
			if m.m.Format == "opus" && !x.turn {
				lead = sampleRate / 10
			}
			done[i], _ = stream.Pages(ctx, m.m.Format, m.m.Bitrate, m.tape.Samples(x.from-int64(lead), x.to), lead)
		})
	}
	wg.Wait()
	return done
}

// encodeOgg prepares all but the first seconds, and finds out how far the listeners are.
func (m *leavingMount) encodeOgg(ctx context.Context, till int64) error {
	rate := stream.OggRate(m.m.Format)
	if b, serial, last := m.watch.Tail(rate, 6*time.Second); b != nil {
		if at, alike, err := m.tape.End(ctx, m.m.Format, b, till-sampleRate/2); err == nil && alike > 0.5 {
			m.serial, m.begins = serial, at-last*sampleRate/rate
		}
	}
	m.bridge = till + bridge
	for _, x := range m.turns {
		if x.Pos > till && x.Pos < m.bridge {
			m.bridge = x.Pos
		}
	}
	m.parts = m.partsFrom(m.bridge, slices.ContainsFunc(m.turns, func(x turn) bool { return x.Pos == m.bridge }))
	m.ready = m.pages(ctx, m.parts)
	return nil
}

// pagesFrom puts together an Ogg stream: a new one for every track.
func (m *leavingMount) pagesFrom(r *carry.Reel, began time.Time) bool {
	from := m.tape.Place(m.cutAt)
	rate := stream.OggRate(m.m.Format)
	if _, serial, last := m.watch.Tail(rate, 0); last > 0 && serial == m.serial {
		from = m.begins + last*sampleRate/rate
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	parts, done := m.parts, m.ready
	if from < m.bridge {
		first := []oggPart{{from, m.bridge, false}}
		parts, done = append(first, parts...), append(m.pages(ctx, first), done...)
	} else {
		parts = m.partsFrom(from, false)
		done = m.pages(ctx, parts)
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
