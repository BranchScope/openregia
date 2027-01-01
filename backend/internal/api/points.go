package api

import (
	"cmp"
	"math"
	"strconv"

	"gorm.io/gorm/clause"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

const mostPoints = 8 // per track: as many as the keys of the desk

// pointRoutes: the points of a track that a DJ goes back to, and its beat.
func (s *Server) pointRoutes() {
	const base = station + "/media/{id}/points"

	s.handle("GET", base, "station:practice", "points_and_beat_of_a_track", trackPoints)
	s.handle("PUT", base+"/{n}", "station:studio", "put_a_point_in_a_track", setPoint)
	s.handle("DELETE", base+"/{n}", "station:studio", "take_a_point_away_from_a_track", dropPoint)
}

func (c *Ctx) mayPoint() bool {
	return core.CanStation(c.User, c.Station.ID, "studio") && (c.Station.Broadcast.CuePoints != "music" || core.CanStation(c.User, c.Station.ID, "media"))
}

func trackPoints(c *Ctx) error {
	m, err := c.media()
	if err != nil {
		return err
	}
	l := []model.MediaPoint{}
	if err := c.DB.Where("media_id = ?", m.ID).Order("n").Find(&l).Error; err != nil {
		return err
	}
	wait := !m.Measured && m.Analyzed && m.Length > 30
	if wait { // nobody needed its tempo until now
		c.App.Jobs.Measure(m.ID)
	}
	first, period := core.Beats(m)
	return c.JSON(map[string]any{"points": l, "may": c.mayPoint(), "bpm": m.BPM, "first": first, "period": period, "measuring": wait})
}

// point is the track and the number of the point they ask for, if they may change it.
func (c *Ctx) point() (*model.Media, int, error) {
	if !c.mayPoint() {
		return nil, 0, &Error{403, i18n.Err("only_who_manages_the_music_changes_the_points"), ""}
	}
	n, _ := strconv.Atoi(c.R.PathValue("n"))
	if n < 1 || n > mostPoints {
		return nil, 0, bad("invalid_data")
	}
	m, err := c.media()
	return m, n, err
}

func setPoint(c *Ctx) error {
	m, n, err := c.point()
	if err != nil {
		return err
	}
	var in struct {
		At   float64
		Name string
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if math.IsNaN(in.At) || in.At < 0 || m.Length > 0 && in.At > m.Length {
		return bad("this_point_is_outside_the_track")
	}
	p := model.MediaPoint{MediaID: m.ID, N: n, At: in.At, Name: clip(in.Name, 24)}
	if err := c.DB.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "media_id"}, {Name: "n"}}, DoUpdates: clause.AssignmentColumns([]string{"at", "name"})}).Create(&p).Error; err != nil {
		return err
	}
	c.Audit("update", "track", m.ID, cmp.Or(m.Title, m.Path), map[string]any{"point_" + itoa(uint(n)): []any{nil, math.Round(in.At*10) / 10}})
	return c.JSON(p)
}

func dropPoint(c *Ctx) error {
	m, n, err := c.point()
	if err != nil {
		return err
	}
	r := c.DB.Where("media_id = ? AND n = ?", m.ID, n).Delete(&model.MediaPoint{})
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected == 0 {
		return errNotFound
	}
	c.Audit("update", "track", m.ID, cmp.Or(m.Title, m.Path), map[string]any{"point_" + itoa(uint(n)): []any{true, nil}})
	return c.OK()
}
