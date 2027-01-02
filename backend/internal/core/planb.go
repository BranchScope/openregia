package core

import (
	"cmp"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// Plan B: when the host of a show is not there some minutes after its time, or the line drops and does not come back, what the station
// chose goes on air. Whoever goes live takes its place, as with any track. Nothing is looked at until somebody chooses one.

const (
	planMost  = 60
	planWorth = 10 * time.Minute // a live that was cut off this close to its end is over
	planLate  = 2 * time.Minute  // and with less than this left nobody starts anything
	planWait  = 5 * time.Minute  // a track that ends within this is heard to its end
	planKeep  = 90               // days of the times it was needed
	early     = 15 * time.Minute // who goes live this much before the time is there for the show
)

const (
	PlanPlaylist = "playlist"
	PlanRerun    = "rerun"
	PlanPrepared = "prepared"
)

// How a live ended, as far as it can be known.
const (
	EndAsked  = "asked"  // from the Studio, with the button
	EndClosed = "closed" // the connection was closed: other programs do not say why
	EndSilent = "silent" // nothing was arriving any more
	EndEngine = "engine" // OpenRegia was restarting
	EndKicked = "kicked" // somebody of the station
)

type planDesk struct {
	on    atomic.Bool
	busy  atomic.Bool
	turns kept[[]Turn]
	run   atomic.Pointer[model.PlanRun] // what is on air in place of somebody
}

// Farewell notes that whoever is live pressed the button to end it.
func (e *Engine) Farewell(dj uint) {
	if l := e.Live(); l != nil && l.StreamerID == dj {
		l.bye.Store(true)
	}
}

func (l *Live) ending(line *Line, reason string) string {
	switch {
	case l.cut.Load():
		return EndEngine
	case l.bye.Load() || line.asked():
		return EndAsked
	case l.shut.Load():
		return EndKicked
	case strings.HasPrefix(reason, "sent no audio"):
		return EndSilent
	}
	return EndClosed
}

func (l *Line) asked() bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.now.Total > 0
}

// readPlans tells whether there is anything to look at, and finds what was on air before a restart.
func (e *Engine) readPlans() {
	on := e.Current().PlanB.On
	if !on {
		on = e.app.DB.Select("id").Where("station_id = ? AND plan_b->>'is_enabled' = 'true'", e.id).Limit(1).Find(&model.Show{}).RowsAffected > 0
	}
	e.planB.turns.forget()
	if on && !e.planB.on.Swap(on) {
		var r model.PlanRun
		if e.app.DB.Where("station_id = ? AND ended_at IS NULL AND until > ?", e.id, time.Now()).Order("id DESC").Limit(1).Find(&r); r.ID != 0 {
			e.planB.run.CompareAndSwap(nil, &r)
		}
	}
	e.planB.on.Store(on)
}

// PlanNow is what is on air in place of somebody.
func (e *Engine) PlanNow() *model.PlanRun { return e.planB.run.Load() }

// planGivesWay tells a live that what it interrupts is the plan B: it does not go on afterwards.
func (e *Engine) planGivesWay() bool {
	r := e.planB.run.Load()
	return r != nil && r.What != PlanPlaylist
}

// plansB runs every few seconds.
func (a *App) plansB() {
	for _, e := range a.running() {
		if (e.planB.on.Load() || e.planB.run.Load() != nil) && !e.planB.busy.Load() {
			e.safely(func() { e.tendPlan(time.Now()) })
		}
	}
}

// missing says whether the plan is needed now: since when, and which live was cut off (0: nobody has come).
func missing(t *Turn, p *model.PlanB, lives []model.LiveSession, up, now time.Time) (since time.Time, cut uint, ok bool) {
	later := func(l ...time.Time) time.Time { return slices.MaxFunc(l, time.Time.Compare) }
	since = later(t.Start, up, p.Since)
	var own *model.LiveSession
	for i := range lives {
		l := &lives[i]
		if !l.StartedAt.Before(t.End) || l.EndedAt != nil && !l.EndedAt.After(t.Start) {
			continue
		}
		if l.EndedAt == nil {
			return since, 0, false
		}
		if l.StreamerID == t.DJ || !l.StartedAt.Before(t.Start.Add(-early)) {
			own = l
		} else {
			since = later(since, *l.EndedAt) // the show before went on for longer
		}
	}
	least := planLate
	if own != nil {
		if !p.Drops || own.Ending == "" || own.Ending == EndAsked || own.Ending == EndKicked {
			return since, 0, false
		}
		since, cut, least = later(*own.EndedAt, up, p.Since), own.ID, planWorth
	}
	return since, cut, !now.Before(since.Add(time.Duration(p.Minutes)*time.Minute)) && t.End.Sub(now) >= least
}

