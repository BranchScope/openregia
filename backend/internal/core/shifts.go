package core

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/schedule"
)

// The shifts of the DJs: the times they see in their own calendar, the reminders, and who takes the place of whom.

// Turn is a shift as it will really be.
type Turn struct {
	Start  time.Time `json:"start"`
	End    time.Time `json:"end"`
	DJ     uint      `json:"dj"`
	Name   string    `json:"name"`
	For    string    `json:"for"`    // whose place it is, when it is not theirs
	Owner  uint      `json:"-"`      // and their id
	Asking uint      `json:"asking"` // the request for somebody to take it, still open
	Note   string    `json:"note"`
}

const shiftMinutes = 15 // two starts closer than this are the same shift: times of the week may have been moved a little

func sameShift(a, b time.Time) bool { return a.Sub(b).Abs() < shiftMinutes*time.Minute }

// swaps are the shifts of a station that changed hands, or look for somebody.
func (a *App) swaps(station uint, from time.Time) []model.Shift {
	var l []model.Shift
	a.DB.Where("station_id = ? AND until > ?", station, from).Order("start, id").Find(&l)
	return l
}

// Turns lists the shifts of a DJ, or of everybody with 0, with the changes in place.
func (a *App) Turns(station, dj uint, from, to time.Time) []Turn {
	return a.turnsIn(a.Engine(station).Seasons(), station, dj, from, to)
}

