package core

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// Automations: when something happens, do something. They use what is already there: the messages on Telegram, the
// integrations, the podcasts, the playlists, the live videos.

// AutoWhens are the things that can start one.
var AutoWhens = []string{"live_connect", "live_disconnect", "recording", "listeners", "clock", "show_soon", "silence", "silence_end", "station_online", "station_offline", "request", "message"}

// AutoDos are the things one can do.
var AutoDos = []string{"telegram", "integration", "podcast", "track", "announcement", "live_on", "live_off", "playlist_on", "playlist_off", "wait"}

const MaxSteps = 10

type automations struct {
	mu    sync.Mutex
	busy  map[uint]bool
	clock time.Time     // up to when those that go by the clock have been looked at
	above map[uint]bool // automations on the listeners that are already past their number
}

// automate starts the automations of a station that wait for this.
func (a *App) automate(station uint, trigger string, np *NowPlaying, rec *model.LiveSession) {
	switch trigger {
	case "listener_gained", "listener_lost":
		trigger = "listeners"
	default:
		if !slices.Contains(AutoWhens, trigger) {
			return
		}
	}
	var l []model.Automation
	if a.DB.Where("station_id = ? AND is_enabled AND trigger = ?", station, trigger).Order("id").Find(&l); len(l) == 0 {
		return
	}
	for i := range l {
		x := &l[i]
		if trigger == "listeners" {
			c, _ := a.Hub.Count(station)
			up := c.Total >= max(x.Listeners, 1)
			a.autos.mu.Lock()
			if a.autos.above == nil {
				a.autos.above = map[uint]bool{}
			}
			was, known := a.autos.above[x.ID]
			a.autos.above[x.ID] = up
			a.autos.mu.Unlock()
			if !up || was || !known && c.Total > x.Listeners { // after a restart everybody comes back together
				continue
			}
		}
		go a.runAutomation(*x, trigger, np, rec, false)
	}
}

// runClocks starts, once a minute, those that go by the clock. It looks at all the time since it last did: during an update, or when
// the database is slow, a minute can pass without anybody looking.
func (a *App) runClocks() {
	now := time.Now()
	after := now.Add(-3 * time.Minute)
	if a.autos.clock.After(after) {
		after = a.autos.clock
	}
	var l []model.Automation
	if a.DB.Where("is_enabled AND trigger = 'clock'").Order("id").Find(&l).Error != nil {
		return
	}
	a.autos.clock = now
	for _, x := range l {
		if at := lastClock(&x, now.In(a.Engine(x.StationID).Loc()), after); !at.IsZero() && (x.LastRun == nil || x.LastRun.Before(at)) {
			go a.runAutomation(x, "clock", nil, nil, false)
		}
	}
}

// lastClock is the last time the hour of an automation struck, after a moment and up to now. Zero if it did not.
func lastClock(x *model.Automation, now, after time.Time) time.Time {
	for d := now; ; d = d.AddDate(0, 0, -1) {
		day := time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, d.Location())
		t := strikes(day, x.Clock)
		if !t.After(after) {
			return time.Time{}
		}
		if !t.After(now) && (len(x.Days) == 0 || slices.Contains(x.Days, (int(day.Weekday())+6)%7+1)) {
			return t
		}
	}
}

// strikes is when the clock shows an hour (HHMM) on a day. Once a year the clocks jump over an hour: what was due in it starts as
// they jump. And once a year an hour comes twice: only the first counts.
func strikes(day time.Time, clock int) time.Time {
	t := time.Date(day.Year(), day.Month(), day.Day(), clock/100, clock%100, 0, 0, day.Location())
	from, to := t.ZoneBounds()
	if shown := t.Hour()*100 + t.Minute(); shown > clock {
		return from
	} else if shown < clock {
		return to
	}
	if !from.IsZero() {
		_, before := from.Add(-time.Second).Zone()
		_, since := t.Zone()
		if first := t.Add(time.Duration(since-before) * time.Second); first.Before(from) && first.Hour()*100+first.Minute() == clock {
			return first
		}
	}
	return t
}

