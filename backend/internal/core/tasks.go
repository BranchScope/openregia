package core

import (
	"errors"
	"log/slog"
	"os"
	"time"

	"gorm.io/gorm"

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
	statistics := func() { a.sampleListeners(); a.FillListened() }
	shows := func() { a.alertShows(); a.announceShows(); a.alertEvents() }
	music := guard("scan", a.SyncAll)
	chats := guard("chat", a.followChats)
	plans := guard("plan B", a.plansB)
	cards := guard("quizzes", func() { a.quizzes(); a.venues(); a.freshCards() })
	relays := guard("relay", a.pollRelays)
	status := guard("how it is doing", a.watchStatus)
	jobs := []struct {
		every, at int // minutes
		run       func()
	}{
		{1, 0, guard("statistics", statistics)},
		{1, 0, guard("few listeners", a.watchLow)},
		{60, 4, guard("eyes that went quiet", a.missEyes)},
		{1, 0, guard("automations", a.runClocks)},
		{1, 0, guard("alarms", a.ring)},
		{1, 0, guard("places", a.watchShops)},
		{1, 0, guard("chart", a.charts)},
		{1, 0, guard("shifts", a.remindShifts)},
		{1, 0, guard("news", a.prepareNews)},
		{1, 0, guard("viewers", a.sampleViewers)},
		{1, 0, guard("alerts", shows)},
		{1, 0, relays},
		{1, 0, a.TendPhones}, // even on a standby server: there they have to be closed
		{1, 0, a.TendHomes},  // the same
		{1, 0, guard("backup", a.scheduledBackup)},
		{1, 0, guard("integrations", a.firePeriodic)},
		{10, 0, guard("waiting tracks", a.Jobs.requeue)},
		{10, 0, guard("podcast", a.SyncPodcasts)},
		{10, 3, guard("shared programs", a.followShared)},
		{10, 0, guard("playlists with rules", a.SyncSmarts)},
		{10, 5, guard("listeners' rooms", a.tendRooms)},
		{10, 8, guard("doubles", a.inLine(a.resumeDoubles))},
		{10, 9, guard("x-rays", a.inLine(a.resumeXrays))},
		{10, 4, guard("missing details", a.resumeDetails)},
		{10, 7, guard("practices", a.inLine(a.measurePractices))},
		{10, 7, guard("shows in pieces", a.inLine(a.makeShows))},
		{10, 7, guard("editing desk", a.inLine(a.makeReels))},
		{1, 0, guard("newsroom", a.readNews)},
		{1, 0, guard("installments", a.TendSerials)},
		{1, 0, guard("on this day", a.tellPast)},
		{30, 9, guard("memory of the stations", a.TendMemory)},
		{10, 3, guard("board", a.remindBoard)},
		{1, 0, guard("special periods", a.tendSeasons)},
		{1, 0, guard("shows that start again", a.tellReturns)},
		{10, 2, guard("experiments", a.tendExperiments)},
		{10, 9, guard("where the singing starts", a.inLine(a.resumeSinging))},
		{10, 7, guard("words of the recordings", a.resumeWords)},
		{60, 2, guard("updates", a.checkUpdates)},
		{1, 0, guard("updates at night", a.tendNight)},
		{5, 0, guard("HTTP/3", a.tendHTTP3)},
		{10, 1, guard("graphics card", a.tendCard)},
		{10, 2, guard("days of the statistics", a.tendDays)},
		{1, 0, guard("database", a.tendDatabase)},
		{5, 1, guard("page of the month", a.PostMonths)},
		{1, 0, guard("weekly letter", a.Bulletins)},
		{10, 6, guard("shows over a shaky line", a.inLine(a.cleanLines))},
		{10, 8, guard("trial of the backups", a.inLine(a.scheduledTrial))},
		{1, 0, guard("posts", a.sendPosts)},
		{2, 1, guard("recordings that wait for the storage", a.sendWaiting)},
		{2, 0, guard("what was recorded on air", a.sendAir)},
		{2, 1, guard("shows cut by a restart", a.rescue)},
		{10, 9, guard("the refrains of the listening tests", a.seekRefrains)},
		{60, 5, guard("cleanup", func() {
			a.cleanup()
			a.cleanQuizzes()
			a.oldAir(time.Now())
			a.tendEvents()
			a.tendPlays()
			a.tendBin()
			a.tendChanges()
			a.tidyPlans(time.Now())
			a.tidyShiftLogs(time.Now())
			a.tendLocal()
			a.tendReaders()
			a.tidyPosters()
			a.tidyPosts()
			a.tendArchive()
			a.tidyStatus()
			a.tendTwo()
		})},
		{60, 35, guard("second copies", a.MirrorAll)},
	}
	a.shops.from = time.Now()
	a.statusBegins()
	a.autostart()
	relays()
	music()
	if !a.Passive() {
		go a.checkHeard()
		go a.tendHTTP3()
		go a.tendCard()
		a.resumeMoves()
		a.resumeClips()
		go a.resumeDoubles()
		go a.resumeXrays()
		go a.resumeDetails()
		go a.resumeSinging()
		go a.measurePractices()
		go a.makeShows()
		go a.makeReels()
		go a.resumeWords()
	}
	minute, often := time.NewTicker(time.Minute), time.NewTicker(5*time.Second)
	defer minute.Stop()
	defer often.Stop()
	for n := 1; ; {
		select {
		case <-a.ctx.Done():
			return
		case <-often.C:
			a.lookAhead()
			chats()
			plans()
			cards()
			status()
		case <-minute.C:
			for _, j := range jobs {
				if n%j.every == j.at {
					j.run()
				}
			}
			if n%max(a.Settings().SyncMinutes, 1) == 0 {
				music()
			}
			n++
		}
	}
}

