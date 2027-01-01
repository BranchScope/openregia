package api

import (
	"net/http"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// Shared programs: the shows this radio lets others broadcast, and those it takes.

func (s *Server) sharedRoutes() {
	s.handle("GET", station+"/given", "station:view", "shows_other_radios_may_broadcast", listGiven)
	s.handle("POST", station+"/given", "station:podcasts", "share_a_show_with_another_radio", giveShow)
	s.handle("DELETE", station+"/given/{id}", "station:podcasts", "stop_sharing_a_show", stopGiving)
	s.handle("GET", station+"/taken", "station:view", "shows_taken_from_other_radios", listTaken)
	s.handle("POST", station+"/taken", "station:playlists", "take_a_show_from_another_radio", takeShow)
	s.handle("PUT", station+"/taken/{id}", "station:playlists", "pause_a_show_of_another_radio", pauseTaken)
	s.handle("DELETE", station+"/taken/{id}", "station:playlists", "leave_a_show_of_another_radio", leaveTaken)
	s.handle("GET", "/api/shared/{key}", "public", "a_show_for_the_radio_that_takes_it", s.sharedShow)
}

func listGiven(c *Ctx) error {
	l := []*model.GivenShow{}
	if err := c.DB.Preload("Show").Where("station_id = ?", c.Station.ID).Order("id").Find(&l).Error; err != nil {
		return err
	}
	can := core.CanStation(c.User, c.Station.ID, "podcasts")
	for _, g := range l {
		if g.Show != nil {
			g.Name = g.Show.Name
		}
		if can { // who has the link can broadcast the show
			g.Link = c.App.GivenLink(g)
		}
		g.OnAir = g.OnAir && g.SeenAt != nil && time.Since(*g.SeenAt) < time.Minute
	}
	return c.JSON(l)
}

func giveShow(c *Ctx) error {
	var in struct {
		ShowID uint `json:"show_id"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	var sh model.Show
	if c.DB.Where("station_id = ?", c.Station.ID).Limit(1).Find(&sh, in.ShowID).RowsAffected == 0 {
		return errNotFound
	}
	if len(sh.Playlists)+len(sh.Streamers) == 0 {
		return bad("give_the_show_its_times_first")
	}
	g, err := c.App.GiveShow(&sh)
	if err != nil {
		return err
	}
	g.Name, g.Link = sh.Name, c.App.GivenLink(g)
	c.Audit("create", "shared_show", g.ID, sh.Name, nil)
	c.mark()
	c.W.WriteHeader(http.StatusCreated)
	return c.JSON(g)
}

func stopGiving(c *Ctx) error {
	var g model.GivenShow
	if c.DB.Preload("Show").Where("station_id = ?", c.Station.ID).Limit(1).Find(&g, c.ID("id")).RowsAffected == 0 {
		return errNotFound
	}
	if err := c.DB.Delete(&model.GivenShow{}, g.ID).Error; err != nil {
		return err
	}
	name := g.Partner
	if g.Show != nil {
		name = strings.TrimSpace(g.Show.Name + " " + name)
	}
	c.Audit("delete", "shared_show", g.ID, name, nil)
	return c.OK()
}

func listTaken(c *Ctx) error {
	l := []*model.TakenShow{}
	if err := c.DB.Where("station_id = ?", c.Station.ID).Order("id").Find(&l).Error; err != nil {
		return err
	}
	on := c.App.Engine(c.Station.ID).SharedOn()
	for _, t := range l {
		t.OnAir = on != nil && on.ID == t.ID
	}
	return c.JSON(l)
}

func takeShow(c *Ctx) error {
	var in struct{ Link string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	t, err := c.App.Engine(c.Station.ID).TakeShow(in.Link)
	if err != nil {
		return &Error{400, err, ""}
	}
	c.Audit("create", "shared_show", t.ID, t.Name+" ("+t.From+")", nil)
	c.mark()
	c.W.WriteHeader(http.StatusCreated)
	return c.JSON(t)
}

func findTaken(c *Ctx) (*model.TakenShow, error) {
	var t model.TakenShow
	if c.DB.Where("station_id = ?", c.Station.ID).Limit(1).Find(&t, c.ID("id")).RowsAffected == 0 {
		return nil, errNotFound
	}
	return &t, nil
}

func pauseTaken(c *Ctx) error {
	t, err := findTaken(c)
	if err != nil {
		return err
	}
	in := struct {
		IsEnabled bool `json:"is_enabled"`
	}{t.IsEnabled}
	if err := c.Bind(&in); err != nil {
		return err
	}
	t.IsEnabled = in.IsEnabled
	if err := c.DB.Model(t).Update("is_enabled", t.IsEnabled).Error; err != nil {
		return err
	}
	c.App.Engine(c.Station.ID).ForgetTaken()
	c.Audit("update", "shared_show", t.ID, t.Name+" ("+t.From+")", nil)
	return c.JSON(t)
}

func leaveTaken(c *Ctx) error {
	t, err := findTaken(c)
	if err != nil {
		return err
	}
	if err := c.DB.Delete(&model.TakenShow{}, t.ID).Error; err != nil {
		return err
	}
	c.App.Engine(c.Station.ID).ForgetTaken()
	c.Audit("delete", "shared_show", t.ID, t.Name+" ("+t.From+")", nil)
	return c.OK()
}

// sharedShow answers to the server of the other radio. The key in the address is all it needs, and all it gets.
func (s *Server) sharedShow(c *Ctx) error {
	if !s.limit.Allow("shared:"+c.Net(), 600, 10*time.Minute) {
		return errSlow
	}
	g := c.App.Given(c.R.PathValue("key"))
	if g == nil || !g.Show.IsEnabled {
		return errNotFound
	}
	if name := clip(core.OneLine(c.Q("station")), 120); name != "" {
		page := clip(c.Q("page"), 300)
		if !strings.HasPrefix(page, "https://") && !strings.HasPrefix(page, "http://") {
			page = ""
		}
		c.App.SharedSeen(g, name, page, c.QInt("listeners", 0, 10_000_000), c.Q("on") == "1")
	}
	return c.JSON(c.App.Engine(g.StationID).SharedShow(g))
}

// takenItems are the shows of other radios in the schedule of this one.
func takenItems(c *Ctx, from, to time.Time) []calItem {
	var l []model.TakenShow
	c.DB.Where("station_id = ? AND is_enabled", c.Station.ID).Order("id").Find(&l)
	out := []calItem{}
	for _, t := range l {
		for _, x := range t.Times {
			if x.End.After(from) && x.Start.Before(to) {
				out = append(out, calItem{Kind: "shared", ID: t.ID, Title: i18n.T(c.lang, "name_with_radio", "name", t.Name, "radio", t.From), Start: x.Start, End: x.End, Enabled: true})
			}
		}
	}
	return out
}
