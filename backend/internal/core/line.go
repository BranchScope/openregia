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
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/safety"
	"openregia/internal/stream"
)

// A live show over a line that drops, as from a phone. The browser numbers the pieces of its recording, and keeps each until it is
// told that it has arrived: after a drop it goes on from the one that is missing, so the sound here has no holes. Listeners are a
// few seconds behind, and hear nothing of a drop shorter than that. After a longer one the show goes on from now, but what was
// said in the meantime arrives all the same, and it is in the recording.
//
// What arrives is kept as it is, one file for each time the browser started to record: lines/<id>/<number>.part. The recording of
// the show is made from these, at the end.

// Line is one of these shows.
type Line struct {
	ID   string
	Held float64 // seconds of reserve
	Late float64 // seconds that the host wants to be able to throw away: see safety.go

	e    *Engine
	dj   *model.Streamer
	dir  string
	mu   sync.Mutex
	news chan struct{} // closed when something changes

	now    lineState
	part   *os.File
	full   bool   // this part cannot grow any more
	sound  []byte // decoded, not on air yet
	total  int64  // frames decoded since the program started
	begins []linePlace
	deafTo int64     // what is said up to this piece is thrown away
	deaf   time.Time // and a little after it has arrived, because it takes some time to decode
	turn   int       // grows when something is thrown away
	air0   []lineMark
	dec    *lineDecoder
	last   *lineDecoder // the one before it may still have something to say
	seen   time.Time    // the last sign of life
	conn   int
	after  string
	airing bool // see Air
	why    error
	live   *Live
	kicked bool
	ended  bool // nothing else goes on air
}

// lineState is what a new start of the program has to know.
type lineState struct {
	Station uint      `json:"station"`
	First   time.Time `json:"first,omitzero"` // when the show began: the recording has everything from here
	DJ      uint      `json:"dj"`
	Last    time.Time `json:"last,omitzero"` // when its last sound arrived
	Session uint      `json:"session"`
	Have    int64     `json:"have"` // pieces, in order
	Parts   int       `json:"parts"`
	Size    int64     `json:"size"`           // of the last part
	Total   int64     `json:"total"`          // how many they are, when the show is over
	Saved   int64     `json:"saved"`          // how many are in the recording
	Keep    bool      `json:"keep"`           // the station records its shows
	Cuts    []lineCut `json:"cuts,omitempty"` // what was thrown away before anybody heard it
	Hz      stream.Hz `json:"hz,omitempty"`   // samples a second, once it is decoded
}

const (
	linePiece   = 0.05                    // seconds given out at a time
	lineDry     = 1500 * time.Millisecond // without sound for so long, the music comes back
	lineForgets = 10 * time.Minute        // without news for so long, the show is over
	lineKeeps   = 48 * time.Hour          // what is missing can still arrive
	lineMost    = 6 << 30                 // bytes of one show
)

// ErrLineGone tells that a show has everything already, or that nothing is known of it: the browser can forget it.
var ErrLineGone = errors.New("nothing is missing")

var lineID = regexp.MustCompile(`^[a-z0-9]{16,40}$`)

func (l *Line) told() { close(l.news); l.news = make(chan struct{}) } // with mu held

// bytes is how many there are in some seconds of its sound, and lasts is the opposite.
func (l *Line) bytes(sec float64) int   { return int(l.now.Hz.Of(sec)) * 4 }
func (l *Line) lasts(bytes int) float64 { return l.now.Hz.Sec(int64(bytes / 4)) }

