package api

import (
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
	s.handle("POST", "/api/storage/{id}/bin/empty", "global:storage", "empty_the_bin", func(c *Ctx) error {
		return c.JSON(map[string]int{"deleted": s.app.EmptyBin(c.ID("id"), time.Now())})
	})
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
	for i := range out {
		x := &out[i]
		if x.Class == i18n.Note("broadcast") { // up to 1.4 these were written without a mark
			x.Target = i18n.Note(x.Target)
		}
		x.CanUndo = kept[x.Change] && x.UndoneAt == nil && mayUndo(c, x)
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
	c.change.Access = first.Access // to go back again takes the same
	r, err := c.App.Undo(first.Change, in.Force)
	if err != nil {
		return err
	}
	if len(r.Changed) == 0 {
		c.App.Audit(c.User, "undo", "", first.TargetID, first.Target, first.StationID, map[string]any{"undone": first.ID})
		c.App.DB.Model(&model.AuditLog{}).Where("change = ?", c.change.ID).Update("class", first.Class)
	}
	return c.JSON(r)
}