func (e *Engine) tendPlan(now time.Time) {
	if r := e.planB.run.Load(); r != nil {
		switch {
		case e.isLive():
			e.endPlan(r, "host")
		case !now.Before(r.End):
			e.endPlan(r, "time")
		case r.What != PlanPlaylist && !e.planAirs(r):
			e.endPlan(r, "over")
		}
		return
	}
	if e.isLive() || e.away.Load() != nil || e.app.behind() {
		return
	}
	turns := e.planB.turns.get(time.Minute, func() ([]Turn, error) {
		return e.app.Turns(e.id, 0, now, now.Add(2*time.Minute)), nil
	})
	for i := range turns {
		t := &turns[i]
		if now.Before(t.Start) || !now.Before(t.End) {
			continue
		}
		sh := e.app.showOf(&model.LiveSession{StationID: e.id, StreamerID: cmp.Or(t.Owner, t.DJ)})
		p := e.PlanFor(sh)
		if !p.On {
			continue
		}
		var lives []model.LiveSession
		e.app.DB.Where("station_id = ? AND started_at < ? AND (ended_at IS NULL OR ended_at > ?)", e.id, t.End, t.Start).Order("started_at").Find(&lives)
		_, cut, ok := missing(t, &p, lives, e.startedAt, now)
		if !ok {
			continue
		}
		r := &model.PlanRun{StationID: e.id, StreamerID: t.DJ, SessionID: cut, Start: t.Start, End: t.End, StartedAt: now, What: p.What, Block: "planb-" + Token(6)}
		if sh != nil {
			r.ShowID = sh.ID
		}
		var before int64 // once for each time somebody is missing, and never again when a person said no
		e.app.DB.Model(&model.PlanRun{}).Where("station_id = ? AND streamer_id = ? AND start = ? AND (session_id = ? OR how = 'stopped')", e.id, t.DJ, t.Start, cut).Count(&before)
		if before > 0 || e.app.DB.Create(r).Error != nil {
			continue
		}
		e.planB.busy.Store(true)
		go e.safely(func() {
			defer e.planB.busy.Store(false)
			e.startPlan(r, &p, sh, t.Name)
		})
		return
	}
}

// PlanFor is the plan of a show: its own, or the one of the station.
func (e *Engine) PlanFor(sh *model.Show) model.PlanB {
	if sh != nil && sh.PlanB != nil {
		return *sh.PlanB
	}
	return e.Current().PlanB
}

func (e *Engine) startPlan(r *model.PlanRun, p *model.PlanB, sh *model.Show, host string) {
	items, err := e.planItems(r, p, sh)
	if err == nil && e.isLive() { // they came while it was getting ready
		e.app.DB.Delete(r)
		return
	}
	if err == nil {
		for _, q := range items {
			q.Block, q.Log = r.Block, []string{i18n.Note("in_place_of_name_who_is_not_there", "name", host)}
		}
		e.planB.run.Store(r)
		on := e.OnAirNow()
		err = e.PlayFirst(items, on != nil && !on.Live && (on.Duration == 0 || on.Duration-time.Since(on.StartedAt).Seconds() > planWait.Seconds()))
	}
	if err != nil {
		e.planB.run.Store(nil)
		slog.Warn("plan B", "station", e.id, "err", err)
		e.logf("Plan B: %v", err)
		now := time.Now()
		r.What, r.How, r.EndedAt, r.Title = "", "failed", &now, i18n.Pack(err)
	}
	e.app.DB.Save(r)
	e.app.Bus.Publish(e.id, "live", nil, false)
	e.tellPlan(r, host, sh, err)
}

