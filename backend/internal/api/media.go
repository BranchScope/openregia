package api

import (
	"cmp"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"openregia/internal/audio"
	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
)

type dirView struct {
	Path      string              `json:"path"`
	Name      string              `json:"name"`
	Songs     int64               `json:"songs"`
	Length    float64             `json:"length"`
	Playlists []model.PlaylistRef `json:"playlists"` // playlists linked to this folder
}

var mediaSorts = map[string]string{"title": "lower(title)", "artist": "lower(artist)", "album": "lower(album)", "genre": "lower(genre)", "length": "length", "uploaded_at": "uploaded_at", "path": "path", "year": "year", "size": "size"}

// searchMedia looks for every word in title, artist, album and path.
func searchMedia(q *gorm.DB, text string) *gorm.DB {
	esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	for _, w := range strings.Fields(text) {
		q = q.Where("(title || ' ' || artist || ' ' || coalesce(artists::text, '') || ' ' || album || ' ' || genre || ' ' || path) ILIKE ?", "%"+esc.Replace(w)+"%")
	}
	return q
}

func (c *Ctx) withPlaylists(ms []model.Media) []model.Media {
	ids := make([]uint, len(ms))
	at := map[uint]int{}
	for i, m := range ms {
		ids[i], at[m.ID] = m.ID, i
		ms[i].Playlists = []model.PlaylistRef{}
	}
	var rows []struct {
		MediaID, ID uint
		Name        string
	}
	if len(ids) > 0 {
		c.DB.Raw(`SELECT pm.media_id, p.id, p.name FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id WHERE p.station_id = ? AND pm.media_id IN ? ORDER BY p.name`, c.Station.ID, ids).Scan(&rows)
	}
	for _, r := range rows {
		i := at[r.MediaID]
		ms[i].Playlists = append(ms[i].Playlists, model.PlaylistRef{ID: r.ID, Name: r.Name})
	}
	return ms
}

func (c *Ctx) media() (*model.Media, error) {
	var m model.Media
	return &m, c.DB.Where("storage_id = ?", c.Station.MediaStorageID).First(&m, c.ID("id")).Error
}

func (c *Ctx) store() (storage.Driver, error) { return c.App.Driver(c.Station.MediaStorageID) }

// ---------------------------------------------------------------- upload in parts

var uploading sync.Map
var uploadID = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)

const maxUpload = 4 << 30

// receiveChunk appends a part of a file. Files arrive in parts so that a large upload is
// not lost when the connection drops: it resumes from where it was.
// It returns the path only when the file is complete.
func receiveChunk(c *Ctx) (string, error) {
	id := c.Q("id")
	if !uploadID.MatchString(id) {
		return "", bad("invalid_upload")
	}
	offset, _ := strconv.ParseInt(c.Q("offset"), 10, 64)
	total, err := strconv.ParseInt(c.Q("total"), 10, 64)
	if err != nil || total <= 0 || total > maxUpload {
		return "", bad("the_file_is_empty_or_larger")
	}
	p := c.App.Path("uploads", itoa(c.User.ID)+"-"+id)
	if _, busy := uploading.LoadOrStore(p, true); busy {
		return "", &Error{409, i18n.Err("this_part_is_already_arriving"), ""}
	}
	defer uploading.Delete(p)
	have := int64(0)
	if fi, err := os.Stat(p); err == nil {
		have = fi.Size()
	}
	if offset != have {
		if offset == 0 {
			os.Remove(p)
		} else { // the browser restarts from the right point
			c.W.Header().Set("X-Upload-Offset", strconv.FormatInt(have, 10))
			return "", &Error{409, i18n.Err("resuming_the_upload"), "resume"}
		}
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return "", err
	}
	n, err := io.Copy(f, io.LimitReader(c.R.Body, total-offset+1))
	f.Close()
	if err != nil {
		return "", bad("the_connection_dropped_during_the_upload")
	}
	if offset+n > total {
		os.Remove(p)
		return "", bad("the_file_received_is_larger")
	}
	if offset+n < total {
		c.W.Header().Set("X-Upload-Offset", strconv.FormatInt(offset+n, 10))
		return "", nil
	}
	return p, nil
}