// RunAutomation runs one now, to try it.
func (a *App) RunAutomation(x model.Automation) error {
	var rec *model.LiveSession
	if x.When == "recording" {
		var s model.LiveSession
		if a.DB.Where("station_id = ? AND recording_path <> ''", x.StationID).Order("id DESC").First(&s).Error != nil {
			return i18n.Err("there_is_no_recording_to_try_it_with")
		}
		rec = &s
	}
	return a.runAutomation(x, x.When, nil, rec, true)
}

func (a *App) runAutomation(x model.Automation, trigger string, np *NowPlaying, rec *model.LiveSession, trying bool) (err error) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("automation interrupted", "name", x.Name, "err", r)
			err = errors.New("interrupted")
		}
	}()
	a.autos.mu.Lock()
	if a.autos.busy == nil {
		a.autos.busy = map[uint]bool{}
	}
	if a.autos.busy[x.ID] || !trying && x.LastRun != nil && time.Since(*x.LastRun) < max(time.Duration(x.Pause)*time.Minute, 5*time.Second) {
		a.autos.mu.Unlock()
		return i18n.Err("it_is_already_running")
	}
	a.autos.busy[x.ID] = true
	a.autos.mu.Unlock()
	defer func() {
		a.autos.mu.Lock()
		delete(a.autos.busy, x.ID)
		a.autos.mu.Unlock()
	}()
	a.DB.Model(&model.Automation{}).Where("id = ?", x.ID).Update("last_run", time.Now())
	if np == nil {
		np = a.Engine(x.StationID).NowPlaying()
	}
	var wrong []string
	for _, s := range x.Then {
		if e := a.autoStep(&x, &s, trigger, np, rec); e != nil { // the others go on: they may be the ones that matter
			slog.Warn("automation failed", "station", x.StationID, "name", x.Name, "step", s.Do, "err", i18n.Error("en", e))
			wrong = append(wrong, i18n.Pack(e))
			err = e
		}
	}
	a.DB.Model(&model.Automation{}).Where("id = ?", x.ID).Update("last_error", strings.Join(wrong[:min(len(wrong), 1)], ""))
	a.Bus.Publish(x.StationID, "automations", nil, false)
	return err
}

func (a *App) autoStep(x *model.Automation, s *model.AutoStep, trigger string, np *NowPlaying, rec *model.LiveSession) error {
	e := a.Engine(x.StationID)
	ctx, cancel := context.WithTimeout(a.ctx, 3*time.Minute)
	defer cancel()
	switch s.Do {
	case "wait":
		select {
		case <-time.After(time.Duration(max(0, min(s.Wait, 3600))) * time.Second):
		case <-a.ctx.Done():
		}
	case "telegram":
		if a.TelegramBot().Token == "" {
			return i18n.Err("the_remote_control_is_off")
		}
		a.Tell(x.StationID, "view", func(lang string) string { return "⚡ " + Render(lang, s.Text, trigger, np) })
	case "integration":
		var h model.Webhook
		if a.DB.Where("station_id = ?", x.StationID).First(&h, s.ID).Error != nil {
			return i18n.Err("what_it_should_act_on_is_gone")
		}
		t := webhookType(h.Type)
		if t == nil {
			return i18n.Err("what_it_should_act_on_is_gone")
		}
		if s.Text != "" {
			if _, ok := h.Config["message"]; ok {
				c := map[string]string{}
				for k, v := range h.Config {
					c[k] = v
				}
				c["message"], h.Config = s.Text, c
			}
		}
		return a.sendHook(&h, t, trigger, np)
	case "podcast":
		if rec == nil {
			return i18n.Err("there_is_no_recording")
		}
		var p model.Podcast
		if a.DB.Where("station_id = ? AND source = 'manual'", x.StationID).First(&p, s.ID).Error != nil {
			return i18n.Err("what_it_should_act_on_is_gone")
		}
		var fresh model.LiveSession
		if a.DB.Preload("Streamer").First(&fresh, rec.ID).Error != nil || fresh.EpisodeID != nil { // its show did it already
			return nil
		}
		st := e.Station()
		name := p.Title
		if fresh.Streamer != nil {
			name = djName(fresh.Streamer)
		}
		_, err := a.episodeOf(&st, &p, &fresh, name, "")
		return err
	case "track":
		var m model.Media
		if a.DB.Where("storage_id = ?", e.Station().MediaStorageID).First(&m, s.ID).Error != nil {
			return i18n.Err("what_it_should_act_on_is_gone")
		}
		how := "now"
		if s.Next {
			how = "next"
		}
		return e.QueueMedia(&m, how)
	case "announcement":
		var n model.Announcement
		if a.DB.Where("station_id = ?", x.StationID).First(&n, s.ID).Error != nil {
			return i18n.Err("what_it_should_act_on_is_gone")
		}
		return e.PlayAnnouncement(ctx, &n, !s.Next)
	case "live_on", "live_off":
		q := a.DB.Model(&model.LiveVideo{}).Where("station_id = ? AND platform <> 'calls'", x.StationID)
		if s.ID > 0 {
			q = q.Where("id = ?", s.ID)
		}
		r := q.Update("is_enabled", s.Do == "live_on")
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected == 0 {
			return i18n.Err("what_it_should_act_on_is_gone")
		}
		e.SyncVideo()
		a.Bus.Publish(x.StationID, "lives", nil, false)
	case "playlist_on", "playlist_off":
		r := a.DB.Model(&model.Playlist{}).Where("station_id = ? AND id = ?", x.StationID, s.ID).Update("is_enabled", s.Do == "playlist_on")
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected == 0 {
			return i18n.Err("what_it_should_act_on_is_gone")
		}
		e.Reload()
		e.MarkDirty()
	default:
		return i18n.Err("this_step_is_incomplete")
	}
	return nil
}

