package core

import (
	"cmp"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The log of the shift: one sheet for each live show. It begins with the show, so a restart does not lose what broke before it, and the
// numbers are written when it ends. Without the setting nothing of this happens.

const (
	shiftTracks  = 300
	shiftBack    = 30 * time.Minute // coming back within this is the same show
	shiftTest    = time.Minute      // shorter than this nobody handed over anything
	shiftMost    = 1000             // letters of the notes
	shiftDaysMax = 730
)

const (
	TroubleCut     = "cut"
	TroubleSilence = "silence"
	TroubleEngine  = "engine"
	TroublePlan    = "plan"
)

// shiftDesk is the sheet that is being written. mu also keeps two troubles from writing over each other.
type shiftDesk struct {
	mu  sync.Mutex
	id  uint
	met map[string]bool
}

// shiftBegins opens the sheet, or goes on with the one of a moment ago. Nobody waits for it: the show may even be over by then.
func (e *Engine) shiftBegins(l model.LiveSession) {
	e.openShift(&l)
	var s model.LiveSession
	if e.app.DB.Where("ended_at IS NOT NULL").Limit(1).Find(&s, l.ID); s.ID != 0 {
		e.shiftEnds(&s)
	}
}

func (e *Engine) openShift(l *model.LiveSession) {
	if e.Current().ShiftLog.Days <= 0 || l.ID == 0 {
		return
	}
	d := &e.shift
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now()
	var x model.ShiftLog
	e.app.DB.Where("station_id = ? AND streamer_id = ? AND (ended_at IS NULL OR ended_at > ?)", e.id, l.StreamerID, now.Add(-shiftBack)).Order("started_at DESC").Limit(1).Find(&x)
	if x.ID != 0 && x.EndedAt == nil && x.StartedAt.Before(now.Add(-24*time.Hour)) {
		x = model.ShiftLog{} // nobody closed it
	}
	if x.ID == 0 {
		var s model.Streamer
		e.app.DB.First(&s, l.StreamerID)
		x = model.ShiftLog{StationID: e.id, StreamerID: l.StreamerID, Host: djName(&s), Sessions: []uint{l.ID}, StartedAt: l.StartedAt, Tracks: []model.ShiftTrack{}, Troubles: []model.ShiftTrouble{}}
		if sh := e.app.showOf(l); sh != nil {
			x.ShowID, x.Show = sh.ID, sh.Name
		}
		var r model.PlanRun // they arrived late, and something was on air meanwhile
		if e.app.DB.Where("station_id = ? AND streamer_id = ? AND session_id = 0 AND what <> '' AND until > ? AND (ended_at IS NULL OR ended_at > ?)", e.id, l.StreamerID, now, now.Add(-time.Minute)).Order("id DESC").Limit(1).Find(&r); r.ID != 0 {
			x.Troubles = append(x.Troubles, model.ShiftTrouble{Kind: TroublePlan, How: r.Title, At: r.StartedAt, End: &now})
		}
		if err := e.app.DB.Create(&x).Error; err != nil {
			slog.Warn("the log of the shift", "station", e.id, "err", err)
			return
		}
		d.id, d.met = x.ID, map[string]bool{}
		return
	}
	if d.id != x.ID {
		d.id, d.met = x.ID, map[string]bool{}
	}
	if n := len(x.Troubles); n > 0 && x.Troubles[n-1].Kind == TroubleCut && x.Troubles[n-1].End == nil {
		x.Troubles[n-1].End = &now
	} else if x.EndedAt == nil && !slices.Contains(x.Sessions, l.ID) { // the server went down without a word
		x.Troubles = append(x.Troubles, model.ShiftTrouble{Kind: TroubleCut, How: EndEngine, At: now, End: &now})
	} else if x.EndedAt != nil && e.endedHow(x.Sessions) != EndAsked {
		x.Troubles = append(x.Troubles, model.ShiftTrouble{Kind: TroubleCut, How: EndClosed, At: *x.EndedAt, End: &now})
	}
	if !slices.Contains(x.Sessions, l.ID) {
		x.Sessions = append(x.Sessions, l.ID)
	}
	x.EndedAt = nil
	e.app.DB.Model(&x).Select("Sessions", "EndedAt", "Troubles").Updates(&x)
}

func (e *Engine) endedHow(sessions []uint) (how string) {
	if len(sessions) > 0 {
		e.app.DB.Model(&model.LiveSession{}).Where("id = ?", sessions[len(sessions)-1]).Pluck("ending", &how)
	}
	return how
}

// shiftEnds writes the numbers. It may run more than once: a show that was cut off can go on.
func (e *Engine) shiftEnds(l *model.LiveSession) {
	d := &e.shift
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.id == 0 || l.EndedAt == nil {
		return
	}
	var x model.ShiftLog // not d.id: with a change of the guard who comes next is on air before the first one has gone
	e.app.DB.Where("station_id = ? AND streamer_id = ?", e.id, l.StreamerID).Order("started_at DESC").Limit(1).Find(&x)
	if !slices.Contains(x.Sessions, l.ID) {
		return
	}
	x.EndedAt = l.EndedAt
	// Other programs close the same way when the show is over and when they crash: that one is written only if they come back.
	if l.Ending != EndAsked && (l.Ending != EndClosed || l.Client == i18n.Note("browser_studio")) {
		x.Troubles = append(x.Troubles, model.ShiftTrouble{Kind: TroubleCut, How: l.Ending, At: *l.EndedAt})
	}
	for i := range x.Troubles { // nothing is still going on
		if t := &x.Troubles[i]; t.End == nil && t.Kind != TroubleCut {
			t.End = l.EndedAt
		}
	}
	var n int64
	e.app.DB.Model(&model.StudioMessage{}).Where("station_id = ? AND created_at BETWEEN ? AND ?", e.id, x.StartedAt, *x.EndedAt).Count(&n)
	x.Messages = int(n)
	e.app.DB.Model(&model.StudioMessage{}).Where("station_id = ? AND length > 0 AND created_at BETWEEN ? AND ?", e.id, x.StartedAt, *x.EndedAt).Count(&n)
	x.Voices = int(n)
	var songs []model.SongHistory
	e.app.DB.Where("station_id = ? AND started_at BETWEEN ? AND ? AND visible AND streamer_id IS NOT NULL", e.id, x.StartedAt, *x.EndedAt).Order("started_at").Find(&songs)
	x.Tracks, x.Played = shiftSongs(songs, e.Current().Broadcast.LiveMessage, x.Host)
	x.Peak, x.PeakAt = e.app.peak(e.id, x.StartedAt, *x.EndedAt)
	e.app.DB.Model(&x).Select("EndedAt", "Troubles", "Messages", "Voices", "Tracks", "Played", "Peak", "PeakAt").Updates(&x)
	e.app.Bus.Publish(e.id, "shift-log", nil, false)
}

// shiftSongs leaves out the name of the host, which is there while no title arrives.
func shiftSongs(l []model.SongHistory, message, host string) (out []model.ShiftTrack, n int) {
	out = []model.ShiftTrack{}
	for _, s := range l {
		if s.Title == "" || s.Title == message && s.Artist == host || n > 0 && len(out) > 0 && out[len(out)-1].Title == s.Title && out[len(out)-1].Artist == s.Artist {
			continue
		}
		if n++; len(out) < shiftTracks {
			out = append(out, model.ShiftTrack{At: s.StartedAt, Title: s.Title, Artist: s.Artist})
		}
	}
	return out, n
}

// peak is when the most people were listening together.
func (a *App) peak(station uint, from, to time.Time) (most int, at *time.Time) {
	var l []model.Listener
	a.DB.Select("started_at", "ended_at").Where("station_id = ? AND started_at < ? AND (ended_at IS NULL OR ended_at > ?)", station, to, from).Find(&l)
	return mostTogether(l, from, to)
}

func mostTogether(l []model.Listener, from, to time.Time) (most int, at *time.Time) {
	type step struct {
		at time.Time
		n  int
	}
	var steps []step
	for _, x := range l {
		s := x.StartedAt
		if s.Before(from) {
			s = from
		}
		steps = append(steps, step{s, 1})
		if x.EndedAt != nil && x.EndedAt.Before(to) {
			steps = append(steps, step{*x.EndedAt, -1})
		}
	}
	slices.SortFunc(steps, func(a, b step) int {
		if c := a.at.Compare(b.at); c != 0 {
			return c
		}
		return a.n - b.n // who leaves goes before who arrives
	})
	n := 0
	for _, s := range steps {
		if n += s.n; n > most {
			most, at = n, new(s.at)
		}
	}
	return most, at
}

// shiftTrouble writes that something broke, or that it is over.
func (e *Engine) shiftTrouble(kind, how string, on bool) {
	d := &e.shift
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.id == 0 || on && !e.isLive() {
		return
	}
	var x model.ShiftLog
	if e.app.DB.Select("id", "troubles", "ended_at").First(&x, d.id).Error != nil {
		return
	}
	now := time.Now()
	if on {
		x.Troubles = append(x.Troubles, model.ShiftTrouble{Kind: kind, How: how, At: now})
	} else if i := slices.IndexFunc(x.Troubles, func(t model.ShiftTrouble) bool { return t.Kind == kind && t.End == nil }); i >= 0 {
		x.Troubles[i].End = &now
	} else {
		return
	}
	if len(x.Troubles) <= 200 {
		e.app.DB.Model(&x).Select("Troubles").Updates(&x)
	}
}

// ShiftMeets counts a guest, or a call, once.
func (e *Engine) ShiftMeets(guest string, phone bool) {
	d := &e.shift
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.id == 0 || d.met[guest] || !e.isLive() {
		return
	}
	d.met[guest] = true
	q := "UPDATE shift_logs SET guests = guests + 1 WHERE id = ?"
	if phone {
		q = "UPDATE shift_logs SET calls = calls + 1 WHERE id = ?"
	}
	e.app.DB.Exec(q, d.id)
}

// shiftPlan writes on the sheet of who was cut off what went on air in their place.
func (e *Engine) shiftPlan(r *model.PlanRun) {
	if r.SessionID == 0 {
		return
	}
	var x model.ShiftLog
	e.shift.mu.Lock()
	defer e.shift.mu.Unlock()
	if e.app.DB.Where("station_id = ? AND sessions @> ?::jsonb", e.id, "["+utoa(r.SessionID)+"]").Limit(1).Find(&x); x.ID == 0 {
		return
	}
	x.Troubles = append(x.Troubles, model.ShiftTrouble{Kind: TroublePlan, How: r.Title, At: r.StartedAt, End: new(time.Now())})
	e.app.DB.Model(&x).Select("Troubles").Updates(&x)
}

// NoteShift keeps the words of who hosted.
func (a *App) NoteShift(x *model.ShiftLog, by, notes string) error {
	now := time.Now()
	x.Notes, x.NotedBy, x.NotedAt = short(strings.TrimSpace(notes), shiftMost), by, &now
	if x.Notes == "" {
		x.NotedBy, x.NotedAt = "", nil
	}
	if err := a.DB.Model(x).Select("Notes", "NotedBy", "NotedAt").Updates(x).Error; err != nil {
		return err
	}
	a.Bus.Publish(x.StationID, "shift-log", nil, false)
	return nil
}

// ShiftSheets are the last ones, the newest first. Shows of a few seconds are not there.
func (a *App) ShiftSheets(station uint, before uint, most int) (l []model.ShiftLog) {
	q := a.DB.Where("station_id = ? AND ended_at - started_at > ? * interval '1 second'", station, shiftTest.Seconds())
	if before != 0 {
		q = q.Where("id < ?", before)
	}
	q.Order("started_at DESC, id DESC").Limit(most).Find(&l)
	return l
}

// SaveShiftLog says for how long the sheets are kept. 0 stops writing them.
func (e *Engine) SaveShiftLog(a *App, c model.ShiftLogConfig) error {
	c.Days = min(max(c.Days, 0), shiftDaysMax)
	if err := a.DB.Model(&model.Station{ID: e.id}).Select("ShiftLog").Updates(&model.Station{ShiftLog: c}).Error; err != nil {
		return err
	}
	e.Reload()
	return nil
}

func (a *App) tidyShiftLogs(now time.Time) {
	a.DB.Exec(`UPDATE shift_logs x SET ended_at = s.ended_at FROM live_sessions s WHERE x.ended_at IS NULL AND s.id = (x.sessions->>-1)::bigint AND s.ended_at IS NOT NULL`)
	var with []uint
	a.DB.Model(&model.ShiftLog{}).Distinct().Pluck("station_id", &with)
	for _, id := range with {
		days := cmp.Or(a.Engine(id).Current().ShiftLog.Days, 30) // turned off: kept a while for who changes their mind
		a.DB.Where("station_id = ? AND started_at < ?", id, now.AddDate(0, 0, -days)).Delete(&model.ShiftLog{})
	}
}
