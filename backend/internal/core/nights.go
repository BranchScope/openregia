package core

import (
	"cmp"
	"database/sql"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// Events: nights, concerts and special shows on the public page. One that goes on air is also in the schedule, and among the
// times of the DJ who is live.

const eventForget = 7 * 24 * time.Hour // after the end who will be there is forgotten, and only how many they were stays

func (a *App) EventArt(id uint) string { return a.Path("art", "event", utoa(id)+".jpg") }

// CheckEvent puts an event in order before it is saved.
func CheckEvent(v *model.Event) error {
	v.Title, v.Place, v.Address = short(OneLine(v.Title), 120), short(OneLine(v.Place), 120), short(OneLine(v.Address), 250)
	v.Text = strings.TrimSpace(Clean(v.Text))
	v.StartsAt, v.EndsAt = v.StartsAt.Truncate(time.Minute), v.EndsAt.Truncate(time.Minute)
	v.Remind = max(0, min(v.Remind, 7*24*60))
	if !v.OnAir {
		v.StreamerID = nil
	}
	long := v.EndsAt.Sub(v.StartsAt)
	switch {
	case v.Title == "":
		return i18n.Err("give_the_event_a_title")
	case len([]rune(v.Text)) > 5000:
		return i18n.Err("the_text_is_too_long")
	case v.StartsAt.Year() < 2000 || v.StartsAt.Year() > 2100:
		return i18n.Err("when_does_the_event_start")
	case long <= 0:
		return i18n.Err("the_event_ends_before_it_starts")
	case long > 31*24*time.Hour:
		return i18n.Err("an_event_lasts_at_most_a_month")
	case v.OnAir && long >= 24*time.Hour:
		return i18n.Err("on_air_an_event_lasts_less_than_a_day")
	}
	if v.RemindAt().After(time.Now()) { // moved to another day: there is time again
		v.RemindedAt = nil
	}
	return nil
}

// EventSlot gives the DJ of an event its time in the schedule, and takes back the one it had.
func EventSlot(tx *gorm.DB, v *model.Event, loc *time.Location) error {
	if err := tx.Where("event_id = ?", v.ID).Delete(&model.ScheduleItem{}).Error; err != nil || !v.OnAir || v.StreamerID == nil || v.Canceled || !v.IsEnabled {
		return err
	}
	return tx.Create(slotOf(v, loc)).Error
}

// MoveEventSlots writes again the times of the DJs of the events that are still to come: they follow the clock of the station,
// which has changed, and an event begins at the same instant as before.
func (a *App) MoveEventSlots(station uint) {
	var l []model.Event
	a.DB.Where("station_id = ? AND streamer_id IS NOT NULL AND ends_at > ?", station, time.Now()).Find(&l)
	for i := range l {
		if err := a.DB.Transaction(func(tx *gorm.DB) error { return EventSlot(tx, &l[i], a.Engine(station).Loc()) }); err != nil {
			slog.Error("the time of a DJ did not follow the new time zone", "event", l[i].ID, "err", err)
		}
	}
}

func slotOf(v *model.Event, loc *time.Location) *model.ScheduleItem {
	from, to := v.StartsAt.In(loc), v.EndsAt.In(loc)
	day := from.Format("2006-01-02")
	return &model.ScheduleItem{EventID: &v.ID, StreamerID: v.StreamerID, StartTime: from.Hour()*100 + from.Minute(), EndTime: to.Hour()*100 + to.Minute(), StartDate: day, EndDate: day, Days: []int{}}
}

// Goes notes that somebody will be there, or that they will not. Who has no key gets one.
func (a *App) Goes(v *model.Event, key string, on bool) (string, error) {
	if !on {
		return key, a.DB.Where("event_id = ? AND key_hash = ?", v.ID, HashToken(key)).Delete(&model.EventGoing{}).Error
	}
	if len(key) < 20 || len(key) > 64 {
		key = Token(18)
	}
	return key, a.DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.EventGoing{EventID: v.ID, KeyHash: HashToken(key), CreatedAt: time.Now()}).Error
}