// CheckAutomation refuses what could never work.
func (a *App) CheckAutomation(x *model.Automation) error {
	if x.Name = strings.TrimSpace(short(OneLine(x.Name), 100)); x.Name == "" {
		return i18n.Err("give_the_automation_a_name")
	}
	if !slices.Contains(AutoWhens, x.When) {
		return i18n.Err("choose_when_it_starts")
	}
	if len(x.Then) == 0 || len(x.Then) > MaxSteps {
		return i18n.Err("add_at_least_one_step")
	}
	if x.Clock < 0 || x.Clock > 2359 || x.Clock%100 > 59 {
		return i18n.Err("this_time_is_not_valid")
	}
	if x.Days == nil {
		x.Days = []int{}
	}
	x.Listeners, x.Pause = max(1, x.Listeners), max(0, min(x.Pause, 60*24*30))
	st := a.Engine(x.StationID).Station()
	for i := range x.Then {
		s := &x.Then[i]
		s.Text = strings.TrimSpace(short(s.Text, 1500))
		s.Wait = max(0, min(s.Wait, 3600))
		var there int64
		is := func(m any, where string, args ...any) {
			a.DB.Model(m).Where(where, args...).Where("id = ?", s.ID).Count(&there)
		}
		switch s.Do {
		case "wait":
			there = int64(s.Wait)
		case "telegram":
			there = int64(len(s.Text))
		case "integration":
			is(&model.Webhook{}, "station_id = ?", x.StationID)
		case "podcast":
			if x.When != "recording" {
				return i18n.Err("a_podcast_needs_a_recording")
			}
			is(&model.Podcast{}, "station_id = ? AND source = 'manual'", x.StationID)
		case "track":
			is(&model.Media{}, "storage_id = ?", st.MediaStorageID)
		case "announcement":
			is(&model.Announcement{}, "station_id = ?", x.StationID)
		case "live_on", "live_off":
			if is(&model.LiveVideo{}, "station_id = ?", x.StationID); s.ID == 0 {
				there = 1
			}
		case "playlist_on", "playlist_off":
			is(&model.Playlist{}, "station_id = ?", x.StationID)
		}
		if there == 0 {
			return i18n.Err("step_n_is_incomplete", "n", i+1)
		}
	}
	return nil
}
