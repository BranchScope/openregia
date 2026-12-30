package core

import (
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gorm.io/gorm/clause"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// runScheduler runs the periodic tasks. Each one runs on its own: a slow one does not block the others.
func (a *App) runScheduler() {
	guard := func(name string, fn func()) func() {
		busy := make(chan struct{}, 1)
		return func() {
			if a.Passive() { // the main server takes care of it
				return
			}
			select {
			case busy <- struct{}{}:
				go func() {
					defer func() {
						<-busy
						if r := recover(); r != nil {
							slog.Error("task interrupted", "name", name, "err", r)
						}
					}()
					fn()
				}()
			default:
			}
		}
	}
	syncAll := guard("scan", a.SyncAll)
	stats := guard("statistics", func() { a.sampleListeners(); a.FillListened() })
	chats := guard("chat", a.followChats)
	alerts := guard("alerts", func() { a.alertShows(); a.announceShows() })
	clocks := guard("automations", a.runClocks)
	bells := guard("alarms", a.ring)
	shifts := guard("shifts", a.remindShifts)
	watching := guard("viewers", a.sampleViewers)
	relays := guard("relay", a.pollRelays)
	backup := guard("backup", a.scheduledBackup)
	clean := guard("cleanup", a.cleanup)
	mirrors := guard("second copies", a.MirrorAll)
	pods := guard("podcast", a.SyncPodcasts)
	news := guard("updates", a.checkUpdates)
	bulletins := guard("news", a.prepareNews)
	smarts := guard("playlists with rules", a.SyncSmarts)
	periodic := guard("integrations", func() {
		for _, id := range a.stationIDs() {
			if a.Engine(id).Running() {
				a.Fire(id, "periodic", nil)
			}
		}
	})
	a.autostart()
	relays()
	syncAll()
	if !a.Passive() {
		a.resumeMoves()
		a.resumeClips()
	}
	t, often := time.NewTicker(time.Minute), time.NewTicker(5*time.Second)
	defer t.Stop()
	defer often.Stop()
	for n := 1; ; n++ {
		for minute := false; !minute; {
			select {
			case <-a.ctx.Done():
				return
			case <-often.C:
				chats()
			case <-t.C:
				minute = true
			}
		}
		stats()
		clocks()
		bells()
		shifts()
		bulletins()
		watching()
		alerts()
		relays()
		backup()
		periodic()
		if n%max(a.Settings().SyncMinutes, 1) == 0 {
			syncAll()
		}
		if n%10 == 0 {
			a.Jobs.requeue()
			pods()
			smarts()
		}
		if n%60 == 2 {
			news()
		}
		if n%60 == 5 {
			clean()
		}
		if n%60 == 35 {
			mirrors()
		}
	}
}

func (a *App) stationIDs() []uint {
	var ids []uint
	a.DB.Model(&model.Station{}).Where("is_enabled").Order("id").Pluck("id", &ids)
	return ids
}

func (a *App) autostart() {
	if a.Cfg.DisableEngines || a.Passive() {
		return
	}
	for _, id := range a.stationIDs() {
		if err := a.Engine(id).Start(); err != nil {
			slog.Error("station not started", "id", id, "err", err)
		}
	}
}

func (a *App) SyncAll() {
	var ls []model.StorageLocation
	a.DB.Where("type = ? AND id IN (SELECT media_storage_id FROM stations)", model.StoreMedia).Find(&ls)
	for _, l := range ls {
		if r, err := a.SyncStorage(l.ID); err != nil && !errors.Is(err, errBusy) {
			slog.Warn("scan failed", "storage", l.ID, "err", err)
		} else if err == nil && r.Added+r.Updated+r.Moved+r.Removed > 0 {
			slog.Info("scan finished", "storage", l.ID, "added", r.Added, "updated", r.Updated, "moved", r.Moved, "removed", r.Removed, "failed", r.Failed)
		}
	}
}

// sampleListeners saves every minute how many people are listening, for the charts.
func (a *App) sampleListeners() {
	now := time.Now().UTC()
	hour := now.Truncate(time.Hour)
	total := 0
	add := func(st uint, n int) {
		a.DB.Exec(`INSERT INTO analytics (station_id, period, moment, min, max, avg, samples, unique_listeners) VALUES (?, 'hour', ?, ?, ?, ?, 1, 0)
			ON CONFLICT (station_id, period, moment) DO UPDATE SET min = LEAST(analytics.min, excluded.min), max = GREATEST(analytics.max, excluded.max),
			avg = (analytics.avg * analytics.samples + excluded.avg) / (analytics.samples + 1), samples = analytics.samples + 1`, st, hour, n, n, float64(n))
	}
	for _, id := range a.stationIDs() {
		c, _ := a.Hub.Count(id)
		add(id, c.Total)
		total += c.Total
	}
	add(0, total)
	if now.Minute()%10 == 0 {
		a.uniques(hour)
		if now.Minute() == 0 {
			a.uniques(hour.Add(-time.Hour))
		}
	}
}

func (a *App) uniques(hour time.Time) {
	a.DB.Exec(`UPDATE analytics x SET unique_listeners = coalesce((SELECT count(DISTINCT l.hash) FROM listeners l
		WHERE (x.station_id = 0 OR l.station_id = x.station_id) AND l.started_at < x.moment + interval '1 hour' AND coalesce(l.ended_at, now()) >= x.moment), 0)
		WHERE x.period = 'hour' AND x.moment = ?`, hour)
}

func (a *App) cleanup() {
	a.DB.Exec("DELETE FROM track_lyrics WHERE media_id NOT IN (SELECT id FROM media)")
	s := a.Settings()
	now := time.Now()
	a.DB.Where("expires_at < ?", now).Delete(&model.Session{})
	a.DB.Where("expires_at < ?", now).Delete(&model.LoginToken{})
	if s.HistoryDays > 0 {
		a.DB.Where("started_at < ?", now.AddDate(0, 0, -s.HistoryDays)).Delete(&model.SongHistory{})
	}
	if s.ListenerDays > 0 {
		a.DB.Where("started_at < ? AND ended_at IS NOT NULL", now.AddDate(0, 0, -s.ListenerDays)).Delete(&model.Listener{})
	}
	a.DB.Where("moment < ?", now.AddDate(-2, 0, 0)).Delete(&model.ViewerSample{})
	a.cleanMessages(now.AddDate(0, 0, -30))
	a.DB.Where("created_at < ?", now.AddDate(0, -12, 0)).Delete(&model.AuditLog{})
	for _, id := range a.stationIDs() {
		st := a.Engine(id).Station()
		if d := st.Broadcast.RecordingsKeepDays; d > 0 {
			var old []model.LiveSession
			a.DB.Where("station_id = ? AND (recording_path <> '' OR video_path <> '') AND started_at < ?", id, now.AddDate(0, 0, -d)).Find(&old)
			for _, o := range old {
				_ = a.DeleteRecording(&st, &o)
			}
		}
	}
	// uploads abandoned halfway
	es, _ := os.ReadDir(a.Path("uploads"))
	for _, e := range es {
		if fi, err := e.Info(); err == nil && now.Sub(fi.ModTime()) > 24*time.Hour {
			os.RemoveAll(a.Path("uploads", e.Name()))
		}
	}
	if s.GeoAuto {
		if fi, err := os.Stat(a.Path("geo", "city.mmdb")); err != nil || now.Sub(fi.ModTime()) > 32*24*time.Hour {
			if err := a.DownloadGeo(); err != nil {
				slog.Warn("geolocation update", "err", err)
			}
		}
	}
}

func (a *App) DeleteRecording(st *model.Station, s *model.LiveSession) error {
	if err := a.DeleteShowVideo(st, s); err != nil {
		return err
	}
	if s.RecordingPath == "" {
		return nil
	}
	d, err := a.Driver(st.RecordingsStorageID)
	if err != nil {
		return err
	}
	if err := d.Delete(s.RecordingPath); err != nil {
		return err
	}
	_ = os.Remove(a.transcriptPath(s.ID)) // the short videos made from it stay
	return a.DB.Model(s).Updates(map[string]any{"recording_path": "", "recording_size": 0}).Error
}

// DeleteShowVideo deletes only the video of a show.
func (a *App) DeleteShowVideo(st *model.Station, s *model.LiveSession) error {
	if s.VideoPath == "" {
		return nil
	}
	d, err := a.Driver(st.RecordingsStorageID)
	if err != nil {
		return err
	}
	if err := d.Delete(s.VideoPath); err != nil {
		return err
	}
	return a.DB.Model(s).Updates(map[string]any{"video_path": "", "video_size": 0}).Error
}

// DownloadGeo downloads the free DB-IP City Lite database (CC BY 4.0 license).
func (a *App) DownloadGeo() error {
	var last error
	cl := &http.Client{Timeout: 10 * time.Minute}
	for _, d := range []time.Time{time.Now(), time.Now().AddDate(0, 0, -20)} { // in the first days of the month only the previous one may exist
		last = func() error {
			res, err := cl.Get("https://download.db-ip.com/free/dbip-city-lite-" + d.Format("2006-01") + ".mmdb.gz")
			if err != nil {
				return err
			}
			defer res.Body.Close()
			if res.StatusCode != 200 {
				return i18n.Err("db_ip_answered_with_status_code", "code", res.StatusCode)
			}
			z, err := gzip.NewReader(res.Body)
			if err != nil {
				return err
			}
			return a.InstallGeo(z)
		}()
		if last == nil {
			return nil
		}
	}
	return last
}

func (a *App) InstallGeo(r io.Reader) error {
	dst := a.Path("geo", "city.mmdb")
	f, err := os.Create(dst + ".tmp")
	if err != nil {
		return err
	}
	defer os.Remove(dst + ".tmp")
	_, err = io.Copy(f, io.LimitReader(r, 2<<30))
	f.Close()
	if err != nil {
		return err
	}
	test := &Geo{path: dst + ".tmp"}
	if err := test.Load(); err != nil {
		return i18n.Err("the_file_isnt_a_valid_mmdb")
	}
	test.set(nil)
	if err := os.Rename(dst+".tmp", dst); err != nil {
		return err
	}
	return a.Geo.Load()
}

func (a *App) geoRemove() {
	os.Remove(a.Path("geo", "city.mmdb"))
	a.Geo.set(nil)
}
func (a *App) RemoveGeo() { a.geoRemove() }

// ---------------------------------------------------------------- creating and deleting stations

func (a *App) CreateStation(st *model.Station) error {
	st.ShortName = Slug(st.ShortName)
	if st.ShortName == "" {
		st.ShortName = Slug(st.Name)
	}
	if err := ValidShortName(st.ShortName); err != nil {
		return err
	}
	if _, err := time.LoadLocation(st.Timezone); err != nil || st.Timezone == "" {
		st.Timezone = "UTC"
	}
	if st.Broadcast.CrossfadeType == "" {
		st.Broadcast = model.DefaultBroadcast()
		st.Broadcast.LiveMessage = a.T(i18n.Key("live"))
	}
	st.ID, st.UUID, st.ApiSecret, st.HarborPass, st.CreatedAt = 0, "", Token(24), Token(18), time.Now()
	tx := a.DB.Begin()
	defer tx.Rollback()
	for _, x := range []struct {
		typ  string
		dst  *uint
		name string
	}{{model.StoreMedia, &st.MediaStorageID, i18n.Key("station_music")}, {model.StoreRecordings, &st.RecordingsStorageID, i18n.Key("station_recordings")}, {model.StorePodcasts, &st.PodcastsStorageID, i18n.Key("station_podcasts")}} {
		if *x.dst != 0 {
			continue
		}
		l := &model.StorageLocation{Type: x.typ, Name: a.T(x.name, "station", st.Name), Adapter: "local", Path: a.Path(x.typ, st.ShortName)}
		if err := tx.Create(l).Error; err != nil {
			return err
		}
		*x.dst = l.ID
	}
	if err := tx.Create(st).Error; err != nil {
		if strings.Contains(err.Error(), "duplicat") {
			return i18n.Err("a_station_with_this_address_already")
		}
		return err
	}
	if err := ApplyQuality(tx, st.ID, QualitySets["best"]); err != nil {
		return err
	}
	tx.Create(&model.Playlist{StationID: st.ID, Name: a.T(i18n.Key("general_rotation")), Description: a.T(i18n.Key("all_the_uploaded_music_when_nothing")), IsEnabled: true, Type: model.PlaylistDefault, Source: model.SourceSongs, Order: model.OrderShuffle, Weight: 3, AvoidDuplicates: true, InRequests: true, InOnDemand: true, Color: "#2f6f73", CreatedAt: time.Now(),
		Folders: []model.PlaylistFolder{{Path: ""}}}) // the root: whatever gets uploaded goes on air by itself
	if err := tx.Commit().Error; err != nil {
		return err
	}
	a.Engine(st.ID).Reload()
	return nil
}

var reserved = map[string]bool{"api": true, "listen": true, "hls": true, "assets": true, "login": true, "setup": true, "recover": true, "station": true, "stations": true, "system": true, "account": true, "embed": true, "dj": true, "podcast": true, "admin": true, "internal": true, "locales": true, "live": true, "docs": true}

func ValidShortName(s string) error {
	if s == "" || Slug(s) != s {
		return i18n.Err("the_short_address_can_only_contain")
	}
	if reserved[s] {
		return i18n.Err("the_address_name_is_reserved_choose", "name", s)
	}
	return nil
}

// DeleteStation stops the processes before touching the database, so none is left orphaned.
func (a *App) DeleteStation(id uint, files bool) error {
	var st model.Station
	if err := a.DB.First(&st, id).Error; err != nil {
		return err
	}
	a.dropEngine(id)
	a.syncRelayMounts(&model.Station{ID: id}, nil)
	var clips []model.Clip
	a.DB.Where("station_id = ?", id).Find(&clips)
	for i := range clips {
		_ = a.DeleteClip(&clips[i])
	}
	var pods, lives []uint
	a.DB.Model(&model.LiveSession{}).Where("station_id = ?", id).Pluck("id", &lives)
	for _, l := range lives {
		_ = os.Remove(a.transcriptPath(l))
	}
	var messages []model.StudioMessage
	a.DB.Where("station_id = ? AND length > 0", id).Find(&messages)
	for i := range messages {
		a.DropMessage(&messages[i])
	}
	a.DB.Model(&model.TelegramChat{}).Where("station_id = ?", id).Update("station_id", 0)
	a.DB.Model(&model.Podcast{}).Where("station_id = ?", id).Pluck("id", &pods)
	if len(pods) > 0 {
		a.DB.Where("podcast_id IN ?", pods).Delete(&model.Episode{})
	}
	a.DB.Exec(`DELETE FROM schedule_items WHERE playlist_id IN (SELECT id FROM playlists WHERE station_id = ?) OR streamer_id IN (SELECT id FROM streamers WHERE station_id = ?)`, id, id)
	for _, m := range []any{&model.QueueItem{}, &model.Playlist{}, &model.LiveSession{}, &model.Streamer{}, &model.Mount{}, &model.HlsStream{}, &model.Relay{}, &model.SongHistory{}, &model.SongRequest{}, &model.SongVote{}, &model.Campaign{}, &model.Announcement{},
		&model.StudioMessage{}, &model.Pad{}, &model.Shift{}, &model.DJChat{}, &model.Automation{}, &model.Alarm{}, &model.Listener{}, &model.Analytics{}, &model.Webhook{}, &model.LiveVideo{}, &model.ViewerSample{}, &model.Show{}, &model.PushSub{}, &model.BotCall{}, &model.BotAccount{}, &model.SftpUser{}, &model.Podcast{}, &model.RolePermission{}} {
		if err := a.DB.Where("station_id = ?", id).Delete(m).Error; err != nil {
			return err
		}
	}
	if err := a.DB.Delete(&st).Error; err != nil {
		return err
	}
	if a.Settings().MainStationID == id {
		_ = a.UpdateSettings(func(s *Settings) { s.MainStationID, s.MainHome = 0, false })
	}
	os.RemoveAll(a.Path("stations", fmt.Sprint(id)))
	os.RemoveAll(a.Path("branding", "pictures", fmt.Sprint(id)))
	for _, k := range brandKinds {
		os.Remove(a.BrandPath(&st, k))
	}
	for _, sid := range []uint{st.MediaStorageID, st.RecordingsStorageID, st.PodcastsStorageID} {
		var used int64
		a.DB.Model(&model.Station{}).Where("media_storage_id = ? OR recordings_storage_id = ? OR podcasts_storage_id = ?", sid, sid, sid).Count(&used)
		var l model.StorageLocation
		if used > 0 || !files || a.DB.First(&l, sid).Error != nil {
			continue
		}
		a.DB.Where("storage_id = ?", sid).Delete(&model.Media{})
		a.DB.Where("storage_id = ?", sid).Delete(&model.UnprocessableMedia{})
		a.DB.Delete(&l)
		if l.Adapter == "local" && strings.HasPrefix(filepath.Clean(l.Path), filepath.Clean(a.Cfg.DataDir)+string(filepath.Separator)) {
			os.RemoveAll(l.Path)
		}
	}
	return nil
}

// CloneStation copies a station: only the chosen parts, and never the music.
func (a *App) CloneStation(src uint, name, short string, parts map[string]bool) (*model.Station, error) {
	var o model.Station
	if err := a.DB.First(&o, src).Error; err != nil {
		return nil, err
	}
	n := o
	n.Name, n.ShortName = name, short
	if n.ShortName == "" {
		n.ShortName = Slug(name)
	}
	n.RecordingsStorageID, n.PodcastsStorageID = 0, 0
	if !parts["media"] {
		n.MediaStorageID = 0
	}
	if err := a.CreateStation(&n); err != nil {
		return nil, err
	}
	id := n.ID
	a.copyBranding(&o, &n)
	if parts["mounts"] {
		a.DB.Where("station_id = ?", id).Delete(&model.Mount{})
		a.DB.Where("station_id = ?", id).Delete(&model.HlsStream{})
		var ms []model.Mount
		a.DB.Where("station_id = ?", src).Find(&ms)
		for _, m := range ms {
			m.ID, m.StationID, m.IntroPath = 0, id, ""
			a.DB.Create(&m)
		}
		var hs []model.HlsStream
		a.DB.Where("station_id = ?", src).Find(&hs)
		for _, h := range hs {
			h.ID, h.StationID = 0, id
			a.DB.Create(&h)
		}
	}
	playlists := map[uint]uint{} // the original and its copy
	if parts["playlists"] {
		a.DB.Where("station_id = ?", id).Delete(&model.Playlist{})
		var ps []model.Playlist
		a.DB.Preload("Schedule").Preload("Folders").Where("station_id = ?", src).Order("id").Find(&ps)
		for _, p := range ps {
			old := p.ID
			p.ID, p.StationID, p.QueueResetAt = 0, id, time.Time{}
			for i := range p.Schedule {
				p.Schedule[i].ID, p.Schedule[i].PlaylistID = 0, nil
			}
			for i := range p.Folders {
				p.Folders[i].ID, p.Folders[i].PlaylistID = 0, 0
			}
			a.DB.Create(&p)
			playlists[old] = p.ID
			if parts["media"] {
				a.DB.Exec(`INSERT INTO playlist_media (playlist_id, media_id, position, shuffle_pos, pending, from_folder, from_rules) SELECT ?, media_id, position, shuffle_pos, true, from_folder, from_rules FROM playlist_media WHERE playlist_id = ?`, p.ID, old)
			}
		}
		var gs []model.Playlist
		a.DB.Where("station_id = ? AND source = ?", id, model.SourceGroup).Find(&gs)
		for _, g := range gs { // lineups must point to the copies, not to the originals
			for i := range g.Members {
				g.Members[i].PlaylistID = playlists[g.Members[i].PlaylistID]
			}
			a.DB.Model(&g).Select("Members").Updates(&g)
		}
	}
	n.NextVote.PlaylistID = playlists[o.NextVote.PlaylistID] // without the copy of that playlist, from all the others
	a.DB.Model(&n).Select("NextVote").Updates(&n)
	if parts["media"] {
		var ps []model.Pad
		a.DB.Where("station_id = ?", src).Order("position, id").Find(&ps)
		for _, p := range ps {
			p.ID, p.StationID = 0, id
			a.DB.Create(&p)
		}
	}
	if parts["streamers"] {
		var ss []model.Streamer
		a.DB.Preload("Schedule").Where("station_id = ?", src).Find(&ss)
		for _, s := range ss {
			s.ID, s.StationID, s.ArtAt = 0, id, 0
			for i := range s.Schedule {
				s.Schedule[i].ID, s.Schedule[i].StreamerID = 0, nil
			}
			a.DB.Create(&s)
		}
	}
	if parts["webhooks"] {
		var ws []model.Webhook
		a.DB.Where("station_id = ?", src).Find(&ws)
		for _, w := range ws {
			w.ID, w.StationID, w.LastSent, w.LastError = 0, id, nil, ""
			w.IsEnabled = false // copied turned off: it avoids double announcements
			a.DB.Create(&w)
		}
	}
	a.Engine(id).Reload()
	return &n, nil
}

var _ = clause.OnConflict{}
