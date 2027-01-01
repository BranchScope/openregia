package api

import (
	"time"

	"openregia/internal/model"
)

// The page with the numbers of the station, for who may become a sponsor.

func (s *Server) numbersRoutes() {
	base := station + "/numbers"
	s.handle("GET", base, "station:profile", "the_numbers_for_who_may_become_a_sponsor", func(c *Ctx) error { return sendNumbers(c, c.App.OpenNumbers(c.Station.ID)) })
	s.handle("PUT", base, "station:profile", "choose_the_numbers_for_who_may_become_a_sponsor", func(c *Ctx) error {
		n := c.App.OpenNumbers(c.Station.ID)
		if err := c.Bind(n); err != nil {
			return err
		}
		if err := c.App.Engine(c.Station.ID).SaveNumbers(n); err != nil {
			return err
		}
		c.Audit("update", "open_numbers", "", c.Station.Name, nil)
		return sendNumbers(c, n)
	})
	link := func(on bool) func(c *Ctx) error {
		return func(c *Ctx) error {
			if err := c.App.Engine(c.Station.ID).NumbersLink(on); err != nil {
				return err
			}
			c.Audit("update", "open_numbers", "", c.Station.Name, nil)
			return sendNumbers(c, c.App.OpenNumbers(c.Station.ID))
		}
	}
	s.handle("POST", base+"/link", "station:profile", "open_the_page_of_the_numbers_with_a_new_address", link(true))
	s.handle("DELETE", base+"/link", "station:profile", "close_the_page_of_the_numbers", link(false))
}

func sendNumbers(c *Ctx, n *model.OpenNumbers) error {
	e := c.App.Engine(c.Station.ID)
	page, err := e.Numbers(n)
	if err != nil {
		return err
	}
	return c.JSON(map[string]any{"show": n.Show, "least": n.Least, "words": n.Words, "contact": n.Contact, "link": e.NumbersURL(n), "station": c.Station.Name, "branding": publicBranding(c.Station), "page": page})
}

// openNumbers is the page behind the address. It works also when the public page of the station is off.
func (s *Server) openNumbers(c *Ctx) error {
	if !s.limit.Allow("numbers|"+c.Net(), 60, time.Minute) {
		return errSlow
	}
	n := c.App.NumbersOf(c.Station.ID, c.R.PathValue("key"))
	if n == nil {
		return errNotFound
	}
	c.W.Header().Set("Cache-Control", "no-store")
	c.W.Header().Set("X-Robots-Tag", "noindex")
	page, err := c.App.Engine(c.Station.ID).Numbers(n)
	if err != nil {
		return err
	}
	return c.JSON(map[string]any{"station": c.Station.Name, "branding": publicBranding(c.Station), "words": n.Words, "contact": n.Contact, "page": page})
}