// planItems prepares what goes on air. A playlist needs nothing in the queue: see covers.
func (e *Engine) planItems(r *model.PlanRun, p *model.PlanB, sh *model.Show) (items []*model.QueueItem, err error) {
	st := e.Current()
	gone := i18n.Err("what_was_chosen_is_not_there_any_more")
	switch p.What {
	case PlanPlaylist:
		var pl model.Playlist
		if e.app.DB.Where("station_id = ?", e.id).First(&pl, p.PlaylistID).Error != nil || e.app.DB.Where("playlist_id = ?", pl.ID).Limit(1).Find(&model.PlaylistMedia{}).RowsAffected == 0 {
			return nil, gone
		}
		r.PlaylistID, r.Title = pl.ID, pl.Name
	case PlanRerun:
		l := e.app.Rerun(e.id, p, sh, r.StreamerID)
		if l == nil || !p.Again {
			return nil, i18n.Err("there_is_no_recording_to_play_again")
		}
		name := cmp.Or(l.EditedPath, l.Sound())
		file, _, err := e.app.near(l, name)
		if err != nil {
			return nil, err
		}
		r.Title, r.Of = l.Who(), &l.StartedAt
		if sh != nil {
			r.Title = sh.Name
		}
		q := &model.QueueItem{URI: file, Title: e.app.T("name_rerun", "name", r.Title), Artist: l.Who(), Duration: l.Length()}
		if r.Title == q.Artist {
			q.Artist = st.Name
		}
		items = append(items, q)
	case PlanPrepared:
		var x model.PreparedShow
		var m model.Media
		if e.app.DB.Where("station_id = ? AND media_id IS NOT NULL", e.id).First(&x, p.PreparedID).Error != nil || e.app.DB.First(&m, *x.MediaID).Error != nil {
			return nil, gone
		}
		r.Title = x.Title
		items = append(items, e.itemFor(&m, nil))
	default:
		return nil, gone
	}
	var m model.Media
	switch {
	case p.Before == "track" && e.app.DB.Where("storage_id = ?", st.MediaStorageID).First(&m, p.MediaID).Error == nil:
		q := e.itemFor(&m, nil)
		q.IsJingle = true
		items = slices.Insert(items, 0, q)
	case p.Before == "words" && e.app.BotsOn():
		if _, err := e.speak(e.app.ctx, p.Voice, p.Words, 1); err != nil { // the show matters more than its introduction
			slog.Warn("the words of the plan B", "station", e.id, "err", err)
			break
		}
		items = slices.Insert(items, 0, &model.QueueItem{Says: &model.Spoken{Voice: p.Voice, Speed: 1, Text: p.Words}, Title: st.Name, Duration: 6, IsJingle: true})
	}
	return items, nil
}

// Rerun is the recording that goes on air again: the one that was chosen, or the last of the same show. Never one that a guest said no to.
func (a *App) Rerun(station uint, p *model.PlanB, sh *model.Show, dj uint) *model.LiveSession {
	q := a.DB.Preload("Streamer").Where("station_id = ? AND recording_path <> '' AND ended_at IS NOT NULL", station)
	if p.SessionID != 0 {
		q = q.Where("id = ?", p.SessionID)
	} else {
		djs := []uint{dj}
		if sh != nil {
			djs = append(djs, sh.Streamers...)
		}
		q = q.Where("streamer_id IN ? AND ended_at - started_at > interval '10 minutes'", djs)
	}
	var l []model.LiveSession
	q.Order("started_at DESC").Limit(20).Find(&l)
	for i := range l {
		if a.Against(station, l[i].ID, "replay") == 0 {
			return &l[i]
		}
	}
	return nil
}

// planAirs tells whether its items are on air, or about to be.
func (e *Engine) planAirs(r *model.PlanRun) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.block == r.Block || e.app.DB.Where("station_id = ? AND block = ?", e.id, r.Block).Limit(1).Find(&model.QueueItem{}).RowsAffected > 0
}

// endPlan gives the air back.
func (e *Engine) endPlan(r *model.PlanRun, how string) {
	if !e.planB.run.CompareAndSwap(r, nil) {
		return
	}
	now := time.Now()
	e.app.DB.Model(&model.PlanRun{}).Where("id = ?", r.ID).Updates(map[string]any{"ended_at": now, "how": how})
	e.shiftPlan(r)
	e.mu.Lock()
	on := e.block == r.Block
	r2 := e.app.DB.Where("station_id = ? AND block = ?", e.id, r.Block).Delete(&model.QueueItem{})
	e.mu.Unlock()
	if cut := on && !e.isLive() || how == "stopped"; cut || r2.RowsAffected > 0 || r.What == PlanPlaylist {
		if err := e.PlayFirst(nil, cut); err != nil {
			slog.Warn("the end of the plan B", "station", e.id, "err", err)
		}
	}
	e.app.Bus.Publish(e.id, "live", nil, false)
}

// StopPlan is for who does not want it: for this time it does not begin again.
func (e *Engine) StopPlan() error {
	r := e.planB.run.Load()
	if r == nil {
		return i18n.Err("the_plan_b_is_not_on_air")
	}
	e.endPlan(r, "stopped")
	return nil
}

