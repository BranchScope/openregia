package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
)

func (c *Ctx) playlist(id uint) (*model.Playlist, error) {
	var p model.Playlist
	return &p, c.DB.Preload("Schedule").Preload("Folders").Where("station_id = ?", c.Station.ID).First(&p, id).Error
}

// jingleSongs takes note of the tracks of a jingle playlist: when they leave it they become
// normal tracks again and return by themselves to the playlists linked to their folder.
func jingleSongs(c *Ctx, p *model.Playlist) func() {
	if !p.IsJingle {
		return func() {}
	}
	var ids []uint
	c.DB.Model(&model.PlaylistMedia{}).Where("playlist_id = ?", p.ID).Pluck("media_id", &ids)
	return func() { c.App.Relink(ids) }
}

func (s *Server) playlistRoutes() {
	register(s, playlists)

	const base = station + "/playlists/{id}"
	h := func(method, sub, perm, summary string, fn func(*Ctx, *model.Playlist) error) {
		s.handle(method, base+sub, "station:"+perm, summary, func(c *Ctx) error {
			p, err := c.playlist(c.ID("id"))
			if err != nil {
				return err
			}
			return fn(c, p)
		})
	}

	s.handle("POST", station+"/playlists/rules", "station:playlists", "how_many_tracks_follow_some_rules", tryRules)
	h("GET", "/songs", "view", "tracks_in_the_playlist", playlistSongs)
	h("POST", "/songs", "playlists", "add_tracks", addSongs)
	h("POST", "/songs/remove", "playlists", "remove_tracks", removeSongs)
	h("PUT", "/order", "playlists", "reorder_the_tracks", orderSongs)
	h("POST", "/restart", "playlists", "start_the_round_again", func(c *Ctx, p *model.Playlist) error { c.App.ResetPlaylist(p); return c.OK() })
	h("POST", "/folders", "playlists", "link_a_folder", linkFolder)
	h("DELETE", "/folders/{folder}", "playlists", "unlink_a_folder", unlinkFolder)
	h("POST", "/clone", "playlists", "duplicate_the_playlist", clonePlaylist)
	h("GET", "/export", "view", "export_as_m3u_or_pls", exportPlaylist)
	h("POST", "/import", "playlists", "import_from_m3u_or_pls", importPlaylist)
}

// clocksWithout goes back to the usual rotation at the minutes of something that is not there any more.
func (c *Ctx) clocksWithout(gone func(model.ClockSlot) bool) {
	var l []model.Clock
	c.DB.Where("station_id = ?", c.Station.ID).Find(&l)
	for _, k := range l {
		if !slices.ContainsFunc(k.Slots, gone) {
			continue
		}
		for i, x := range k.Slots {
			if gone(x) {
				k.Slots[i] = model.ClockSlot{At: x.At, Do: model.ClockRotation}
			}
		}
		c.DB.Model(&k).Select("Slots").Updates(&k)
	}
}

