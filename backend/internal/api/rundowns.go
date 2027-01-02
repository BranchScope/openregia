package api

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/model"
)

// The rundown of a show, and the prompter that follows it on a phone.

func (s *Server) rundownRoutes() {
	register(s, rundowns)

	const base = station + "/rundowns/{id}"
	s.handle("POST", base+"/go", "station:studio", "move_to_an_item_of_the_rundown", func(c *Ctx) error {
		m, err := own[model.Rundown](c)
		if err != nil {
			return err
		}
		return goRundown(c, m)
	})
	s.handle("POST", base+"/key", "station:studio", "change_the_link_of_the_prompter", func(c *Ctx) error {
		m, err := own[model.Rundown](c)
		if err != nil {
			return err
		}
		m.Key = core.Token(18)
		if err := c.DB.Model(m).Select("Key").Updates(m).Error; err != nil {
			return err
		}
		return c.JSON(m)
	})

	const public = "/api/public/{station}/prompter/{key}"
	s.handle("GET", public, "public", "the_rundown_for_the_prompter", func(c *Ctx) error {
		m, err := promptedBy(c)
		if err != nil {
			return err
		}
		return c.JSON(m)
	})
	s.handle("GET", public+"/events", "public", "the_rundown_as_it_moves_on", func(c *Ctx) error {
		m, err := promptedBy(c)
		if err != nil {
			return err
		}
		return s.sse(c, c.Station.ID, func(e *core.Event) bool {
			var x struct{ ID uint }
			return e.Type == "rundown" && json.Unmarshal(e.Data, &x) == nil && x.ID == m.ID
		}, func(send func(string, any)) { send("rundown", m) })
	})
	s.handle("POST", public+"/go", "public", "move_on_from_the_prompter", func(c *Ctx) error {
		m, err := promptedBy(c)
		if err != nil {
			return err
		}
		return goRundown(c, m)
	})
}

// whereItIs finds the item that is on air after somebody has moved, added or removed the others.
func whereItIs(old *model.Rundown, items []model.RundownItem) int {
	if old.StartedAt == nil || old.Index >= len(old.Items) {
		return max(min(old.Index, len(items)-1), 0)
	}
	now, best := old.Items[old.Index], -1
	if i := slices.IndexFunc(items, func(x model.RundownItem) bool { return now.ID != "" && x.ID == now.ID }); i >= 0 {
		return i
	}
	for i, x := range items {
		if x.Kind == now.Kind && x.Title == now.Title && (best < 0 || max(i-old.Index, old.Index-i) < max(best-old.Index, old.Index-best)) {
			best = i
		}
	}
	if best < 0 { // it has another title, or it is gone
		best = min(old.Index, len(items)-1)
	}
	return max(best, 0)
}

func promptedBy(c *Ctx) (*model.Rundown, error) {
	key := c.R.PathValue("key")
	if len(key) < 16 {
		return nil, errNotFound
	}
	m := &model.Rundown{}
	return m, c.DB.Where("station_id = ? AND key = ?", c.Station.ID, key).First(m).Error
}

func goRundown(c *Ctx, m *model.Rundown) error {
	var in struct {
		Index *int `json:"index"` // nil: the show is over
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	defer lockRow("rundowns", m.ID)()
	c.quiet = true                                    // there is an event for it
	if err := c.DB.First(m, m.ID).Error; err != nil { // somebody may be writing in it
		return err
	}
	if err := c.App.MoveRundown(m, in.Index); err != nil {
		return err
	}
	return c.JSON(m)
}

var rundownKinds = map[string]bool{"talk": true, "track": true, "guest": true, "jingle": true, "break": true}

var rundowns = resource[model.Rundown]{
	path: "rundowns", perm: "studio", class: "rundown", name: func(m *model.Rundown) string { return m.Name },
	defaults: func(_ *Ctx, m *model.Rundown) {
		m.CreatedAt, m.Items = time.Now(), []model.RundownItem{}
	},
	check: func(c *Ctx, old, m *model.Rundown) error {
		if m.Name = strings.TrimSpace(m.Name); m.Name == "" || len([]rune(m.Name)) > 120 {
			return bad("give_the_rundown_a_name")
		}
		if len(m.Items) > 200 {
			return bad("too_many_items")
		}
		if m.ShowID != nil {
			var n int64
			if c.DB.Model(&model.Show{}).Where("station_id = ? AND id = ?", c.Station.ID, *m.ShowID).Count(&n); n == 0 {
				m.ShowID = nil
			}
		}
		for i := range m.Items {
			x := &m.Items[i]
			x.Title, x.Seconds = strings.TrimSpace(x.Title), max(0, min(x.Seconds, 6*3600))
			if !rundownKinds[x.Kind] {
				x.Kind = "talk"
			}
			if len([]rune(x.Title)) > 200 || len([]rune(x.Text)) > 20000 {
				return bad("the_text_is_too_long")
			}
		}
		if old == nil {
			nameItems(nil, m.Items)
		} else {
			nameItems(old.Items, m.Items)
		}
		if old == nil {
			m.Key, m.StartedAt, m.Index, m.Since = core.Token(18), nil, 0, nil
		} else { // where the show is does not change by writing
			m.Key, m.StartedAt, m.Index, m.Since, m.CreatedAt = old.Key, old.StartedAt, whereItIs(old, m.Items), old.Since, old.CreatedAt
		}
		m.UpdatedAt = time.Now()
		return nil
	},
	after: func(c *Ctx, _, m *model.Rundown) {
		if m != nil {
			c.App.Bus.Publish(m.StationID, "rundown", m, false)
		}
	},
	hide: func(m *model.Rundown) { m.Key = "" }, // with it one moves the show on
}
