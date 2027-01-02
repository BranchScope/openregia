package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"gorm.io/gorm"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// Who comes in for a time: a role of somebody, a DJ, an API key. The end counts by itself, because whoever reads a user reads
// only the roles of that moment (see model.User.AfterFind). What is here is the rest: to sign out who has nothing left, to close
// the pages that are open, to let a live show end, and to tell it the day before. When nobody has an end, nothing of this runs.

const (
	doorWait  = 20 * time.Second // after a live show: the line may have dropped, and comes back
	doorStart = 90 * time.Second // after this program starts: whoever was live is coming back
	doorTell  = 24 * time.Hour
)

// Covers tells whether u already has every permission of the given roles: only then can u assign them or edit someone who has them.
func Covers(u *model.User, roles []model.Role) bool {
	if IsSuper(u) {
		return true
	}
	for _, r := range roles {
		if r.IsSuper {
			return false
		}
		for _, g := range r.Global {
			if !CanGlobal(u, g) {
				return false
			}
		}
		for _, p := range r.Permissions {
			for _, a := range p.Actions {
				if !CanStation(u, p.StationID, a) {
					return false
				}
			}
		}
	}
	return true
}

// CoversFor is Covers for as long as the roles are given: who has an end cannot give what outlasts it, or touch who stays longer.
func CoversFor(u *model.User, roles []model.Role, times map[uint]model.Stay) bool {
	for _, r := range roles {
		if !Covers(u.Lasts(times[r.ID].Until), []model.Role{r}) {
			return false
		}
	}
	return true
}

// RoleEnd is when the last of who has a role stops having it. Nil: never.
func RoleEnd(db *gorm.DB, role uint) (until *time.Time, held bool) {
	var us []model.User
	db.Select("id", "access").Where("id IN (SELECT user_id FROM user_roles WHERE role_id = ?)", role).Find(&us)
	for _, u := range us {
		end := u.Access[role].Until
		if end == nil {
			return nil, true
		}
		if until == nil || end.After(*until) {
			until = end
		}
	}
	return until, len(us) > 0
}

// Barred tells why somebody cannot come in now: all they had has ended, or has not begun. Who never had a role comes in, and sees nothing.
func (a *App) Barred(u *model.User) error {
	if len(u.Access) == 0 || len(u.Roles) > 0 || len(u.Given) == 0 {
		return nil
	}
	var next, last time.Time
	now := time.Now()
	for _, r := range u.Given {
		switch s := u.Access[r.ID]; {
		case s.Early(now) && (next.IsZero() || s.From.Before(next)):
			next = *s.From
		case s.Over(now) && s.Until.After(last):
			last = *s.Until
		}
	}
	if !next.IsZero() {
		return i18n.Err("your_access_begins_at", "time", a.doorTime(next))
	}
	return i18n.Err("your_access_ended_at", "time", a.doorTime(last))
}

// doorTime is read in the time of the main station: a server has no place of its own.
func (a *App) doorTime(at time.Time) string {
	loc := time.Local
	if m := a.MainStation(); m != nil {
		loc = a.Engine(m.ID).Loc()
	} else if l := a.Engines(); len(l) > 0 {
		loc = l[0].Loc()
	}
	return dayAndTime(at.In(loc))
}

func dayAndTime(t time.Time) string {
	return i18n.Note("day_at_time", "day", i18n.Note(dayNames[t.Month()-1], "day", t.Day()), "time", i18n.Clock(t))
}

// onAir tells whether a DJ is live right now, or was a moment ago and may be coming back.
func (a *App) onAir(e *Engine, dj uint) bool {
	if l := e.Live(); l != nil {
		return l.StreamerID == dj
	}
	var s model.LiveSession
	a.DB.Select("id", "ended_at").Where("streamer_id = ?", dj).Order("started_at DESC").Limit(1).Find(&s)
	if s.EndedAt == nil {
		return s.ID > 0 && time.Since(a.Started) < doorStart
	}
	return time.Since(*s.EndedAt) < doorWait
}