var playlists = resource[model.Playlist]{
	path: "playlists", perm: "playlists", class: "playlist", name: func(p *model.Playlist) string { return p.Name },
	query: func(_ *Ctx, q *gorm.DB) *gorm.DB { return q.Preload("Schedule").Preload("Folders") },
	defaults: func(c *Ctx, p *model.Playlist) {
		p.IsEnabled, p.Type, p.Source, p.Order, p.Weight, p.AvoidDuplicates, p.InRequests, p.InOnDemand = true, model.PlaylistDefault, model.SourceSongs, model.OrderShuffle, 3, true, true, true
		p.PerSongs, p.PerMinutes, p.RemoteType, p.RemoteBuffer, p.CreatedAt = 5, 30, "stream", 10, time.Now()
		p.Color = palette[c.countPlaylists()%len(palette)]
	},
	check: func(c *Ctx, old, p *model.Playlist) error {
		p.Name = strings.TrimSpace(p.Name)
		if p.Name == "" {
			return bad("give_the_playlist_a_name")
		}
		if !oneOf(p.Type, model.PlaylistDefault, model.PlaylistPerSongs, model.PlaylistPerMinutes, model.PlaylistPerHour, model.PlaylistAdvanced) || !oneOf(p.Source, model.SourceSongs, model.SourceRemote, model.SourceGroup) || !oneOf(p.Order, model.OrderShuffle, model.OrderRandom, model.OrderSequential) {
			return bad("invalid_playlist_type")
		}
		p.Weight, p.PerSongs = int(clamp(float64(p.Weight), 1, 25)), int(clamp(float64(p.PerSongs), 1, 1000))
		p.PerMinutes, p.PerHourMinute = int(clamp(float64(p.PerMinutes), 1, 1440)), int(clamp(float64(p.PerHourMinute), 0, 59))
		if p.Color != "" && !hexColor.MatchString(p.Color) {
			return bad("the_color_must")
		}
		if p.Source == model.SourceRemote {
			u, err := url.Parse(p.RemoteURL)
			if err != nil || u.Host == "" || !oneOf(u.Scheme, "http", "https") {
				return bad("write_the_address_of_the_remote")
			}
			if !oneOf(p.RemoteType, "stream", "playlist") {
				return bad("invalid_remote_stream_type")
			}
			if err := c.App.CheckAddress(p.RemoteURL); err != nil {
				return err
			}
			p.RemoteBuffer = clamp(p.RemoteBuffer, 1, 60)
		}
		if p.Source == model.SourceGroup {
			if len(p.Members) == 0 {
				return bad("add_at_least_one_block")
			}
			for i, m := range p.Members {
				q, err := c.playlist(m.PlaylistID)
				if err != nil || q.Source != model.SourceSongs {
					return bad("block_n_of_the_lineup_doesnt", "n", i+1)
				}
				p.Members[i].Count = int(clamp(float64(m.Count), 1, 50))
			}
		}
		if p.Source != model.SourceSongs || p.IsJingle {
			p.Smart.Enabled, p.Mix = false, false
		}
		if p.Order == model.OrderSequential {
			p.Mix = false
		}
		if err := core.CheckSmart(&p.Smart); err != nil {
			return &Error{400, err, ""}
		}
		return checkSchedule(p.Schedule)
	},
	saved:   func(_ *Ctx, tx *gorm.DB, _, p *model.Playlist) error { return saveSchedule(tx, &p.ID, nil, p.Schedule) },
	leaving: jingleSongs,
	after: func(c *Ctx, old, p *model.Playlist) {
		e := c.App.Engine(c.Station.ID)
		if old != nil && p != nil && old.IsJingle && !p.IsJingle {
			jingleSongs(c, old)()
		}
		c.App.DropJingles(c.Station.ID)
		if p != nil {
			c.App.SyncSmart(p)
			go c.App.MeasureMissing()
		}
		if old != nil && p != nil && old.Order != p.Order {
			c.App.ResetPlaylist(p)
		}
		if p == nil { // lineups that used it must not be left with an empty block
			var groups []model.Playlist
			c.DB.Where("station_id = ? AND source = 'group'", c.Station.ID).Find(&groups)
			for _, g := range groups {
				keep := []model.GroupMember{}
				for _, m := range g.Members {
					if m.PlaylistID != old.ID {
						keep = append(keep, m)
					}
				}
				if len(keep) != len(g.Members) {
					g.Members = keep
					c.DB.Model(&g).Select("Members").Updates(&g)
				}
			}
			c.clocksWithout(func(x model.ClockSlot) bool { return x.Do == model.ClockPlaylist && x.PlaylistID == old.ID })
			// Its podcasts keep the episodes they have: from now on they are added by hand.
			c.DB.Model(&model.Podcast{}).Where("station_id = ? AND playlist_id = ?", c.Station.ID, old.ID).Updates(map[string]any{"source": "manual", "playlist_id": nil})
			if c.Station.NextVote.PlaylistID == old.ID { // nothing to choose from
				c.Station.NextVote.Enabled, c.Station.NextVote.PlaylistID = false, 0
				c.DB.Model(c.Station).Select("NextVote").Updates(c.Station)
			}
		}
		e.Reload()
		e.MarkDirty()
	},
	show: func(c *Ctx, l []*model.Playlist) {
		var rows []struct {
			PlaylistID uint
			N          int64
			L          float64
		}
		c.DB.Raw(`SELECT pm.playlist_id, count(*) AS n, coalesce(sum(m.length),0) AS l FROM playlist_media pm JOIN media m ON m.id = pm.media_id JOIN playlists p ON p.id = pm.playlist_id WHERE p.station_id = ? GROUP BY 1`, c.Station.ID).Scan(&rows)
		for _, p := range l {
			if p.Schedule == nil {
				p.Schedule = []model.ScheduleItem{}
			}
			if p.Folders == nil {
				p.Folders = []model.PlaylistFolder{}
			}
			if p.Members == nil {
				p.Members = []model.GroupMember{}
			}
			for _, r := range rows {
				if r.PlaylistID == p.ID {
					p.NumSongs, p.TotalLength = r.N, r.L
				}
			}
		}
	},
	hide: func(p *model.Playlist) { p.RemoteURL = bare(p.RemoteURL) },
}

