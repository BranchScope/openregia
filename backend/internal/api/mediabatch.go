package api

import (
	"path"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
)

func (s *Server) mediaBatch(c *Ctx) error {
	var in struct {
		Do     string
		IDs    []uint
		Dirs   []string
		To     string
		Add    []uint
		Remove []uint
		New    string
		When   string
		Fields map[string]string
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	sid := c.Station.MediaStorageID
	var ms []model.Media
	if len(in.IDs) > 0 {
		c.DB.Where("storage_id = ? AND id IN ?", sid, in.IDs).Order("path").Find(&ms)
	}
	e := c.App.Engine(c.Station.ID)
	var failed []string
	fail := func(what string, err error) {
		failed = append(failed, i18n.Note("file_error", "file", what, "error", err))
	}
	done := 0
	all := func() []uint { // the chosen tracks plus those in the chosen folders
		ids := []uint{}
		for _, m := range ms {
			ids = append(ids, m.ID)
		}
		for _, d := range in.Dirs {
			var x []uint
			c.DB.Model(&model.Media{}).Where("storage_id = ? AND starts_with(path, ?)", sid, storage.Clean(d)+"/").Order("path").Pluck("id", &x)
			ids = append(ids, x...)
		}
		return ids
	}
	switch in.Do {
	case "playlists":
		if !core.CanStation(c.User, c.Station.ID, "playlists") {
			return errDenied
		}
		if in.New != "" {
			p := model.Playlist{StationID: c.Station.ID, Name: in.New, IsEnabled: true, Type: model.PlaylistDefault, Source: model.SourceSongs, Order: model.OrderShuffle, Weight: 3, AvoidDuplicates: true, InRequests: true, InOnDemand: true, Color: palette[c.countPlaylists()%len(palette)], CreatedAt: time.Now()}
			if err := c.DB.Create(&p).Error; err != nil {
				return err
			}
			in.Add = append(in.Add, p.ID)
		}
		ids := all()
		for _, pid := range in.Add {
			p, err := c.playlist(pid)
			if err != nil || p.Source != model.SourceSongs {
				continue
			}
			done += int(c.App.AddToPlaylist(p.ID, ids, false))
		}
		for _, pid := range in.Remove {
			if p, err := c.playlist(pid); err == nil {
				done += int(core.Each(ids, func(part []uint) *gorm.DB {
					return c.DB.Where("playlist_id = ? AND media_id IN ?", p.ID, part).Delete(&model.PlaylistMedia{})
				}))
			}
		}
		e.MarkDirty()
	case "move":
		to := cleanDir(in.To)
		for _, m := range ms {
			if err := c.App.MovePath(sid, m.Path, strings.TrimPrefix(to+"/"+path.Base(m.Path), "/")); err != nil {
				fail(path.Base(m.Path), err)
				continue
			}
			done++
		}
		for _, d := range in.Dirs {
			if err := c.App.MovePath(sid, d, strings.TrimPrefix(to+"/"+path.Base(d), "/")); err != nil {
				fail(path.Base(d), err)
				continue
			}
			done++
		}
	case "delete":
		var names []string
		for _, m := range ms {
			names = append(names, path.Base(m.Path))
		}
		for _, d := range in.Dirs {
			names = append(names, path.Base(storage.Clean(d)))
		}
		n := max(len(all()), len(names))
		if err := c.twoTracks(c.Station.ID, n, i18n.Note("delete_n_tracks_names", "n", n, "names", someOf(names))); err != nil {
			return err
		}
		for _, m := range ms {
			if err := c.App.DeletePath(sid, m.Path); err != nil {
				fail(path.Base(m.Path), err)
				continue
			}
			done++
			c.Audit("delete", "track", m.ID, m.Path, nil)
		}
		for _, d := range in.Dirs { // folders, or unreadable files
			if err := c.App.DeletePath(sid, d); err != nil {
				fail(path.Base(d), err)
				continue
			}
			done++
			c.Audit("delete", "folder", "", d, nil)
		}
	case "queue":
		if !core.CanStation(c.User, c.Station.ID, "broadcast") {
			return errDenied
		}
		if len(ms) > 50 {
			return bad("you_can_queue_at_most_50")
		}
		if in.When == "next" { // the last one inserted ends up on top: start from the bottom
			slices.Reverse(ms)
		}
		for i := range ms {
			if err := e.QueueMedia(&ms[i], in.When); err != nil {
				return err
			}
			done++
		}
	case "analyze":
		ids := all()
		core.Each(ids, func(part []uint) *gorm.DB {
			return c.DB.Model(&model.Media{}).Where("id IN ?", part).Update("analyzed", false)
		})
		for _, id := range ids {
			c.App.Jobs.Analyze(id)
		}
		done = len(ids)
	case "reset": // back to the automatic values
		done = int(core.Each(all(), func(part []uint) *gorm.DB {
			return c.DB.Model(&model.Media{}).Where("id IN ?", part).Updates(map[string]any{"amplify": nil, "cue_in": nil, "cue_out": nil, "fade_in": nil, "fade_out": nil, "start_next": nil})
		}))
		e.MarkDirty()
	case "edit": // same album, genre, label… for many tracks at once
		for i := range ms {
			m := &ms[i]
			old := *m
			for k, dst := range map[string]*string{"artist": &m.Artist, "album": &m.Album, "genre": &m.Genre, "year": &m.Year, "label": &m.Label, "composer": &m.Composer} {
				if v, ok := in.Fields[k]; ok {
					*dst = strings.TrimSpace(v)
				}
			}
			if core.Credit(&old, m); !tagsChanged(&old, m) {
				continue
			}
			m.SongID = core.SongID(m.Artist, m.Title)
			if err := c.DB.Save(m).Error; err != nil {
				fail(m.Title, err)
				continue
			}
			if w := c.writeTags(m, false); w != "" {
				failed = append(failed, i18n.Note("title_the_tags_were_not_written", "title", m.Title))
			}
			done++
		}
		c.App.StorageChanged(sid)
	default:
		return bad("unknown_operation")
	}
	return c.JSON(map[string]any{"done": done, "failed": failed})
}