// djNow tells whether the door of a DJ is open. Who is live stays until the end of the show.
func (a *App) djNow(e *Engine, s *model.Streamer) error {
	switch now := time.Now(); {
	case s.Span().Early(now):
		return i18n.Err("your_access_begins_at", "time", dayAndTime(s.StartsAt.In(e.Loc())))
	case s.Span().Over(now) && !a.onAir(e, s.ID):
		return i18n.Err("your_access_ended_at", "time", dayAndTime(s.EndsAt.In(e.Loc())))
	}
	return nil
}

// what somebody needs to end the show they are in
var onAirActions = []string{"view", "studio", "broadcast", "room"}

// StillOnAir gives back, to who was live when a role ended, what it takes to end the show in that station, and nothing else.
func (a *App) StillOnAir(u *model.User, station uint) {
	now := time.Now()
	var back []model.Role
	for _, r := range u.Given {
		if !u.Access[r.ID].Over(now) {
			continue
		}
		can := []string{"view", "studio"}
		if !r.IsSuper && !slices.Contains(r.Global, "stations") {
			i := slices.IndexFunc(r.Permissions, func(p model.RolePermission) bool { return p.StationID == station })
			if i < 0 {
				continue
			}
			can = slices.DeleteFunc(slices.Clone(r.Permissions[i].Actions), func(x string) bool { return !slices.Contains(onAirActions, x) })
		}
		if slices.Contains(can, "studio") {
			back = append(back, model.Role{ID: r.ID, Name: r.Name, Permissions: []model.RolePermission{{RoleID: r.ID, StationID: station, Actions: can}}})
		}
	}
	if len(back) == 0 {
		return
	}
	var d model.Streamer
	if a.DB.Select("id").Where("station_id = ? AND username = ?", station, "studio-"+utoa(u.ID)).Limit(1).Find(&d).RowsAffected == 1 && a.onAir(a.Engine(station), d.ID) {
		u.Roles = append(u.Roles, back...)
	}
}

// ---------------------------------------------------------------- the pages that are open

type held struct {
	user         uint
	key, session string // one of the two
	cut          context.CancelCauseFunc
}

// ErrDoor is why a connection was closed: what its owner may do has changed.
var ErrDoor = errors.New("what you may do has changed")

type entries struct {
	mu   sync.Mutex
	held map[*held]bool
	was  map[uint]string // the roles that each person had the last time
	wake chan struct{}
}

// Hold gives a connection that stays open an end: the one of whoever opened it.
func (a *App) Hold(ctx context.Context, user uint, key, session string) (context.Context, func()) {
	ctx, cut := context.WithCancelCause(ctx)
	h := &held{user, key, session, cut}
	d := &a.entries
	d.mu.Lock()
	if d.held == nil {
		d.held = map[*held]bool{}
	}
	d.held[h] = true
	d.mu.Unlock()
	return ctx, func() { d.mu.Lock(); delete(d.held, h); d.mu.Unlock(); cut(nil) }
}

// cut closes the open connections of a person but for one session, or those of a key. The pages open them again by
// themselves, if they still may.
func (d *entries) cut(user uint, key, but string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for h := range d.held {
		if key != "" && h.key == key || key == "" && h.user == user && (but == "" || h.session != but) {
			h.cut(ErrDoor)
		}
	}
}

// DoorsChanged looks again at who may come in.
func (a *App) DoorsChanged() {
	select {
	case a.entries.wake <- struct{}{}:
	default:
	}
}

func (a *App) watchDoors() {
	for {
		var next <-chan time.Time
		if wait := a.tendDoors(time.Now()); wait > 0 {
			next = time.After(min(wait, time.Hour)) // the clock of the computer can be moved
		}
		select {
		case <-a.ctx.Done():
			return
		case <-a.entries.wake:
		case <-next:
		}
	}
}

