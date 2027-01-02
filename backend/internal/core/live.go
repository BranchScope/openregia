package core

import (
	"bufio"
	"cmp"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gorm.io/gorm"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/safety"
)

// Live is a live show in progress. The state belongs to OpenRegia, not to Liquidsoap: when
// the connection ends, the DJ counts as disconnected instantly.
type Live struct {
	SessionID  uint
	StreamerID uint
	Name       string
	ArtAt      int64
	Client     string
	Started    time.Time
	Bytes      atomic.Int64
	Recording  bool
	Held       float64                // seconds of reserve before it goes on air: see Line
	cut        atomic.Bool            // see CanReturn
	shut       atomic.Bool            // somebody closed it: see closedByOthers
	bye        atomic.Bool            // whoever was live ended it: see Farewell
	unheard    atomic.Bool            // see hearing
	late       *cushion               // nil: it goes out at once. See safety.go
	to         atomic.Pointer[Relief] // who it gives the line to: see guard.go
	mp3        *wholes
	over       func() // ends it, after what was said until now

	mu     sync.Mutex
	title  string
	close  func()
	resume bool // the track that was on goes on at the end
	left   bool // too late for that: it has been thrown away
}

// Resumes tells whether the track that was interrupted goes on at the end.
func (l *Live) Resumes() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.resume && !l.left
}

// A track that was interrupted for longer than this does not come back: nobody remembers it.
const longLive = 10 * time.Minute

// AfterLive chooses what follows the live show in progress: the track that it interrupted, or a new one. It tells what
// is going to happen, because a track that has been thrown away does not come back.
func (e *Engine) AfterLive(l *Live, resume bool) bool {
	l.mu.Lock()
	l.resume = resume
	leave := !resume && !l.left
	l.left = l.left || leave
	back := !l.left
	l.mu.Unlock()
	if leave {
		e.mu.Lock()
		e.paused = nil
		e.mu.Unlock()
		time.AfterFunc(max(0, 3*time.Second-time.Since(l.Started)), func() { _, _ = e.command("openregia.leave") }) // not while it fades away
	}
	return back
}

type LiveView struct {
	SessionID  uint      `json:"session_id"`
	StreamerID uint      `json:"streamer_id"`
	Name       string    `json:"name"`
	Client     string    `json:"client"`
	Title      string    `json:"title"`
	Started    time.Time `json:"started_at"`
	Bytes      int64     `json:"bytes"`
	Kbps       int       `json:"kbps"`
	Recording  bool      `json:"recording"`

	Safety *safety.State `json:"safety,omitempty"` // of a show that goes out a few seconds late
}

func (l *Live) View() *LiveView {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	v := &LiveView{l.SessionID, l.StreamerID, l.Name, l.Client, l.title, l.Started, l.Bytes.Load(), 0, l.Recording, l.Safety()}
	if s := time.Since(l.Started).Seconds(); s > 1 {
		v.Kbps = int(float64(v.Bytes) * 8 / 1000 / s)
	}
	return v
}

func (e *Engine) Live() *Live  { e.lmu.Lock(); defer e.lmu.Unlock(); return e.live }
func (e *Engine) isLive() bool { return e.Live() != nil }

// CanReturn tells whether the live show was cut by the audio engine, not by a person: the studio connects again by itself.
func (l *Live) CanReturn() bool { return l.cut.Load() }

// closedByOthers tells whether it ended because somebody here wanted so.
func (l *Live) closedByOthers() bool { return l.shut.Load() }

// LeaveLive closes the connection that a DJ has lost and is about to open again: it may look alive for a while.
func (e *Engine) LeaveLive(streamer uint) {
	if l := e.Live(); l != nil && l.StreamerID == streamer {
		if l.late != nil && l.late.line == nil { // the last words have still to go out, and the next connection goes on from there
			l.late.mu.Lock()
			hang := l.late.hang
			l.late.mu.Unlock()
			hang()
			return
		}
		l.close()
	}
}

// cutLive disconnects the DJ because the audio engine stops.
func (e *Engine) cutLive() {
	if l := e.Live(); l != nil {
		l.cut.Store(true)
		l.shut.Store(true)
		l.close()
	}
}