func playlistsChanged(c *Ctx) {
	c.App.DropJingles(c.Station.ID)
	c.App.Engine(c.Station.ID).MarkDirty()
}

func tryRules(c *Ctx) error {
	var in model.SmartRules
	if err := c.Bind(&in); err != nil {
		return err
	}
	in.Enabled = true
	if err := core.CheckSmart(&in); err != nil {
		return &Error{400, err, ""}
	}
	n, some, err := c.App.SmartCount(c.Station, &in)
	if err != nil {
		return err
	}
	return c.JSON(map[string]any{"count": n, "some": some})
}

func playlistSongs(c *Ctx, p *model.Playlist) error {
	type row struct {
		ID         uint    `json:"id"`
		MediaID    uint    `json:"media_id"`
		UniqueID   string  `json:"unique_id"`
		Title      string  `json:"title"`
		Artist     string  `json:"artist"`
		Album      string  `json:"album"`
		Path       string  `json:"path"`
		Length     float64 `json:"length"`
		ArtAt      int64   `json:"art_updated_at"`
		Pending    bool    `json:"pending"`
		FromFolder bool    `json:"from_folder"`
		FromRules  bool    `json:"from_rules"`
		BPM        float64 `gorm:"column:bpm" json:"bpm"`
		Key        string  `gorm:"column:music_key" json:"key"`
		Position   int     `json:"position"`
	}
	rows := []row{}
	order := "pm.position, pm.id"
	if c.Q("view") == "round" && p.Order == model.OrderShuffle { // real order of the shuffle in progress
		order = "NOT pm.pending, pm.shuffle_pos, pm.id"
	}
	c.DB.Raw(`SELECT pm.id, pm.media_id, m.unique_id, m.title, m.artist, m.album, m.path, m.length, m.art_at, pm.pending, pm.from_folder, pm.from_rules, m.bpm, m.music_key, pm.position
		FROM playlist_media pm JOIN media m ON m.id = pm.media_id WHERE pm.playlist_id = ? ORDER BY `+order, p.ID).Scan(&rows)
	return c.JSON(rows)
}

func addSongs(c *Ctx, p *model.Playlist) error {
	var in struct{ IDs []uint }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if p.Source != model.SourceSongs {
		return bad("this_playlist_has_no_tracks")
	}
	var ids []uint
	core.Each(in.IDs, func(part []uint) *gorm.DB {
		var ok []uint
		q := c.DB.Model(&model.Media{}).Where("storage_id = ? AND id IN ?", c.Station.MediaStorageID, part).Pluck("id", &ok)
		ids = append(ids, ok...)
		return q
	})
	n := c.App.AddToPlaylist(p.ID, ids, false)
	playlistsChanged(c)
	return c.JSON(map[string]int64{"added": n})
}