// Line finds the show that a browser is sending, or begins it. late: the show is over, and what is missing from its recording
// arrives now.
func (e *Engine) Line(dj *model.Streamer, id string, held float64, late bool) (*Line, error) {
	if !lineID.MatchString(id) {
		return nil, i18n.Err("invalid_upload")
	}
	a := e.app
	a.lines.Lock()
	defer a.lines.Unlock()
	if l := a.lines.m[id]; l != nil {
		if l.dj.ID != dj.ID || l.e.id != e.id {
			return nil, i18n.Err("invalid_upload")
		}
		if late {
			l.leave()
		}
		return l, nil
	}
	l := &Line{ID: id, Held: min(max(held, 1), 20), e: e, dj: dj, dir: a.Path("lines", id), news: make(chan struct{}), seen: time.Now()}
	if b, err := os.ReadFile(filepath.Join(l.dir, "line.json")); err == nil && json.Unmarshal(b, &l.now) == nil {
		if l.now.DJ != dj.ID || l.now.Station != e.id {
			return nil, i18n.Err("invalid_upload")
		}
		if l.now.Parts > 0 && l.now.Keep { // what came after this note will come again
			_ = os.Truncate(l.partName(l.now.Parts), l.now.Size)
		}
	} else if late {
		return nil, ErrLineGone
	} else {
		l.now = lineState{Station: e.id, DJ: dj.ID, Hz: e.hz(), Keep: e.Station().Broadcast.RecordStreams}
		if err := os.MkdirAll(l.dir, 0o700); err != nil {
			slog.Error("the show will not be recorded", "station", e.id, "err", err)
		}
	}
	if a.lines.m == nil {
		a.lines.m = map[string]*Line{}
	}
	if late {
		l.ended = true
	} else {
		for _, o := range a.lines.m { // the page was opened again: the show of before is over
			if o.dj.ID == dj.ID {
				o.leave()
			}
		}
	}
	a.lines.m[id] = l
	go l.watch()
	return l, nil
}

type lines struct {
	sync.Mutex
	m map[string]*Line
}

func (l *Line) save() { // with mu held
	if l.part != nil {
		l.now.Size, _ = l.part.Seek(0, io.SeekEnd)
	}
	b, _ := json.Marshal(l.now)
	tmp := filepath.Join(l.dir, "line.json.tmp")
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, filepath.Join(l.dir, "line.json"))
	}
}

// Join is a new connection of the browser. have is how many pieces are here. fresh: the browser has to begin a new recording,
// because the old one cannot be understood from the middle.
func (l *Line) Join(after string, late float64) (conn int, have int64, fresh bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.conn++
	l.seen, l.after, l.Late = time.Now(), after, late
	l.told()
	return l.conn, l.now.Have, l.dec == nil && l.now.Have > 0
}

// Leave tells that a connection is gone.
func (l *Line) Leave(conn int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.conn == conn {
		l.seen = time.Now()
	}
}

// Take receives a piece. It returns how many are here now: the ones that are not next in line are not taken. again: a new
// recording is needed. conn is 0 for the ones that come by two networks at once: each arrives twice.
func (l *Line) Take(conn int, n int64, begins bool, b []byte) (have int64, again bool, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if conn != 0 && l.conn != conn {
		return l.now.Have, false, errors.New("another connection took its place")
	}
	l.seen = time.Now()
	if n != l.now.Have+1 {
		return l.now.Have, false, nil
	}
	if l.now.First.IsZero() {
		l.now.First = time.Now()
	}
	if !l.ended || l.now.Last.IsZero() { // what was missing may arrive much later
		l.now.Last = time.Now()
	}
	if begins || l.now.Parts == 0 {
		if l.part != nil {
			l.part.Close()
			l.part = nil
		}
		l.now.Parts++
		l.now.Size = 0
		l.full = false
	}
	if l.now.Keep && !l.full {
		if err := l.keep(b); err != nil { // the disk is full, perhaps: the show is on air all the same
			slog.Error("recording interrupted", "station", l.e.id, "err", err)
			l.full = true
		}
	}
	l.now.Have = n
	if l.ended { // only for the recording
		return n, false, nil
	}
	if begins {
		l.decode()
	}
	if l.dec == nil {
		return n, n > 1 && !begins, nil
	}
	if !l.dec.put(b) {
		l.dec = nil
		again = true
	}
	return n, again, nil
}

// keep writes a piece: all of it, or nothing.
func (l *Line) keep(b []byte) (err error) {
	if l.part == nil {
		if l.part, err = os.OpenFile(l.partName(l.now.Parts), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err != nil {
			return err
		}
	}
	at, _ := l.part.Seek(0, io.SeekEnd)
	if at > lineMost {
		return errors.New("too long")
	}
	if _, err = l.part.Write(b); err != nil {
		_ = l.part.Truncate(at)
	}
	return err
}

func (l *Line) partName(n int) string { return filepath.Join(l.dir, fmt.Sprintf("%04d.part", n)) }

// Over tells that the show is made of these pieces and no more.
func (l *Line) Over(total int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.now.Total = max(total, 1)
	l.save()
	if l.now.Have >= l.now.Total && l.dec != nil {
		l.dec.end()
	}
	l.told()
}

// leave ends a show that nobody is sending anymore. What is missing can still arrive.
func (l *Line) leave() {
	l.mu.Lock()
	l.ended = true
	if l.dec != nil {
		l.dec.end()
	}
	live := l.live
	l.told()
	l.mu.Unlock()
	if live != nil {
		live.close()
	}
}

// fold ends a show after what is here: what is still on its way is only for the recording.
func (l *Line) fold() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ended {
		return
	}
	if l.ended = true; l.dec != nil {
		l.dec.end()
	}
	l.told()
}

