package core

import (
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/schedule"
	"openregia/internal/storage"
)

type Check struct {
	Level   string `json:"level"` // error, warning, info, ok
	Title   string `json:"title"`
	Detail  string `json:"detail"`
	Link    string `json:"link"` // section of the management area where it gets fixed
	LinkTxt string `json:"link_text"`
}

// Health checks the station and explains in plain words what is wrong and where to fix it.
func (e *Engine) Health() []Check {
	st := e.Station()
	db := e.app.DB
	out := []Check{}
	add := func(l, t, d, link, txt string) { out = append(out, Check{l, t, d, link, txt}) }
	ps := e.Status()
	if !st.IsEnabled {
		add("error", i18n.Note("The station is disabled"), i18n.Note("As long as it stays like this it doesn't broadcast."), "settings", i18n.Note("Open the settings"))
	} else if !ps.Running {
		d := i18n.Note("Press “Go on air” to start broadcasting.")
		if ps.LastError != "" {
			d = ps.LastError
		}
		add("error", i18n.Note("The station is off"), d, "", "")
	} else if ps.Restarts > 2 {
		add("warning", i18n.Note("The audio engine restarted several times"), ps.LastError, "logs", i18n.Note("See the logs"))
	}
	var songs, media int64
	db.Raw(`SELECT count(DISTINCT pm.media_id) FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id WHERE p.station_id = ? AND p.is_enabled AND p.type = 'default' AND NOT p.is_jingle`, st.ID).Scan(&songs)
	db.Model(&model.Media{}).Where("storage_id = ?", st.MediaStorageID).Count(&media)
	var pls []model.Playlist
	db.Preload("Schedule").Where("station_id = ? AND is_enabled", st.ID).Find(&pls)
	remote := false
	always := false
	for _, p := range pls {
		if p.Source == model.SourceRemote {
			remote = true
		}
		if len(p.Schedule) == 0 && p.Type == model.PlaylistDefault {
			var n int64
			db.Model(&model.PlaylistMedia{}).Where("playlist_id = ?", p.ID).Count(&n)
			if n > 0 || p.Source != model.SourceSongs {
				always = true
			}
		}
	}
	switch {
	case media == 0 && !remote:
		add("error", i18n.Note("There's no music"), i18n.Note("Upload some tracks to get the AutoDJ going."), "music", i18n.Note("Upload music"))
	case songs == 0 && !remote:
		add("error", i18n.Note("The playlists are empty"), i18n.Note("The tracks are there, but the AutoDJ only plays those in an active playlist."), "music", i18n.Note("Assign the tracks"))
	case songs > 0 && songs < 15:
		add("info", i18n.Note("Only {n} tracks in rotation", songs), i18n.Note("With few tracks, repeats are unavoidable."), "music", i18n.Note("Add music"))
	}
	if (songs > 0 || remote) && !always {
		if gap, ok := e.scheduleGap(pls); ok {
			add("warning", i18n.Note("There's a gap in the schedule"), i18n.Note("Nothing is planned from {time} on {day}, and no playlist without a time slot covers it.", i18n.Clock(gap), i18n.Note(weekdays[gap.Weekday()])), "schedule", i18n.Note("Open the schedule"))
		}
	}
	for _, p := range pls {
		if p.Source == model.SourceSongs {
			var n int64
			db.Model(&model.PlaylistMedia{}).Where("playlist_id = ?", p.ID).Count(&n)
			if n == 0 && len(p.Schedule) > 0 {
				add("warning", i18n.Note("The playlist “{name}” is scheduled but empty", p.Name), i18n.Note("The playlists in rotation will play instead."), "playlists", i18n.Note("Open the playlists"))
			}
		}
	}
	var mounts, visible int64
	db.Model(&model.Mount{}).Where("station_id = ?", st.ID).Count(&mounts)
	db.Model(&model.Mount{}).Where("station_id = ? AND is_visible", st.ID).Count(&visible)
	if mounts == 0 {
		add("error", i18n.Note("No streams"), i18n.Note("At least one stream is needed to listen to the station."), "streams", i18n.Note("Add a stream"))
	} else if visible == 0 {
		add("warning", i18n.Note("No stream is visible to the public"), i18n.Note("The public page has nothing to play."), "streams", i18n.Note("Open the streams"))
	}
	var badN, unassigned int64
	db.Model(&model.UnprocessableMedia{}).Where("storage_id = ?", st.MediaStorageID).Count(&badN)
	if badN > 0 {
		add("warning", i18n.Note("Unreadable files: {n}", badN), i18n.Note("They're damaged or in an unsupported format."), "music?filter=errors", i18n.Note("See the files"))
	}
	db.Raw(`SELECT count(*) FROM media m WHERE m.storage_id = ? AND NOT EXISTS (SELECT 1 FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id WHERE pm.media_id = m.id AND p.station_id = ?)`, st.MediaStorageID, st.ID).Scan(&unassigned)
	if unassigned > 0 && songs > 0 {
		add("info", i18n.Note("Tracks outside any playlist: {n}", unassigned), i18n.Note("They will never go on air on their own."), "music?filter=no-playlist", i18n.Note("See the tracks"))
	}
	var hooks int64
	db.Model(&model.Webhook{}).Where("station_id = ? AND is_enabled AND last_error <> ''", st.ID).Count(&hooks)
	if hooks > 0 {
		add("warning", i18n.Note("Integrations that aren't working: {n}", hooks), i18n.Note("The last delivery failed."), "integrations", i18n.Note("See the integrations"))
	}
	var l model.StorageLocation
	hasStore := db.First(&l, st.MediaStorageID).Error == nil
	if hasStore && l.Adapter != "local" {
		if d, err := e.app.Driver(l.ID); err != nil || storage.Down(d) {
			add("error", i18n.Note("The music storage isn't responding"), i18n.Note("Meanwhile, the tracks already downloaded keep playing. Check “{name}”.", l.Name), "/system/storage", i18n.Note("See the storage"))
		}
	}
	if hasStore && l.QuotaBytes > 0 && l.UsedBytes > l.QuotaBytes*9/10 {
		add("warning", i18n.Note("Space for music is almost full"), i18n.Note("{percent}% used.", l.UsedBytes*100/l.QuotaBytes), "music", i18n.Note("Free up space"))
	}
	e.mu.Lock()
	silent := e.silent
	e.mu.Unlock()
	if silent && ps.Running {
		add("error", i18n.Note("Silence on air"), i18n.Note("No audio has come out for several seconds."), "queue", i18n.Note("Check the queue"))
	}
	if e.app.Settings().BaseURL == "" {
		add("info", i18n.Note("The public address is missing"), i18n.Note("It's needed for shared links, podcasts and emails."), "/system", i18n.Note("Set it"))
	}
	return out
}

var weekdays = i18n.Keys("Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday")

// scheduleGap looks for a moment with nothing planned in the coming week.
func (e *Engine) scheduleGap(pls []model.Playlist) (time.Time, bool) {
	now := time.Now().In(e.loc()).Truncate(time.Minute)
	end := now.AddDate(0, 0, 7)
	var slots []schedule.Slot
	for _, p := range pls {
		if p.Type == model.PlaylistDefault {
			slots = append(slots, schedule.Between(p.Schedule, now, end)...)
		}
	}
	cur := now
	for moved := true; moved && cur.Before(end); {
		moved = false
		for _, s := range slots {
			if !s.Start.After(cur) && s.End.After(cur) {
				cur, moved = s.End, true
			}
		}
	}
	return cur, cur.Before(end)
}
