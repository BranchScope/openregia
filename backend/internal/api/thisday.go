package api

import (
	"context"
	"net/http"
	"time"

	"gorm.io/gorm/clause"

	"openregia/internal/core"
	"openregia/internal/model"
)

// thisDayRoutes: what was on air on the same day of the years before, ready to be played again.
func (s *Server) thisDayRoutes() {
	const base = station + "/on-this-day"
	s.handle("GET", base, "station:podcasts", "what_was_on_air_on_this_day", func(c *Ctx) error {
		e := c.App.Engine(c.Station.ID)
		day := time.Now().In(e.Loc())
		if d := c.Q("date"); d != "" {
			var err error
			if day, err = time.ParseInLocation(time.DateOnly, d, e.Loc()); err != nil || day.Year() < 1950 || day.Year() > 2200 {
				return bad("this_date_is_not_valid")
			}
		}
		hears, _, _ := c.App.Hears()
		return c.JSON(map[string]any{"date": day.Format(time.DateOnly), "days": c.App.PastDays(e, day), "morning": c.App.PastMorning(c.Station.ID), "hears": hears})
	})
	type which struct {
		Date  string `json:"date"`
		Key   string `json:"key"`
		Title string `json:"title"`
		When  string `json:"when"` // now, next, queue, or nothing: only in the music
	}
	s.handle("GET", base+"/listen", "station:podcasts", "hear_a_moment_of_the_past", func(c *Ctx) error {
		e := c.App.Engine(c.Station.ID)
		m, err := c.App.PastMoment(e, c.Q("date"), c.Q("key"))
		if err != nil {
			return &Error{404, err, ""}
		}
		ctx, cancel := context.WithTimeout(c.R.Context(), 4*time.Minute)
		defer cancel()
		file, done, err := c.App.PastSound(ctx, e, m)
		if err != nil {
			return &Error{400, err, ""}
		}
		defer done()
		c.W.Header().Set("Content-Type", "audio/mpeg")
		c.W.Header().Set("Cache-Control", "no-store")
		http.ServeFile(c.W, c.R, file)
		return nil
	})
	s.handle("POST", base+"/play", "station:podcasts", "play_a_moment_of_the_past_again", func(c *Ctx) error {
		var in which
		if err := c.Bind(&in); err != nil {
			return err
		}
		need := "broadcast"
		switch in.When {
		case "now", "next", "queue":
		case "":
			need = "media"
		default:
			return bad("invalid_data")
		}
		if !core.CanStation(c.User, c.Station.ID, need) {
			return errDenied
		}
		e := c.App.Engine(c.Station.ID)
		m, err := c.App.PastMoment(e, in.Date, in.Key)
		if err != nil {
			return &Error{404, err, ""}
		}
		if in.Title = clip(in.Title, 150); in.Title == "" {
			if in.Title = m.Title; in.Title == "" {
				return bad("give_it_a_title")
			}
		}
		ctx, cancel := context.WithTimeout(c.R.Context(), 10*time.Minute)
		defer cancel()
		f, err := c.App.PlayAgain(ctx, e, m, in.Title, in.When)
		if err != nil {
			return &Error{400, err, ""}
		}
		c.Audit("action", "past_moment", f.ID, in.Title, nil)
		return c.JSON(map[string]any{"media_id": f.ID, "title": f.Title})
	})
	s.handle("POST", base+"/hide", "station:podcasts", "do_not_offer_a_moment_again", func(c *Ctx) error {
		var in which
		if err := c.Bind(&in); err != nil {
			return err
		}
		e := c.App.Engine(c.Station.ID)
		m, err := c.App.PastMoment(e, in.Date, in.Key)
		if err != nil {
			return &Error{404, err, ""}
		}
		if err := c.App.HidePast(e, m.Key); err != nil {
			return err
		}
		c.Audit("update", "past_moment", m.Key, m.Title, nil)
		return c.OK()
	})
	s.handle("PUT", base+"/morning", "station:podcasts", "choose_the_message_of_the_morning", func(c *Ctx) error {
		w := c.App.PastMorning(c.Station.ID)
		on := w.IsOn
		if err := c.Bind(w); err != nil {
			return err
		}
		if err := checkHours(nil, w.Time, w.Time); err != nil {
			return err
		}
		if _, ok := core.FindVoice(w.Voice); !ok && w.Voice != "" {
			return bad("choose_a_voice")
		}
		w.StationID, w.Speed = c.Station.ID, max(0.5, min(w.Speed, 2))
		if now := time.Now().In(c.Loc()); w.IsOn && !on && now.Hour()*100+now.Minute() >= w.Time { // from tomorrow
			w.Last = now.Format(time.DateOnly)
		}
		if err := c.DB.Clauses(clause.OnConflict{UpdateAll: true}).Create(w).Error; err != nil {
			return err
		}
		c.Audit("update", "past_moment", "", "", nil)
		return c.JSON(w)
	})
}
