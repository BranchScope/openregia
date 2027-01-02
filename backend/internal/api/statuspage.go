package api

import (
	"html"
	"slices"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/model"
)

// The page that says to everybody whether the station works, and what the station writes on it.

var statusWorks = resource[model.StatusWork]{
	path: "planned-works", perm: "profile", class: "planned_work", name: func(w *model.StatusWork) string { return clip(w.Text, 60) },
	defaults: func(c *Ctx, w *model.StatusWork) { w.Parts = []string{} },
	check:    func(c *Ctx, old, w *model.StatusWork) error { return asBad(core.CheckStatusWork(w)) },
	after: func(c *Ctx, old, v *model.StatusWork) {
		c.App.WorksChanged()
		c.App.StatusTurned(c.App.Engine(c.Station.ID))
	},
}

func (s *Server) statusRoutes() {
	register(s, statusWorks)
	base := station + "/status-page"
	s.handle("GET", base, "station:profile", "the_page_with_the_state_of_the_station", statusCard)
	s.handle("PUT", base, "station:profile", "change_the_page_with_the_state", func(c *Ctx) error {
		e := c.App.Engine(c.Station.ID)
		old := e.Station().Status
		x := old
		x.Hide = nil // what comes takes the place of what was there, and does not mix with it
		if err := c.Bind(&x); err != nil {
			return err
		}
		if x.Hide == nil {
			x.Hide = slices.Clone(old.Hide)
		}
		if err := e.SaveStatus(c.DB, x); err != nil {
			return asBad(err)
		}
		c.Audit("update", "status_page", "", c.Station.Name, nil)
		return statusCard(c)
	})
	s.handle("PUT", base+"/stops/{id}", "station:profile", "write_why_something_stopped", func(c *Ctx) error {
		var in struct {
			Note string `json:"note"`
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		note := strings.TrimSpace(core.Clean(in.Note))
		q := c.DB.Model(&model.StatusStop{}).Where("station_id = ? AND id = ? AND what <> 'watch'", c.Station.ID, c.ID("id")).Update("note", clip(note, 300))
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected == 0 {
			return errNotFound
		}
		c.App.StatusTurned(c.App.Engine(c.Station.ID))
		return statusCard(c)
	})
}

func statusCard(c *Ctx) error {
	e := c.App.Engine(c.Station.ID)
	st := e.Station()
	hide := st.Status.Hide
	if hide == nil {
		hide = []string{}
	}
	out := map[string]any{"on": st.Status.On, "hide": hide, "line": st.Status.Line, "line_at": st.Status.LineAt, "address": c.App.URL("/" + st.ShortName + "/status"), "silence": st.Broadcast.SilenceSeconds > 0, "video": len(e.Lives()) > 0, "view": nil}
	if st.Status.On {
		v, err := e.StatusView()
		if err != nil {
			return err
		}
		out["view"] = v
	}
	return c.JSON(out)
}

func (s *Server) publicStatus(pub func(method, sub, summary string, open bool, fn Handler)) {
	open := func(fn func(c *Ctx, e *core.Engine) error) Handler {
		return func(c *Ctx) error {
			e := c.App.Engine(c.Station.ID)
			if !e.Current().Status.On {
				return errNotFound
			}
			if !s.limit.Allow("status|"+c.Net(), 120, time.Minute) {
				return errSlow
			}
			c.W.Header().Set("Cache-Control", "public, max-age=10")
			return fn(c, e)
		}
	}
	pub("GET", "/status", "how_the_station_is_doing", true, open(func(c *Ctx, e *core.Engine) error {
		v, err := e.StatusView()
		if err != nil {
			return err
		}
		return c.JSON(map[string]any{"view": v, "branding": publicBranding(c.Station), "page": c.Station.EnablePublicPage && c.Station.IsEnabled})
	}))
	pub("GET", "/status/feed", "what_stopped_as_a_feed", true, open(func(c *Ctx, e *core.Engine) error {
		base := c.App.Settings().BaseURL
		if base == "" {
			base = "http://" + c.R.Host
			if c.App.Secure(c.R) {
				base = "https://" + c.R.Host
			}
		}
		b, err := e.StatusFeed(strings.TrimRight(base, "/"))
		if err != nil {
			return err
		}
		c.W.Header().Set("Content-Type", "application/atom+xml; charset=utf-8")
		c.W.Header().Set("Cache-Control", "public, max-age=60")
		_, err = c.W.Write(b)
		return err
	}))
}

// statusHead is what goes at the top of the page, when the station has it: it is there even without a page for who listens.
func (s *Server) statusHead(st *model.Station) []byte {
	name := s.app.T("how_name_is_doing", "name", st.Name)
	desc := s.app.T("whether_it_works_and_what_stopped")
	return []byte("<title>" + html.EscapeString(name) + `</title><meta name="description" content="` + html.EscapeString(desc) + `"><meta property="og:title" content="` + html.EscapeString(name) + `"><meta property="og:description" content="` + html.EscapeString(desc) +
		`"><link rel="alternate" type="application/atom+xml" title="` + html.EscapeString(name) + `" href="/api/public/` + html.EscapeString(st.ShortName) + `/status/feed">`)
}
