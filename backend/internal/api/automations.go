package api

import (
	"slices"
	"time"

	"openregia/internal/core"
	"openregia/internal/model"
)

// automationRoutes: when something happens, do something.
func (s *Server) automationRoutes() {
	register(s, resource[model.Automation]{path: "automations", perm: "webhooks", class: "automation", name: func(x *model.Automation) string { return x.Name },
		defaults: func(_ *Ctx, x *model.Automation) { x.IsEnabled, x.Days, x.Listeners = true, []int{}, 50 },
		check: func(c *Ctx, old, x *model.Automation) error {
			if old == nil {
				x.StationID = c.Station.ID
				var n int64
				if c.DB.Model(&model.Automation{}).Where("station_id = ?", c.Station.ID).Count(&n); n >= 50 {
					return bad("there_are_already_n_automations", "n", 50)
				}
			}
			// It acts in the name of who writes it, and must not do what they could not do by hand.
			for _, t := range x.Then {
				need := map[string]string{"track": "broadcast", "announcement": "broadcast", "playlist_on": "playlists", "playlist_off": "playlists", "podcast": "podcasts"}[t.Do]
				if need != "" && !core.CanStation(c.User, c.Station.ID, need) && (old == nil || !slices.Contains(old.Then, t)) {
					return errDenied
				}
			}
			if old != nil && old.LastRun != nil {
				x.LastRun = old.LastRun
			}
			if err := c.App.CheckAutomation(x); err != nil {
				return &Error{400, err, ""}
			}
			x.LastError = ""
			return nil
		}})
	s.handle("POST", "/api/stations/{station}/automations/{id}/run", "station:webhooks", "try_an_automation", func(c *Ctx) error {
		var x model.Automation
		if c.DB.Where("station_id = ?", c.Station.ID).First(&x, c.ID("id")).Error != nil {
			return errNotFound
		}
		if err := c.App.RunAutomation(x); err != nil {
			return &Error{400, err, ""}
		}
		c.Audit("action", "automation", x.ID, x.Name, nil)
		return c.OK()
	})
}

// alarmRoutes: a listener chooses when the radio wakes them up. Nobody has to say who they are.
func (s *Server) alarmRoutes() {
	s.handle("POST", "/api/public/{station}/alarms", "public", "the_alarms_of_a_listener", func(c *Ctx) error {
		st, err := s.station(c.R.PathValue("station"))
		if err != nil {
			return err
		}
		if !st.EnablePublicPage {
			return errNotFound
		}
		if !s.limit.Allow("alarms:"+c.Net(), 60, 10*time.Minute) {
			return errSlow
		}
		var in struct {
			Endpoint string `json:"endpoint"`
			Keys     struct {
				P256dh string `json:"p256dh"`
				Auth   string `json:"auth"`
			} `json:"keys"`
			Set *struct {
				Clock    int    `json:"clock"`
				Days     []int  `json:"days"`
				Timezone string `json:"timezone"`
			} `json:"set"`
			Delete uint `json:"delete"`
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		if !core.PushAllowed(in.Endpoint) || len(in.Keys.P256dh) > 200 || len(in.Keys.Auth) > 100 {
			return bad("this_browser_cannot_receive_alerts")
		}
		mine := func() []model.Alarm {
			l := []model.Alarm{}
			c.DB.Where("station_id = ? AND endpoint = ?", st.ID, in.Endpoint).Order("clock, id").Find(&l)
			return l
		}
		if in.Delete > 0 {
			c.DB.Where("station_id = ? AND endpoint = ? AND id = ?", st.ID, in.Endpoint, in.Delete).Delete(&model.Alarm{})
		}
		if x := in.Set; x != nil {
			if x.Clock < 0 || x.Clock > 2359 || x.Clock%100 > 59 {
				return bad("this_time_is_not_valid")
			}
			if _, err := time.LoadLocation(x.Timezone); err != nil || len(x.Timezone) > 60 {
				return bad("unknown_time_zone")
			}
			days := []int{}
			for d := 1; d <= 7; d++ {
				if slices.Contains(x.Days, d) {
					days = append(days, d)
				}
			}
			if len(mine()) >= core.MaxAlarms {
				return bad("you_already_have_n_alarms", "n", core.MaxAlarms)
			}
			var n int64
			if c.DB.Model(&model.Alarm{}).Where("station_id = ?", st.ID).Count(&n); n >= 20000 {
				return errSlow
			}
			if err := c.DB.Create(&model.Alarm{StationID: st.ID, Endpoint: in.Endpoint, Key: in.Keys.P256dh, Auth: in.Keys.Auth, Locale: c.Lang(), Clock: x.Clock, Days: days, Timezone: x.Timezone, CreatedAt: time.Now()}).Error; err != nil {
				return err
			}
		}
		out := []map[string]any{}
		for _, l := range mine() {
			out = append(out, map[string]any{"id": l.ID, "clock": l.Clock, "days": l.Days, "next": core.NextRing(&l, time.Now())})
		}
		return c.JSON(out)
	})
}