// tendDoors does what is due, and tells how long until the next thing. 0: nobody has an end.
func (a *App) tendDoors(now time.Time) (wait time.Duration) {
	defer caught("doors")
	if a.Passive() {
		return time.Hour
	}
	soon := func(at time.Time) {
		if d := at.Sub(now); d > 0 && (wait == 0 || d < wait) {
			wait = max(d, 50*time.Millisecond)
		}
	}
	coming := func(s model.Stay, told *time.Time) (tell bool) { // it also tells whether the end has to be announced
		if s.From != nil {
			soon(*s.From)
		}
		if s.Until == nil || s.Over(now) {
			return false
		}
		soon(*s.Until)
		if told != nil && told.Equal(*s.Until) {
			return false
		}
		soon(s.Until.Add(-doorTell))
		return s.Until.Sub(now) <= doorTell
	}
	var us []model.User
	a.DB.Omit("Panel").Preload("Roles.Permissions").Where("access IS NOT NULL AND access <> '{}'::jsonb").Order("id").Find(&us)
	for i := range us {
		u := &us[i]
		told, tell := maps.Clone(u.AccessTold), time.Time{}
		for _, r := range u.Given {
			s, ok := u.Access[r.ID]
			if !ok {
				continue
			}
			var was *time.Time
			if x, ok := told[r.ID]; ok {
				was = &x
			}
			if coming(s, was) {
				if told == nil {
					told = map[uint]time.Time{}
				}
				told[r.ID] = *s.Until
				if tell.IsZero() || s.Until.Before(tell) {
					tell = *s.Until
				}
			}
		}
		if !tell.IsZero() && a.DB.Model(&model.User{ID: u.ID}).Select("AccessTold").Updates(&model.User{AccessTold: told}).Error == nil {
			a.tellEnd(u, tell)
		}
		if a.closeDoor(u) && (wait == 0 || wait > 3*time.Second) {
			wait = 3 * time.Second // they are live: the door closes when they end
		}
	}
	var ks []model.ApiKey
	a.DB.Where("starts_at IS NOT NULL OR ends_at IS NOT NULL").Find(&ks)
	for i := range ks {
		k := &ks[i]
		s := model.Stay{From: k.StartsAt, Until: k.EndsAt}
		if coming(s, k.EndsTold) && a.DB.Model(&model.ApiKey{}).Where("id = ?", k.ID).Update("ends_told", *k.EndsAt).Error == nil {
			a.tellUser(k.UserID, func(lang string) string {
				return "🔑 " + i18n.T(lang, "the_key_name_ends_at", "name", k.Comment, "time", a.doorTime(*k.EndsAt))
			})
		}
		if s.Over(now) {
			a.entries.cut(0, k.ID, "")
		}
	}
	var djs []model.Streamer
	a.DB.Where("ends_at > ?", now).Find(&djs)
	for i := range djs {
		d := &djs[i]
		if coming(model.Stay{Until: d.EndsAt}, d.EndsTold) && a.DB.Model(&model.Streamer{}).Where("id = ?", d.ID).UpdateColumn("ends_told", *d.EndsAt).Error == nil {
			e := a.Engine(d.StationID)
			a.Tell(d.StationID, "streamers", func(lang string) string {
				return "🔑 " + e.Station().Name + ": " + i18n.T(lang, "the_access_of_name_ends_at", "name", djName(d), "time", dayAndTime(d.EndsAt.In(e.Loc()))) + "\n\n" + a.URL("/station/"+e.Station().UUID+"/djs")
			})
		}
	}
	return wait
}

