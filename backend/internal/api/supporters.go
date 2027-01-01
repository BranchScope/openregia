package api

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/vault"
)

// The address of their own that who gives something receives: what it gives, who has one, and what they see on the page.

func (s *Server) supporterRoutes() {
	base := station + "/supporters"
	s.handle("GET", base, "station:profile", "who_has_an_address_of_their_own", listSupporters)
	s.handle("PUT", base, "station:profile", "choose_what_who_gives_receives", saveSupportPlan)
	s.handle("POST", base, "station:profile", "give_an_address_by_hand", func(c *Ctx) error { return putSupporter(c, &model.Supporter{StationID: c.Station.ID}) })
	s.handle("PUT", base+"/{id}", "station:profile", "change_a_supporter", func(c *Ctx) error {
		x, err := own[model.Supporter](c)
		if err != nil {
			return err
		}
		return putSupporter(c, x)
	})
	s.handle("POST", base+"/{id}/address", "station:profile", "give_a_supporter_a_new_address", func(c *Ctx) error {
		x, err := own[model.Supporter](c)
		if err != nil {
			return err
		}
		e := c.App.Engine(c.Station.ID)
		if err := e.SaveSupporter(x, true); err != nil {
			return err
		}
		c.Audit("update", "supporter", x.ID, x.Name, nil)
		e.MailSupporter(x)
		return c.JSON(x)
	})
	s.handle("POST", base+"/{id}/mail", "station:profile", "send_a_supporter_their_address_again", func(c *Ctx) error {
		x, err := own[model.Supporter](c)
		if err != nil {
			return err
		}
		if x.Email == "" {
			return bad("no_recipient")
		}
		if !c.App.MailReady() {
			return bad("first_set_up_the_email_server")
		}
		c.App.Engine(c.Station.ID).MailSupporter(x)
		return c.OK()
	})
	s.handle("DELETE", base+"/{id}", "station:profile", "remove_a_supporter", func(c *Ctx) error {
		x, err := own[model.Supporter](c)
		if err != nil {
			return err
		}
		if err := c.App.Engine(c.Station.ID).DropSupporter(x); err != nil {
			return err
		}
		c.Audit("delete", "supporter", x.ID, x.Name, nil)
		return c.OK()
	})
}

func listSupporters(c *Ctx) error {
	e := c.App.Engine(c.Station.ID)
	l := []*model.Supporter{}
	if err := c.DB.Where("station_id = ?", c.Station.ID).Order("id DESC").Limit(2000).Find(&l).Error; err != nil {
		return err
	}
	var n []struct {
		SupporterID uint
		N           int64
	}
	c.DB.Model(&model.Gift{}).Select("supporter_id, count(*) AS n").Where("station_id = ? AND supporter_id > 0", c.Station.ID).Group("supporter_id").Scan(&n)
	for _, x := range l {
		for _, g := range n {
			if g.SupporterID == x.ID {
				x.Gifts = g.N
			}
		}
		if vault.Locked(x.Code) {
			x.Code = ""
		}
	}
	st := c.Station.ShortName
	return c.JSON(map[string]any{"plan": e.SupportPlan(), "list": l, "mail_ready": c.App.MailReady(), "qualities": e.Ways(),
		"listen": c.App.URL("/listen/" + st + "/"), "page": c.App.URL("/" + st + "#code="), "thanks": c.App.URL("/" + st + "/thanks")})
}

