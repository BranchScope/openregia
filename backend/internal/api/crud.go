package api

import (
	"io"
	"reflect"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// resource generates list, detail, create, update and delete endpoints for an entity of
// the station, with permissions, data checks and activity log.
type resource[T any] struct {
	path, perm, class string
	name              func(*T) string
	query             func(c *Ctx, q *gorm.DB) *gorm.DB
	defaults          func(c *Ctx, v *T)
	check             func(c *Ctx, old, v *T) error
	saved             func(c *Ctx, tx *gorm.DB, old, v *T) error // inside the transaction
	after             func(c *Ctx, old, v *T)                    // old nil = created, v nil = deleted
	leaving           func(c *Ctx, v *T) func()                  // before deleting; returns what to do afterwards
	show              func(c *Ctx, list []*T)
}

func setUint(v any, field string, n uint) {
	if f := reflect.ValueOf(v).Elem().FieldByName(field); f.IsValid() {
		f.SetUint(uint64(n))
	}
}
func getID(v any) uint { return uint(reflect.ValueOf(v).Elem().FieldByName("ID").Uint()) }

func register[T any](s *Server, r resource[T]) {
	base := "/api/stations/{station}/" + r.path
	q := func(c *Ctx) *gorm.DB {
		d := c.DB.Where("station_id = ?", c.Station.ID)
		if r.query != nil {
			d = r.query(c, d)
		}
		return d
	}
	find := func(c *Ctx) (*T, error) {
		var v T
		if err := q(c).First(&v, c.ID("id")).Error; err != nil {
			return nil, err
		}
		return &v, nil
	}
	s.handle("GET", base, "station:view", i18n.Note("list_item", "item", i18n.Note(r.class)), func(c *Ctx) error {
		out := []*T{}
		if err := q(c).Order("id").Find(&out).Error; err != nil {
			return err
		}
		if r.show != nil {
			r.show(c, out)
		}
		return c.JSON(out)
	})
	s.handle("GET", base+"/{id}", "station:view", i18n.Note("details_item", "item", i18n.Note(r.class)), func(c *Ctx) error {
		v, err := find(c)
		if err != nil {
			return err
		}
		if r.show != nil {
			r.show(c, []*T{v})
		}
		return c.JSON(v)
	})
	save := func(c *Ctx, old, v *T) error {
		if r.check != nil {
			if err := r.check(c, old, v); err != nil {
				return err
			}
		}
		return c.DB.Transaction(func(tx *gorm.DB) error {
			if err := tx.Omit(clause.Associations).Save(v).Error; err != nil {
				return err
			}
			if r.saved != nil {
				return r.saved(c, tx, old, v)
			}
			return nil
		})
	}
	s.handle("POST", base, "station:"+r.perm, i18n.Note("create_item", "item", i18n.Note(r.class)), func(c *Ctx) error {
		b, err := io.ReadAll(io.LimitReader(c.R.Body, 8<<20))
		if err != nil {
			return err
		}
		v := new(T)
		if r.defaults != nil {
			r.defaults(c, v)
		}
		if err := patch(v, b); err != nil {
			return err
		}
		setUint(v, "StationID", c.Station.ID)
		if err := save(c, nil, v); err != nil {
			return err
		}
		c.Audit("create", r.class, getID(v), r.name(v), nil)
		if r.after != nil {
			r.after(c, nil, v)
		}
		if r.show != nil {
			r.show(c, []*T{v})
		}
		c.W.WriteHeader(201)
		return c.JSON(v)
	})
	s.handle("PUT", base+"/{id}", "station:"+r.perm, i18n.Note("edit_item", "item", i18n.Note(r.class)), func(c *Ctx) error {
		v, err := find(c)
		if err != nil {
			return err
		}
		b, err := io.ReadAll(io.LimitReader(c.R.Body, 8<<20))
		if err != nil {
			return err
		}
		old := *v
		before := toMap(v)
		if err := patch(v, b); err != nil {
			return err
		}
		if err := save(c, &old, v); err != nil {
			return err
		}
		c.Audit("update", r.class, getID(v), r.name(v), diff(before, toMap(v)))
		if r.after != nil {
			r.after(c, &old, v)
		}
		if r.show != nil {
			r.show(c, []*T{v})
		}
		return c.JSON(v)
	})
	s.handle("DELETE", base+"/{id}", "station:"+r.perm, i18n.Note("delete_item", "item", i18n.Note(r.class)), func(c *Ctx) error {
		v, err := find(c)
		if err != nil {
			return err
		}
		then := func() {}
		if r.leaving != nil {
			then = r.leaving(c, v)
		}
		if err := c.DB.Delete(v).Error; err != nil {
			return err
		}
		then()
		c.Audit("delete", r.class, getID(v), r.name(v), nil)
		if r.after != nil {
			r.after(c, v, nil)
		}
		return c.OK()
	})
}

// saveSchedule replaces the time slots of a playlist or a DJ.
func saveSchedule(tx *gorm.DB, playlist, streamer *uint, items []model.ScheduleItem) error {
	q := tx.Where("playlist_id = ?", playlist)
	if streamer != nil {
		q = tx.Where("streamer_id = ?", streamer)
	}
	if err := q.Delete(&model.ScheduleItem{}).Error; err != nil {
		return err
	}
	for i := range items {
		items[i].ID, items[i].PlaylistID, items[i].StreamerID = 0, playlist, streamer
		if err := tx.Create(&items[i]).Error; err != nil {
			return err
		}
	}
	return nil
}

func checkSchedule(items []model.ScheduleItem) error {
	for i, s := range items {
		for _, t := range []int{s.StartTime, s.EndTime} {
			if t < 0 || t/100 > 23 || t%100 > 59 {
				return bad("invalid_time_in_time_slot_n", "n", i+1)
			}
		}
		for _, d := range s.Days {
			if d < 1 || d > 7 {
				return bad("invalid_day_in_time_slot_n", "n", i+1)
			}
		}
		if s.StartDate != "" && s.EndDate != "" && s.EndDate < s.StartDate {
			return bad("in_time_slot_n_the_end", "n", i+1)
		}
	}
	return nil
}