// session is the show that a break has interrupted. nil: it has not begun yet.
func (l *Line) session() *model.LiveSession {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	id := l.now.Session
	l.mu.Unlock()
	var s model.LiveSession
	if id == 0 {
		return nil
	}
	if err := l.e.app.DB.First(&s, id).Error; unreachable(err) {
		return &model.LiveSession{ID: id, StationID: l.e.id, StreamerID: l.dj.ID, StartedAt: l.now.First}
	} else if err != nil {
		return nil
	}
	return &s
}

func (l *Line) began(s *model.LiveSession) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.now.Session = s.ID
	l.save()
}

// Done tells that nothing else is needed from the browser.
func (l *Line) Done() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.kicked || l.now.Total > 0 && l.now.Have >= l.now.Total
}

func (l *Line) over() bool { l.mu.Lock(); defer l.mu.Unlock(); return l.ended }

// LineState is what the browser shows.
type LineState struct {
	Have  int64   `json:"have"`
	Air   bool    `json:"air"`
	Kept  float64 `json:"kept"`  // seconds in reserve
	Ended bool    `json:"ended"` // somebody closed the show
	Error error   `json:"-"`     // it cannot be on air
}

// State is told to the browser, which forgets what has arrived: it is on the disk by then.
func (l *Line) State() LineState {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.save()
	return LineState{l.now.Have, l.live != nil, l.lasts(len(l.sound)), l.kicked, l.why}
}

// ---------------------------------------------------------------- on air

// lineDecoder turns a recording of the browser into sound, while it comes.
type lineDecoder struct {
	in   chan []byte
	done chan struct{} // it has said everything
	stop context.CancelFunc
	once sync.Once
}

func (d *lineDecoder) end() { d.once.Do(func() { close(d.in) }) }

func (d *lineDecoder) put(b []byte) bool {
	select {
	case <-d.done:
		return false
	default:
	}
	select {
	case d.in <- b:
		return true
	case <-time.After(5 * time.Second): // it is stuck
		d.stop()
		return false
	}
}

func (l *Line) decode() { // with mu held
	part := l.now.Parts
	before := l.dec
	if before != nil {
		before.end()
	} else {
		before = l.last
	}
	ctx, cancel := context.WithCancel(l.e.app.ctx)
	d := &lineDecoder{in: make(chan []byte, 4096), done: make(chan struct{}), stop: cancel}
	l.dec, l.last = d, d
	go func() {
		defer close(d.done)
		defer cancel()
		cmd := exec.CommandContext(ctx, "ffmpeg", slices.Concat([]string{"-hide_banner", "-loglevel", "error", "-fflags", "+nobuffer", "-probesize", "4096", "-analyzeduration", "0"}, audio.Pipe(),
			[]string{"-vn", "-ac", "2", "-ar", l.now.Hz.String(), "-f", "s16le", "-flush_packets", "1", "pipe:1"})...)
		in, err1 := cmd.StdinPipe()
		out, err2 := cmd.StdoutPipe()
		if err := errors.Join(err1, err2, cmd.Start()); err != nil {
			slog.Error("the sound of a live show can't be read", "err", err)
			return
		}
		go func() {
			defer in.Close()
			for {
				select {
				case b, ok := <-d.in:
					if !ok {
						return
					}
					if _, err := in.Write(b); err != nil {
						return
					}
				case <-ctx.Done():
					return
				}
			}
		}()
		if before != nil {
			<-before.done
		}
		b := make([]byte, 32768)
		l.mu.Lock()
		l.begins = append(l.begins, linePlace{part, l.total})
		l.mu.Unlock()
		for odd := 0; ; {
			n, err := io.ReadAtLeast(out, b[odd:], 4)
			n += odd
			if odd = n % 4; n-odd > 0 {
				l.mu.Lock()
				l.total += int64(n-odd) / 4
				if !l.throws() {
					l.sound = append(l.sound, b[:n-odd]...)
				}
				l.told()
				l.mu.Unlock()
				copy(b, b[n-odd:n])
			}
			if err != nil {
				break
			}
		}
		_ = cmd.Wait()
	}()
}

