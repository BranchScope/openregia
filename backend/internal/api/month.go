package api

import (
	"slices"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The page of the month, for who runs the station and, through a private link, for who has to read it without an account.

func (s *Server) monthRoutes(base string) {
	s.handle("GET", base+"/month", "station:reports", "the_page_of_a_month", monthPage)
	s.handle("GET", base+"/month/sponsors/{id}", "station:reports", "a_month_of_a_sponsor", sponsorMonth)
	s.handle("GET", base+"/month/post", "station:profile", "who_receives_the_page_of_the_month", monthPost)
	s.handle("PUT", base+"/month/post", "station:profile", "choose_who_receives_the_page_of_the_month", saveMonthPost)
	s.handle("POST", base+"/month/send", "station:profile", "send_the_page_of_a_month_now", sendMonth)
	s.handle("POST", base+"/month/link", "station:profile", "new_private_link_to_the_months", func(c *Ctx) error { return monthLink(c, true) })
	s.handle("DELETE", base+"/month/link", "station:profile", "close_the_private_link_to_the_months", func(c *Ctx) error { return monthLink(c, false) })
	s.handle("POST", base+"/month/sponsors/{id}/link", "station:profile", "new_private_link_for_a_sponsor", func(c *Ctx) error { return sponsorLink(c, true) })
	s.handle("DELETE", base+"/month/sponsors/{id}/link", "station:profile", "close_the_private_link_of_a_sponsor", func(c *Ctx) error { return sponsorLink(c, false) })
}

// askedMonth is the month in the address, or the last one that is over.
func (c *Ctx) askedMonth(l []string) string {
	if m := c.Q("m"); m != "" {
		return m
	}
	now := time.Now().In(c.Loc()).Format("2006-01")
	for _, m := range l {
		if m != now {
			return m
		}
	}
	return now
}

func monthPage(c *Ctx) error {
	e := c.App.Engine(c.Station.ID)
	l := e.Months()
	m, err := e.Month(c.askedMonth(l))
	if err != nil {
		return err
	}
	return c.JSON(map[string]any{"months": l, "page": m})
}

func sponsorMonth(c *Ctx) error {
	x, err := own[model.Campaign](c)
	if err != nil {
		return err
	}
	e := c.App.Engine(c.Station.ID)
	m, err := e.SponsorMonth(x, c.askedMonth(e.SponsorMonths(x.ID)))
	if err != nil {
		return err
	}
	return c.JSON(m)
}

func monthPost(c *Ctx) error {
	e, p := c.App.Engine(c.Station.ID), c.App.MonthPost(c.Station.ID)
	type sponsor struct {
		ID   uint   `json:"id"`
		Name string `json:"name"`
		Mail string `json:"mail"`
		Link string `json:"link"`
	}
	l := []sponsor{}
	var all []model.Campaign
	if err := c.DB.Where("station_id = ?", c.Station.ID).Order("name").Find(&all).Error; err != nil {
		return err
	}
	for i := range all {
		x := c.App.MonthSponsor(&all[i])
		l = append(l, sponsor{x.CampaignID, all[i].Name, x.Mail, e.MonthURL(x.Key, "", "")})
	}
	sent := []model.MonthSent{}
	if m := c.Q("m"); m != "" {
		if err := c.DB.Where("station_id = ? AND month = ?", c.Station.ID, m).Order("campaign_id, dest").Find(&sent).Error; err != nil {
			return err
		}
	}
	return c.JSON(map[string]any{"enabled": p.Enabled, "mails": p.Mails, "telegram": p.Telegram, "locale": p.Locale, "link": e.MonthURL(p.Key, "", ""), "sponsors": l, "sent": sent,
		"mail_ready": c.App.MailReady(), "bot": c.App.TelegramBot().Name})
}

func saveMonthPost(c *Ctx) error {
	p := struct {
		model.MonthPost
		Sponsors []struct {
			ID   uint   `json:"id"`
			Mail string `json:"mail"`
		} `json:"sponsors"`
	}{MonthPost: *c.App.MonthPost(c.Station.ID)}
	if err := c.Bind(&p); err != nil {
		return err
	}
	if p.Locale != "" {
		p.Locale = i18n.Match(p.Locale)
	}
	e, mails := c.App.Engine(c.Station.ID), map[uint]string{}
	for _, x := range p.Sponsors {
		mails[x.ID] = x.Mail
	}
	if err := e.SponsorMails(c.DB, mails); err != nil {
		return err
	}
	if err := e.SaveMonthPost(c.DB, &p.MonthPost); err != nil {
		return err
	}
	c.Audit("update", "page_of_the_month", "", c.Station.Name, nil)
	return monthPost(c)
}

func sendMonth(c *Ctx) error {
	var in struct {
		Month string `json:"month"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := c.App.Engine(c.Station.ID).SendMonth(in.Month); err != nil {
		return err
	}
	c.Audit("action", "page_of_the_month", in.Month, c.Station.Name, nil)
	return c.OK()
}

func monthLink(c *Ctx, on bool) error {
	if err := c.App.MonthLink(c.Station.ID, on); err != nil {
		return err
	}
	c.Audit("update", "page_of_the_month", "", c.Station.Name, nil)
	return c.OK()
}

func sponsorLink(c *Ctx, on bool) error {
	x, err := own[model.Campaign](c)
	if err != nil {
		return err
	}
	if err := c.App.SponsorLink(x, on); err != nil {
		return err
	}
	c.Audit("update", "page_of_the_month", itoa(x.ID), x.Name, nil)
	return c.OK()
}

// openMonth is the page behind a private link, which works also when the public page of the station is off. Only the months that
// are over: a page that changes every day is not a report.
func (s *Server) openMonth(c *Ctx) error {
	if !s.limit.Allow("month|"+c.Net(), 60, time.Minute) {
		return errSlow
	}
	sponsor, ok := c.App.MonthKey(c.Station.ID, c.R.PathValue("key"))
	if !ok {
		return errNotFound
	}
	c.W.Header().Set("Cache-Control", "no-store")
	c.W.Header().Set("X-Robots-Tag", "noindex")
	e := c.App.Engine(c.Station.ID)
	out := map[string]any{"station": c.Station.Name, "branding": publicBranding(c.Station), "sponsor": sponsor != nil, "months": []string{}, "page": nil}
	var l []string
	if sponsor != nil {
		l = e.SponsorMonths(sponsor.ID)
	} else if l = e.Months(); len(l) > 0 && l[0] == time.Now().In(c.Loc()).Format("2006-01") {
		l = l[1:]
	}
	if out["months"] = l; len(l) == 0 {
		return c.JSON(out)
	}
	month := c.askedMonth(l)
	if !slices.Contains(l, month) {
		return errNotFound
	}
	var err error
	if sponsor != nil {
		out["page"], err = e.SponsorMonth(sponsor, month)
	} else {
		out["page"], err = e.Month(month)
	}
	if err != nil {
		return err
	}
	return c.JSON(out)
}