// closeDoor signs out who has nothing left, and closes the pages of who has something less, or more. True: they are live, and it waits.
func (a *App) closeDoor(u *model.User) (waits bool) {
	d := &a.entries
	ids := []uint{}
	for _, r := range u.Roles {
		ids = append(ids, r.ID)
	}
	out := len(u.Roles) == 0 && len(u.Given) > 0
	var air model.Session
	if slices.ContainsFunc(u.Given, func(r model.Role) bool { return u.Access[r.ID].Over(time.Now()) }) {
		if a.DB.Where("user_id = ? AND air > 0", u.ID).Order("last_seen DESC").Limit(1).Find(&air); air.Air > 0 {
			n := len(u.Roles)
			if a.StillOnAir(u, air.Air); len(u.Roles) > n {
				waits = true
			} else {
				a.DB.Model(&model.Session{}).Where("id = ?", air.ID).Update("air", 0)
				air.ID = ""
			}
		}
	}
	if out {
		q := a.DB.Where("user_id = ?", u.ID)
		if waits {
			q = q.Where("id <> ?", air.ID)
		}
		if q.Delete(&model.Session{}).RowsAffected > 0 {
			a.ForgetDevices(u.ID, "", air.ID)
		}
	}
	now := fmt.Sprint(ids, waits)
	d.mu.Lock()
	was, known := d.was[u.ID]
	if d.was == nil {
		d.was = map[uint]string{}
	}
	d.was[u.ID] = now
	d.mu.Unlock()
	if known && was != now {
		if !waits {
			air.ID = ""
		}
		d.cut(u.ID, "", air.ID)
	}
	return waits
}

// tellEnd tells a person and who looks after the accounts that an end is near.
func (a *App) tellEnd(u *model.User, at time.Time) {
	a.tellUser(u.ID, func(lang string) string { return "🔑 " + i18n.T(lang, "your_access_ends_at", "time", a.doorTime(at)) })
	name := cmp.Or(u.Name, u.Email)
	a.tellWho(func(x *model.User) bool { return x.ID != u.ID && CanGlobal(x, "users") }, i18n.Note("the_access_of_name_ends_at", "name", name, "time", a.doorTime(at)), "/system/users")
}

func (a *App) tellUser(id uint, text func(lang string) string) {
	a.reach(func(u *model.User) bool { return u.ID == id }, text)
}

// tellWho writes a note to some people, with the address of a page.
func (a *App) tellWho(who func(*model.User) bool, note, page string) {
	a.reach(who, func(lang string) string { return "🔑 " + i18n.Show(lang, note) + "\n\n" + a.URL(page) })
}

// reach writes to some people on their devices, on Telegram, and by mail. It returns at once.
func (a *App) reach(who func(*model.User) bool, text func(lang string) string) {
	a = a.With(a.ctx) // it is no part of the change that made the news
	var us []model.User
	a.DB.Omit("Panel").Preload("Roles.Permissions").Order("id").Find(&us)
	us = slices.DeleteFunc(us, func(u model.User) bool { return !who(&u) })
	lang := a.Settings().Locale
	for i := range us {
		a.TellDevices(TeamNews{Kind: "access", User: us[i].ID, Text: text})
	}
	go func() {
		defer caught("doors")
		if a.TelegramBot().Token != "" {
			var l []chat
			for _, u := range us {
				var cs []model.TelegramChat
				a.DB.Where("user_id = ?", u.ID).Find(&cs)
				for _, c := range cs {
					l = append(l, chat{c, cmp.Or(u.Locale, c.Locale)})
				}
			}
			go a.tellAll(l, text)
		}
		if a.MailReady() {
			for _, u := range us {
				l := cmp.Or(i18n.Match(u.Locale), lang)
				_ = a.SendMail([]string{u.Email}, i18n.T(l, "about_who_comes_in", "name", a.Settings().InstanceName), text(l))
			}
		}
	}()
}

// ---------------------------------------------------------------- administrators

// LastingAdmins counts the administrators that have no end: one must remain, or the server would be left without.
func LastingAdmins(db *gorm.DB) (n int) {
	var us []model.User
	db.Select("id", "access").Preload("Roles", "is_super").Find(&us)
	for i := range us {
		if IsSuper(us[i].Lasts(nil)) {
			n++
		}
	}
	return n
}
