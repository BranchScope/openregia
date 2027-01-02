package api

import (
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// weekRoutes: a whole week from a few answers. The draft is in the browser: nothing is written before it goes on air. See core/week.go.
func (s *Server) weekRoutes() {
	const base = station + "/week"
	s.handle("GET", base, "station:playlists", "what_there_is_for_a_week", func(c *Ctx) error {
		e := c.App.Engine(c.Station.ID)
		m, err := e.WeekMusic(c.App)
		if err != nil {
			return err
		}
		type dj struct {
			ID       uint                 `json:"id"`
			Name     string               `json:"name"`
			Schedule []model.ScheduleItem `json:"schedule"`
		}
		djs := []dj{}
		var l []model.Streamer
		c.DB.Preload("Schedule").Where("station_id = ? AND is_active", c.Station.ID).Order("display_name, id").Find(&l)
		for i := range l {
			djs = append(djs, dj{l[i].ID, l[i].Name(), l[i].Schedule})
		}
		var clocks []string
		c.DB.Model(&model.Clock{}).Where("station_id = ? AND is_enabled", c.Station.ID).Order("name").Pluck("name", &clocks)
		return c.JSON(map[string]any{"music": m, "today": e.WeekToday(c.App), "clocks": clocks, "djs": djs})
	})
	s.handle("POST", base+"/plan", "station:playlists", "prepare_a_week", func(c *Ctx) error {
		var q core.WeekAsked
		if err := c.Bind(&q); err != nil {
			return err
		}
		w, err := c.App.Engine(c.Station.ID).PlanWeek(c.App, q, c.Lang())
		if err != nil {
			return err
		}
		return c.JSON(w)
	})
	s.handle("POST", base+"/rehearsal", "station:playlists", "try_a_week_before_it_is_on_air", func(c *Ctx) error {
		var in struct {
			Week core.Week `json:"week"`
			From time.Time `json:"from"`
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		if !s.limit.Allow("week:"+itoa(c.User.ID), 60, 10*time.Minute) {
			return errSlow
		}
		r, err := c.App.Engine(c.Station.ID).RehearseWeek(c.R.Context(), c.App, &in.Week, in.From, in.From.Add(3*time.Hour))
		if err != nil {
			return err
		}
		return c.JSON(r)
	})
	s.handle("POST", base+"/air", "station:playlists", "put_a_week_on_air", func(c *Ctx) error {
		var w core.Week
		if err := c.Bind(&w); err != nil {
			return err
		}
		if len(w.Turns) > 0 && !core.CanStation(c.User, c.Station.ID, "streamers") {
			return &Error{403, i18n.Err("you_cannot_choose_who_goes_live"), ""}
		}
		made, err := c.App.Engine(c.Station.ID).AirWeek(c.App, &w)
		if err != nil {
			return err
		}
		c.Audit("create", "week_of_the_station", "", c.Station.Name, map[string]any{"playlists": len(made)})
		return c.JSON(map[string]any{"playlists": made})
	})
}