func (s *Server) mediaRoutes() {
	const base = "/api/stations/{station}/media"

	s.handle("GET", base, "station:view", "browse_or_search_the_music", func(c *Ctx) error {
		sid := c.Station.MediaStorageID
		dir, text, filter := storage.Clean(c.Q("dir")), strings.TrimSpace(c.Q("q")), c.Q("filter")
		pl := c.QInt("playlist", 0, 1<<30)
		q := c.DB.Model(&model.Media{}).Where("storage_id = ?", sid)
		flat := text != "" || filter != "" || pl > 0 || c.Q("flat") == "1"
		if dir != "" {
			q = q.Where("starts_with(path, ?)", dir+"/")
		}
		if !flat {
			q = q.Where("position('/' in substr(path, ?)) = 0", len([]rune(dir))+boolInt(dir != "")+1)
		}
		q = searchMedia(q, text)
		if pl > 0 {
			q = q.Where("id IN (SELECT media_id FROM playlist_media WHERE playlist_id = ?)", pl)
		}
		switch filter {
		case "no-playlist":
			q = q.Where("id NOT IN (SELECT pm.media_id FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id WHERE p.station_id = ?)", c.Station.ID)
		case "duplicates":
			q = q.Where("song_id IN (SELECT song_id FROM media WHERE storage_id = ? GROUP BY song_id HAVING count(*) > 1)", sid)
		case "never-played":
			q = q.Where("id NOT IN (SELECT media_id FROM song_histories WHERE station_id = ? AND media_id IS NOT NULL)", c.Station.ID)
		case "no-cover":
			q = q.Where("art_at = 0")
		case "no-artist":
			q = q.Where("artist = ''")
		}
		var total int64
		var length float64
		q.Session(&gorm.Session{}).Count(&total)
		q.Session(&gorm.Session{}).Select("coalesce(sum(length),0)").Scan(&length)
		sort := mediaSorts[c.Q("sort")]
		if sort == "" {
			sort = "path"
			if filter == "duplicates" {
				sort = "song_id"
			}
		}
		if c.Q("desc") == "1" {
			sort += " DESC"
		}
		files := []model.Media{}
		if err := q.Order(sort + ", id").Omit("lyrics").Limit(c.QInt("limit", 100, 500)).Offset(c.QInt("offset", 0, 1<<30)).Find(&files).Error; err != nil {
			return err
		}
		out := map[string]any{"dir": dir, "files": c.withPlaylists(files), "total": total, "length": length, "dirs": []dirView{}, "pending": c.App.Jobs.Pending()}
		if !flat {
			out["dirs"] = c.dirs(dir)
		}
		var l model.StorageLocation
		c.DB.First(&l, sid)
		out["used"], out["quota"] = l.UsedBytes, l.QuotaBytes
		return c.JSON(out)
	})
	s.handle("GET", base+"/folders", "station:view", "all_folders", func(c *Ctx) error {
		return c.JSON(c.allDirs())
	})
	s.handle("GET", base+"/errors", "station:view", "unreadable_files", func(c *Ctx) error {
		out := []model.UnprocessableMedia{}
		c.DB.Where("storage_id = ?", c.Station.MediaStorageID).Order("path").Find(&out)
		return c.JSON(out)
	})
	s.handle("POST", base+"/upload", "station:media", "upload_a_track_in_parts_id", func(c *Ctx) error {
		name := core.SafeName(path.Base(strings.ReplaceAll(c.Q("name"), "\\", "/")))
		if !audio.IsAudio(name) {
			return bad("name_isnt_a_supported_audio_file", "name", name)
		}
		tmp, err := receiveChunk(c)
		if err != nil {
			return err
		}
		if tmp == "" {
			return c.JSON(map[string]any{"done": false})
		}
		defer os.Remove(tmp)
		d, err := c.store()
		if err != nil {
			return err
		}
		dst := storage.Clean(c.Q("dir") + "/" + name)
		// Same name but a different file: both are kept, nothing is silently overwritten.
		if old, err := d.Stat(dst); err == nil {
			if fi, e := os.Stat(tmp); e == nil && fi.Size() != old.Size && c.Q("overwrite") != "1" {
				dst = core.FreeName(d, dst)
			}
		}
		m, err := c.App.StoreUpload(c.Station.MediaStorageID, dst, tmp)
		if err != nil {
			return err
		}
		if id := c.QInt("playlist", 0, 1<<30); id > 0 {
			if p, err := c.playlist(uint(id)); err == nil && p.Source == model.SourceSongs {
				c.App.AddToPlaylist(p.ID, []uint{m.ID}, false)
				c.App.Engine(c.Station.ID).MarkDirty()
			}
		}
		c.Audit("create", "track", m.ID, m.Path, nil)
		return c.JSON(map[string]any{"done": true, "media": m})
	})
	s.handle("POST", base+"/folders", "station:media", "new_folder", func(c *Ctx) error {
		var in struct{ Path string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		p := cleanDir(in.Path)
		if p == "" {
			return bad("write_the_folder_name")
		}
		d, err := c.store()
		if err != nil {
			return err
		}
		if _, err := d.Stat(p); err == nil {
			return bad("a_folder_with_this_name_already")
		}
		if err := d.Mkdir(p); err != nil {
			return err
		}
		return c.JSON(map[string]string{"path": p})
	})
	s.handle("POST", base+"/rename", "station:media", "rename_a_file_or_folder", func(c *Ctx) error {
		var in struct{ From, Name string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		from := storage.Clean(in.From)
		name := core.SafeName(in.Name)
		if name == "" {
			return bad("write_the_new_name")
		}
		if audio.IsAudio(from) && !strings.EqualFold(path.Ext(name), path.Ext(from)) {
			name += path.Ext(from)
		}
		to := storage.Clean(path.Dir("/"+from) + "/" + name)
		if err := c.App.MovePath(c.Station.MediaStorageID, from, to); err != nil {
			return err
		}
		c.Audit("update", "track", "", from+" → "+to, nil)
		return c.JSON(map[string]string{"path": to})
	})
	s.handle("POST", base+"/batch", "station:media", "work_on_several_tracks_or_folders", s.mediaBatch)
	s.handle("POST", base+"/rescan", "station:media", "rescan_the_library", func(c *Ctx) error {
		r, err := c.App.SyncStorage(c.Station.MediaStorageID)
		if err != nil {
			return &Error{400, err, ""}
		}
		return c.JSON(map[string]int{"found": r.Found, "added": r.Added, "updated": r.Updated, "moved": r.Moved, "removed": r.Removed, "failed": r.Failed})
	})
	s.handle("GET", base+"/export", "station:media", "export_track_details_as_csv", exportMedia)
	s.handle("POST", base+"/import", "station:media", "import_track_details_from_csv", importMedia)

	s.handle("GET", base+"/{id}", "station:view", "track_details", func(c *Ctx) error {
		m, err := c.media()
		if err != nil {
			return err
		}
		v := toMap(c.withPlaylists([]model.Media{*m})[0])
		var h struct {
			N    int64
			Last *time.Time
		}
		c.DB.Model(&model.SongHistory{}).Where("station_id = ? AND media_id = ?", c.Station.ID, m.ID).Select("count(*) AS n, max(started_at) AS last").Scan(&h)
		v["plays"], v["last_played"] = h.N, h.Last
		b := c.Station.Broadcast
		v["loudness_target"], v["loudness_enabled"] = b.LoudnessTarget, b.LoudnessEnabled
		return c.JSON(v)
	})
	s.handle("PUT", base+"/{id}", "station:media", "edit_the_track_details", func(c *Ctx) error {
		m, err := c.media()
		if err != nil {
			return err
		}
		b, err := readBody(c)
		if err != nil {
			return err
		}
		before, old := toMap(m), *m
		if err := patch(m, b); err != nil {
			return err
		}
		keepFileInfo(&old, m)
		var sent struct{ Artist, Artists json.RawMessage }
		_ = json.Unmarshal(b, &sent)
		if core.CleanCredit(m); sent.Artist == nil || sent.Artists == nil || m.Artist == "" || len(m.Artists) == 0 {
			core.Credit(&old, m)
		}
		if err := checkCues(m); err != nil {
			return err
		}
		m.SongID = core.SongID(m.Artist, m.Title)
		if err := c.DB.Save(m).Error; err != nil {
			return err
		}
		warn := ""
		if tagsChanged(&old, m) {
			warn = c.writeTags(m, false)
		}
		c.Audit("update", "track", m.ID, cmp.Or(m.Title, m.Path), diff(before, toMap(m)))
		c.App.StorageChanged(m.StorageID)
		return c.JSON(map[string]any{"media": m, "warning": warn})
	})
	s.handle("POST", base+"/{id}/art", "station:media", "upload_the_cover", func(c *Ctx) error {
		m, err := c.media()
		if err != nil {
			return err
		}
		if err := c.App.SaveImage(c.R.Body, c.App.MediaArt(m), 1200); err != nil {
			return err
		}
		m.ArtAt = time.Now().Unix()
		c.DB.Model(m).Update("art_at", m.ArtAt)
		return c.JSON(map[string]any{"art_updated_at": m.ArtAt, "warning": c.writeTags(m, true)})
	})
	s.handle("DELETE", base+"/{id}/art", "station:media", "remove_the_cover", func(c *Ctx) error {
		m, err := c.media()
		if err != nil {
			return err
		}
		os.Remove(c.App.MediaArt(m))
		c.DB.Model(m).Update("art_at", 0)
		return c.OK()
	})
	s.handle("GET", base+"/{id}/waveform", "station:view", "waveform", func(c *Ctx) error {
		m, err := c.media()
		if err != nil {
			return err
		}
		b, err := c.App.Waveform(m)
		if err != nil {
			return bad("cant_draw_the_waveform")
		}
		c.W.Header().Set("Content-Type", "application/json")
		c.W.Header().Set("Cache-Control", "private, max-age=3600")
		_, err = c.W.Write(b)
		return err
	})
	s.handle("GET", base+"/{id}/audio", "station:view", "listen_to_or_download_the_file", func(c *Ctx) error {
		m, err := c.media()
		if err != nil {
			return err
		}
		if c.Q("download") == "1" && !core.CanStation(c.User, c.Station.ID, "media") {
			return errDenied
		}
		d, err := c.store()
		if err != nil {
			return err
		}
		c.W.Header().Set("Content-Type", audio.Mime(m.Path))
		c.W.Header().Set("Cache-Control", "private, max-age=600")
		return serveFile(c, d, m.Path, path.Base(m.Path), c.Q("download") == "1")
	})
	s.handle("POST", base+"/{id}/queue", "station:broadcast", "add_to_the_queue_when_now", func(c *Ctx) error {
		m, err := c.media()
		if err != nil {
			return err
		}
		if err := c.App.Engine(c.Station.ID).QueueMedia(m, c.Q("when")); err != nil {
			return err
		}
		c.Audit("action", "queue", m.ID, m.Artist+" - "+m.Title, nil)
		return c.OK()
	})
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func cleanDir(p string) string {
	var out []string
	for _, s := range strings.Split(storage.Clean(p), "/") {
		if s = core.SafeName(s); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, "/")
}

func keepFileInfo(old, m *model.Media) { // derived from the file: not editable by hand
	m.Path, m.SongID, m.Length, m.Size, m.Mtime, m.ArtAt = old.Path, old.SongID, old.Length, old.Size, old.Mtime, old.ArtAt
	m.Loudness, m.TruePeak, m.AutoCueIn, m.AutoCueOut, m.Analyzed, m.UploadedAt = old.Loudness, old.TruePeak, old.AutoCueIn, old.AutoCueOut, old.Analyzed, old.UploadedAt
	if m.Custom == nil {
		m.Custom = map[string]string{}
	}
}

func checkCues(m *model.Media) error {
	for _, v := range []*float64{m.CueIn, m.CueOut, m.StartNext} {
		if v != nil && (*v < 0 || *v > m.Length+0.5 || math.IsNaN(*v)) {
			return bad("cue_points_must_be_within")
		}
	}
	if m.CueIn != nil && m.CueOut != nil && *m.CueOut-*m.CueIn < 1 {
		return bad("at_least_one_second_must_remain")
	}
	for _, v := range []*float64{m.FadeIn, m.FadeOut} {
		if v != nil && (*v < 0 || *v > 30) {
			return bad("fades_go_from_0_to_30")
		}
	}
	if m.Amplify != nil && math.Abs(*m.Amplify) > 40 {
		return bad("volume_goes_from_40_to_plus")
	}
	return nil
}

func tagsChanged(a, b *model.Media) bool {
	return a.Title != b.Title || a.Artist != b.Artist || !slices.Equal(a.Artists, b.Artists) || a.Album != b.Album || a.Genre != b.Genre || a.Year != b.Year || a.ISRC != b.ISRC || a.Lyrics != b.Lyrics || a.Label != b.Label || a.Composer != b.Composer
}

// writeTags updates the file; if it fails the details stay valid and the person is told.
func (c *Ctx) writeTags(m *model.Media, art bool) string {
	if !c.Station.Broadcast.WriteTags {
		return ""
	}
	if err := c.App.SaveTags(m, art); err != nil {
		return i18n.Note("the_details_are_saved")
	}
	return ""
}

func (c *Ctx) linkedFolders() map[string][]model.PlaylistRef {
	var rows []struct {
		Path, Name string
		ID         uint
	}
	c.DB.Raw(`SELECT f.path, p.id, p.name FROM playlist_folders f JOIN playlists p ON p.id = f.playlist_id WHERE p.station_id = ?`, c.Station.ID).Scan(&rows)
	out := map[string][]model.PlaylistRef{}
	for _, r := range rows {
		out[r.Path] = append(out[r.Path], model.PlaylistRef{ID: r.ID, Name: r.Name})
	}
	return out
}

func (c *Ctx) dirs(dir string) []dirView {
	type row struct {
		Name   string
		Songs  int64
		Length float64
	}
	var rows []row
	from := 1
	q := c.DB.Model(&model.Media{}).Where("storage_id = ?", c.Station.MediaStorageID)
	if dir != "" {
		q, from = q.Where("starts_with(path, ?)", dir+"/"), len([]rune(dir))+2
	}
	q.Where("position('/' in substr(path, ?)) > 0", from).
		Select("split_part(substr(path, ?), '/', 1) AS name, count(*) AS songs, sum(length) AS length", from).Group("name").Scan(&rows)
	seen := map[string]row{}
	for _, r := range rows {
		seen[r.Name] = r
	}
	if d, err := c.store(); err == nil { // empty folders too
		if l, err := d.List(dir); err == nil {
			for _, i := range l {
				if n := path.Base(i.Path); i.Dir {
					if _, ok := seen[n]; !ok {
						seen[n] = row{Name: n}
					}
				}
			}
		}
	}
	linked := c.linkedFolders()
	out := []dirView{}
	for n, r := range seen {
		p := strings.TrimPrefix(dir+"/"+n, "/")
		v := dirView{p, n, r.Songs, r.Length, linked[p]}
		if v.Playlists == nil {
			v.Playlists = []model.PlaylistRef{}
		}
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b dirView) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out
}

func (c *Ctx) allDirs() []string {
	seen := map[string]bool{}
	var ps []string
	c.DB.Model(&model.Media{}).Where("storage_id = ? AND position('/' in path) > 0", c.Station.MediaStorageID).Distinct("regexp_replace(path, '/[^/]*$', '')").Pluck("regexp_replace(path, '/[^/]*$', '')", &ps)
	for _, p := range ps {
		for ; p != "" && p != "."; p = path.Dir(p) {
			seen[p] = true
		}
	}
	if d, err := c.store(); err == nil && d.IsLocal() {
		_ = d.Walk(c.R.Context(), func(i storage.Info) error {
			if i.Dir {
				seen[i.Path] = true
			}
			return nil
		})
	} else if err == nil {
		if l, err := d.List(""); err == nil {
			for _, i := range l {
				if i.Dir {
					seen[i.Path] = true
				}
			}
		}
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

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
				done += int(c.DB.Where("playlist_id = ? AND media_id IN ?", p.ID, ids).Delete(&model.PlaylistMedia{}).RowsAffected)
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
		c.DB.Model(&model.Media{}).Where("id IN ?", ids).Update("analyzed", false)
		for _, id := range ids {
			c.App.Jobs.Analyze(id)
		}
		done = len(ids)
	case "reset": // back to the automatic values
		done = int(c.DB.Model(&model.Media{}).Where("id IN ?", all()).Updates(map[string]any{"amplify": nil, "cue_in": nil, "cue_out": nil, "fade_in": nil, "fade_out": nil, "start_next": nil}).RowsAffected)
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

var palette = []string{"#2f6f73", "#c2553a", "#7a5195", "#b8860b", "#3b6fb6", "#8a4f6d", "#4f7a3a", "#a0522d"}

func (c *Ctx) countPlaylists() int {
	var n int64
	c.DB.Model(&model.Playlist{}).Where("station_id = ?", c.Station.ID).Count(&n)
	return int(n)
}

// ---------------------------------------------------------------- CSV

var csvText = []string{"title", "artist", "album", "genre", "year", "isrc", "label", "composer", "lyrics"}
var csvNum = []string{"amplify", "cue_in", "cue_out", "fade_in", "fade_out", "start_next"}

func mediaText(m *model.Media) map[string]*string {
	return map[string]*string{"title": &m.Title, "artist": &m.Artist, "album": &m.Album, "genre": &m.Genre, "year": &m.Year, "isrc": &m.ISRC, "label": &m.Label, "composer": &m.Composer, "lyrics": &m.Lyrics}
}
func mediaNum(m *model.Media) map[string]**float64 {
	return map[string]**float64{"amplify": &m.Amplify, "cue_in": &m.CueIn, "cue_out": &m.CueOut, "fade_in": &m.FadeIn, "fade_out": &m.FadeOut, "start_next": &m.StartNext}
}

func exportMedia(c *Ctx) error {
	var fields []model.CustomField
	c.DB.Order("id").Find(&fields)
	head := append(append([]string{"id", "path"}, csvText...), "artists")
	head = append(head, csvNum...)
	for _, f := range fields {
		head = append(head, "campo:"+f.ShortName)
	}
	head = append(head, "length", "playlists")
	return c.CSV("music-"+c.Station.ShortName+".csv", head, func(add func(...any)) {
		var ms []model.Media
		c.DB.Where("storage_id = ?", c.Station.MediaStorageID).Order("path, id").FindInBatches(&ms, 500, func(*gorm.DB, int) error {
			for _, m := range c.withPlaylists(ms) {
				row := []any{m.UniqueID, m.Path}
				tx, nm := mediaText(&m), mediaNum(&m)
				for _, k := range csvText {
					row = append(row, *tx[k])
				}
				row = append(row, strings.Join(m.Artists, "; "))
				for _, k := range csvNum {
					if v := *nm[k]; v != nil {
						row = append(row, strconv.FormatFloat(*v, 'f', -1, 64))
					} else {
						row = append(row, "")
					}
				}
				for _, f := range fields {
					row = append(row, m.Custom[f.ShortName])
				}
				var pl []string
				for _, p := range m.Playlists {
					pl = append(pl, p.Name)
				}
				add(append(row, fmt.Sprintf("%.2f", m.Length), strings.Join(pl, "|"))...)
			}
			return nil
		})
	})
}

func cutField(column string) (string, bool) {
	if f, ok := strings.CutPrefix(column, "field:"); ok {
		return f, true
	}
	return strings.CutPrefix(column, "campo:") // files exported by version 1.0
}

// importMedia updates only the columns present in the file; empty cells clear the value
// only with ?empty=1, so an incomplete CSV does not wipe the track details.
func importMedia(c *Ctx) error {
	b, err := io.ReadAll(io.LimitReader(c.R.Body, 64<<20))
	if err != nil {
		return err
	}
	txt := strings.TrimPrefix(string(b), "\uFEFF")
	r := csv.NewReader(strings.NewReader(txt))
	r.FieldsPerRecord, r.LazyQuotes = -1, true
	line, _, _ := strings.Cut(txt, "\n")
	if strings.Count(line, ";") > strings.Count(line, ",") {
		r.Comma = ';'
	} else if strings.Count(line, "\t") > strings.Count(line, ",") {
		r.Comma = '\t'
	}
	head, err := r.Read()
	if err != nil {
		return bad("the_csv_file_is_empty")
	}
	col := map[string]int{}
	for i, h := range head {
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	_, hasID := col["id"]
	_, hasPath := col["path"]
	if !hasID && !hasPath {
		return bad("the_csv_needs_an_id")
	}
	empty := c.Q("empty") == "1"
	updated, same, missing := 0, 0, []string{}
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return bad("unreadable_row_in_the_csv_error", "error", err)
		}
		get := func(k string) (string, bool) {
			i, ok := col[k]
			if !ok || i >= len(row) {
				return "", false
			}
			v := strings.TrimSpace(row[i])
			if len(v) > 1 && v[0] == '\'' && strings.ContainsRune("=+-@", rune(v[1])) { // added by our own export
				v = v[1:]
			}
			return v, v != "" || empty
		}
		var m model.Media
		id, _ := get("id")
		p, _ := get("path")
		err = gorm.ErrRecordNotFound
		if id != "" {
			err = c.DB.Where("storage_id = ? AND unique_id = ?", c.Station.MediaStorageID, id).First(&m).Error
		}
		if err != nil && p != "" {
			err = c.DB.Where("storage_id = ? AND path = ?", c.Station.MediaStorageID, storage.Clean(p)).First(&m).Error
		}
		if err != nil {
			if len(missing) < 100 {
				missing = append(missing, cmp.Or(p, id))
			}
			continue
		}
		before := toMap(&m)
		old := m
		for k, dst := range mediaText(&m) {
			if v, ok := get(k); ok {
				*dst = v
			}
		}
		if v, ok := get("artists"); ok {
			m.Artists = core.SplitArtists(v)
		}
		core.Credit(&old, &m)
		for k, dst := range mediaNum(&m) {
			if v, ok := get(k); ok {
				if v == "" {
					*dst = nil
				} else if f, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", "."), 64); err == nil {
					*dst = &f
				}
			}
		}
		if m.Custom == nil {
			m.Custom = map[string]string{}
		}
		for h := range col {
			if f, ok := cutField(h); ok {
				if v, ok := get(h); ok {
					m.Custom[f] = v
				}
			}
		}
		if len(diff(before, toMap(&m))) == 0 {
			same++
			continue
		}
		if err := checkCues(&m); err != nil {
			return bad("file_error", "file", m.Path, "error", err)
		}
		m.SongID = core.SongID(m.Artist, m.Title)
		if err := c.DB.Save(&m).Error; err != nil {
			return err
		}
		if tagsChanged(&old, &m) {
			c.writeTags(&m, false)
		}
		updated++
	}
	c.App.StorageChanged(c.Station.MediaStorageID)
	c.Audit("update", "track", "", i18n.Note("csv_import_n_tracks", "n", updated), nil)
	return c.JSON(map[string]any{"updated": updated, "unchanged": same, "missing": missing})
}

var _ = filepath.Join
var _ = http.MethodGet