func (a *App) turnsIn(seasons []model.Season, station, dj uint, from, to time.Time) []Turn {
	e := a.Engine(station)
	from, to = from.In(e.Loc()), to.In(e.Loc())
	var djs []model.Streamer
	a.DB.Preload("Schedule").Where("station_id = ? AND is_active", station).Order("id").Find(&djs)
	names := map[uint]string{}
	for i := range djs {
		names[djs[i].ID] = djName(&djs[i])
	}
	swaps := a.swaps(station, from)
	out := []Turn{}
	for i := range djs {
		d := &djs[i]
		for _, s := range DJSlots(d, seasons, from, to) {
			if s.Point {
				continue
			}
			t := Turn{Start: s.Start, End: s.End, DJ: d.ID, Name: names[d.ID]}
			if k := slices.IndexFunc(swaps, func(x model.Shift) bool { return x.StreamerID == d.ID && sameShift(x.Start, s.Start) }); k >= 0 {
				if x := swaps[k]; x.TakenBy != nil && names[*x.TakenBy] != "" {
					t.DJ, t.Name, t.For, t.Owner = *x.TakenBy, names[*x.TakenBy], t.Name, t.DJ
				} else {
					t.Asking, t.Note = x.ID, x.Note
				}
			}
			if dj == 0 || t.DJ == dj {
				out = append(out, t)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Turn) int { return a.Start.Compare(b.Start) })
	return out
}

// OnShift tells whether it is the time of a DJ, counting who took whose place.
func (a *App) OnShift(e *Engine, s *model.Streamer, at time.Time) bool {
	at = at.In(e.Loc())
	swaps := a.swaps(e.id, at.Add(-time.Minute))
	for _, x := range swaps {
		if x.TakenBy != nil && *x.TakenBy == s.ID && !at.Before(x.Start) && at.Before(x.End) {
			return true
		}
	}
	times := s.Schedule
	if w := wornDJ(s, e.Seasons()); w != nil {
		times = w.At(at).Times
	}
	_, o, ok := schedule.Current(times, at)
	return ok && !slices.ContainsFunc(swaps, func(x model.Shift) bool {
		return x.StreamerID == s.ID && x.TakenBy != nil && sameShift(x.Start, o.Start)
	})
}

// AskSwap looks for somebody who can take a shift.
func (a *App) AskSwap(d *model.Streamer, start time.Time, note string) error {
	if start.Before(time.Now()) {
		return i18n.Err("this_shift_has_already_started")
	}
	for _, t := range a.Turns(d.StationID, d.ID, start.Add(-time.Minute), start.Add(time.Minute)) {
		if !sameShift(t.Start, start) || t.For != "" || t.Asking != 0 {
			continue
		}
		x := &model.Shift{StationID: d.StationID, StreamerID: d.ID, Start: t.Start, End: t.End, Note: short(OneLine(note), 200), CreatedAt: time.Now()}
		if err := a.DB.Create(x).Error; err != nil {
			return err
		}
		a.tellShift(x, 0, func(lang, when string) string {
			s := "🔁 " + i18n.T(lang, "name_looks_for_somebody_for_when", "name", djName(d), "when", when)
			if x.Note != "" {
				s += "\n" + x.Note
			}
			return s
		})
		return nil
	}
	return i18n.Err("this_shift_is_not_there_any_more")
}

// TakeShift gives a shift to who offered to do it. Taking one's own back closes the request.
func (a *App) TakeShift(d *model.Streamer, id uint) error {
	var x model.Shift
	if a.DB.Where("station_id = ?", d.StationID).First(&x, id).Error != nil {
		return i18n.Err("this_shift_is_not_there_any_more")
	}
	if x.StreamerID == d.ID {
		if x.TakenBy != nil {
			return i18n.Err("somebody_already_took_this_shift")
		}
		return a.DB.Where("taken_by IS NULL").Delete(&x).Error
	}
	if x.End.Before(time.Now()) {
		return i18n.Err("this_shift_is_not_there_any_more")
	}
	r := a.DB.Model(&model.Shift{}).Where("id = ? AND taken_by IS NULL", x.ID).Update("taken_by", d.ID) // only one of two who press together
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected == 0 {
		return i18n.Err("somebody_already_took_this_shift")
	}
	var who model.Streamer
	a.DB.First(&who, x.StreamerID)
	a.tellShift(&x, d.ID, func(lang, when string) string {
		return "✅ " + i18n.T(lang, "name_takes_the_shift_of_other_when", "name", djName(d), "other", djName(&who), "when", when)
	})
	return nil
}

// tellShift writes to the DJs and to the people of the station.
func (a *App) tellShift(x *model.Shift, but uint, text func(lang, when string) string) {
	loc := a.Engine(x.StationID).Loc()
	say := func(lang string) string { return text(lang, i18n.Clock(x.Start.In(loc))) }
	a.Tell(x.StationID, "streamers", say)
	var l []model.DJChat
	a.DB.Where("station_id = ? AND streamer_id <> ?", x.StationID, but).Find(&l)
	for i := range l {
		c := l[i]
		go a.tellDJ(&c, say(c.Locale))
	}
}

func (a *App) tellDJ(c *model.DJChat, text string) {
	defer caught("shifts")
	b := a.TelegramBot()
	if b.Token == "" {
		return
	}
	if err := a.Telegram(a.ctx, b, "sendMessage", map[string]any{"chat_id": c.ChatID, "text": text}, nil); errors.Is(err, ErrTelegramGone) {
		a.DB.Delete(c)
	}
}

// remindShifts runs every minute.
func (a *App) remindShifts() {
	if a.TelegramBot().Token == "" {
		return
	}
	var stations []uint
	a.DB.Model(&model.DJChat{}).Distinct().Pluck("station_id", &stations)
	for _, id := range stations {
		now := time.Now()
		turns := a.Turns(id, 0, now, now.Add(24*time.Hour))
		var djs []model.Streamer
		a.DB.Where("station_id = ? AND is_active AND remind_minutes > 0", id).Find(&djs)
		for i := range djs {
			d := &djs[i]
			for _, t := range turns {
				if t.DJ != d.ID || t.Start.Before(now) || t.Start.Sub(now) > time.Duration(d.RemindMinutes)*time.Minute || d.RemindedAt != nil && sameShift(*d.RemindedAt, t.Start) {
					continue
				}
				a.DB.Model(d).Update("reminded_at", t.Start)
				var chats []model.DJChat
				a.DB.Where("streamer_id = ?", d.ID).Find(&chats)
				for k := range chats {
					c := chats[k]
					a.tellDJ(&c, "⏰ "+i18n.T(c.Locale, "your_show_on_station_starts_at", "station", a.Engine(id).Station().Name, "time", t.Start.In(a.Engine(id).Loc()).Format("15:04")))
				}
				break
			}
		}
	}
}

// ShiftsKey is the secret part of the address of the calendar of a DJ. A new password makes a new one.
func (a *App) ShiftsKey(d *model.Streamer) string {
	m := hmac.New(sha256.New, []byte(a.Engine(d.StationID).Station().ApiSecret))
	fmt.Fprintf(m, "shifts %d %s", d.ID, d.PasswordHash)
	return hex.EncodeToString(m.Sum(nil))[:40]
}

// ShiftsCalendar is what the calendars of phones and computers read.
func (a *App) ShiftsCalendar(d *model.Streamer) string {
	st := a.Engine(d.StationID).Station()
	esc := strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\n", `\n`)
	var b strings.Builder
	line := func(k, v string) { // no line longer than 75 bytes: the rest goes on the next one, after a space
		s := k + ":" + v
		for n := 73; len(s) > n; {
			i := n
			for i > 0 && s[i]&0xC0 == 0x80 { // not in the middle of a letter
				i--
			}
			b.WriteString(s[:i] + "\r\n ")
			s = s[i:]
		}
		b.WriteString(s + "\r\n")
	}
	line("BEGIN", "VCALENDAR")
	line("VERSION", "2.0")
	line("PRODID", "-//OpenRegia//Shifts//EN")
	line("X-WR-CALNAME", esc.Replace(st.Name))
	line("REFRESH-INTERVAL;VALUE=DURATION", "PT1H")
	line("X-PUBLISHED-TTL", "PT1H")
	const at = "20060102T150405Z"
	for _, t := range a.Turns(st.ID, d.ID, time.Now().AddDate(0, 0, -14), time.Now().AddDate(0, 3, 0)) {
		line("BEGIN", "VEVENT")
		line("UID", fmt.Sprintf("%d-%s@openregia", d.ID, t.Start.UTC().Format(at)))
		line("DTSTAMP", time.Now().UTC().Format(at))
		line("DTSTART", t.Start.UTC().Format(at))
		line("DTEND", t.End.UTC().Format(at))
		line("SUMMARY", esc.Replace(st.Name))
		if t.For != "" {
			line("DESCRIPTION", esc.Replace(a.T("in_place_of_name", "name", t.For)))
		}
		line("END", "VEVENT")
	}
	line("END", "VCALENDAR")
	return b.String()
}
