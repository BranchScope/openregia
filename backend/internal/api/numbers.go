package api

import (
	"time"

	"openregia/internal/core"
	"openregia/internal/model"
)

// What the numbers of the listeners say beyond how many they are: the forecast, the curve of a show, the experiments.
func (s *Server) numberRoutes(base string) {
	s.handle("GET", base+"/forecast", "station:reports", "how_many_people_are_expected", forecast)
	s.handle("PUT", base+"/forecast", "station:profile", "choose_the_notice_and_the_holidays", saveForecast)
	s.handle("GET", base+"/curves", "station:reports", "shows_and_episodes_with_a_curve", listCurves)
	s.handle("GET", base+"/curve", "station:reports", "minute_by_minute_who_comes_in_and_who_leaves", curve)
	s.experimentRoutes(base)
}

func forecast(c *Ctx) error {
	e := c.App.Engine(c.Station.ID)
	n, _ := c.App.Hub.Count(c.Station.ID)
	return c.JSON(struct {
		*core.Forecast
		model.ForecastConfig
		Found     string   `json:"found"`     // the country that counts
		Countries []string `json:"countries"` // those whose holidays are known
		Listening int      `json:"listening"`
	}{e.Forecast(), e.Current().Forecast, e.ForecastCountry(), core.HolidayCountries(), n.Total})
}

func saveForecast(c *Ctx) error {
	var x model.ForecastConfig
	if err := c.Bind(&x); err != nil {
		return err
	}
	if err := core.CheckForecast(&x); err != nil {
		return err
	}
	if err := c.DB.Model(&model.Station{ID: c.Station.ID}).Select("Forecast").Updates(&model.Station{Forecast: x}).Error; err != nil {
		return err
	}
	e := c.App.Engine(c.Station.ID)
	e.Reload()
	e.ForecastChanged()
	c.Audit("update", "forecast_of_the_listeners", "", c.Station.Name, map[string]any{"notice": x.Notice})
	return forecast(c)
}

func listCurves(c *Ctx) error {
	l, err := c.App.Engine(c.Station.ID).CurveChoices()
	if err != nil {
		return err
	}
	return c.JSON(map[string]any{"off": c.App.Settings().AnalyticsLevel == "none", "rows": l})
}

// curve is the one of an episode, or of what was on air from an instant to another.
func curve(c *Ctx) error {
	if n := c.QInt("episode", 0, 1<<31-1); n > 0 {
		var e model.Episode
		if err := c.DB.Where("podcast_id IN (SELECT id FROM podcasts WHERE station_id = ?)", c.Station.ID).First(&e, n).Error; err != nil {
			return err
		}
		x, err := c.App.EpisodeCurve(c.Station, &e)
		if err != nil {
			return err
		}
		return c.JSON(x)
	}
	from, e1 := time.Parse(time.RFC3339, c.Q("from"))
	to, e2 := time.Parse(time.RFC3339, c.Q("to"))
	if e1 != nil || e2 != nil {
		return bad("invalid_data")
	}
	x, err := c.App.Engine(c.Station.ID).AirCurve(from, to, "")
	if err != nil {
		return err
	}
	return c.JSON(x)
}
