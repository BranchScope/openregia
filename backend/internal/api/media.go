package api

import (
	"cmp"
	"encoding/json"
	"math"
	"path"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"openregia/internal/audio"
	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
)

var mediaSorts = map[string]string{"title": "lower(title)", "artist": "lower(artist)", "album": "lower(album)", "genre": "lower(genre)", "length": "length", "uploaded_at": "uploaded_at", "path": "path", "year": "year", "size": "size"}

// searchMedia looks for every word in title, artist, album and path. Each one goes through the whole library: beyond ten, nobody is looking for a track.
func searchMedia(q *gorm.DB, text string) *gorm.DB {
	l := strings.Fields(text)
	for _, w := range l[:min(len(l), 10)] {
		q = q.Where("(title || ' ' || artist || ' ' || coalesce(artists::text, '') || ' ' || album || ' ' || genre || ' ' || path) ILIKE ?", "%"+core.Like(w)+"%")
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

func (s *Server) mediaRoutes() {
	const base = station + "/media"

	s.handle("GET", base, "station:view", "browse_or_search_the_music", browseMedia)
	s.handle("GET", base+"/folders", "station:view", "all_folders", listFolders)
	s.handle("GET", base+"/errors", "station:view", "unreadable_files", unreadableFiles)
	s.handle("POST", base+"/upload", "station:media", "upload_a_track_in_parts_id", uploadMedia)
	s.handle("POST", base+"/folders", "station:media", "new_folder", createFolder)
	s.handle("POST", base+"/rename", "station:media", "rename_a_file_or_folder", renameMedia)
	s.handle("POST", base+"/batch", "station:media", "work_on_several_tracks_or_folders", s.mediaBatch)
	s.handle("POST", base+"/rescan", "station:media", "rescan_the_library", rescanMedia)
	s.handle("GET", base+"/export", "station:media", "export_track_details_as_csv", exportMedia)
	s.handle("POST", base+"/import", "station:media", "import_track_details_from_csv", importMedia)

	s.handle("GET", base+"/{id}", "station:view", "track_details", getMedia)
	s.handle("PUT", base+"/{id}", "station:media", "edit_the_track_details", editMedia)
	s.handle("POST", base+"/{id}/art", "station:media", "upload_the_cover", uploadCover)
	s.handle("DELETE", base+"/{id}/art", "station:media", "remove_the_cover", removeCover)
	s.handle("GET", base+"/{id}/waveform", "station:view", "waveform", waveform)
	s.handle("GET", base+"/{id}/audio", "station:view", "listen_to_or_download_the_file", mediaAudio)
	s.handle("POST", base+"/{id}/queue", "station:broadcast", "add_to_the_queue_when_now", queueMedia)
}

func browseMedia(c *Ctx) error {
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
		q = q.Where("id IN (SELECT pm.media_id FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id WHERE p.id = ? AND p.station_id = ?)", pl, c.Station.ID)
	}
	switch filter {
	case "no-playlist":
		q = q.Where("NOT EXISTS (SELECT 1 FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id WHERE pm.media_id = media.id AND p.station_id = ?)", c.Station.ID)
	case "duplicates":
		q = q.Where("song_id IN (SELECT song_id FROM media WHERE storage_id = ? GROUP BY song_id HAVING count(*) > 1)", sid)
	case "never-played":
		q = q.Where("NOT EXISTS (SELECT 1 FROM song_histories h WHERE h.media_id = media.id AND h.station_id = ?)", c.Station.ID)
	case "no-cover":
		q = q.Where("art_at = 0")
	case "no-artist":
		q = q.Where("artist = ''")
	case "faulty":
		q = q.Where("EXISTS (SELECT 1 FROM media_xrays x WHERE x.media_id = media.id AND x.worst > 0 AND NOT x.as_is)")
	}
	var total int64
	var length float64
	_ = q.Session(&gorm.Session{}).Select("count(*), coalesce(sum(length),0)").Row().Scan(&total, &length)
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
	out := map[string]any{"dir": dir, "files": c.withFaults(c.withPlaylists(files)), "total": total, "length": length, "dirs": []dirView{}, "pending": c.App.Jobs.Pending()}
	if !flat {
		out["dirs"] = c.dirs(dir)
	}
	var l model.StorageLocation
	c.DB.First(&l, sid)
	out["used"], out["quota"] = l.UsedBytes, l.QuotaBytes
	return c.JSON(out)
}

func unreadableFiles(c *Ctx) error {
	out := []model.UnprocessableMedia{}
	c.DB.Where("storage_id = ?", c.Station.MediaStorageID).Order("path").Find(&out)
	return c.JSON(out)
}

func renameMedia(c *Ctx) error {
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
}

func rescanMedia(c *Ctx) error {
	r, err := c.App.SyncStorage(c.Station.MediaStorageID)
	if err != nil {
		return &Error{400, err, ""}
	}
	if r.Kept > 0 {
		return bad("almost_all_the_tracks_are_missing", "n", r.Kept)
	}
	return c.JSON(map[string]int{"found": r.Found, "added": r.Added, "updated": r.Updated, "moved": r.Moved, "removed": r.Removed, "failed": r.Failed})
}

func getMedia(c *Ctx) error {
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
}

func editMedia(c *Ctx) error {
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
	} else if m.Title != old.Title && slices.Equal(m.Artists, old.Artists) { // the guests of a new title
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
}

func uploadCover(c *Ctx) error {
	m, err := c.media()
	if err != nil {
		return err
	}
	if err := c.App.SaveImage(c.R.Body, c.App.MediaArt(m), 1200); err != nil {
		return err
	}
	m.ArtAt = time.Now().Unix()
	c.DB.Model(m).Update("art_at", m.ArtAt)
	c.newPicture("track", m.ID, cmp.Or(m.Title, m.Path), true)
	return c.JSON(map[string]any{"art_updated_at": m.ArtAt, "warning": c.writeTags(m, true)})
}

func removeCover(c *Ctx) error {
	m, err := c.media()
	if err != nil {
		return err
	}
	c.App.DiscardLocal(c.App.MediaArt(m)) // an undo finds it again
	m.ArtAt = 0
	if err := c.DB.Model(m).Update("art_at", 0).Error; err != nil {
		return err
	}
	c.newPicture("track", m.ID, cmp.Or(m.Title, m.Path), false)
	return c.JSON(map[string]any{"ok": true, "warning": c.writeTags(m, true)})
}

// newPicture puts a cover, a photo or a logo in the activity, where it can be taken back.
func (c *Ctx) newPicture(class string, id uint, name string, there bool) {
	c.Audit("update", class, id, name, map[string]any{"cover": there})
}

func waveform(c *Ctx) error {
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
}

func mediaAudio(c *Ctx) error {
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
}

func queueMedia(c *Ctx) error {
	m, err := c.media()
	if err != nil {
		return err
	}
	if err := c.App.Engine(c.Station.ID).QueueMedia(m, c.Q("when")); err != nil {
		return err
	}
	c.Audit("action", "queue", m.ID, m.Artist+" - "+m.Title, nil)
	return c.OK()
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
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
	if v := m.Vocals; v != nil {
		if *v > m.Length+0.5 || math.IsNaN(*v) {
			return bad("cue_points_must_be_within")
		}
		if *v < 0 { // nobody sings
			*v = -1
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

var palette = []string{"#2f6f73", "#c2553a", "#7a5195", "#b8860b", "#3b6fb6", "#8a4f6d", "#4f7a3a", "#a0522d"}

func (c *Ctx) countPlaylists() int {
	var n int64
	c.DB.Model(&model.Playlist{}).Where("station_id = ?", c.Station.ID).Count(&n)
	return int(n)
}
