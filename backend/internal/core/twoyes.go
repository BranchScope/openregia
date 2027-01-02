package core

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"gorm.io/gorm"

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
	if kind == "admins" { // who could change the administrators alone could make the second person, or unmake it
		return len(all.Kinds) > 0, 0
	}
	need, many := slices.Contains(all.Kinds, kind), all.Many
	if station > 0 {
		x := a.TwoRule(station)
		if slices.Contains(x.Kinds, kind) {
			if !need || x.Many < many {
				many = x.Many
			}
			need = true
		}
	}
	return need, many
}

// Allowed tells whether somebody has the permission of an address, or all of them when there are more, with a + in between.
func Allowed(u *model.User, access string, station uint) bool {
	if one, more, ok := strings.Cut(access, "+"); ok {
		return Allowed(u, one, station) && Allowed(u, more, station)
	}
	switch kind, action, _ := strings.Cut(access, ":"); kind {
	case "global":
		return CanGlobal(u, action)
	case "station":
		return CanStation(u, station, action)
	case "somewhere": // in a station, whichever it is
		return CanStation(u, 0, action) || slices.ContainsFunc(u.Roles, func(r model.Role) bool {
			return slices.ContainsFunc(r.Permissions, func(p model.RolePermission) bool { return CanStation(u, p.StationID, action) })
		})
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
	return IsSuper(u) || x.Kind != "admins" && x.Kind != "restore" && Allowed(u, x.Access, x.StationID)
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
func (a *App) puppet(u *model.User, by uint) bool { return puppetOf(u, by, accountsIn(a.DB)) }

// accountsIn finds who touched an account last, and when. Nil: there is no such account.
func accountsIn(db *gorm.DB) func(uint) *model.User {
	return func(id uint) *model.User {
		var u model.User
		if db.Select("id", "set_by", "set_at").Limit(1).Find(&u, id).RowsAffected == 0 {
			return nil
		}
		return &u
	}
}

func puppetOf(u *model.User, by uint, find func(uint) *model.User) bool {
	for range 10 {
		if u.SetBy == 0 || u.SetAt == nil || time.Since(*u.SetAt) > twoFresh {
			return false
		}
		if u.SetBy == by {
			return true
		}
		if u = find(u.SetBy); u == nil {
			return true // whoever did it is gone: nobody can tell
		}
	}
	return true
}

// Seconds are the people who could say the second yes. Ready: only those who can already.
func (a *App) Seconds(x *model.TwoAsk, ready bool) []model.User {
	var us []model.User
	a.DB.Omit("Panel").Preload("Roles.Permissions").Order("id").Find(&us)
	return slices.DeleteFunc(us, func(u model.User) bool { return !second(&u, x) || ready && a.MaySecond(&u, x) != nil })
}

// MadeAlone tells whether nobody can say the second yes because who asks took it away from them in the last days: they wait as long
// as for an account that they made. What counts is whether somebody would be there now without what they did, by whatever way: so it
// is read from what the changes keep (see undo.go), going back one change at a time. What a second person agreed to does not count,
// and neither do the permissions of a station that was deleted.
func (a *App) MadeAlone(x *model.TwoAsk) (alone bool, err error) {
	type row struct {
		Tbl      string
		Old, New []byte
		Change   int64
		By       uint
		Agreed   bool
	}
	since := time.Now().Add(-twoFresh).UnixMicro()
	err = a.DB.Transaction(func(tx *gorm.DB) error {
		var rows []row
		c, err := crewNow(tx)
		if err != nil {
			return err
		}
		if err := tx.Raw(`SELECT u.tbl, u.old, u.new, abs(u.change) AS change, coalesce(w.user_id, 0) AS by, coalesce(w.agreed, false) AS agreed FROM openregia_undo u
			LEFT JOIN LATERAL (SELECT l.user_id, l.changes ->> 'second' IS NOT NULL AS agreed FROM audit_logs l WHERE l.change = abs(u.change) ORDER BY l.id LIMIT 1) w ON true
			WHERE (u.change > ? OR u.change < ?) AND u.tbl IN ('users', 'user_roles', 'roles', 'role_permissions')
			AND (u.tbl <> 'role_permissions' OR EXISTS (SELECT 1 FROM stations s WHERE s.id = (coalesce(u.old, u.new) ->> 'station_id')::bigint)) ORDER BY u.id DESC`, since, -since).Scan(&rows).Error; err != nil {
			return err
		}
		left := map[uint]*model.User{} // those whose account was deleted: a real person may leave, and is no puppet for that
		for _, r := range rows {
			if r.Tbl != "users" || len(r.New) > 0 {
				continue
			}
			var u struct {
				ID    uint       `json:"id"`
				SetBy uint       `json:"set_by"`
				SetAt *time.Time `json:"set_at"`
			}
			if err := json.Unmarshal(r.Old, &u); err != nil {
				return err
			}
			left[u.ID] = &model.User{ID: u.ID, SetBy: u.SetBy, SetAt: u.SetAt}
		}
		here := accountsIn(tx)
		find := func(id uint) *model.User { return cmp.Or(here(id), left[id]) }
		theirs := map[uint]bool{0: true, x.UserID: true} // zero: it is not written yet who did it
		for len(rows) > 0 && !alone {
			n := 1
			for n < len(rows) && rows[n].Change == rows[0].Change {
				n++
			}
			by := rows[0].By
			if _, known := theirs[by]; !known {
				who := find(by)
				theirs[by] = who == nil || puppetOf(who, x.UserID, find)
			}
			count := theirs[by] && !rows[0].Agreed
			var after map[uint]bool
			if count {
				if after, err = c.seconds(x); err != nil {
					return err
				}
			}
			for _, r := range rows[:n] {
				if err := c.put(r.Tbl, r.New, r.Old); err != nil {
					return err
				}
			}
			if count {
				before, err := c.seconds(x)
				if err != nil {
					return err
				}
				for id := range before {
					alone = alone || !after[id]
				}
			}
			rows = rows[n:]
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return alone, err
}

// crew is who may do what, as rows of the database: by table and key.
type crew map[string]map[[2]uint][]byte

func crewNow(db *gorm.DB) (crew, error) {
	var l []undoRow
	if err := db.Raw(`SELECT 'users' AS tbl, jsonb_build_object('id', id, 'access', access) AS new FROM users UNION ALL SELECT 'user_roles', to_jsonb(t) FROM user_roles t
		UNION ALL SELECT 'roles', to_jsonb(t) FROM roles t UNION ALL SELECT 'role_permissions', to_jsonb(t) FROM role_permissions t`).Scan(&l).Error; err != nil {
		return nil, err
	}
	c := crew{"users": {}, "user_roles": {}, "roles": {}, "role_permissions": {}}
	for _, r := range l {
		if err := c.put(r.Tbl, nil, r.New); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// put takes a row away and puts another one in its place. One of the two can be missing.
func (c crew) put(table string, was, now []byte) error {
	if c[table] == nil {
		c[table] = map[[2]uint][]byte{}
	}
	for i, b := range [][]byte{was, now} {
		if len(b) == 0 {
			continue
		}
		var k struct {
			ID     uint `json:"id"`
			UserID uint `json:"user_id"`
			RoleID uint `json:"role_id"`
		}
		if err := json.Unmarshal(b, &k); err != nil {
			return err
		}
		key := [2]uint{k.ID}
		if table == "user_roles" {
			key = [2]uint{k.UserID, k.RoleID}
		}
		if i == 0 {
			delete(c[table], key)
		} else {
			c[table][key] = b
		}
	}
	return nil
}

// standing reads them as people and roles.
func (c crew) standing() (*standing, error) {
	roles := map[uint]*model.Role{}
	for k, b := range c["roles"] {
		roles[k[0]] = &model.Role{}
		if err := json.Unmarshal(b, roles[k[0]]); err != nil {
			return nil, err
		}
	}
	for k, b := range c["role_permissions"] {
		var p struct {
			RoleID uint `json:"role_id"`
			model.RolePermission
		}
		if err := json.Unmarshal(b, &p); err != nil {
			return nil, err
		}
		p.RolePermission.ID = k[0]
		if r := roles[p.RoleID]; r != nil {
			r.Permissions = append(r.Permissions, p.RolePermission)
		}
	}
	people := map[uint]*model.User{}
	for k, b := range c["users"] {
		var u struct{ Access map[uint]model.Stay }
		if err := json.Unmarshal(b, &u); err != nil {
			return nil, err
		}
		people[k[0]] = &model.User{ID: k[0], Access: u.Access}
	}
	for k := range c["user_roles"] {
		if u, r := people[k[0]], roles[k[1]]; u != nil && r != nil {
			u.Roles = append(u.Roles, *r)
		}
	}
	s := &standing{people: map[uint]model.User{}, roles: map[uint]model.Role{}}
	for id, u := range people {
		if err := u.AfterFind(nil); err != nil {
			return nil, err
		}
		s.people[id] = *u
	}
	for id, r := range roles {
		s.roles[id] = *r
	}
	return s, nil
}

// seconds are those who could say the second yes, at this moment.
func (c crew) seconds(x *model.TwoAsk) (map[uint]bool, error) {
	s, err := c.standing()
	if err != nil {
		return nil, err
	}
	can := map[uint]bool{}
	for id, u := range s.people {
		if second(&u, x) {
			can[id] = true
		}
	}
	return can, nil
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
