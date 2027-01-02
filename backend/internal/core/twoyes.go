package core

import (
	"cmp"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// Two yeses: some things are done only after a second person has said yes too. What is asked is kept as it was asked, and is done
// again in the same way, by who asked it: see api/two.go. When there is no second person, one yes is enough: nobody is locked out.

var (
	TwoKinds        = []string{"station", "tracks", "backup", "restore", "admins"}
	TwoStationKinds = []string{"station", "tracks"}
)

const (
	twoLasts   = 24 * time.Hour
	twoMany    = 50                 // tracks
	twoFresh   = 7 * 24 * time.Hour // an account made by who asks is not a second person
	twoKept    = 90 * 24 * time.Hour
	twoWaiting = 50 // for each person who asks
)

type twoDesk struct{ some atomic.Int32 } // whether something waits: 0 not known, 1 no, 2 yes

// TwoRule is what a station wants, or the server with 0.
func (a *App) TwoRule(station uint) model.TwoRule {
	x := model.TwoRule{StationID: station}
	a.DB.Where("station_id = ?", station).Limit(1).Find(&x)
	if x.Kinds == nil {
		x.Kinds = []string{}
	}
	x.Many = cmp.Or(x.Many, twoMany)
	return x
}

// NeedsTwo tells whether a thing takes two yeses, and for the tracks from how many.
func (a *App) NeedsTwo(kind string, station uint) (bool, int) {
	all := a.TwoRule(0)
	if kind == "admins" || kind == "rules" && station == 0 { // who could change the administrators alone could make the second person, or unmake it
		return len(all.Kinds) > 0, 0
	}
	need, many := slices.Contains(all.Kinds, kind), all.Many
	if station > 0 {
		x := a.TwoRule(station)
		if kind == "rules" {
			return len(x.Kinds) > 0, 0
		}
		if slices.Contains(x.Kinds, kind) {
			if !need || x.Many < many {
				many = x.Many
			}
			need = true
		}
	}
	return need, many
}

// Allowed tells whether somebody has the permission of an address.
func Allowed(u *model.User, access string, station uint) bool {
	switch kind, action, _ := strings.Cut(access, ":"); kind {
	case "global":
		return CanGlobal(u, action)
	case "station":
		return CanStation(u, station, action)
	case "super":
		return IsSuper(u)
	}
	return false
}

// second tells whether u is one of those who can say the second yes.
func second(u *model.User, x *model.TwoAsk) bool {
	if u.ID == x.UserID {
		return false
	}
	return IsSuper(u) || x.Kind != "admins" && x.Kind != "restore" && !(x.Kind == "rules" && x.StationID == 0) && Allowed(u, x.Access, x.StationID)
}

// MaySecond tells why somebody cannot say the second yes.
func (a *App) MaySecond(u *model.User, x *model.TwoAsk) error {
	switch {
	case u.ID == x.UserID:
		return i18n.Err("somebody_else_has_to_say_yes")
	case !second(u, x):
		return i18n.Err("you_dont_have_permission_to_do")
	case a.puppet(u, x.UserID):
		return i18n.Err("who_asks_changed_your_account_days_ago")
	}
	return nil
}

// puppet tells whether an account was made, or changed, in the last days by who asks, or by an account that they made.
func (a *App) puppet(u *model.User, by uint) bool {
	for range 10 {
		if u.SetBy == 0 || u.SetAt == nil || time.Since(*u.SetAt) > twoFresh {
			return false
		}
		if u.SetBy == by {
			return true
		}
		var who model.User
		if a.DB.Select("id", "set_by", "set_at").Limit(1).Find(&who, u.SetBy).RowsAffected == 0 {
			return true // whoever did it is gone: nobody can tell
		}
		u = &who
	}
	return true
}

// Seconds are the people who could say the second yes. Ready: only those who can already.
func (a *App) Seconds(x *model.TwoAsk, ready bool) []model.User {
	var us []model.User
	a.DB.Omit("Panel").Preload("Roles.Permissions").Order("id").Find(&us)
	return slices.DeleteFunc(us, func(u model.User) bool { return !second(&u, x) || ready && a.MaySecond(&u, x) != nil })
}

func (a *App) twoPage(x *model.TwoAsk) string {
	var st model.Station
	if x.StationID > 0 && a.DB.Select("uuid").Limit(1).Find(&st, x.StationID).RowsAffected == 1 {
		return "/station/" + st.UUID + "/two-yeses"
	}
	return "/system/two-yeses"
}

// AskTwo keeps what somebody asked, and tells the others.
func (a *App) AskTwo(x *model.TwoAsk) error {
	var was model.TwoAsk
	if a.DB.Where("user_id = ? AND result = '' AND expires_at > now() AND method = ? AND path = ? AND what = ?", x.UserID, x.Method, x.Path, x.What).Limit(1).Find(&was).RowsAffected == 1 {
		r := a.DB.Model(&model.TwoAsk{}).Where("id = ? AND result = '' AND expires_at > now()", was.ID).Select("station_id", "kind", "access", "body", "user_name").Updates(x)
		if r.Error != nil || r.RowsAffected == 1 {
			x.ID, x.CreatedAt, x.ExpiresAt = was.ID, was.CreatedAt, was.ExpiresAt
			return r.Error
		} // somebody has answered in the meantime, and that answer stands: this is another request
	}
	var n int64
	if a.DB.Model(&model.TwoAsk{}).Where("user_id = ? AND result = '' AND expires_at > now()", x.UserID).Count(&n); n >= twoWaiting {
		return i18n.Err("too_many_things_wait_for_a_yes")
	}
	x.CreatedAt = time.Now()
	x.ExpiresAt = x.CreatedAt.Add(twoLasts)
	if err := a.DB.Create(x).Error; err != nil {
		return err
	}
	a.two.some.Store(2)
	a.tellWho(func(u *model.User) bool { return second(u, x) }, i18n.Note("name_asks_for_your_yes", "name", x.UserName, "what", x.What, "time", a.doorTime(x.ExpiresAt)), a.twoPage(x))
	return nil
}

// TakeTwo closes a request: only the first answer counts.
func (a *App) TakeTwo(x *model.TwoAsk, by *model.User, result string) bool {
	now := time.Now()
	x.Result, x.DoneAt, x.SecondID, x.SecondName = result, &now, by.ID, cmp.Or(by.Name, by.Email)
	ok := a.DB.Model(&model.TwoAsk{}).Where("id = ? AND result = '' AND expires_at > ?", x.ID, now).
		Updates(map[string]any{"result": result, "done_at": now, "second_id": x.SecondID, "second_name": x.SecondName, "body": ""}).RowsAffected == 1
	a.two.some.Store(0)
	return ok
}

// ToldTwo tells who asked how it went.
func (a *App) ToldTwo(x *model.TwoAsk) {
	id := map[string]string{"yes": i18n.Key("name_said_yes_to"), "no": i18n.Key("name_said_no_to_this"), "error": i18n.Key("name_said_yes_but_it_failed")}[x.Result]
	a.tellWho(func(u *model.User) bool { return u.ID == x.UserID && u.ID != x.SecondID }, i18n.Note(id, "name", x.SecondName, "what", x.What, "error", x.Error), a.twoPage(x))
}

// LateTwo closes what nobody answered in time.
func (a *App) LateTwo() {
	var l []model.TwoAsk
	a.DB.Omit("Body").Where("result = '' AND expires_at <= now()").Find(&l)
	for i := range l {
		x := &l[i]
		if a.DB.Model(&model.TwoAsk{}).Where("id = ? AND result = ''", x.ID).Updates(map[string]any{"result": "late", "done_at": x.ExpiresAt, "body": ""}).RowsAffected == 1 {
			a.Audit(nil, "expire", "two_yeses", utoa(x.ID), x.What, x.StationID, nil)
		}
	}
	a.two.some.Store(0)
}

// WaitingTwo counts what waits for the yes of somebody, by station. It costs nothing when there is nothing.
func (a *App) WaitingTwo(u *model.User) map[uint]int {
	n := map[uint]int{}
	if a.two.some.Load() == 1 {
		return n
	}
	var l []model.TwoAsk
	if a.DB.Omit("Body").Where("result = '' AND expires_at > now()").Find(&l).Error != nil {
		return n
	}
	a.two.some.Store(int32(1 + min(len(l), 1)))
	for i := range l {
		if a.MaySecond(u, &l[i]) == nil {
			n[l[i].StationID]++
		}
	}
	return n
}

// tendTwo runs at night.
func (a *App) tendTwo() {
	a.LateTwo()
	a.DB.Where("done_at < ?", time.Now().Add(-twoKept)).Delete(&model.TwoAsk{})
}

// OneYes turns the two yeses off: it is for the command line, when the second person is not there any more.
func (a *App) OneYes() error {
	if err := a.DB.Where("true").Delete(&model.TwoRule{}).Error; err != nil {
		return err
	}
	a.Audit(nil, "action", "two_yeses", "", i18n.Note("turned_off_from_the_command_line"), 0, nil)
	return nil
}
