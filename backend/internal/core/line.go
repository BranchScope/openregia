package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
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

	e    *Engine
	dj   *model.Streamer
	dir  string
	mu   sync.Mutex
	news chan struct{} // closed when something changes

	now    lineState
	part   *os.File
	full   bool   // this part cannot grow any more
	sound  []byte // decoded, not on air yet
	dec    *lineDecoder
	last   *lineDecoder // the one before it may still have something to say
	seen   time.Time    // the last sign of life
	first  time.Time    // when the show began: the recording has everything from here
	conn   int
	after  string
	airing bool // see Air
	why    error
	live   *Live
	kicked bool
	ended  bool // nothing else goes on air
	saving sync.Mutex
}

// lineState is what a new start of the program has to know.
type lineState struct {
	Station uint  `json:"station"`
	DJ      uint  `json:"dj"`
	Session uint  `json:"session"`
	Have    int64 `json:"have"` // pieces, in order
	Parts   int   `json:"parts"`
	Size    int64 `json:"size"`  // of the last part
	Total   int64 `json:"total"` // how many they are, when the show is over
	Saved   int64 `json:"saved"` // how many are in the recording
	Keep    bool  `json:"keep"`  // the station records its shows
}

const (
	lineRate    = 44100
	lineBytes   = lineRate * 4
	linePiece   = lineBytes / 20
	lineDry     = 1500 * time.Millisecond // without sound for so long, the music comes back
	lineForgets = 10 * time.Minute        // without news for so long, the show is over
	lineKeeps   = 48 * time.Hour          // what is missing can still arrive
	lineMost    = 6 << 30                 // bytes of one show
)

// ErrLineGone tells that a show has everything already, or that nothing is known of it: the browser can forget it.
var ErrLineGone = errors.New("nothing is missing")

var lineID = regexp.MustCompile(`^[a-z0-9]{16,40}$`)

func (l *Line) told() { close(l.news); l.news = make(chan struct{}) } // with mu held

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
		l.now = lineState{Station: e.id, DJ: dj.ID, Keep: e.Station().Broadcast.RecordStreams}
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
func (l *Line) Join(after string) (conn int, have int64, fresh bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.conn++
	l.seen, l.after = time.Now(), after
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
// recording is needed.
func (l *Line) Take(conn int, n int64, begins bool, b []byte) (have int64, again bool, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.conn != conn {
		return l.now.Have, false, errors.New("another connection took its place")
	}
	l.seen = time.Now()
	if n != l.now.Have+1 {
		return l.now.Have, false, nil
	}
	if l.first.IsZero() {
		l.first = time.Now()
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

// session is the show that a break has interrupted. nil: it has not begun yet.
func (l *Line) session() *model.LiveSession {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	id := l.now.Session
	l.mu.Unlock()
	var s model.LiveSession
	if id == 0 || l.e.app.DB.First(&s, id).Error != nil {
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
	return LineState{l.now.Have, l.live != nil, float64(len(l.sound)) / lineBytes, l.kicked, l.why}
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
			[]string{"-vn", "-ac", "2", "-ar", "44100", "-f", "s16le", "-flush_packets", "1", "pipe:1"})...)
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
		for {
			n, err := io.ReadAtLeast(out, b, 4)
			if n > 0 {
				l.mu.Lock()
				l.sound = append(l.sound, b[:n]...)
				l.told()
				l.mu.Unlock()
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
		live, err := l.air(ready)
		l.mu.Lock()
		l.live = nil
		l.told()
		over := l.ended
		if live != nil && live.closedByOthers() && !live.CanReturn() && !over {
			l.kicked, l.ended, over = true, true, true
		}
		if err != nil {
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
		size := float64(len(l.sound)) / lineBytes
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
	cmd := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-loglevel", "error", "-f", "s16le", "-ar", "44100", "-ac", "2", "-i", "pipe:0", "-c:a", "libmp3lame", "-b:a", "320k", "-flush_packets", "1", "-f", "mp3", "pipe:1")
	cmd.Stdin = &lineReader{l: l, ctx: ctx, began: time.Now()}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	l.mu.Lock()
	after := l.after
	l.mu.Unlock()
	err = l.e.goLive(l, l.dj, "audio/mpeg", i18n.Note("browser_studio"), after, out, cancel, func(x *Live) error {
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
	cancel()
	_ = cmd.Wait()
	return live, err
}

// lineReader gives out the sound at the speed of a clock, a few seconds after it has come.
type lineReader struct {
	l     *Line
	ctx   context.Context
	began time.Time
	given int64
}

func (r *lineReader) Read(b []byte) (int, error) {
	due := r.began.Add(time.Duration(float64(r.given) / lineBytes * float64(time.Second)))
	select {
	case <-time.After(time.Until(due)):
	case <-r.ctx.Done():
		return 0, io.EOF
	}
	dry := time.Now().Add(lineDry)
	for {
		r.l.mu.Lock()
		if most := int((r.l.Held*1.5 + 2) * lineRate); len(r.l.sound)/4 > most { // after a long drop: it goes on from now
			r.l.sound = r.l.sound[len(r.l.sound)-int(r.l.Held*lineRate)*4:]
		}
		n := min(len(r.l.sound)/4*4, linePiece, len(b)/4*4)
		if n > 0 {
			copy(b, r.l.sound[:n])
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
	now := l.now
	l.mu.Unlock()
	a := l.e.app
	var sess model.LiveSession
	if now.Session == 0 || a.DB.First(&sess, now.Session).Error != nil {
		return nil
	}
	go l.e.safely(func() { l.e.keepShow(&sess, l.dj) }) // if the show ended during a break, nobody else did it
	if !now.Keep || now.Saved >= now.Have {
		return nil
	}
	if now.Saved > 0 && sess.RecordingPath == "" && !a.waits(sess.ID, "recording") { // somebody has deleted it in the meantime
		return nil
	}
	out := a.Path("tmp", "line-"+Token(8)+".mp3")
	ctx, cancel := context.WithTimeout(a.ctx, 2*time.Hour)
	defer cancel()
	enc := exec.CommandContext(ctx, "nice", "-n", "10", "ffmpeg", "-hide_banner", "-loglevel", "error", "-f", "s16le", "-ar", "44100", "-ac", "2", "-i", "pipe:0", "-c:a", "libmp3lame", "-b:a", "320k", "-f", "mp3", "-y", out)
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
		dec := exec.CommandContext(ctx, "nice", slices.Concat([]string{"-n", "10", "ffmpeg", "-hide_banner", "-loglevel", "error"}, audio.Pipe(), []string{"-vn", "-ac", "2", "-ar", "44100", "-f", "s16le", "pipe:1"})...)
		dec.Stdin, dec.Stdout = f, in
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
			o := &Line{ID: x.Name(), dir: a.Path("lines", x.Name()), news: make(chan struct{})}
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
