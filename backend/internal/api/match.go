package api

import (
	"time"

	"gorm.io/gorm"

	"openregia/internal/core"
	"openregia/internal/model"
)

// Live sports. See core/match.go.

var matches = resource[model.Match]{
	path: "matches", perm: "studio", class: "match", name: func(m *model.Match) string { return m.Home + " – " + m.Away },
	defaults: func(_ *Ctx, m *model.Match) {
		m.Sport, m.Page, m.Video, m.CreatedAt = "football", true, true, time.Now()
	},
	check: func(c *Ctx, old, m *model.Match) error {
		m.Key, m.Score, m.OverAt, m.SessionID = "", "", nil, 0
		if old != nil {
			m.Key, m.Score, m.OverAt, m.SessionID = old.Key, old.Score, old.OverAt, old.SessionID
		}
		if l := c.App.Engine(c.Station.ID).Live(); l != nil && m.IsOn && m.SessionID == 0 {
			m.SessionID = l.SessionID
		}
		return core.CheckMatch(m)
	},
	saved: func(c *Ctx, tx *gorm.DB, _, m *model.Match) error {
		if !m.IsOn {
			return nil
		}
		return tx.Model(&model.Match{}).Where("station_id = ? AND id <> ? AND is_on", c.Station.ID, m.ID).Update("is_on", false).Error // one at a time
	},
	leaving: func(c *Ctx, m *model.Match) func() {
		return func() { c.DB.Where("match_id = ?", m.ID).Delete(&model.MatchStep{}) }
	},
	after: func(c *Ctx, _, _ *model.Match) { c.App.Engine(c.Station.ID).MatchChanged() },
	hide:  func(m *model.Match) { m.Key = "" },
}

// matchView is what who keeps the score needs. Without news only the number of the steps.
type matchView struct {
	Match *model.Match      `json:"match,omitempty"`
	Steps []model.MatchStep `json:"steps,omitempty"`
	Rev   int64             `json:"rev"`
	Now   int64             `json:"now"`
}

func (s *Server) matchRoutes() {
	register(s, matches)
	s.handle("GET", station+"/matches/{id}/steps", "station:studio", "what_happened_in_a_match", func(c *Ctx) error { return stepsOf(c, "", nil) })
	s.handle("POST", station+"/matches/{id}/steps", "station:studio", "write_what_happens_in_a_match", func(c *Ctx) error {
		var in struct{ Ops []core.MatchOp }
		if err := c.Bind(&in); err != nil {
			return err
		}
		return stepsOf(c, c.User.Name, in.Ops)
	})
	s.handle("POST", station+"/matches/{id}/link", "station:studio", "another_link_for_who_keeps_the_score", func(c *Ctx) error {
		m, err := matches.find(c)
		if err != nil {
			return err
		}
		m.Key = core.Token(18)
		m.KeyHash = core.HashToken(m.Key)
		if err := c.DB.Model(m).Select("key", "key_hash").Updates(m).Error; err != nil {
			return err
		}
		c.Audit("update", "match", m.ID, m.Home+" – "+m.Away, nil)
		return c.JSON(m)
	})
	s.handle("GET", "/api/public/{station}/match", "public", "the_match_that_is_being_told", func(c *Ctx) error { return c.JSON(c.App.Engine(c.Station.ID).PublicMatch()) })
	s.handle("POST", "/api/public/{station}/match", "public", "keep_the_score_from_a_phone", s.keepScore)
}

func stepsOf(c *Ctx, by string, ops []core.MatchOp) error {
	m, err := matches.find(c)
	if err != nil {
		return err
	}
	if err := c.App.Engine(c.Station.ID).WriteMatch(m, by, ops); err != nil {
		return err
	}
	return tellMatch(c, m, -1)
}

func tellMatch(c *Ctx, m *model.Match, known int64) error {
	v := matchView{Rev: -1}
	if known >= 0 {
		if err := c.DB.Model(&model.MatchStep{}).Where("match_id = ?", m.ID).Count(&v.Rev).Error; err != nil {
			return err
		}
	}
	if known < 0 || v.Rev != known {
		v.Steps = c.App.MatchSteps(m)
		v.Rev = int64(len(v.Steps))
	}
	m.Key = ""
	v.Match, v.Now = m, time.Now().UnixMilli()
	return c.JSON(v)
}

// keepScore is the phone of a friend at the pitch: what they wrote goes up, what is known comes down. They ask again until they have an
// answer.
func (s *Server) keepScore(c *Ctx) error {
	var in struct {
		Token, Name string
		Ops         []core.MatchOp
		Rev         int64
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	e := c.App.Engine(c.Station.ID)
	m, err := e.MatchOf(in.Token)
	if err != nil {
		if !s.limit.Allow("match:"+c.Net(), 30, 10*time.Minute) {
			return errSlow
		}
		return &Error{403, err, "gone"}
	}
	if len(in.Ops) > 500 {
		in.Ops = in.Ops[:500] // the others next time
	}
	if err := e.WriteMatch(m, core.Clip(core.OneLine(in.Name), 40), in.Ops); err != nil {
		return err
	}
	return tellMatch(c, m, in.Rev)
}