// tellPlan writes to the host and to the people of the station.
func (e *Engine) tellPlan(r *model.PlanRun, host string, sh *model.Show, err error) {
	a, loc := e.app, e.Loc()
	name := host
	if sh != nil {
		name = sh.Name
	}
	what := func(lang string) string {
		if r.Of != nil {
			return i18n.T(lang, "rerun_of_name_day", "name", r.Title, "day", EventLine(&model.Event{StartsAt: *r.Of}, lang, loc, time.Now()))
		}
		return r.Title
	}
	at := i18n.Clock(r.Start.In(loc))
	a.Tell(e.id, "streamers", func(lang string) string {
		s := i18n.T(lang, "host_is_not_on_air_for_show_at", "host", host, "show", name, "time", at)
		if r.SessionID != 0 {
			s = i18n.T(lang, "host_was_cut_off_and_did_not_come_back", "host", host, "show", name)
		}
		if err != nil {
			return "⚠️ " + s + "\n" + i18n.T(lang, "the_plan_b_could_not_start", "why", i18n.Error(lang, err))
		}
		return "🅱️ " + s + "\n" + i18n.T(lang, "in_the_meantime_what_is_on_air", "what", what(lang))
	})
	mine := func(lang string) string {
		s := i18n.T(lang, "your_show_on_station_was_at", "station", e.Station().Name, "time", at)
		if r.SessionID != 0 {
			s = i18n.T(lang, "your_show_on_station_was_cut_off", "station", e.Station().Name)
		}
		if err == nil {
			s += "\n" + i18n.T(lang, "in_the_meantime_what_is_on_air", "what", what(lang))
		}
		return s + "\n" + i18n.T(lang, "go_live_when_you_can_and_it_gives_way")
	}
	var chats []model.DJChat
	a.DB.Where("station_id = ? AND streamer_id = ?", e.id, r.StreamerID).Find(&chats)
	for _, c := range chats {
		go a.tellDJ(&c, "⏰ "+mine(c.Locale))
	}
	var d model.Streamer
	if a.DB.First(&d, r.StreamerID).Error == nil {
		if u := ofAccount(&d); u != 0 {
			a.TellDevices(TeamNews{Station: e.id, Kind: "team", User: u, Place: "studio", Text: mine})
		}
	}
}

// CheckPlanB keeps only what belongs to the station. When it is on, nothing may be missing.
func (a *App) CheckPlanB(st *model.Station, sh *model.Show, p, was *model.PlanB) error {
	p.Minutes, p.Words, p.Voice = min(max(p.Minutes, 1), planMost), short(strings.TrimSpace(p.Words), 500), short(p.Voice, 100)
	var l model.LiveSession
	var x model.PreparedShow
	has := func(v any, q string, args ...any) bool {
		return a.DB.Select("id").Where(q, args...).Limit(1).Find(v).RowsAffected > 0
	}
	if !has(&model.Playlist{}, "id = ? AND station_id = ?", p.PlaylistID, st.ID) {
		p.PlaylistID = 0
	}
	if p.SessionID != 0 && !has(&l, "id = ? AND station_id = ? AND recording_path <> ''", p.SessionID, st.ID) {
		return i18n.Err("the_recording_is_no_longer_there")
	}
	if !has(&x, "id = ? AND station_id = ? AND media_id IS NOT NULL", p.PreparedID, st.ID) {
		p.PreparedID = 0
	}
	if !has(&model.Media{}, "id = ? AND storage_id = ?", p.MediaID, st.MediaStorageID) {
		p.MediaID = 0
	}
	if p.Before != "words" && p.Before != "track" {
		p.Before = ""
	}
	if !p.On {
		p.Since = time.Time{}
		return nil
	}
	switch {
	case p.What == PlanPlaylist && p.PlaylistID == 0:
		return i18n.Err("choose_the_playlist")
	case p.What == PlanPrepared && p.PreparedID == 0:
		return i18n.Err("choose_the_prepared_show")
	case p.What == PlanRerun && !p.Again:
		return i18n.Err("say_that_your_recordings_may_go_on_air_again")
	case p.What == PlanRerun && p.SessionID != 0 && a.Against(st.ID, p.SessionID, "replay") > 0:
		return i18n.Err("a_guest_of_that_show_did_not_agree_to_a_rerun")
	case !slices.Contains([]string{PlanPlaylist, PlanRerun, PlanPrepared}, p.What):
		return i18n.Err("choose_what_goes_on_air")
	case p.Before == "track" && p.MediaID == 0:
		return i18n.Err("choose_the_track_of_the_message")
	case p.Before == "words" && (p.Words == "" || p.Voice == ""):
		return i18n.Err("write_the_words_and_choose_a_voice")
	}
	if p.Since = time.Now(); was != nil && was.On {
		p.Since = was.Since // what is being waited for goes on
	}
	return nil
}

// tidyPlans forgets what happened long ago, and closes what a restart left open.
func (a *App) tidyPlans(now time.Time) {
	a.DB.Where("started_at < ?", now.AddDate(0, 0, -planKeep)).Delete(&model.PlanRun{})
	a.DB.Model(&model.PlanRun{}).Where("ended_at IS NULL AND until < ?", now.Add(-time.Minute)).Updates(map[string]any{"ended_at": now, "how": "time"})
}