// Air puts the show on air for as long as it lasts, with the breaks that the line forces on it. Only the first call does
// something: the show does not end with the connection that began it.
func (l *Line) Air(ready func(*Live)) error {
	l.mu.Lock()
	if l.ended || l.airing {
		l.mu.Unlock()
		return nil
	}
	l.airing = true
	l.mu.Unlock()
	for {
		if !l.enough() {
			return nil
		}
		if l.e.comes(); l.e.leaving() { // the browser goes on with the next OpenRegia, and nothing must tell it that the show is over
			return nil
		}
		if l.over() { // meanwhile the page was opened again, and the show is the one of the new one
			return nil
		}
		live, err := l.air(ready)
		l.mu.Lock()
		l.live = nil
		l.told()
		over := l.ended
		if live != nil && live.closedByOthers() && !live.CanReturn() && !over {
			l.kicked, l.ended, over = true, true, true
		}
		if err != nil && !l.e.leaving() {
			l.why, l.ended, over = err, true, true
		}
		l.mu.Unlock()
		if over {
			return err
		}
	}
}

// enough waits for the reserve to be there. false: the show is over.
func (l *Line) enough() bool {
	for {
		l.mu.Lock()
		if l.ended {
			l.mu.Unlock()
			return false
		}
		size := l.lasts(len(l.sound))
		all := l.now.Total > 0 && l.now.Have >= l.now.Total
		if size >= l.Held || all && size > 0.2 {
			l.mu.Unlock()
			return true
		}
		if all && (l.dec == nil || isClosed(l.dec.done)) {
			l.ended = true
			l.told()
			l.mu.Unlock()
			return false
		}
		news := l.news
		l.mu.Unlock()
		select {
		case <-news:
		case <-time.After(time.Second):
		case <-l.e.app.ctx.Done():
			return false
		}
	}
}

