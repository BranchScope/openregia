package api

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

func (s *Server) changeRoutes() {
	s.handle("GET", "/api/audit", "global:logs", "activity_log", activityLog)
	s.handle("GET", station+"/activity", "station:logs", "activity_log", activityLog)
	s.handle("POST", "/api/changes/{change}/undo", "user", "put_a_change_back", putBack)
	s.handle("POST", "/api/storage/{id}/bin/empty", "global:storage", "empty_the_bin", emptyBin)
}

func emptyBin(c *Ctx) error {
	var l model.StorageLocation
	if err := c.DB.Select("id", "name").First(&l, c.ID("id")).Error; err != nil {
		return err
	}
	st := uint(0)
	var users []uint // a station that wants two yeses for its tracks wants them here too
	c.DB.Model(&model.Station{}).Where("media_storage_id = ?", l.ID).Order("id").Pluck("id", &users)
	for _, id := range users {
		if need, _ := c.App.NeedsTwo("tracks", id); need {
			st = id
			break
		}
	}
	if err := c.two("tracks", st, i18n.Note("empty_for_good_the_bin_of_name", "name", l.Name)); err != nil {
		return err
	}
	return c.JSON(map[string]int{"deleted": c.App.EmptyBin(l.ID, time.Now())})
}

// activityLog is what people did: everywhere, or in a station.
func activityLog(c *Ctx) error {
	q := c.DB.Model(&model.AuditLog{})
	if c.Station != nil {
		q = q.Where("station_id = ?", c.Station.ID)
	}
	if v := c.Q("q"); v != "" {
		l := "%" + strings.ToLower(v) + "%"
		q = q.Where("lower(user_name) LIKE ? OR lower(target) LIKE ? OR lower(class) LIKE ?", l, l, l)
	}
	var total int64
	q.Count(&total)
	out := []model.AuditLog{}
	q.Order("id DESC").Limit(c.QInt("limit", 50, 200)).Offset(c.QInt("offset", 0, 1<<30)).Find(&out)
	var ids, can []int64
	for _, x := range out {
		if x.Change > 0 && x.UndoneAt == nil {
			ids = append(ids, x.Change)
		}
	}
	if len(ids) > 0 {
		c.DB.Raw("SELECT DISTINCT change FROM openregia_undo WHERE change IN ?", ids).Scan(&can)
	}
	kept := map[int64]bool{}
	for _, n := range can {
		kept[n] = true
	}
	roles, beyond, err := c.App.BeyondSome(can, c.User)
	if err != nil {
		return err
	}
	for i := range out {
		x := &out[i]
		if x.Class == i18n.Note("broadcast") { // up to 1.4 these were written without a mark
			x.Target = i18n.Note(x.Target)
		}
		x.CanUndo = kept[x.Change] && x.UndoneAt == nil && mayUndo(c, x) && !beyond[x.Change] && (!roles[x.Change] || mayUndoRoles(c, x))
	}
	return c.JSON(map[string]any{"total": total, "rows": out})
}

// mayUndo tells whether somebody could make that change today: to put it back takes the same permission. The changes of others
// take that of seeing them too.
func mayUndo(c *Ctx, x *model.AuditLog) bool {
	kind, action, _ := strings.Cut(x.Access, ":")
	ok := false
	switch kind {
	case "user":
		ok = x.UserID == c.User.ID
	case "global":
		ok = core.CanGlobal(c.User, action)
	case "station":
		ok = core.CanStation(c.User, x.StationID, action)
	case "super":
		ok = core.IsSuper(c.User)
	}
	return ok && (x.UserID == c.User.ID || core.CanGlobal(c.User, "logs") || x.StationID > 0 && core.CanStation(c.User, x.StationID, "logs"))
}

// mayUndoRoles is for a change about who may do what: of others, or by who comes in for a time and could stay, it takes an
// administrator.
func mayUndoRoles(c *Ctx, x *model.AuditLog) bool {
	return core.IsSuper(c.User.Lasts(nil)) || x.UserID == c.User.ID && len(c.User.Access) == 0
}

// undoDoors: to put a change back can delete a station or many tracks, or give somebody back what was taken away. It takes what
// doing the same thing by hand would take.
func undoDoors(c *Ctx, x *model.AuditLog) error {
	t := c.App.Touched(x.Change)
	if t.Roles && !mayUndoRoles(c, x) {
		return errDenied
	}
	if t.Roles && !core.IsSuper(c.User.Lasts(nil)) { // before asking anybody for a second yes
		if err := c.App.MayUndo(x.Change, c.User); err != nil {
			return beyond(err)
		}
	}
	what := i18n.Note("put_back_what_name_did_what", "name", x.UserName, "what", x.Target)
	switch {
	case t.Doors:
		return c.two("admins", 0, what)
	case t.Stations > 0:
		return c.two("station", 0, what)
	case t.Tracks > 0:
		return c.twoTracks(x.StationID, t.Tracks, what)
	}
	return nil
}

func beyond(err error) error {
	if errors.Is(err, core.ErrBeyond) {
		return errDenied
	}
	return err
}

func putBack(c *Ctx) error {
	var in struct {
		Force bool `json:"force"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	var l []model.AuditLog
	if err := c.DB.Where("change > 0 AND change = ?", c.R.PathValue("change")).Order("id").Find(&l).Error; err != nil || len(l) == 0 {
		return gorm.ErrRecordNotFound
	}
	for i := range l {
		if !mayUndo(c, &l[i]) {
			return errDenied
		}
	}
	first := l[0]
	if err := undoDoors(c, &first); err != nil {
		return err
	}
	c.change.Access = first.Access // to go back again takes the same
	r, err := c.App.Undo(first.Change, in.Force, c.User)
	if err != nil {
		return beyond(err)
	}
	if len(r.Changed) == 0 {
		c.App.Audit(c.User, "undo", "", first.TargetID, first.Target, first.StationID, map[string]any{"undone": first.ID})
		c.App.DB.Model(&model.AuditLog{}).Where("change = ?", c.change.ID).Update("class", first.Class)
	}
	return c.JSON(r)
}
