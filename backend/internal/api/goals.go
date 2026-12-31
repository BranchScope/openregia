package api

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"openregia/internal/core"
	"openregia/internal/gifts"
	"openregia/internal/model"
	"openregia/internal/vault"
)

// What the station needs money for, and who gave some. The money goes from who gives to the service that the station chose:
// here only the news of it arrive.

var goals = resource[model.Goal]{
	path: "goals", perm: "studio", class: "goal", name: func(g *model.Goal) string { return g.Title },
	defaults: func(c *Ctx, g *model.Goal) {
		g.Currency, g.Page, g.Video, g.Thanks, g.Ask, g.IsEnabled = "EUR", true, "sometimes", true, true, true
		if slices.Contains([]string{"", "en"}, c.App.Settings().Locale) {
			g.Currency = "USD"
		}
	},
	check: func(_ *Ctx, _, g *model.Goal) error { return core.CheckGoal(g) },
	saved: func(c *Ctx, tx *gorm.DB, old, g *model.Goal) error {
		if old != nil && old.Currency != g.Currency { // what was given in the new one counts now
			if err := tx.Exec("UPDATE gifts SET counts = CASE WHEN currency = ? THEN amount ELSE 0 END WHERE goal_id = ?", g.Currency, g.ID).Error; err != nil {
				return err
			}
		}
		if !g.IsEnabled {
			return nil
		}
		return tx.Model(&model.Goal{}).Where("station_id = ? AND id <> ? AND is_enabled", c.Station.ID, g.ID).Update("is_enabled", false).Error // one at a time
	},
	leaving: func(c *Ctx, g *model.Goal) func() {
		return func() { c.DB.Where("station_id = ? AND goal_id = ?", c.Station.ID, g.ID).Delete(&model.Gift{}) }
	},
	after: func(c *Ctx, _, _ *model.Goal) { c.App.Engine(c.Station.ID).GoalChanged() },
	show:  func(c *Ctx, list []*model.Goal) { c.App.CountGoals(list) },
}