func (a *App) firePeriodic() {
	for _, e := range a.running() {
		a.Fire(e.id, "periodic", nil)
	}
}

func (a *App) autostart() {
	defer a.begun.Store(true)
	if a.Cfg.DisableEngines || a.Passive() {
		return
	}
	go a.cleanRecordings()
	go a.workTapes()
	go a.workArchive()
	var ids []uint // a standby server that takes over has not met them yet
	a.DB.Model(&model.Station{}).Where("is_enabled").Order("id").Pluck("id", &ids)
	for _, id := range ids {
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
		} else if err == nil && r.Kept > 0 {
			slog.Warn("almost all the tracks are missing: is the disk connected?", "storage", l.ID, "missing", r.Kept)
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
		_ = a.write(func(db *gorm.DB) error {
			return db.Exec(`INSERT INTO analytics (station_id, period, moment, min, max, avg, samples, unique_listeners) VALUES (?, 'hour', ?, ?, ?, ?, 1, 0)
				ON CONFLICT (station_id, period, moment) DO UPDATE SET min = LEAST(analytics.min, excluded.min), max = GREATEST(analytics.max, excluded.max),
				avg = (analytics.avg * analytics.samples + excluded.avg) / (analytics.samples + 1), samples = analytics.samples + 1`, st, hour, n, n, float64(n)).Error
		})
	}
	for _, e := range a.Engines() {
		if !e.st.Load().IsEnabled {
			continue
		}
		c, _ := a.Hub.Count(e.id)
		add(e.id, c.Total)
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
		WHERE (x.station_id = 0 OR l.station_id = x.station_id) AND `+ListenSpan("l")+` && tstzrange(x.moment, x.moment + interval '1 hour')), 0)
		WHERE x.period = 'hour' AND x.moment = ?`, hour)
}

func (a *App) cleanup() {
	a.DB.Exec("DELETE FROM track_lyrics t WHERE NOT EXISTS (SELECT 1 FROM media m WHERE m.id = t.media_id)")
	s := a.Settings()
	now := time.Now()
	a.DB.Where("expires_at < ?", now).Delete(&model.Session{})
	a.DB.Where("expires_at < ?", now).Delete(&model.LoginToken{})
	a.DB.Where("expires_at < ?", now).Delete(&model.PersonCode{})
	// The stations are named because the indexes begin with them: otherwise these two read years of rows, every hour.
	if s.HistoryDays > 0 {
		a.DB.Where("station_id IN (SELECT id FROM stations) AND started_at < ?", now.AddDate(0, 0, -s.HistoryDays)).Delete(&model.SongHistory{})
		a.DB.Where("started_at < ?", now.AddDate(0, 0, -s.HistoryDays)).Delete(&model.InsteadPlay{})
		a.DB.Exec(`DELETE FROM past_credits p WHERE NOT EXISTS (SELECT 1 FROM song_histories h WHERE h.media_id = p.media_id) AND NOT EXISTS (SELECT 1 FROM instead_plays h WHERE h.media_id = p.media_id)`)
	}
	if s.ListenerDays > 0 {
		a.DB.Where("station_id IN (SELECT id FROM stations) AND started_at < ? AND ended_at IS NOT NULL", now.AddDate(0, 0, -s.ListenerDays)).Delete(&model.Listener{})
		a.DB.Where("start < ?", now.AddDate(0, 0, -s.ListenerDays)).Delete(&model.ListenerDay{})
	}
	a.DB.Where("moment < ?", now.AddDate(-2, 0, 0)).Delete(&model.ViewerSample{})
	a.cleanMessages(now.AddDate(0, 0, -30))
	a.tendAuditions()
	a.tendNotices()
	a.tendPractices()
	a.tendShows()
	a.tendReels()
	a.tendBeds()
	a.tendTakes()
	a.tendAsks()
	a.tendSubmissions()
	a.DB.Where("opened_at < ?", now.AddDate(-heartsKept, 0, 0)).Delete(&model.HeartList{})
	a.DB.Where("until < ?", now.AddDate(0, -2, 0)).Delete(&model.Shift{})
	a.DB.Where("created_at < ?", now.AddDate(0, -12, 0)).Delete(&model.AuditLog{})
	for _, e := range a.Engines() {
		st := e.Station()
		if d := st.Broadcast.RecordingsKeepDays; d > 0 {
			var old []model.LiveSession
			a.DB.Where("station_id = ? AND (recording_path <> '' OR video_path <> '' OR voices_path <> '') AND started_at < ?", st.ID, now.AddDate(0, 0, -d)).Find(&old)
			for _, o := range old {
				_ = a.DeleteRecording(&st, &o)
			}
		}
	}
	tidyJoints(a.Path("tmp", "joints"))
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
	if err := a.DropVoices(st, s); err != nil {
		return err
	}
	if s.RecordingPath == "" {
		return nil
	}
	if err := a.ForgetEdit(st, s); err != nil {
		return err
	}
	if err := a.ForgetClean(st, s); err != nil {
		return err
	}
	d, err := a.Driver(st.RecordingsStorageID)
	if err != nil {
		return err
	}
	if err := a.Discard(st.RecordingsStorageID, d, s.RecordingPath); err != nil {
		return err
	}
	a.leaveWords(s) // the short videos made from it stay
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
	if err := a.Discard(st.RecordingsStorageID, d, s.VideoPath); err != nil {
		return err
	}
	return a.DB.Model(s).Updates(map[string]any{"video_path": "", "video_size": 0}).Error
}