func saveSupportPlan(c *Ctx) error {
	e := c.App.Engine(c.Station.ID)
	p, was := *e.SupportPlan(), *e.SupportPlan()
	if err := c.Bind(&p); err != nil {
		return err
	}
	p.ID, p.StationID, p.Currency = was.ID, c.Station.ID, strings.ToUpper(strings.TrimSpace(p.Currency))
	switch {
	case p.Least < 0 || p.Least > 1e12:
		return bad("write_an_amount")
	case len(p.Currency) != 3 || strings.Trim(p.Currency, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "":
		return bad("choose_a_currency")
	case p.Days < 1 || p.Days > 3660:
		return bad("the_days_go_from_1_to_3660")
	}
	p.Places = min(max(p.Places, 0), 1000)
	if p.PlaylistID > 0 && c.DB.Where("station_id = ? AND source = ?", c.Station.ID, model.SourceSongs).First(&model.Playlist{}, p.PlaylistID).Error != nil {
		return bad("choose_another_playlist")
	}
	if err := c.DB.Save(&p).Error; err != nil {
		return err
	}
	c.Audit("update", "support_plan", c.Station.ID, c.Station.Name, diff(toMap(was), toMap(p)))
	e.SupportChanged()
	if was.IsEnabled != p.IsEnabled || was.NoAds != p.NoAds {
		c.App.SyncLocal(c.Station.ID)
	}
	return listSupporters(c)
}

func putSupporter(c *Ctx, x *model.Supporter) error {
	e, made := c.App.Engine(c.Station.ID), x.ID == 0
	in := struct {
		Name, Email string
		Until       *time.Time
		IsOff       bool `json:"is_off"`
		Seen        bool // somebody of the station knows that the places were too many
	}{x.Name, x.Email, x.Until, x.IsOff, false}
	if err := c.Bind(&in); err != nil {
		return err
	}
	x.Name, x.Email, x.Until, x.IsOff = in.Name, in.Email, in.Until, in.IsOff
	if in.Seen {
		x.CrowdAt, x.Most = nil, 0
	}
	if err := core.CheckSupporter(x); err != nil {
		return err
	}
	if x.Name == "" && x.Email == "" {
		return bad("write_a_name_or_an_email")
	}
	if err := e.SaveSupporter(x, false); err != nil {
		return err
	}
	if made {
		c.Audit("create", "supporter", x.ID, x.Name, nil)
		e.MailSupporter(x)
		c.code = http.StatusCreated
	} else {
		c.Audit("update", "supporter", x.ID, x.Name, nil)
	}
	return c.JSON(x)
}

// ---------------------------------------------------------------- on the page of the station

// supporterSees is what who has a code finds on the page.
func supporterSees(c *Ctx, x *model.Supporter) error {
	e := c.App.Engine(c.Station.ID)
	ways := []core.MountView{}
	good := core.Lasts(x)
	if good {
		ways = e.Ways()
	}
	return c.JSON(map[string]any{"code": x.Code, "until": x.Until, "good": good, "no_ads": good && e.SupportPlan().NoAds, "address": e.SupportURL(x), "qualities": ways})
}

// openSupporter reads a code.
func (s *Server) openSupporter(c *Ctx) error {
	if !s.limit.Allow("supporter|"+c.Net(), 20, time.Minute) {
		return errSlow
	}
	var in struct{ Code string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	x := c.App.Engine(c.Station.ID).SupporterOf(in.Code)
	if x == nil {
		return &Error{404, i18n.Err("this_code_is_not_right"), ""}
	}
	return supporterSees(c, x)
}

// findSupporter is for who has just given: with the number of the payment they read their code, with an email it is sent there.
func (s *Server) findSupporter(c *Ctx) error {
	var in struct{ Ref, Email string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	e := c.App.Engine(c.Station.ID)
	if in.Ref != "" {
		if !s.limit.Allow("supporter-ref|"+c.Net(), 30, time.Minute) {
			return errSlow
		}
		if x := e.FindSupporter(in.Ref); x != nil {
			return supporterSees(c, x)
		}
		return &Error{404, i18n.Err("this_payment_has_not_arrived"), ""}
	}
	if !c.App.MailReady() {
		return bad("the_station_cant_send_emails")
	}
	if _, err := normEmail(in.Email); err != nil {
		return err
	}
	if !s.limit.Allow("supporter-mail|"+c.Net(), 5, time.Hour) || !s.limit.Allow("supporter-mail|"+strings.ToLower(strings.TrimSpace(in.Email)), 3, time.Hour) {
		return errSlow
	}
	e.RemindSupporter(in.Email)
	return c.OK()
}

// gives is what the page says about it. nil: nothing.
func gives(a *core.App, st *model.Station) map[string]any {
	e := a.Engine(st.ID)
	p := e.SupportPlan()
	if !p.IsEnabled {
		return nil
	}
	return map[string]any{"least": p.Least, "currency": p.Currency, "days": p.Days, "no_ads": p.NoAds, "quality": slices.ContainsFunc(e.Mounts(), func(m model.Mount) bool { return m.OnlySupporters }), "mail": a.MailReady()}
}

// checkOnlySupporters keeps a stream for everybody.
func checkOnlySupporters(c *Ctx, m *model.Mount) error {
	if !m.OnlySupporters {
		return nil
	}
	if m.IsDefault {
		return bad("the_main_quality_is_for_everybody")
	}
	var n int64
	if c.DB.Model(&model.Mount{}).Where("station_id = ? AND id <> ? AND NOT only_supporters", c.Station.ID, m.ID).Count(&n); n == 0 {
		return bad("keep_a_quality_for_everybody")
	}
	m.IsVisible = false
	return nil
}
