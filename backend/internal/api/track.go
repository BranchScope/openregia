package api

import (
	"openregia/internal/core"
	"openregia/internal/model"
)

// trackRoutes is the page with everything about a track.
func (s *Server) trackRoutes() {
	s.handle("GET", station+"/tracks/{ref}", "station:view", "everything_about_a_track", trackPage)
}

// trackPage answers with what whoever asks may see: how it goes is for who sees the statistics.
func trackPage(c *Ctx) error {
	t, err := c.App.FindTrack(c.Station, c.R.PathValue("ref"))
	if err != nil {
		return err
	}
	out := map[string]any{"track": t, "words": nil, "versions": []core.TrackVersion{}, "playlists": []any{}, "numbers": nil}
	if t.Media != nil {
		m := c.withPlaylists([]model.Media{*t.Media})[0]
		t.Media = &m
		out["playlists"], out["words"] = m.Playlists, c.App.TrackWords(&m)
		if out["versions"], err = c.App.TrackVersions(c.Station, &m); err != nil {
			return err
		}
	}
	if core.CanStation(c.User, c.Station.ID, "reports") {
		if out["numbers"], err = c.App.TrackNumbers(c.Station, t); err != nil {
			return err
		}
	}
	return c.JSON(out)
}
