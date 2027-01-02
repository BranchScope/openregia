package api

import (
	"bytes"
	"net/http"
	"reflect"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/core"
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
	parting           func(c *Ctx, v *T) error                   // before deleting: an error leaves everything as it is
	leaving           func(c *Ctx, v *T) func()                  // before deleting; returns what to do afterwards
	show              func(c *Ctx, list []*T)
	hide              func(v *T) // takes away what people who may not change it must not read
}

func setUint(v any, field string, n uint) {
	if f := reflect.ValueOf(v).Elem().FieldByName(field); f.IsValid() {
		f.SetUint(uint64(n))
	}
}
func getID(v any) uint { return uint(reflect.ValueOf(v).Elem().FieldByName("ID").Uint()) }

func register[T any](s *Server, r resource[T]) {
	base, item, change := station+"/"+r.path, i18n.Note(r.class), "station:"+r.perm
	s.handle("GET", base, "station:view", i18n.Note("list_item", "item", item), r.list)
	s.handle("GET", base+"/{id}", "station:view", i18n.Note("details_item", "item", item), r.get)
	s.handle("POST", base, change, i18n.Note("create_item", "item", item), r.create)
	s.handle("PUT", base+"/{id}", change, i18n.Note("edit_item", "item", item), r.edit)
	s.handle("DELETE", base+"/{id}", change, i18n.Note("delete_item", "item", item), r.remove)
}

// rows are those of this station.
func (r resource[T]) rows(c *Ctx) *gorm.DB {
	q := c.DB.Where("station_id = ?", c.Station.ID)
	if r.query != nil {
		q = r.query(c, q)
	}
	return q
}

func (r resource[T]) find(c *Ctx) (*T, error) {
	v := new(T)
	return v, r.rows(c).First(v, c.ID("id")).Error
}

func (r resource[T]) list(c *Ctx) error {
	out := []*T{}
	if err := r.rows(c).Order("id").Find(&out).Error; err != nil {
		return err
	}
	r.ready(c, out)
	return c.JSON(out)
}

func (r resource[T]) get(c *Ctx) error {
	v, err := r.find(c)
	if err != nil {
		return err
	}
	return r.answer(c, v)
}

func (r resource[T]) create(c *Ctx) error {
	b, err := readBody(c)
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
	if err := r.save(c, nil, v); err != nil {
		return err
	}
	c.Audit("create", r.class, getID(v), r.name(v), nil)
	if r.after != nil {
		r.after(c, nil, v)
	}
	c.mark()
	c.code = http.StatusCreated
	return r.answer(c, v)
}

func (r resource[T]) edit(c *Ctx) error {
	b, err := readBody(c)
	if err != nil {
		return err
	}
	if bytes.Contains(b, []byte(`"_base"`)) {
		defer lockRow(r.path, c.ID("id"))()
	}
	v, err := r.find(c)
	if err != nil {
		return err
	}
	b, both := onlyMine(b, v)
	if both {
		r.ready(c, []*T{v})
		return c.clash(v)
	}
	old, before := *v, toMap(v)
	if err := patch(v, b); err != nil {
		return err
	}
	if err := r.save(c, &old, v); err != nil {
		return err
	}
	changes := diff(before, toMap(v))
	for _, k := range derived(reflect.TypeOf(*v)) {
		delete(changes, k)
	}
	c.Audit("update", r.class, getID(v), r.name(v), changes)
	if r.after != nil {
		r.after(c, &old, v)
	}
	return r.answer(c, v)
}

func (r resource[T]) remove(c *Ctx) error {
	v, err := r.find(c)
	if err != nil {
		return err
	}
	if r.parting != nil {
		if err := r.parting(c, v); err != nil {
			return err
		}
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
}

// save checks what somebody wrote, and keeps it all or nothing.
func (r resource[T]) save(c *Ctx, old, v *T) error {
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

func (r resource[T]) ready(c *Ctx, list []*T) {
	if r.show != nil {
		r.show(c, list)
	}
	if r.hide != nil && !core.CanStation(c.User, c.Station.ID, r.perm) {
		for _, v := range list {
			r.hide(v)
		}
	}
}

func (r resource[T]) answer(c *Ctx, v *T) error {
	r.ready(c, []*T{v})
	return c.JSON(v)
}

// saveSchedule replaces the time slots of a playlist or a DJ. Those of the events stay: they change with the event.
func saveSchedule(tx *gorm.DB, playlist, streamer *uint, items []model.ScheduleItem) error {
	q := tx.Where("playlist_id = ?", playlist)
	if streamer != nil {
		q = tx.Where("streamer_id = ?", streamer)
	}
	if err := q.Where("event_id IS NULL").Delete(&model.ScheduleItem{}).Error; err != nil {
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