// CountGoing fills in how many people will be at each event.
func (a *App) CountGoing(l []*model.Event) {
	var ids []uint
	for _, v := range l {
		ids = append(ids, v.ID)
	}
	var rows []struct {
		EventID uint
		N       int64
	}
	a.DB.Model(&model.EventGoing{}).Select("event_id, count(*) AS n").Where("event_id IN ?", append(ids, 0)).Group("event_id").Scan(&rows)
	n := map[uint]int64{}
	for _, r := range rows {
		n[r.EventID] = r.N
	}
	for _, v := range l {
		v.Going = v.Went + n[v.ID]
	}
}

// EventsChanged makes the next minute look at the reminders again.
func (a *App) EventsChanged() { a.remindAt.Store(0) }

// alertEvents sends the reminders. It runs every minute, and looks at the database only when there is one to send, or once an hour.
func (a *App) alertEvents() {
	now := time.Now()
	if a.remindAt.Load() > now.Unix() {
		return
	}
	next := now.Add(time.Hour)
	hour := next.Unix()
	a.remindAt.Store(hour) // before looking: who changes an event meanwhile puts it back to zero
	var l []model.Event
	if a.DB.Where("reminded_at IS NULL").Find(&l).Error != nil {
		a.EventsChanged()
		return
	}
	for i := range l {
		v := &l[i]
		if at := v.RemindAt(); at.After(now) {
			if at.Before(next) {
				next = at
			}
			continue
		}
		if r := a.DB.Model(v).Where("reminded_at IS NULL").Update("reminded_at", now); r.Error != nil || r.RowsAffected == 0 {
			continue
		}
		st := a.Engine(v.StationID).Station()
		if v.Remind > 0 && v.IsEnabled && !v.Canceled && v.StartsAt.After(now) && st.EnablePublicPage {
			go a.tellEvent(&st, v, func(lang string) string { return EventLine(v, lang, a.Engine(st.ID).Loc(), now) })
		}
	}
	a.remindAt.CompareAndSwap(hour, next.Unix())
}

// EventLine is when and where, in a few words: "Tomorrow, 9:00 PM, Blue Room". Without now it says the date.
func EventLine(v *model.Event, lang string, loc *time.Location, now time.Time) string {
	from, today := v.StartsAt.In(loc), now.In(loc)
	day := i18n.Note(weekdays[from.Weekday()])
	if from.After(today.AddDate(0, 0, 6)) {
		day = from.Format("2006-01-02")
	}
	switch from.Format("2006-01-02") {
	case today.Format("2006-01-02"):
		day = i18n.Note("today")
	case today.AddDate(0, 0, 1).Format("2006-01-02"):
		day = i18n.Note("tomorrow")
	}
	when := i18n.T(lang, "day_at_time", "day", day, "time", i18n.Clock(from))
	if v.Place == "" {
		return when
	}
	return when + ", " + v.Place
}

func (a *App) tellEvent(st *model.Station, v *model.Event, body func(lang string) string) {
	defer caught("nights")
	id := utoa(v.ID)
	a.tell(st.ID, followsEvent, v.ID, func(lang string) PushMessage {
		return PushMessage{Title: v.Title, Body: body(lang), Icon: "/api/public/" + st.ShortName + "/agenda/" + id + "/art.jpg", URL: "/" + st.ShortName + "/event/" + id, Tag: "event-" + id, Life: max(30*time.Minute, time.Until(v.StartsAt))}
	})
}

// EventCanceled tells who had asked for the reminder.
func (a *App) EventCanceled(v *model.Event) {
	if st := a.Engine(v.StationID).Station(); st.EnablePublicPage && v.IsEnabled && v.EndsAt.After(time.Now()) {
		go a.tellEvent(&st, v, func(lang string) string {
			return i18n.T(lang, "canceled_when", "when", EventLine(v, lang, a.Engine(st.ID).Loc(), time.Now()))
		})
	}
}

