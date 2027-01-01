package api

import (
	"strings"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// detailRoutes: what an open encyclopedia knows about the tracks, and their files do not say.
func (s *Server) detailRoutes() {
	const base = station + "/media/details"

	s.handle("GET", base, "station:media", "the_details_found_for_the_tracks", listDetails)
	s.handle("POST", base+"/search", "station:media", "look_for_the_missing_details", searchDetails)
	s.handle("PUT", base+"/key", "station:media", "the_key_to_recognize_tracks_by_their_sound", setSoundKey)
	s.handle("POST", base+"/accept", "station:media", "accept_the_details_found", acceptDetails)
	s.handle("POST", base+"/refuse", "station:media", "refuse_the_details_found", refuseDetails)
	s.handle("GET", station+"/media/{id}/details", "station:media", "the_details_found_for_a_track", getDetails)
	s.handle("POST", station+"/media/{id}/details", "station:media", "look_for_the_missing_details_of_a_track", findDetails)
	s.handle("GET", station+"/media/{id}/details/cover", "station:media", "the_cover_found_for_a_track", proposedCover)
}

func listDetails(c *Ctx) error {
	sid := c.Station.MediaStorageID
	state := c.Q("state")
	if state == "" {
		state = model.DetailOpen
	}
	list, total, err := c.App.Detailed(sid, state, c.QInt("offset", 0, 1<<30), c.QInt("limit", 25, 100))
	if err != nil {
		return err
	}
	return c.JSON(map[string]any{"search": c.App.DetailsOf(sid), "counts": c.App.DetailCounts(sid), "tracks": list, "total": total})
}

func searchDetails(c *Ctx) error {
	var in struct {
		Mode *string
		IDs  []uint
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	sid := c.Station.MediaStorageID
	if in.Mode == nil {
		if len(in.IDs) == 0 || len(in.IDs) > 1000 {
			return bad("invalid_data")
		}
		n, err := c.App.AskDetails(sid, in.IDs)
		if err != nil {
			return err
		}
		return c.JSON(map[string]any{"done": n})
	}
	if !oneOf(*in.Mode, "", core.DetailsOnce, core.DetailsAlways) {
		return bad("invalid_data")
	}
	if err := c.App.SetDetails(sid, *in.Mode); err != nil {
		return err
	}
	return c.OK()
}

func setSoundKey(c *Ctx) error {
	var in struct{ Key string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	in.Key = strings.TrimSpace(in.Key)
	if len(in.Key) > 100 || strings.ContainsAny(in.Key, " \t\r\n") {
		return bad("acoustid_refuses_the_key")
	}
	if err := c.App.SetAcoustID(c.R.Context(), c.Station.MediaStorageID, in.Key); err != nil {
		if core.Explain(err) == i18n.Note("acoustid_refuses_the_key") {
			return bad("acoustid_refuses_the_key")
		}
		return bad("the_key_was_not_checked", "error", core.ExplainService(err))
	}
	return c.OK()
}

func acceptDetails(c *Ctx) error {
	var in struct {
		Sure   bool
		Tracks []core.Answer
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !in.Sure && len(in.Tracks) == 0 || len(in.Tracks) > 1000 {
		return bad("invalid_data")
	}
	n, err := c.App.AcceptDetails(c.Station.MediaStorageID, in.Tracks, in.Sure, c.Station.Broadcast.WriteTags)
	if err != nil {
		return err
	}
	return c.JSON(map[string]any{"done": n})
}

func refuseDetails(c *Ctx) error {
	var in struct {
		IDs  []uint
		Back bool
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if len(in.IDs) == 0 || len(in.IDs) > 1000 {
		return bad("invalid_data")
	}
	n, err := c.App.RefuseDetails(c.Station.MediaStorageID, in.IDs, !in.Back)
	if err != nil {
		return err
	}
	return c.JSON(map[string]any{"done": n})
}

func (c *Ctx) detailsOf(m *model.Media) error {
	var d model.MediaDetail
	if c.DB.Limit(1).Find(&d, m.ID).RowsAffected == 0 {
		return c.JSON(map[string]any{"details": nil, "lacks": core.Lacks(m)})
	}
	return c.JSON(map[string]any{"details": d, "lacks": core.Lacks(m)})
}

func getDetails(c *Ctx) error {
	m, err := c.media()
	if err != nil {
		return err
	}
	return c.detailsOf(m)
}

func findDetails(c *Ctx) error {
	m, err := c.media()
	if err != nil {
		return err
	}
	if _, err := c.App.FindDetails(c.R.Context(), m); err != nil {
		return bad("the_encyclopedia_does_not_answer", "error", core.ExplainService(err))
	}
	return c.detailsOf(m)
}

func proposedCover(c *Ctx) error {
	m, err := c.media()
	if err != nil {
		return err
	}
	if !serveImage(c, c.App.ProposedArt(m)) {
		return errNotFound
	}
	return nil
}