// KickLive disconnects the DJ and, on request, keeps them out for a while.
func (e *Engine) KickLive(ban time.Duration) bool {
	l := e.Live()
	if l == nil {
		return false
	}
	if ban > 0 {
		e.app.DB.Model(&model.Streamer{}).Where("id = ?", l.StreamerID).Update("blocked_until", time.Now().Add(ban))
		e.DJsChanged()
	}
	l.shut.Store(true)
	l.close()
	return true
}

// AuthStreamer checks the credentials of a DJ and explains why they cannot connect.
func (a *App) AuthStreamer(stationID uint, user, pass string) (*model.Streamer, error) {
	s, err := a.KnownStreamer(stationID, user, pass)
	if err != nil {
		return nil, err
	}
	return s, a.streamerAllowed(a.Engine(stationID), s)
}

// KnownStreamer checks the credentials alone: whether they may go live right now is another matter.
func (a *App) KnownStreamer(stationID uint, user, pass string) (*model.Streamer, error) {
	user, pass = strings.TrimSpace(user), strings.TrimSpace(pass)
	// Many programs always send "source" as the user: then the password is "user:password".
	if u, p, ok := strings.Cut(pass, ":"); ok && (user == "" || user == "source") {
		user, pass = u, p
	}
	st := a.Engine(stationID).Station()
	if !st.EnableStreamers {
		return nil, i18n.Err("live_shows_are_turned_off")
	}
	var s model.Streamer
	err := a.DB.Preload("Schedule").Where("station_id = ? AND lower(username) = lower(?)", stationID, user).First(&s).Error
	if unreachable(err) { // the show goes on air all the same, with what is known about them
		e := a.Engine(stationID)
		for _, x := range e.djs.get(planKept, e.readDJs) {
			if strings.EqualFold(x.Username, user) {
				s, err = x, nil
			}
		}
	}
	if err != nil {
		HashPassword(pass) // same response time even if the user does not exist
		return nil, i18n.Err("wrong_username_or_password")
	}
	if !CheckPassword(s.PasswordHash, pass) {
		return nil, i18n.Err("wrong_username_or_password")
	}
	if !s.IsActive {
		return nil, i18n.Err("this_dj_account_is_turned_off")
	}
	return &s, a.djNow(a.Engine(stationID), &s)
}

// StillDJ tells why a DJ who came in a while ago could not come in now. With next, also why they could not take the line.
func (a *App) StillDJ(station, dj uint, next bool) error {
	var s model.Streamer
	if err := a.DB.Preload("Schedule").Where("station_id = ?", station).First(&s, dj).Error; unreachable(err) {
		return nil
	} else if err != nil {
		return err
	}
	if !s.IsActive {
		return i18n.Err("this_dj_account_is_turned_off")
	}
	if next {
		return a.Engine(station).mayRelieve(&s)
	}
	return a.djNow(a.Engine(station), &s)
}

func (e *Engine) readDJs() (l []model.Streamer, err error) {
	return l, e.app.DB.Preload("Schedule").Where("station_id = ?", e.id).Find(&l).Error
}

// DJsChanged says that somebody has changed a DJ: who may not go live must not, with the database or without.
func (e *Engine) DJsChanged() {
	e.djs.forget()
	e.planB.turns.forget()
	go e.djs.get(planKept, e.readDJs)
}

func (a *App) streamerAllowed(e *Engine, s *model.Streamer) error {
	if err := a.djNow(e, s); err != nil {
		return err
	}
	if s.BlockedUntil != nil && s.BlockedUntil.After(time.Now()) {
		return i18n.Err("this_dj_account_is_blocked_until", "time", i18n.Clock(s.BlockedUntil.In(e.Loc())))
	}
	if s.EnforceSchedule && !a.OnShift(e, s, time.Now()) {
		return i18n.Err("youre_outside_your_scheduled_times")
	}
	return nil
}

func djName(s *model.Streamer) string {
	if s.DisplayName != "" {
		return s.DisplayName
	}
	return s.Username
}

func liveExt(ct string) string {
	switch {
	case strings.Contains(ct, "ogg"), strings.Contains(ct, "opus"):
		return "ogg"
	case strings.Contains(ct, "matroska"):
		return "mka"
	case strings.Contains(ct, "aac"):
		return "aac"
	case strings.Contains(ct, "flac"):
		return "flac"
	}
	return "mp3"
}

// A small server may need this long to have the audio engine ready, the first time after an update.
const engineComes = 40 * time.Second

