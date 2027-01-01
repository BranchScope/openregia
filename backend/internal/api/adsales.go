package api

import (
	"net/http"
	"slices"
	"time"

	"openregia/internal/core"
	"openregia/internal/model"
)

// Selling the ad breaks: what is free, the prices and the quotes.

func (s *Server) adSalesRoutes() {
	base := station + "/ad-sales"
	s.handle("GET", base, "station:profile", "the_ad_breaks_that_can_be_sold", func(c *Ctx) error { return sendSales(c, c.App.AdSales(c.Station.ID)) })
	s.handle("PUT", base, "station:profile", "choose_the_prices_of_the_ads", func(c *Ctx) error {
		x := c.App.AdSales(c.Station.ID)
		if err := c.Bind(x); err != nil {
			return err
		}
		if err := c.App.Engine(c.Station.ID).SaveAdSales(x); err != nil {
			return err
		}
		c.Audit("update", "ad_prices", "", c.Station.Name, nil)
		return sendSales(c, x)
	})
	quotes := station + "/quotes"
	s.handle("GET", quotes, "station:profile", "the_quotes_for_the_customers", func(c *Ctx) error {
		l := []model.Quote{}
		if err := c.DB.Where("station_id = ?", c.Station.ID).Order("id DESC").Limit(500).Find(&l).Error; err != nil {
			return err
		}
		for i := range l {
			l[i].Sums = core.SumQuote(&l[i])
		}
		return c.JSON(l)
	})
	s.handle("POST", quotes, "station:profile", "write_a_quote", newQuote)
	on := func(method, sub, perm, summary string, fn func(c *Ctx, q *model.Quote) error) {
		s.handle(method, quotes+"/{id}"+sub, "station:"+perm, summary, func(c *Ctx) error {
			q, err := own[model.Quote](c)
			if err != nil {
				return err
			}
			return fn(c, q)
		})
	}
	on("PUT", "", "profile", "change_a_quote_that_has_not_left", changeQuote)
	on("DELETE", "", "profile", "delete_a_quote", func(c *Ctx, q *model.Quote) error {
		if err := c.DB.Delete(q).Error; err != nil {
			return err
		}
		c.Audit("delete", "quote", q.ID, q.Number+" "+q.Customer, nil)
		return c.OK()
	})
	on("PUT", "/state", "profile", "say_how_a_quote_went", quoteState)
	on("GET", "/pdf", "profile", "the_file_of_a_quote", func(c *Ctx, q *model.Quote) error {
		e := c.App.Engine(c.Station.ID)
		b := e.QuotePDF(q)
		h := c.W.Header()
		h.Set("Content-Type", "application/pdf")
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Length", itoa(uint(len(b))))
		h.Set("Content-Disposition", contentDisposition(core.QuoteFile(q, e.QuoteLang(q))))
		c.W.WriteHeader(http.StatusOK)
		_, err := c.W.Write(b)
		return err
	})
	on("POST", "/mail", "profile", "send_a_quote_by_email", func(c *Ctx, q *model.Quote) error {
		var in struct{ Words string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		if !s.limit.Allow("quote|"+itoa(c.Station.ID), 60, time.Hour) {
			return errSlow
		}
		if err := c.App.Engine(c.Station.ID).MailQuote(q, in.Words); err != nil {
			return err
		}
		c.Audit("action", "quote", q.ID, q.Number+" "+q.Customer, nil)
		return c.JSON(q)
	})
	// A sponsor goes on air: it is up to who chooses what is played.
	on("POST", "/sponsors", "playlists", "make_the_sponsors_of_a_quote", func(c *Ctx, q *model.Quote) error {
		if err := c.App.Engine(c.Station.ID).QuoteSponsors(q); err != nil {
			return err
		}
		c.Audit("create", "sponsor", q.Sponsors[0], q.Customer, nil)
		return c.JSON(map[string]any{"sponsors": q.Sponsors})
	})
}

func sendSales(c *Ctx, x *model.AdSales) error {
	r, err := c.App.Engine(c.Station.ID).AdRoom(x)
	if err != nil {
		return err
	}
	return c.JSON(map[string]any{"sales": x, "room": r, "mail_ready": c.App.MailReady(), "locale": c.App.Settings().Locale})
}

func newQuote(c *Ctx) error {
	x, now := c.App.AdSales(c.Station.ID), time.Now().In(c.Loc())
	today := now.Format("2006-01-02")
	q := &model.Quote{Until: now.AddDate(0, 0, x.Valid).Format("2006-01-02"), Currency: x.Currency, Tax: x.Tax, TaxName: x.TaxName, Issuer: x.Issuer, Terms: x.Terms}
	if err := c.Bind(q); err != nil {
		return err
	}
	q.ID, q.StationID, q.State, q.Day, q.Sponsors, q.SentAt, q.CreatedAt = 0, c.Station.ID, "draft", today, []uint{}, nil, time.Now()
	if err := c.App.Engine(c.Station.ID).SaveQuote(q); err != nil {
		return err
	}
	c.Audit("create", "quote", q.ID, q.Number+" "+q.Customer, nil)
	return c.JSON(q)
}

func changeQuote(c *Ctx, q *model.Quote) error {
	if q.State != "draft" {
		return bad("a_quote_that_left_stays_as_it_is")
	}
	was := *q
	if err := c.Bind(q); err != nil {
		return err
	}
	q.ID, q.StationID, q.Number, q.State, q.Day, q.Sponsors, q.SentAt, q.CreatedAt = was.ID, was.StationID, was.Number, was.State, was.Day, was.Sponsors, was.SentAt, was.CreatedAt
	if err := c.App.Engine(c.Station.ID).SaveQuote(q); err != nil {
		return err
	}
	c.Audit("update", "quote", q.ID, q.Number+" "+q.Customer, nil)
	return c.JSON(q)
}

func quoteState(c *Ctx, q *model.Quote) error {
	var in struct{ State string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !slices.Contains([]string{"sent", "yes", "no"}, in.State) {
		return bad("invalid_data")
	}
	if len(q.Sponsors) > 0 {
		return bad("its_sponsors_are_there_already")
	}
	q.State = in.State
	if q.SentAt == nil {
		q.SentAt = new(time.Now())
	}
	if err := c.DB.Model(q).Select("State", "SentAt").Updates(q).Error; err != nil {
		return err
	}
	c.Audit("update", "quote", q.ID, q.Number+" "+q.Customer, nil)
	return c.JSON(q)
}
