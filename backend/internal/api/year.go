package api

import (
	"strconv"
	"time"

	"openregia/internal/core"
	"openregia/internal/model"
)

// The story of a year: for who runs the station, and on the public page once they decide so.

func (s *Server) yearRoutes(base string) {
	s.handle("GET", base+"/year", "station:reports", "the_story_of_a_year", yearStory)
	s.handle("PUT", base+"/year/{year}", "station:profile", "choose_what_the_story_of_a_year_tells", saveYear)
}

func yearStory(c *Ctx) error {
	e := c.App.Engine(c.Station.ID)
	l := e.Years()
	n := c.QInt("y", 0, 9999)
	if n == 0 && len(l) > 0 {
		n = l[0]
		if len(l) > 1 && time.Now().In(c.Loc()).Month() < 7 { // the one that is over is still the one to tell
			n = l[1]
		}
	}
	y, err := e.Year(n)
	if err != nil {
		return err
	}
	return c.JSON(map[string]any{"years": l, "story": y, "page": e.YearPage(n), "parts": core.YearParts})
}

func saveYear(c *Ctx) error {
	n, err := strconv.Atoi(c.R.PathValue("year"))
	if err != nil {
		return errNotFound
	}
	e := c.App.Engine(c.Station.ID)
	p := e.YearPage(n)
	if err := c.Bind(&p); err != nil {
		return err
	}
	p.Year = n
	if p, err = e.SaveYearPage(c.DB, p); err != nil {
		return err
	}
	c.Audit("update", "story_of_the_year", 0, strconv.Itoa(n), map[string]any{"is_public": p.IsPublic})
	return c.JSON(p)
}

// publicYear is what everybody can read: only the parts that the station shows.
func publicYear(c *Ctx) error {
	n, err := strconv.Atoi(c.R.PathValue("year"))
	if err != nil {
		return errNotFound
	}
	var p model.YearPage
	if c.DB.Where("station_id = ? AND year = ? AND is_public", c.Station.ID, n).Limit(1).Find(&p).RowsAffected == 0 {
		return errNotFound
	}
	y, err := c.App.Engine(c.Station.ID).Year(n)
	if err != nil {
		return err
	}
	c.W.Header().Set("Cache-Control", "public, max-age=300")
	return c.JSON(map[string]any{"story": y.Shown(p.Hidden), "words": p.Words})
}
