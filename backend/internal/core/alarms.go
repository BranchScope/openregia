package core

import (
	"log/slog"
	"slices"
	"sync"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

const MaxAlarms = 5 // for each browser and station

// NextRing is when an alarm rings next, after a moment.
func NextRing(l *model.Alarm, after time.Time) time.Time {
	loc, err := time.LoadLocation(l.Timezone)
	if err != nil {
		loc = time.UTC
	}
	after = after.In(loc)
	for i := range 8 {
		t := time.Date(after.Year(), after.Month(), after.Day()+i, l.Clock/100, l.Clock%100, 0, 0, loc)
		if t.After(after) && (len(l.Days) == 0 || slices.Contains(l.Days, (int(t.Weekday())+6)%7+1)) {
			return t
		}
	}
	return time.Time{}
}

// ring wakes people up. It runs every minute. A phone does not let a page make noise by itself: the alarm is an alert
// that opens the radio.
func (a *App) ring() {
	var l []model.Alarm
	a.DB.Find(&l)
	if len(l) == 0 {
		return
	}
	now := time.Now()
	var due []model.Alarm
	for _, x := range l {
		since := now.Add(-3 * time.Minute) // a minute may be late, for example during an update
		if x.Rang != nil && x.Rang.After(since) {
			since = *x.Rang
		}
		if x.CreatedAt.After(since) {
			since = x.CreatedAt
		}
		if at := NextRing(&x, since); !at.IsZero() && !at.After(now) {
			due = append(due, x)
		}
	}
	var wg sync.WaitGroup
	room := make(chan struct{}, 16)
	for i := range due {
		x := &due[i]
		st := a.Engine(x.StationID).Station()
		if !st.EnablePublicPage {
			continue
		}
		room <- struct{}{}
		wg.Go(func() {
			defer func() { <-room }()
			a.DB.Model(x).Update("rang", now)
			gone, err := a.sendPush(&model.PushSub{Endpoint: x.Endpoint, Key: x.Key, Auth: x.Auth}, PushMessage{Title: "⏰ " + st.Name, Body: i18n.T(x.Locale, "good_morning_touch_to_listen"), Icon: "/api/public/" + st.ShortName + "/art/default.jpg", URL: "/" + st.ShortName + "?wake=1", Tag: "alarm-" + utoa(st.ID), Alarm: true})
			if gone || len(x.Days) == 0 && err == nil { // once is once
				a.DB.Delete(x)
			} else if err != nil {
				slog.Warn("alarm not delivered", "station", x.StationID, "error", err)
			}
		})
	}
	wg.Wait()
}