func isClosed(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

func (l *Line) air(ready func(*Live)) (live *Live, err error) {
	ctx, cancel := context.WithCancel(l.e.app.ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffmpeg", lateEncoder(l.now.Hz.String())...)
	r := &lineReader{l: l, ctx: ctx, began: time.Now()}
	l.mu.Lock()
	after, wants := l.after, l.Late
	l.mu.Unlock()
	cmd.Stdin = r
	var d *cushion
	if n := Lateness(l.e.Current(), wants); n > 0 {
		d = &cushion{Delay: safety.New(n, l.now.Hz.Num(), l.e.filmMoves), line: l, hang: func() {}}
		defer d.Close()
		cmd.Stdin = d
		go l.pour(r, d)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	stop := func() {
		if d != nil {
			d.Close()
		}
		cancel()
	}
	err = l.e.goLive(l, d, l.dj, "audio/mpeg", i18n.Note("browser_studio"), after, out, stop, func(x *Live) error {
		live = x
		x.Held = l.Held
		l.mu.Lock()
		l.live = x
		l.told()
		l.mu.Unlock()
		if ready != nil {
			ready(x)
		}
		return nil
	})
	stop()
	_ = cmd.Wait()
	return live, err
}

// lineReader gives out the sound at the speed of a clock, a few seconds after it has come.
type lineReader struct {
	l     *Line
	ctx   context.Context
	began time.Time
	given int64
	turn  int   // of the line, when the last piece was taken
	place int64 // the frame it began with
}

func (r *lineReader) Read(b []byte) (int, error) {
	due := r.began.Add(r.l.now.Hz.Time(r.given / 4))
	select {
	case <-time.After(time.Until(due)):
	case <-r.ctx.Done():
		return 0, io.EOF
	}
	dry := time.Now().Add(lineDry)
	for {
		r.l.mu.Lock()
		if len(r.l.sound) > r.l.bytes(r.l.Held*1.5+2) { // after a long drop: it goes on from now
			r.l.sound = r.l.sound[len(r.l.sound)-r.l.bytes(r.l.Held):]
		}
		n := min(len(r.l.sound)/4*4, r.l.bytes(linePiece), len(b)/4*4)
		if n > 0 {
			copy(b, r.l.sound[:n])
			r.turn, r.place = r.l.turn, r.l.total-int64(len(r.l.sound)/4)
			r.l.sound = r.l.sound[n:]
			r.l.mu.Unlock()
			r.given += int64(n)
			if late := time.Since(due); late > 200*time.Millisecond { // the clock starts again after a wait
				r.began = r.began.Add(late)
			}
			return n, nil
		}
		over := r.l.ended || r.l.now.Total > 0 && r.l.now.Have >= r.l.now.Total && (r.l.dec == nil || isClosed(r.l.dec.done))
		if over {
			r.l.ended = true
		}
		news := r.l.news
		r.l.mu.Unlock()
		if over || time.Now().After(dry) {
			return 0, io.EOF
		}
		select {
		case <-news:
		case <-time.After(time.Until(dry) + time.Millisecond):
		case <-r.ctx.Done():
			return 0, io.EOF
		}
	}
}

// ---------------------------------------------------------------- the recording

// watch looks after a show until everything about it is in its place.
func (l *Line) watch() {
	a := l.e.app
	for {
		select {
		case <-a.ctx.Done(): // the program closes: the browser comes back when it is on again
			l.mu.Lock()
			l.save()
			l.mu.Unlock()
			return
		case <-time.After(time.Second):
		}
		l.mu.Lock()
		whole := l.now.Total > 0 && l.now.Have >= l.now.Total
		lost := time.Since(l.seen) > lineForgets
		if lost && !l.ended {
			l.ended = true
			l.told()
		}
		done := l.ended && l.live == nil && (whole || lost || time.Since(l.seen) > 30*time.Second)
		l.mu.Unlock()
		if !done {
			continue
		}
		a.lines.Lock()
		if a.lines.m[l.ID] == l {
			delete(a.lines.m, l.ID)
		}
		a.lines.Unlock()
		l.mu.Lock()
		if l.part != nil {
			l.part.Close()
			l.part = nil
		}
		if l.dec != nil {
			l.dec.end()
		}
		l.save()
		l.mu.Unlock()
		if err := l.finish(); err != nil { // the pieces stay: cleanLines tries again
			slog.Error("recording not saved", "station", l.e.id, "err", err)
		} else if whole {
			_ = os.RemoveAll(l.dir)
		}
		return
	}
}

// finish makes the recording of the show, with everything that has come.
func (l *Line) finish() error {
	l.mu.Lock()
	now, why := l.now, l.why
	l.mu.Unlock()
	a := l.e.app
	var sess model.LiveSession
	if now.Session == 0 {
		if why != nil || now.First.IsZero() { // it was refused, or nothing was said, or it comes from a version that forgot these
			_ = os.RemoveAll(l.dir)
			return nil
		}
		if err := l.missed(&sess); err != nil {
			return err
		}
	} else if a.DB.First(&sess, now.Session).Error != nil {
		return nil
	}
	go l.e.safely(func() { l.e.keepShow(&sess, l.dj) }) // if the show ended during a break, nobody else did it
	go l.e.safely(func() { l.e.showOver(&sess) })
	if !now.Keep || now.Saved >= now.Have {
		return nil
	}
	if now.Saved > 0 && sess.RecordingPath == "" && !a.waits(sess.ID, "recording") { // somebody has deleted it in the meantime
		return nil
	}
	out := a.Path("tmp", "line-"+Token(8)+".mp3")
	ctx, cancel := context.WithTimeout(a.ctx, 2*time.Hour)
	defer cancel()
	enc := exec.CommandContext(ctx, "nice", "-n", "10", "ffmpeg", "-hide_banner", "-loglevel", "error", "-f", "s16le", "-ar", l.now.Hz.String(), "-ac", "2", "-i", "pipe:0", "-c:a", "libmp3lame", "-b:a", "320k", "-f", "mp3", "-y", out)
	in, err := enc.StdinPipe()
	if err != nil {
		return err
	}
	if err := enc.Start(); err != nil {
		return err
	}
	for i := 1; i <= now.Parts; i++ {
		f, err := os.Open(l.partName(i))
		if err != nil {
			continue
		}
		dec := exec.CommandContext(ctx, "nice", slices.Concat([]string{"-n", "10", "ffmpeg", "-hide_banner", "-loglevel", "error"}, audio.Pipe(), []string{"-vn", "-ac", "2", "-ar", l.now.Hz.String(), "-f", "s16le", "pipe:1"})...)
		dec.Stdin, dec.Stdout = f, now.without(i, in)
		if err := dec.Run(); err != nil { // a part cut at the end is still worth keeping
			slog.Warn("a part of the recording has something wrong", "station", l.e.id, "err", err)
		}
		f.Close()
	}
	in.Close()
	if err := enc.Wait(); err != nil {
		os.Remove(out)
		return err
	}
	// What was missing may have come later: then it takes the place of the one before.
	if err := l.e.saveRecording(&sess, l.dj, out, "mp3"); err != nil {
		os.Remove(out)
		return err
	}
	l.mu.Lock()
	l.now.Saved = now.Have
	l.save()
	l.mu.Unlock()
	return nil
}

// missed puts in the list a show that ended before it could go on air: the server started again, or the line dropped, when its
// reserve was not there yet. What was said has arrived, and is worth a recording.
func (l *Line) missed(s *model.LiveSession) error {
	l.mu.Lock()
	end := cmp.Or(l.now.Last, l.seen) // it may come from a version that did not write it
	*s = model.LiveSession{StationID: l.e.id, StreamerID: l.dj.ID, StartedAt: l.now.First, EndedAt: &end, Client: i18n.Note("browser_studio"), Ending: EndClosed}
	if l.now.Total > 0 {
		s.Ending = EndAsked
	}
	l.mu.Unlock()
	if err := insert(l.e.app, "live_sessions", s, &s.ID, "station_id = ? AND streamer_id = ? AND started_at = ?", s.StationID, s.StreamerID, s.StartedAt); err != nil {
		return err
	}
	l.began(s)
	l.e.logf("Live: %s left before the show could go on air", djName(l.dj))
	l.e.app.Bus.Publish(l.e.id, "live", nil, false)
	return nil
}

// cleanLines forgets the shows whose missing pieces never came, and finishes those cut by a restart.
func (a *App) cleanLines() {
	l, _ := os.ReadDir(a.Path("lines"))
	for _, x := range l {
		fi, err := os.Stat(a.Path("lines", x.Name(), "line.json"))
		if err == nil && time.Since(fi.ModTime()) < lineForgets {
			continue
		}
		a.lines.Lock()
		busy := a.lines.m[x.Name()] != nil
		a.lines.Unlock()
		if busy {
			continue
		}
		if err == nil && time.Since(fi.ModTime()) < lineKeeps {
			o := &Line{ID: x.Name(), dir: a.Path("lines", x.Name()), news: make(chan struct{}), seen: fi.ModTime()}
			b, err := os.ReadFile(filepath.Join(o.dir, "line.json"))
			var dj model.Streamer
			if err == nil && json.Unmarshal(b, &o.now) == nil && o.now.Saved < o.now.Have && a.DB.First(&dj, o.now.DJ).Error == nil {
				o.dj, o.e = &dj, a.Engine(o.now.Station)
				if o.now.Parts > 0 {
					_ = os.Truncate(o.partName(o.now.Parts), o.now.Size)
				}
				if err := o.finish(); err != nil {
					slog.Error("recording not saved", "station", o.now.Station, "err", err)
				}
			}
			continue
		}
		_ = os.RemoveAll(a.Path("lines", x.Name()))
	}
}

// ---------------------------------------------------------------- what is thrown away

// linePlace is a frame of a part.
type linePlace struct {
	Part int   `json:"part"`
	At   int64 `json:"at"`
}

// lineCut is a piece that must not be in the recording. To with no part: up to the end.
type lineCut struct {
	From linePlace `json:"from"`
	To   linePlace `json:"to"`
}

// lineMark ties the frames of the delay to those of the line, from one on.
type lineMark struct{ out, in int64 }

// place tells in which part a frame is. With l.mu held.
func (l *Line) place(frame int64) linePlace {
	p := linePlace{Part: 1}
	for _, b := range l.begins {
		if b.At <= frame {
			p = linePlace{b.Part, frame - b.At}
		}
	}
	return p
}

// pour gives the sound to the delay. A drop of the line shorter than what is in there is not heard.
func (l *Line) pour(r *lineReader, d *cushion) {
	defer d.End()
	l.mu.Lock()
	l.air0 = nil
	l.mu.Unlock()
	b := make([]byte, l.bytes(linePiece))
	var out int64
	for {
		n, err := r.Read(b)
		if n > 0 {
			l.mu.Lock()
			if r.turn == l.turn { // otherwise it was thrown away in the meantime
				if k := len(l.air0); k == 0 || l.air0[k-1].in+out-l.air0[k-1].out != r.place {
					l.air0 = append(l.air0, lineMark{out, r.place})
				}
				_, _ = d.Write(b[:n])
				out += int64(n / 4)
			}
			l.mu.Unlock()
		}
		if err != nil && (r.ctx.Err() != nil || l.over() || d.State().Has == 0) {
			return
		}
	}
}

// rescue throws away what nobody has heard yet, up to a piece that may still be on its way.
func (l *Line) rescue(d *safety.Delay, cover []int16, upto int64) float64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	from := l.total - int64(len(l.sound)/4)
	at := d.Place() // the oldest frame in there
	for i := len(l.air0) - 1; i >= 0; i-- {
		if m := l.air0[i]; m.out <= at {
			from = min(from, m.in+at-m.out)
			break
		}
	}
	gone := d.Drop(cover, 0) + l.lasts(len(l.sound))
	l.sound = nil
	l.turn++
	if upto <= 0 {
		upto = l.now.Have + 8 // two seconds
	}
	l.deafTo, l.deaf = min(upto, l.now.Have+2400), time.Time{}
	if k := len(l.now.Cuts); k == 0 || l.now.Cuts[k-1].To.Part > 0 {
		l.now.Cuts = append(l.now.Cuts, lineCut{From: l.place(from)})
	}
	l.save()
	return gone
}

// throws tells whether what has just been decoded is still part of what was thrown away. With l.mu held.
func (l *Line) throws() bool {
	if l.deafTo == 0 {
		return false
	}
	if l.now.Have >= l.deafTo {
		if l.deaf.IsZero() {
			l.deaf = time.Now().Add(400 * time.Millisecond)
		} else if time.Now().After(l.deaf) {
			l.deafTo = 0
			if k := len(l.now.Cuts); k > 0 {
				l.now.Cuts[k-1].To = l.place(l.total)
			}
			return false
		}
	}
	return true
}

// without leaves out of a part what was thrown away.
func (s *lineState) without(part int, w io.Writer) io.Writer {
	c := &cutter{w: w, soft: s.Hz.Of(.01)}
	for _, x := range s.Cuts {
		if part < x.From.Part || x.To.Part > 0 && part > x.To.Part {
			continue
		}
		from, to := int64(0), int64(math.MaxInt64)
		if part == x.From.Part {
			from = x.From.At
		}
		if part == x.To.Part {
			to = x.To.At
		}
		c.cuts = append(c.cuts, [2]int64{from, to})
	}
	if len(c.cuts) == 0 {
		return w
	}
	return c
}

// cutter writes everything but some pieces, and lets the sound leave and come back softly around them.
type cutter struct {
	w    io.Writer
	soft int64 // samples it takes to leave and to come back
	cuts [][2]int64
	at   int64
	rest []byte
}

func (c *cutter) Write(b []byte) (int, error) {
	n := len(b)
	b = append(c.rest, b...)
	out := b[:0:0]
	for ; len(b) >= 4; b, c.at = b[4:], c.at+1 {
		v := 1.
		for _, x := range c.cuts {
			switch {
			case c.at >= x[0] && c.at < x[1]:
				v = 0
			case c.at < x[0]:
				v = min(v, float64(x[0]-c.at)/float64(c.soft))
			default:
				v = min(v, float64(c.at-x[1])/float64(c.soft))
			}
		}
		switch {
		case v >= 1:
			out = append(out, b[:4]...)
		case v > 0:
			for i := 0; i < 4; i += 2 {
				out = binary.LittleEndian.AppendUint16(out, uint16(int16(float64(int16(binary.LittleEndian.Uint16(b[i:])))*v)))
			}
		}
	}
	c.rest = bytes.Clone(b)
	_, err := c.w.Write(out)
	return n, err
}
