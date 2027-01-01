package api

import (
	"cmp"

	"openregia/internal/core"
	"openregia/internal/model"
)

// singingRoutes: where the singing starts in a track, for whoever talks over its beginning.
func (s *Server) singingRoutes() {
	const base = station + "/media/singing"

	s.handle("GET", base, "station:view", "where_the_singing_starts_in_the_library", listSinging)
	s.handle("POST", base+"/search", "station:media", "listen_for_where_the_singing_starts", searchSinging)
	s.handle("GET", station+"/media/{id}/singing", "station:view", "where_the_singing_starts_in_a_track", trackSinging)
	s.handle("POST", station+"/media/{id}/singing", "station:media", "listen_to_a_track_now", hearSinging)
	s.handle("PUT", station+"/media/{id}/singing", "station:media", "say_where_the_singing_starts", setSinging)
}

// runUp is what the desk needs to count: the point, and from where the track plays on air.
type runUp struct {
	core.Singing
	Start float64 `json:"start"`
}

func (c *Ctx) runUp(m *model.Media) runUp {
	in, _ := core.Cues(m, c.Station.Broadcast)
	return runUp{c.App.SingingOf(m), in}
}

func trackSinging(c *Ctx) error {
	m, err := c.media()
	if err != nil {
		return err
	}
	return c.JSON(c.runUp(m))
}

// hearSinging listens to the sound, whatever the lyrics say: it also answers with what was heard.
func hearSinging(c *Ctx) error {
	m, err := c.media()
	if err != nil {
		return err
	}
	if err := c.App.Listen(c.R.Context(), m); err != nil {
		return err
	}
	var h model.MediaSinging
	if err := c.DB.First(&h, m.ID).Error; err != nil {
		return err
	}
	return c.JSON(map[string]any{"at": h.At, "known": c.runUp(m)})
}

func setSinging(c *Ctx) error {
	m, err := c.media()
	if err != nil {
		return err
	}
	var in struct{ Vocals *float64 }
	if err := c.Bind(&in); err != nil {
		return err
	}
	was := toMap(m)
	m.Vocals = in.Vocals
	if err := checkCues(m); err != nil {
		return err
	}
	if err := c.DB.Model(m).Select("Vocals").Updates(m).Error; err != nil {
		return err
	}
	c.Audit("update", "track", m.ID, cmp.Or(m.Title, m.Path), diff(was, toMap(m)))
	c.App.StorageChanged(m.StorageID)
	return c.JSON(c.runUp(m))
}

func searchSinging(c *Ctx) error {
	var in struct{ Mode string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !oneOf(in.Mode, "", core.DoublesOnce, core.DoublesAlways) {
		return bad("invalid_data")
	}
	if err := c.App.LookForSinging(c.Station.MediaStorageID, in.Mode); err != nil {
		return err
	}
	return c.OK()
}

// listSinging gives the tracks of one kind: heard (to be checked), nobody (none was heard), hand, and lyrics.
func listSinging(c *Ctx) error {
	sid, kind := c.Station.MediaStorageID, c.Q("kind")
	if kind == "" {
		kind = "heard"
	}
	ms, total, err := c.App.TracksBySinging(sid, kind, c.QInt("offset", 0, 1<<30), c.QInt("limit", 30, 100))
	if err != nil {
		return err
	}
	type row struct {
		model.Media
		Singing runUp `json:"singing"`
	}
	rows := make([]row, len(ms))
	for i, s := range c.App.SingingOfAll(ms) {
		in, _ := core.Cues(&ms[i], c.Station.Broadcast)
		rows[i] = row{ms[i], runUp{s, in}}
	}
	return c.JSON(map[string]any{"search": c.App.SingHuntOf(sid), "rows": rows, "total": total})
}
