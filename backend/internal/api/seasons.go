package api

import (
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// Special periods: programming that begins on a date and goes away by itself. See core/season.go.

func (s *Server) seasonRoutes() { register(s, seasons) }

var seasons = resource[model.Season]{
	path: "seasons", perm: "playlists", class: "period_of_programming", name: func(m *model.Season) string { return m.Name },
	defaults: func(_ *Ctx, m *model.Season) {
		m.IsEnabled, m.CreatedAt, m.Color = true, time.Now(), "#c2410c"
		m.Playlists, m.Clocks, m.DJs = []model.SeasonPlaylist{}, []model.SeasonClock{}, []model.SeasonDJ{}
	},
	check: func(c *Ctx, _, m *model.Season) error {
		if m.Color != "" && !hexColor.MatchString(m.Color) {
			return bad("the_color_must")
		}
		if m.Theme != "" && !oneOf(m.Theme, looks...) && !ownTheme(&c.Station.Branding, m.Theme) {
			m.Theme = "" // it was deleted
		}
		for _, x := range m.Playlists {
			if err := checkSchedule(x.Times); err != nil {
				return err
			}
		}
		for _, x := range m.DJs {
			if err := checkSchedule(x.Times); err != nil {
				return err
			}
		}
		if err := c.App.CheckSeason(c.Station, m); err != nil {
			return &Error{400, err, ""}
		}
		return nil
	},
	after: func(c *Ctx, _, _ *model.Season) { c.App.Engine(c.Station.ID).SeasonsChanged() },
	show: func(c *Ctx, l []*model.Season) {
		for _, m := range l {
			m.From, m.To, _ = core.SeasonSpan(m, c.Loc())
			m.State = core.SeasonState(m, time.Now())
		}
	},
}

func ownTheme(b *model.Branding, id string) bool {
	for _, t := range b.Themes {
		if t.ID == id {
			return true
		}
	}
	return false
}

// tried is the special period that a rehearsal asks for, ready or not.
func tried(c *Ctx) (*model.Season, error) {
	id := c.QInt("season", 0, 1<<31-1)
	if id == 0 {
		return nil, nil
	}
	var m model.Season
	if err := c.DB.Where("station_id = ?", c.Station.ID).First(&m, id).Error; err != nil {
		return nil, err
	}
	var err error
	if m.From, m.To, err = core.SeasonSpan(&m, c.Loc()); err != nil {
		return nil, &Error{400, err, ""}
	}
	if !m.To.After(time.Now()) {
		return nil, &Error{400, i18n.Err("this_period_is_over"), ""}
	}
	return &m, nil
}