func removeSongs(c *Ctx, p *model.Playlist) error {
	var in struct {
		IDs []uint
		All bool
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	then := jingleSongs(c, p)
	var n int64
	if in.All {
		n = c.DB.Where("playlist_id = ?", p.ID).Delete(&model.PlaylistMedia{}).RowsAffected
	} else {
		n = core.Each(in.IDs, func(part []uint) *gorm.DB {
			return c.DB.Where("playlist_id = ? AND id IN ?", p.ID, part).Delete(&model.PlaylistMedia{})
		})
	}
	then()
	playlistsChanged(c)
	return c.JSON(map[string]int64{"removed": n})
}

func orderSongs(c *Ctx, p *model.Playlist) error {
	var ids []uint
	if err := c.Bind(&ids); err != nil {
		return err
	}
	list, _ := json.Marshal(append([]uint{}, ids...))
	if err := c.DB.Exec(`UPDATE playlist_media pm SET position = x.n FROM jsonb_array_elements_text(?::jsonb) WITH ORDINALITY AS x(id, n)
		WHERE pm.playlist_id = ? AND pm.id = x.id::bigint AND pm.position <> x.n`, string(list), p.ID).Error; err != nil {
		return err
	}
	playlistsChanged(c)
	return c.OK()
}

func linkFolder(c *Ctx, p *model.Playlist) error {
	var in struct{ Path string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if p.Source != model.SourceSongs {
		return bad("this_playlist_has_no_tracks")
	}
	dir := storage.Clean(in.Path)
	for _, f := range p.Folders {
		if f.Path == dir {
			return bad("this_folder_is_already_linked")
		}
	}
	c.DB.Create(&model.PlaylistFolder{PlaylistID: p.ID, Path: dir})
	n := c.App.SyncFolder(c.Station.MediaStorageID, p.ID, dir)
	playlistsChanged(c)
	return c.JSON(map[string]int64{"added": n})
}

func unlinkFolder(c *Ctx, p *model.Playlist) error {
	var f model.PlaylistFolder
	if err := c.DB.Where("playlist_id = ?", p.ID).First(&f, c.ID("folder")).Error; err != nil {
		return err
	}
	n := dropFolder(c, p, &f)
	playlistsChanged(c)
	return c.JSON(map[string]int{"removed": n})
}

// dropFolder takes a folder away from a playlist, with the tracks that came from there.
func dropFolder(c *Ctx, p *model.Playlist, f *model.PlaylistFolder) int {
	c.DB.Delete(f)
	// Tracks added by hand or covered by another linked folder stay.
	var rows []struct {
		ID   uint
		Path string
	}
	c.DB.Raw(`SELECT pm.id, m.path FROM playlist_media pm JOIN media m ON m.id = pm.media_id WHERE pm.playlist_id = ? AND pm.from_folder`, p.ID).Scan(&rows)
	var del []uint
	for _, r := range rows {
		keep := false
		for _, o := range p.Folders {
			keep = keep || o.ID != f.ID && storage.Under(r.Path, o.Path)
		}
		if !keep {
			del = append(del, r.ID)
		}
	}
	if len(del) > 0 {
		then := jingleSongs(c, p)
		core.Each(del, func(part []uint) *gorm.DB { return c.DB.Where("id IN ?", part).Delete(&model.PlaylistMedia{}) })
		then()
	}
	return len(del)
}

func clonePlaylist(c *Ctx, p *model.Playlist) error {
	n := *p
	n.ID, n.Name, n.CreatedAt, n.Folders = 0, i18n.T(c.Lang(), "name_copy", "name", p.Name), time.Now(), nil
	n.IsEnabled = false // it gets turned on when it is ready
	sch := p.Schedule
	if c.Q("schedule") == "0" {
		sch = nil
	}
	n.Schedule = nil
	err := c.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit(clause.Associations).Create(&n).Error; err != nil {
			return err
		}
		if err := saveSchedule(tx, &n.ID, nil, sch); err != nil {
			return err
		}
		for _, f := range p.Folders {
			tx.Create(&model.PlaylistFolder{PlaylistID: n.ID, Path: f.Path})
		}
		return tx.Exec(`INSERT INTO playlist_media (playlist_id, media_id, position, shuffle_pos, pending, from_folder, from_rules) SELECT ?, media_id, position, floor(random()*2000000000)::int, true, from_folder, from_rules FROM playlist_media WHERE playlist_id = ?`, n.ID, p.ID).Error
	})
	if err != nil {
		return err
	}
	c.Audit("create", "playlist", n.ID, n.Name, nil)
	return c.JSON(n)
}