// comes waits for a station that is off only for a moment, because it is starting again: a show that begins right then, or that was
// on air until a second ago, must not be told that the station is off.
func (e *Engine) comes() {
	for end := time.Now().Add(engineComes); e.between() && time.Now().Before(end); {
		time.Sleep(100 * time.Millisecond)
	}
}

func (e *Engine) between() bool {
	on := e.Running()
	if e.leaving() {
		return false
	}
	if !on && e.again.Load() {
		return true
	}
	e.pmu.Lock()
	want, young, failed := e.want, time.Since(e.startedAt) < engineComes, e.failed
	e.pmu.Unlock()
	if !on {
		return !failed && (want || !e.app.begun.Load() && e.Current().IsEnabled)
	}
	if !young {
		return false
	}
	_, err := e.command("openregia.status")
	return err != nil
}

// GoLive forwards the DJ's audio to Liquidsoap and records it. It blocks until the end.
// ready is called when the live show has been accepted.
//
// after is what follows: "resume", "next", or nothing to do as the station prefers.
func (e *Engine) GoLive(s *model.Streamer, ctype, client, after string, r io.Reader, closeFn func(), ready func(*Live) error) error {
	r, leave, here := e.awaits(r, ctype)
	defer leave()
	if !here { // nobody is left to answer
		closeFn()
		return nil
	}
	if n := Lateness(e.Current(), 0); n > 0 && e.Running() {
		return e.goLate(n, s, lateInput(ctype), client, after, r, closeFn, ready)
	}
	return e.goLive(nil, nil, s, ctype, client, after, r, closeFn, ready)
}

