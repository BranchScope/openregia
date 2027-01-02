package api

import (
	"path"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// doubleRoutes: the same recording in the library more than once.
func (s *Server) doubleRoutes() {
	const base = station + "/media/doubles"

	s.handle("GET", base, "station:media", "the_same_recordings_in_the_library", listDoubles)
	s.handle("POST", base+"/search", "station:media", "look_for_the_same_recordings", searchDoubles)
	s.handle("POST", base+"/keep", "station:media", "keep_one_copy_of_a_recording", keepCopies)
	s.handle("POST", base+"/apart", "station:media", "say_that_two_tracks_are_not_the_same", setApart)
}

func listDoubles(c *Ctx) error {
	sid := c.Station.MediaStorageID
	groups, total, spare, err := c.App.DoubleGroups(sid, c.Q("kind"), c.QInt("offset", 0, 1<<30), c.QInt("limit", 20, 50))
	if err != nil {
		return err
	}
	var ms []model.Media
	for _, g := range groups {
		for _, x := range g.Copies {
			ms = append(ms, x.Media)
		}
	}
	ms = c.withPlaylists(ms)
	ids := make([]uint, len(ms))
	for i := range ms {
		ids[i] = ms[i].ID
	}
	var plays []struct {
		MediaID uint
		N       int64
	}
	c.DB.Model(&model.SongHistory{}).Select("media_id, count(*) AS n").Where("station_id = ? AND media_id IN ?", c.Station.ID, append(ids, 0)).Group("media_id").Scan(&plays)
	played := map[uint]int64{}
	for _, p := range plays {
		played[p.MediaID] = p.N
	}
	n := 0
	for _, g := range groups {
		for i := range g.Copies {
			g.Copies[i].Playlists, g.Copies[i].Plays = ms[n].Playlists, played[ms[n].ID]
			n++
		}
	}
	return c.JSON(map[string]any{"search": c.App.HuntOf(sid), "groups": groups, "total": total, "spare": spare})
}

func searchDoubles(c *Ctx) error {
	var in struct{ Mode string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !oneOf(in.Mode, "", core.DoublesOnce, core.DoublesAlways) {
		return bad("invalid_data")
	}
	if err := c.App.Doubles(c.Station.MediaStorageID, in.Mode); err != nil {
		return err
	}
	return c.OK()
}

func keepCopies(c *Ctx) error {
	var in struct {
		Groups []struct {
			Keep uint
			Drop []uint
		}
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if len(in.Groups) == 0 || len(in.Groups) > 50 {
		return bad("invalid_data")
	}
	sid := c.Station.MediaStorageID
	var drop []uint
	for _, g := range in.Groups {
		drop = append(drop, g.Drop...)
	}
	var names []string
	c.DB.Model(&model.Media{}).Where("storage_id = ? AND id IN ?", sid, drop).Order("path").Pluck("path", &names)
	for i := range names {
		names[i] = path.Base(names[i])
	}
	if err := c.twoTracks(c.Station.ID, len(names), i18n.Note("delete_n_tracks_names", "n", len(names), "names", someOf(names))); err != nil {
		return err
	}
	done, failed := 0, []string{}
	for _, g := range in.Groups {
		var before []model.Media
		c.DB.Where("storage_id = ? AND id IN ?", sid, append(g.Drop, g.Keep)).Find(&before)
		m, wrong, err := c.App.KeepCopy(sid, g.Keep, g.Drop)
		if err != nil {
			if len(in.Groups) == 1 {
				return err
			}
			failed = append(failed, i18n.Pack(err))
			continue
		}
		done++
		failed = append(failed, wrong...)
		for i := range before {
			if before[i].ID != m.ID {
				c.Audit("delete", "track", before[i].ID, before[i].Path, map[string]any{"kept": m.Path})
			} else if tagsChanged(&before[i], m) || m.ArtAt != before[i].ArtAt {
				if w := c.writeTags(m, m.ArtAt != before[i].ArtAt); w != "" {
					failed = append(failed, w)
				}
			}
		}
	}
	return c.JSON(map[string]any{"done": done, "failed": failed})
}

func setApart(c *Ctx) error {
	var in struct {
		One    uint
		Others []uint
		Apart  bool
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if len(in.Others) == 0 || len(in.Others) > 200 {
		return bad("invalid_data")
	}
	if err := c.App.SetApart(c.Station.MediaStorageID, in.One, in.Others, in.Apart); err != nil {
		return err
	}
	return c.OK()
}