// EventMoved tells who had asked for the reminder that it has another time or another place, or that it is on again.
func (a *App) EventMoved(v *model.Event) {
	if st := a.Engine(v.StationID).Station(); st.EnablePublicPage && v.IsEnabled && !v.Canceled && v.StartsAt.After(time.Now()) {
		go a.tellEvent(&st, v, func(lang string) string {
			return i18n.T(lang, "changed_now_when", "when", EventLine(v, lang, a.Engine(st.ID).Loc(), time.Now()))
		})
	}
}

// forgetReminders forgets who had asked for the reminder of an event that is over or is not there any more. Until then they
// stay, because it may still be canceled.
func (a *App) forgetReminders() {
	a.DB.Exec(`UPDATE push_subs p SET events = coalesce((SELECT jsonb_agg(e.id ORDER BY e.id) FROM events e WHERE p.events @> to_jsonb(e.id) AND e.ends_at > @now), '[]')
		WHERE EXISTS (SELECT 1 FROM jsonb_array_elements(CASE WHEN jsonb_typeof(p.events) = 'array' THEN p.events ELSE '[]' END) x WHERE NOT EXISTS (SELECT 1 FROM events e WHERE to_jsonb(e.id) = x AND e.ends_at > @now))`, sql.Named("now", time.Now()))
	a.DB.Where(followsNone).Delete(&model.PushSub{})
}

// DeleteEvent removes what an event leaves behind.
func (a *App) DeleteEvent(v *model.Event) {
	a.discardLocal(filepath.Clean(a.EventArt(v.ID)))
	a.forgetReminders()
}

// tendEvents forgets who was at the events that are over, and keeps how many.
func (a *App) tendEvents() {
	a.forgetReminders()
	a.DB.Exec(`WITH gone AS (DELETE FROM event_goings g USING events e WHERE e.id = g.event_id AND e.ends_at < ? RETURNING g.event_id)
		UPDATE events SET went = went + n FROM (SELECT event_id, count(*) AS n FROM gone GROUP BY event_id) x WHERE events.id = x.event_id`, time.Now().Add(-eventForget))
}

// ---------------------------------------------------------------- the file for the calendar

var icsText = strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`, "\r", "")

// EventICS is an event for the calendar of whoever opens it (RFC 5545).
func EventICS(st *model.Station, v *model.Event, page string) []byte {
	stamp := func(t time.Time) string { return t.UTC().Format("20060102T150405Z") }
	status := "CONFIRMED"
	if v.Canceled {
		status = "CANCELLED"
	}
	lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//OpenRegia//Events//EN", "METHOD:PUBLISH", "BEGIN:VEVENT",
		"UID:" + st.UUID + "-" + utoa(v.ID), "DTSTAMP:" + stamp(time.Now()), "DTSTART:" + stamp(v.StartsAt), "DTEND:" + stamp(v.EndsAt), "STATUS:" + status,
		"SUMMARY:" + icsText.Replace(v.Title), "DESCRIPTION:" + icsText.Replace(strings.TrimSpace(v.Text+"\n\n"+page)), "URL:" + page}
	if where := strings.Trim(v.Place+", "+v.Address, ", "); where != "" || v.OnAir {
		lines = append(lines, "LOCATION:"+icsText.Replace(cmp.Or(where, st.Name)))
	}
	out := []byte{}
	for _, l := range append(lines, "END:VEVENT", "END:VCALENDAR") {
		n := 0
		for _, r := range l { // a line has at most 75 bytes: the rest goes on after a space
			if w := len(string(r)); n+w > 75 {
				out, n = append(out, "\r\n "...), 1+w
			} else {
				n += w
			}
			out = append(out, string(r)...)
		}
		out = append(out, "\r\n"...)
	}
	return out
}