// goLive is the same. With a line, the recording is made by it, and a show that was broken off goes on as the same show.
func (e *Engine) goLive(line *Line, d *cushion, s *model.Streamer, ctype, client, after string, r io.Reader, closeFn func(), ready func(*Live) error) error {
	if e.leaving() { // it is for the next OpenRegia: whoever gets no answer tries again, and whoever gets a no may not
		closeFn()
		time.Sleep(time.Minute)
	}
	if !e.Running() {
		return i18n.Err("the_station_is_off")
	}
	if ctype == "" {
		ctype = "audio/mpeg"
	}
	st := e.Station()
	l := &Live{StreamerID: s.ID, Name: djName(s), ArtAt: s.ArtAt, Client: client, Started: time.Now(), Recording: st.Broadcast.RecordStreams, late: d}
	l.resume = cmp.Or(after, st.Broadcast.AfterLive) != "next" && !e.planGivesWay()
	l.left = !l.resume
	var once sync.Once
	stop := make(chan struct{})
	l.close = func() { once.Do(func() { close(stop); closeFn() }) }
	if l.over = l.close; line != nil {
		l.over = line.fold
	} else if d != nil {
		l.over = d.fold
	}

	release := func() {
		e.lmu.Lock()
		if e.live == l {
			e.live = nil
		}
		e.lmu.Unlock()
	}
	hb, err := e.takes(l), error(nil)
	if hb == nil {
		// If the previous slot is ending right now, wait a few seconds.
		deadline := time.Now().Add(6 * time.Second)
		for {
			e.lmu.Lock()
			if e.live == nil {
				e.live = l
				e.lmu.Unlock()
				break
			}
			other, leaving := e.live.Name, e.live.leaving()
			e.lmu.Unlock()
			if time.Now().After(deadline) && !leaving {
				return i18n.Err("name_is_already_live", "name", other)
			}
			time.Sleep(150 * time.Millisecond)
		}
		e.Arouse(context.Background(), false)
		e.takeOver()

		how := "off"
		if l.resume {
			how = "on"
		}
		_, _ = e.command("openregia.resume " + how)
		if hb, err = e.dialHarbor(ctype, st.HarborPass); err != nil {
			release()
			return err
		}
	}

	sess := line.session()
	goesOn := sess != nil
	if goesOn {
		l.Started, sess.EndedAt = sess.StartedAt, nil
		_ = e.app.write(func(db *gorm.DB) error {
			return db.Model(&model.LiveSession{}).Where("id = ?", sess.ID).Update("ended_at", nil).Error
		})
	} else {
		if line != nil {
			l.Started = line.now.First
		}
		sess = &model.LiveSession{StationID: e.id, StreamerID: s.ID, StartedAt: l.Started, Client: client}
		if err := insert(e.app, "live_sessions", sess, &sess.ID, "station_id = ? AND streamer_id = ? AND started_at = ?", e.id, s.ID, sess.StartedAt); err != nil {
			slog.Error("a show is missing from the list", "station", e.id, "err", err)
		}
		line.began(sess)
	}
	l.SessionID = sess.ID
	if e.app.Phones.Present != nil {
		go e.app.Phones.Present(s.ID)
	}
	var rec *recorder
	if l.Recording && line == nil {
		if f, err := os.CreateTemp(e.app.Path("tmp"), fmt.Sprintf("rec-%d-*.%s", sess.ID, liveExt(ctype))); err != nil {
			slog.Error("recording not started", "err", err)
			l.Recording = false
		} else {
			rec = record(f)
		}
	}
	e.logf("Live: %s connected (%s)", l.Name, client)
	e.liveTitle(l, "")
	if d.long() {
		go e.safely(func() { e.prepareCover(l) })
	}
	go e.app.Fire(e.id, "live_connect", nil)
	go e.safely(func() { e.filmShow(sess) })
	if !goesOn {
		go e.alertLive(s.ID)
	}
	go e.safely(func() { e.shiftBegins(*sess) })
	if ready != nil {
		if err = ready(l); err != nil {
			l.close()
		}
	}

	go e.hearing(l, stop)

	timeout := time.Duration(max(st.Broadcast.DJTimeout, 5)) * time.Second
	data := make(chan []byte, 64)
	go func() {
		defer close(data)
		for {
			b := make([]byte, 8192)
			n, err := r.Read(b)
			if n > 0 {
				select {
				case data <- b[:n]:
				case <-stop:
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	reason := "disconnected"
	head := beginningOf(ctype)
	back := make(chan net.Conn, 1)
	away := false // the audio engine is starting again: what arrives goes only in the recording
	idle := time.NewTimer(timeout)
	long := time.AfterFunc(longLive, func() { e.AfterLive(l, false) })
	defer long.Stop()
loop:
	for {
		select {
		case b, ok := <-data:
			if !ok {
				break loop
			}
			idle.Reset(timeout)
			l.Bytes.Add(int64(len(b)))
			if rec != nil {
				rec.in <- b
			}
			head.see(b)
			if b = l.whole(e.Next() != nil, b); away || len(b) == 0 {
				continue
			}
			_ = hb.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if _, err := hb.Write(b); err != nil { // hook up again without kicking the DJ out
				hb.Close()
				away = true
				go func() { back <- e.redialHarbor(ctype, st.HarborPass, stop) }()
			}
		case c := <-back:
			if away = false; c == nil {
				reason = "was disconnected: the audio engine isn't responding"
				l.cut.Store(true)
				break loop
			}
			hb = c
			_ = hb.SetWriteDeadline(time.Now().Add(10 * time.Second))
			_, _ = hb.Write(head.again())
		case <-idle.C:
			reason = fmt.Sprintf("sent no audio for %s", timeout)
			break loop
		case <-stop:
			reason = "was disconnected"
			break loop
		}
	}
	idle.Stop()
	asked := l.closedByOthers()
	l.close()
	long.Stop()
	passed := e.handsOn(l, hb, away, asked)
	if passed {
		reason = "gave the line to who came next"
	} else {
		hb.Close()
	}
	if line != nil && l.to.Load() != nil { // or it would wait to be on air again
		line.fold()
	}
	if away {
		go func() {
			if c := <-back; c != nil {
				c.Close()
			}
		}()
	}
	release()
	if !passed {
		e.closeSong()
	}
	if !passed && l.Resumes() { // in case the audio engine does not say that it is back
		time.AfterFunc(6*time.Second, func() { e.goOn(0) })
	}
	now := time.Now()
	sess.EndedAt, sess.Ending = &now, l.ending(line, reason)
	_ = e.app.write(func(db *gorm.DB) error {
		return db.Model(&model.LiveSession{}).Where("id = ?", sess.ID).Updates(map[string]any{"ended_at": now, "ending": sess.Ending}).Error
	})
	if line == nil || line.over() {
		go e.safely(func() { e.keepShow(sess, s) })
		go e.safely(func() { e.showOver(sess) })
	}
	go e.safely(func() { e.shiftEnds(sess) })
	e.logf("Live: %s %s", l.Name, reason)
	e.app.Bus.Publish(e.id, "live", nil, false)
	e.publish()
	go e.app.Fire(e.id, "live_disconnect", nil)
	if rec != nil {
		close(rec.in)
		go func() {
			defer caught("live")
			<-rec.done
			if e.saveRecording(sess, s, rec.f.Name(), liveExt(ctype)) != nil {
				e.app.later(cutFile{"rec", sess.ID, rec.f.Name()})
			}
		}()
	}
	return nil
}

// recorder writes a show on the disk without making it wait: a disk may stop for a few seconds, and whoever is live must not notice.
type recorder struct {
	f    *os.File
	in   chan []byte
	done chan struct{}
	cut  bool // the disk is full, perhaps: what was written until then is good. To be read after done
}

func record(f *os.File) *recorder {
	r := &recorder{f: f, in: make(chan []byte, 2048), done: make(chan struct{})}
	go func() {
		defer close(r.done)
		for b := range r.in {
			if r.cut {
				continue
			}
			if _, err := f.Write(b); err != nil {
				slog.Error("recording interrupted", "err", err)
				r.cut = true
			}
		}
		f.Close()
	}()
	return r
}

// saveRecording sends it to the storage. If that fails, the file stays where it is.
func (e *Engine) saveRecording(sess *model.LiveSession, s *model.Streamer, tmp, ext string) error {
	fi, err := os.Stat(tmp)
	if err != nil || fi.Size() < 16*1024 { // test connection: not worth a recording
		os.Remove(tmp)
		return nil
	}
	src := tmp
	if ext == "mka" { // the same sound, in the file that every player reads
		if to := filepath.Join(filepath.Dir(tmp), "wrap-"+filepath.Base(tmp)+".ogg"); audio.Rewrap(tmp, to) == nil {
			defer os.Remove(to)
			src, ext = to, "ogg"
		}
	}
	p := path.Join(SafeName(s.Username), sess.StartedAt.In(e.Loc()).Format("2006-01-02_15-04-05")+"."+ext)
	err = e.app.keep(leftover{e.id, sess.ID, "recording", p}, src)
	if err != nil {
		slog.Error("recording not saved", "station", e.id, "err", err)
		e.logf("Recording not saved: %v", err)
		return err
	}
	os.Remove(tmp)
	return nil
}

func (e *Engine) dialHarbor(ctype, pass string) (net.Conn, error) {
	var last error
	for range 25 { // the previous slot may take a moment to free the input
		c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", e.harborPort()), 2*time.Second)
		if err != nil {
			last = i18n.Err("the_audio_engine_isnt_accepting_live")
			time.Sleep(200 * time.Millisecond)
			continue
		}
		_ = c.SetDeadline(time.Now().Add(6 * time.Second))
		fmt.Fprintf(c, "SOURCE /live HTTP/1.0\r\nHost: localhost\r\nAuthorization: Basic %s\r\nUser-Agent: OpenRegia\r\nContent-Type: %s\r\n\r\n",
			base64.StdEncoding.EncodeToString([]byte("source:"+pass)), ctype)
		line, err := bufio.NewReader(c).ReadString('\n')
		if err == nil && strings.Contains(line, " 200") {
			_ = c.SetDeadline(time.Time{})
			return c, nil
		}
		c.Close()
		last = i18n.Err("the_audio_engine_refused_the_live", "status", strings.TrimSpace(line))
		if strings.Contains(line, "415") || strings.Contains(strings.ToLower(line), "mime") {
			return nil, i18n.Err("unsupported_audio_format_format", "format", ctype)
		}
		time.Sleep(200 * time.Millisecond)
	}
	return nil, last
}

// hearing notices a sound that arrives and that the audio engine cannot read: the DJ thinks they are on air, and listeners hear the usual music.
func (e *Engine) hearing(l *Live, stop <-chan struct{}) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	var was int64
	for lost := 0; ; {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		n := l.Bytes.Load()
		came := n - was
		was = n
		if came < 4<<10 { // it is the line
			continue
		}
		switch a, err := e.command("openregia.heard"); {
		case err != nil: // it is starting again
			continue
		case strings.TrimSpace(a) == "false":
			lost++
		default:
			lost = 0
		}
		if l.unheard.Swap(lost > 2) != (lost > 2) && lost > 2 {
			e.logf("Live: %s is connected, but the audio engine cannot read what they send", l.Name)
			e.app.Bus.Publish(e.id, "live", nil, false)
		}
	}
}

// redialHarbor waits for the audio engine to come back, and gives nil if it does not.
func (e *Engine) redialHarbor(ctype, pass string, stop chan struct{}) net.Conn {
	for end := time.Now().Add(2 * time.Minute); time.Now().Before(end); {
		select {
		case <-stop:
			return nil
		default:
		}
		if c, err := e.dialHarbor(ctype, pass); err == nil {
			return c
		}
	}
	return nil
}

// SetLiveTitle records the track announced by the DJ, when its sound goes out.
func (e *Engine) SetLiveTitle(l *Live, title string) {
	if d := l.late; d != nil {
		d.mu.Lock()
		d.asked = title
		d.mu.Unlock()
		d.At(safety.Last, func() { e.liveTitle(l, title) })
		return
	}
	e.liveTitle(l, title)
}

// liveTitle is the title of what is on air. If the program sends no titles, the name of whoever is on air is shown instead of an
// empty field.
func (e *Engine) liveTitle(l *Live, title string) {
	if l.late != nil && e.Live() != l { // it was waiting for a sound that never went out
		return
	}
	title = OneLine(title)
	l.mu.Lock()
	if title != "" && title == l.title {
		l.mu.Unlock()
		return
	}
	l.title = title
	l.mu.Unlock()
	st := e.Station()
	o := &OnAir{Live: true, StreamerID: &l.StreamerID}
	if title == "" {
		o.Title, o.Artist = st.Broadcast.LiveMessage, l.Name
	} else if a, t, ok := strings.Cut(title, " - "); ok {
		o.Artist, o.Title = strings.TrimSpace(a), strings.TrimSpace(t)
	} else {
		o.Title = title
	}
	o.SongID = SongID(o.Artist, o.Title)
	e.mu.Lock()
	if e.now != nil && !e.now.Live {
		e.held, e.paused, e.pausedAt = e.now.QID, nil, time.Now()
		if e.now.QID != 0 && l.Resumes() {
			e.paused = e.now
		}
	}
	e.startSong(o)
	e.mu.Unlock()
	go func() {
		// Liquidsoap's input becomes active after the initial buffer: the title is sent as soon as it is there.
		for range 40 {
			if s, err := e.command("openregia.status"); err == nil && strings.Contains(s, `"live": true`) || strings.Contains(s, `"live":true`) {
				break
			}
			time.Sleep(400 * time.Millisecond)
		}
		_, _ = e.command("openregia.live_meta " + songText(o.Artist, o.Title))
	}()
	e.app.Bus.Publish(e.id, "live", nil, false)
	e.announceSong()
}

// GoLiveBrowser receives the microphone audio from the browser (WebM/Opus, Ogg or MP4) and converts it. late is how many seconds
// late the host wants to be.
func (e *Engine) GoLiveBrowser(ctx context.Context, s *model.Streamer, after string, late float64, r io.Reader, closeFn func(), ready func(*Live) error) error {
	ctx, cancel := context.WithCancel(ctx)
	hang := func() { closeFn(); cancel() }
	defer hang()
	r, leave, here := e.awaits(r, "audio/webm")
	defer leave()
	if !here {
		return nil
	}
	if n := Lateness(e.Current(), late); n > 0 && e.Running() {
		return e.goLate(n, s, audio.Pipe(), i18n.Note("browser_studio"), after, r, closeFn, ready)
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", slices.Concat([]string{"-hide_banner", "-loglevel", "error", "-fflags", "+nobuffer", "-probesize", "4096", "-analyzeduration", "0"}, audio.Pipe(),
		[]string{"-vn", "-ac", "2", "-ar", e.hz().String(), "-c:a", "libmp3lame", "-b:a", "320k", "-flush_packets", "1", "-f", "mp3", "pipe:1"})...)
	cmd.Stdin = r
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	err = e.GoLive(s, "audio/mpeg", i18n.Note("browser_studio"), after, out, hang, ready)
	hang() // a show that was refused never sends its sound: without this, ffmpeg would wait for it
	_ = cmd.Wait()
	return err
}