func exportPlaylist(c *Ctx, p *model.Playlist) error {
	var ms []model.Media
	c.DB.Raw(`SELECT m.* FROM media m JOIN playlist_media pm ON pm.media_id = m.id WHERE pm.playlist_id = ? ORDER BY pm.position, pm.id`, p.ID).Scan(&ms)
	var b strings.Builder
	ext := "m3u8"
	if c.Q("format") == "pls" {
		ext = "pls"
		b.WriteString("[playlist]\r\n")
		for i, m := range ms {
			fmt.Fprintf(&b, "File%d=%s\r\nTitle%d=%s\r\nLength%d=%d\r\n", i+1, m.Path, i+1, songLine(&m), i+1, int(m.Length+.5))
		}
		fmt.Fprintf(&b, "NumberOfEntries=%d\r\nVersion=2\r\n", len(ms))
	} else {
		b.WriteString("#EXTM3U\r\n")
		for _, m := range ms {
			fmt.Fprintf(&b, "#EXTINF:%d,%s\r\n%s\r\n", int(m.Length+.5), songLine(&m), m.Path)
		}
	}
	c.W.Header().Set("Content-Type", "audio/x-mpegurl; charset=utf-8")
	c.W.Header().Set("Content-Disposition", contentDisposition(core.SafeName(p.Name)+"."+ext))
	_, err := io.WriteString(c.W, b.String())
	return err
}

func songLine(m *model.Media) string {
	if m.Artist == "" {
		return m.Title
	}
	return m.Artist + " - " + m.Title
}

var plsFile = regexp.MustCompile(`(?i)^File\d+=(.+)$`)

// importPlaylist matches the lines with the tracks already there: first the path, then the
// file name, finally "artist - title". An ambiguous name is reported instead of guessed.
// plsLine is what a PLS file says besides the addresses.
var plsLine = regexp.MustCompile(`(?i)^(Title|Length|NumberOfEntries|Version)\d*=`)

func importPlaylist(c *Ctx, p *model.Playlist) error {
	b, err := readBody(c)
	if err != nil {
		return err
	}
	if p.Source != model.SourceSongs {
		return bad("this_playlist_has_no_tracks")
	}
	var ms []model.Media
	c.DB.Select("id", "path", "song_id").Where("storage_id = ?", c.Station.MediaStorageID).Find(&ms)
	byName, bySong := map[string][]model.Media{}, map[string]uint{}
	for _, m := range ms {
		k := strings.ToLower(path.Base(m.Path))
		byName[k] = append(byName[k], m)
		bySong[m.SongID] = m.ID
	}
	var ids []uint
	missing := []string{}
	title := ""
	for _, l := range strings.Split(strings.TrimPrefix(string(b), "\uFEFF"), "\n") {
		l = strings.TrimSpace(l)
		if m := plsFile.FindStringSubmatch(l); m != nil {
			l = m[1]
		} else if strings.HasPrefix(l, "#EXTINF:") {
			_, title, _ = strings.Cut(l, ",")
			continue
		} else if l == "" || l[0] == '#' || l[0] == '[' || strings.Contains(l, "=") && len(l) > 6 && plsLine.MatchString(l) {
			continue
		}
		raw := strings.ReplaceAll(strings.TrimPrefix(l, "file://"), "\\", "/")
		best, score, tie := uint(0), 0, false
		cands := []string{raw} // the path may contain a real "%" or be encoded
		if u, err := url.PathUnescape(raw); err == nil && u != raw {
			cands = append(cands, u)
		}
		for _, cand := range cands {
			for _, m := range byName[strings.ToLower(path.Base(cand))] {
				n := commonTail(cand, m.Path)
				if n > score {
					best, score, tie = m.ID, n, false
				} else if n == score && m.ID != best {
					tie = true
				}
			}
		}
		if best == 0 && title != "" {
			ar, ti, ok := strings.Cut(title, " - ")
			if !ok {
				ar, ti = "", title
			}
			best = bySong[core.SongID(strings.TrimSpace(ar), strings.TrimSpace(ti))]
		}
		if best == 0 || tie {
			missing = append(missing, l)
		} else {
			ids = append(ids, best)
		}
		title = ""
	}
	n := c.App.AddToPlaylist(p.ID, ids, false)
	c.App.Engine(c.Station.ID).MarkDirty()
	return c.JSON(map[string]any{"found": len(ids), "added": n, "missing": missing})
}

func commonTail(a, b string) int {
	x, y := strings.Split(strings.ToLower(a), "/"), strings.Split(strings.ToLower(b), "/")
	n := 0
	for i, j := len(x)-1, len(y)-1; i >= 0 && j >= 0 && x[i] == y[j]; i, j = i-1, j-1 {
		n++
	}
	return n
}