func (s *Server) goalRoutes() {
	register(s, goals)
	s.handle("POST", station+"/goals/{id}/try", "station:studio", "see_how_the_thanks_look", func(c *Ctx) error {
		g, err := goals.find(c)
		if err != nil {
			return err
		}
		var in struct{ Name string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		c.App.Engine(c.Station.ID).TryThanks(g, core.Clip(core.OneLine(in.Name), 40))
		return c.OK()
	})
	s.handle("GET", station+"/gifts", "station:studio", "who_gave_something", func(c *Ctx) error {
		out := []model.Gift{}
		q := c.DB.Where("station_id = ?", c.Station.ID)
		if n := c.QInt("goal", 0, 1<<31-1); n > 0 {
			q = q.Where("goal_id = ?", n)
		}
		if err := q.Order("id DESC").Limit(500).Find(&out).Error; err != nil {
			return err
		}
		return c.JSON(out)
	})
	s.handle("POST", station+"/gifts", "station:studio", "write_down_a_gift", addGift)
	s.handle("PUT", station+"/gifts/{id}", "station:studio", "change_a_gift", changeGift)
	s.handle("DELETE", station+"/gifts/{id}", "station:studio", "remove_a_gift", func(c *Ctx) error {
		g, err := giftOf(c)
		if err != nil {
			return err
		}
		if err := c.DB.Delete(g).Error; err != nil {
			return err
		}
		c.Audit("delete", "gift", g.ID, g.Name, nil)
		c.App.Engine(c.Station.ID).GoalChanged()
		return c.OK()
	})
	s.handle("GET", station+"/gifts/services", "station:webhooks", "the_services_that_tell_about_gifts", func(c *Ctx) error { return doorSays(c, false) })
	s.handle("PUT", station+"/gifts/services", "station:webhooks", "write_the_keys_of_the_services", saveDoor)
	s.handle("POST", station+"/gifts/services", "station:webhooks", "new_addresses_for_the_services", func(c *Ctx) error {
		c.Audit("update", "gift", c.Station.ID, "", nil)
		return doorSays(c, true)
	})
}

func giftOf(c *Ctx) (*model.Gift, error) {
	var g model.Gift
	return &g, c.DB.Where("station_id = ?", c.Station.ID).First(&g, c.ID("id")).Error
}

func addGift(c *Ctx) error {
	var in struct {
		Name, Text string
		Amount     int64
		Shown      bool
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	goal, _ := c.App.Engine(c.Station.ID).Goal()
	if goal == nil {
		return bad("turn_on_a_goal_first")
	}
	if in.Amount < 0 || in.Amount > 1e12 || in.Amount == 0 && strings.TrimSpace(in.Name) == "" {
		return bad("write_an_amount")
	}
	if _, err := c.App.AddGift(c.Station.ID, "hand", gifts.Gift{Name: in.Name, Text: in.Text, Amount: in.Amount, Currency: goal.Currency}, &in.Shown); err != nil {
		return err
	}
	c.Audit("create", "gift", goal.ID, in.Name, nil)
	return c.OK()
}

// changeGift is for who decides about a name, or counts what came in another currency.
func changeGift(c *Ctx) error {
	g, err := giftOf(c)
	if err != nil {
		return err
	}
	in := struct {
		Name   string
		Counts int64
		Shown  bool
	}{g.Name, g.Counts, g.Shown}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if in.Counts < 0 || in.Counts > 1e12 {
		return bad("write_an_amount")
	}
	show := in.Shown && !g.Shown
	g.Name, g.Counts, g.Shown = core.Clip(core.OneLine(in.Name), 40), in.Counts, in.Shown
	if err := c.DB.Select("name", "counts", "shown").Save(g).Error; err != nil {
		return err
	}
	c.Audit("update", "gift", g.ID, g.Name, nil)
	e := c.App.Engine(c.Station.ID)
	if show {
		return errors.Join(e.ShowGift(g), c.JSON(g))
	}
	e.GoalChanged()
	return c.JSON(g)
}

// doorSays gives the addresses for the services, and says which secrets are there without showing them.
func doorSays(c *Ctx, renew bool) error {
	d, err := c.App.GiftDoor(c.Station.ID, renew)
	if err != nil {
		return err
	}
	set, at := map[string]bool{}, map[string]string{}
	for k, v := range map[string]string{"kofi": d.Kofi, "stripe": d.Stripe, "coffee": d.Coffee} {
		set[k] = v != "" && !vault.Locked(v)
	}
	for _, x := range gifts.Services {
		at[x] = c.App.URL("/api/public/" + c.Station.ShortName + "/gifts/" + x + "/" + d.Key)
	}
	return c.JSON(map[string]any{"addresses": at, "set": set})
}

func saveDoor(c *Ctx) error {
	d, err := c.App.GiftDoor(c.Station.ID, false)
	if err != nil {
		return err
	}
	var in map[string]string // what is missing stays, what is empty goes away
	if err := c.Bind(&in); err != nil {
		return err
	}
	for k, to := range map[string]*string{"kofi": &d.Kofi, "stripe": &d.Stripe, "coffee": &d.Coffee} {
		if v, ok := in[k]; ok {
			*to = core.Clip(strings.TrimSpace(v), 200)
		}
	}
	if err := c.DB.Save(d).Error; err != nil {
		return err
	}
	c.Audit("update", "gift", c.Station.ID, "", nil)
	return doorSays(c, false)
}

// giftArrives is where the services knock. They try again when they don't hear a yes, so a gift that is already there is a yes too.
func (s *Server) giftArrives(c *Ctx) error {
	service := c.R.PathValue("service")
	if !slices.Contains(gifts.Services, service) || !s.limit.Allow("gift|"+c.Net(), 240, time.Minute) {
		return errNotFound
	}
	d, ok := c.App.Knock(c.Station.ID, c.R.PathValue("key"))
	if !ok {
		s.limit.Allow("gift|"+c.Net(), 240, time.Minute)
		return errNotFound
	}
	b, err := io.ReadAll(http.MaxBytesReader(c.W, c.R.Body, 256<<10))
	if err != nil {
		return bad("invalid_data")
	}
	secret := map[string]string{"kofi": d.Kofi, "stripe": d.Stripe, "coffee": d.Coffee}[service]
	if vault.Locked(secret) {
		return bad("invalid_data")
	}
	g, err := c.App.ReadGift(c.R.Context(), service, secret, c.R.Header, b)
	switch {
	case errors.Is(err, gifts.ErrForged):
		slog.Warn("a gift that did not come from its service", "station", c.Station.ID, "service", service)
		return errNotFound
	case err != nil:
		slog.Warn("a gift that was not understood", "station", c.Station.ID, "service", service, "err", err)
		return bad("invalid_data")
	case g != nil:
		if _, err := c.App.AddGift(c.Station.ID, service, *g, nil); err != nil {
			return err
		}
	}
	c.W.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(c.W, "ok")
	return nil
}
