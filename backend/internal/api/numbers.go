package api

import (
	"openregia/internal/core"
	"openregia/internal/model"
)

// What the numbers of the listeners say beyond how many they are: the forecast, the curve of a show, the experiments.
func (s *Server) numberRoutes(base string) {
	s.handle("GET", base+"/forecast", "station:reports", "how_many_people_are_expected", forecast)
	s.handle("PUT", base+"/forecast", "station:profile", "choose_the_notice_and_the_holidays", saveForecast)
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
