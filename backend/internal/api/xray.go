package api

import (
	"slices"

	"openregia/internal/core"
	"openregia/internal/model"
)

// xrayRoutes: the files with something wrong in them.
func (s *Server) xrayRoutes() {
	const base = station + "/media/xray"

	s.handle("GET", base, "station:media", "the_files_with_something_wrong", listXrays)
	s.handle("POST", base+"/search", "station:media", "look_for_the_files_with_something_wrong", searchXrays)
	s.handle("POST", base+"/leave", "station:media", "leave_some_files_as_they_are", leaveXrays)
	s.handle("GET", station+"/media/{id}/xray", "station:media", "the_xray_of_a_track", getXray)
	s.handle("POST", station+"/media/{id}/xray", "station:media", "take_the_xray_of_a_track", takeXray)
	s.handle("POST", station+"/media/{id}/replace", "station:media", "put_another_file_in_the_place_of_a_track", replaceMedia)
	s.handle("POST", station+"/media/{id}/mend", "station:media", "put_right_what_can_be_without_touching_the_file", mendMedia)
}

// withFaults adds what was found in the files of a page of tracks, but for the ones left as they are.
func (c *Ctx) withFaults(ms []model.Media) []model.Media {
	ids := make([]uint, len(ms))
	for i := range ms {
		ids[i] = ms[i].ID
	}
	var xs []model.MediaXray
	c.DB.Where("media_id IN ? AND worst > 0 AND NOT as_is", append(ids, 0)).Find(&xs)
	for _, x := range xs {
		i := slices.Index(ids, x.MediaID)
		for _, f := range x.Faults {
			ms[i].Faults = append(ms[i].Faults, f.Kind)
		}
	}
	return ms
}

func listXrays(c *Ctx) error {
	sid := c.Station.MediaStorageID
	list, total, err := c.App.Rayed(sid, c.Q("kind"), c.Q("as_is") == "1", c.QInt("offset", 0, 1<<30), c.QInt("limit", 25, 100))
	if err != nil {
		return err
	}
	ms := make([]model.Media, len(list))
	for i := range list {
		ms[i] = list[i].Media
	}
	for i, m := range c.withPlaylists(ms) {
		list[i].Playlists = m.Playlists
	}
	return c.JSON(map[string]any{"search": c.App.XrayOf(sid), "counts": c.App.RayCounts(sid), "tracks": list, "total": total})
}

func searchXrays(c *Ctx) error {
	var in struct{ Mode string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !oneOf(in.Mode, "", core.XrayOnce, core.XrayAlways) {
		return bad("invalid_data")
	}
	if err := c.App.SetXray(c.Station.MediaStorageID, in.Mode); err != nil {
		return err
	}
	return c.OK()
}

func leaveXrays(c *Ctx) error {
	var in struct {
		IDs  []uint
		AsIs bool `json:"as_is"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if len(in.IDs) == 0 || len(in.IDs) > 1000 {
		return bad("invalid_data")
	}
	n, err := c.App.LeaveAsIs(c.Station.MediaStorageID, in.IDs, in.AsIs)
	if err != nil {
		return err
	}
	return c.JSON(map[string]any{"done": n})
}

func (c *Ctx) xrayOf(m *model.Media) error {
	var x model.MediaXray
	if c.DB.Limit(1).Find(&x, m.ID).RowsAffected == 0 {
		return c.JSON(map[string]any{"xray": nil, "play": nil})
	}
	return c.JSON(map[string]any{"xray": x, "play": core.Longest(m, x.Faults)})
}

func getXray(c *Ctx) error {
	m, err := c.media()
	if err != nil {
		return err
	}
	return c.xrayOf(m)
}

func takeXray(c *Ctx) error {
	m, err := c.media()
	if err != nil {
		return err
	}
	if x, err := c.App.XrayNow(c.R.Context(), m); err != nil {
		return err
	} else if x == nil {
		return errNotFound
	}
	return c.xrayOf(m)
}

func mendMedia(c *Ctx) error {
	m, err := c.media()
	if err != nil {
		return err
	}
	var in struct{ Kind string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	before := toMap(m)
	if err := c.App.Mend(m, in.Kind); err != nil {
		return err
	}
	c.Audit("update", "track", m.ID, m.Path, diff(before, toMap(m)))
	c.App.StorageChanged(m.StorageID)
	return c.JSON(map[string]any{"media": m})
}

func replaceMedia(c *Ctx) error {
	o, err := c.media()
	if err != nil {
		return err
	}
	var in struct{ With uint }
	if err := c.Bind(&in); err != nil {
		return err
	}
	m, failed, err := c.App.Replace(o.StorageID, o.ID, in.With)
	if err != nil {
		return err
	}
	c.Audit("delete", "track", o.ID, o.Path, map[string]any{"kept": m.Path})
	if w := c.writeTags(m, m.ArtAt > 0); w != "" {
		failed = append(failed, w)
	}
	return c.JSON(map[string]any{"media": m, "failed": failed})
}
