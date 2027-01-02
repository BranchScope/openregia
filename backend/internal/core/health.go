package core

import (
	"slices"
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
		add("error", i18n.Note("the_station_is_disabled"), i18n.Note("as_long_as_it_stays_like"), "settings", i18n.Note("open_the_settings"))
	} else if !ps.Running {
		d := i18n.Note("press_go_on_air_to_start")
		if ps.LastError != "" {
			d = ps.LastError
		}
		add("error", i18n.Note("the_station_is_off"), d, "", "")
	} else if ps.Restarts > 2 {
		add("warning", i18n.Note("the_audio_engine_restarted_several_times"), ps.LastError, "logs", i18n.Note("see_the_logs"))
	}
	var songs, media int64
	db.Raw(`SELECT count(DISTINCT pm.media_id) FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id WHERE p.station_id = ? AND coalesce(p.season_on, p.is_enabled) AND p.type = 'default' AND NOT p.is_jingle`, st.ID).Scan(&songs)
	db.Model(&model.Media{}).Where("storage_id = ?", st.MediaStorageID).Count(&media)
	var all, pls []model.Playlist
	db.Preload("Schedule").Where("station_id = ?", st.ID).Order("id").Find(&all)
	spent := e.spent()
	for i := range all { // as the special period going on wants them
		if all[i].IsEnabled || !slices.Contains(spent, all[i].ID) {
			wearPlaylist(&all[i], e.Seasons())
		}
		if all[i].Dress(time.Now()); all[i].IsEnabled {
			pls = append(pls, all[i])
		}
	}
	filled := map[uint]bool{} // the playlists with something in them
	var with []uint
	db.Raw(`SELECT DISTINCT pm.playlist_id FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id WHERE p.station_id = ?`, st.ID).Scan(&with)
	for _, id := range with {
		filled[id] = true
	}
	if p := e.SupportPlan(); p.IsEnabled && p.Places > 0 {
		var who model.Supporter
		if db.Where("station_id = ? AND crowd_at IS NOT NULL AND NOT is_off", st.ID).Order("crowd_at DESC").Limit(1).Find(&who); who.ID != 0 {
			add("warning", i18n.Note("an_address_was_given_around"), i18n.Note("this_address_played_in_n_places", "n", who.Most), "supporters", i18n.Note("see_whose_it_is"))
		}
	}
	remote := slices.ContainsFunc(pls, func(p model.Playlist) bool { return p.Source == model.SourceRemote })
	switch {
	case media == 0 && !remote:
		add("error", i18n.Note("theres_no_music"), i18n.Note("upload_some_tracks_to_get"), "music", i18n.Note("upload_music"))
	case songs == 0 && !remote:
		add("error", i18n.Note("the_playlists_are_empty"), i18n.Note("the_tracks_are_there"), "music", i18n.Note("assign_the_tracks"))
	case songs > 0 && songs < 15:
		add("info", i18n.Note("only_n_tracks_in_rotation", "n", songs), i18n.Note("with_few_tracks_repeats_are_unavoidable"), "music", i18n.Note("add_music"))
	}
	if songs > 0 || remote {
		if gap, ok := e.scheduleGap(all, filled); ok {
			add("warning", i18n.Note("theres_a_gap_in_the_schedule"), i18n.Note("nothing_is_planned_from_time", "time", i18n.Clock(gap), "day", i18n.Note(weekdays[gap.Weekday()])), "schedule", i18n.Note("open_the_schedule"))
		}
	}
	for _, p := range pls {
		if p.Source == model.SourceSongs && len(p.Schedule) > 0 && !filled[p.ID] {
			add("warning", i18n.Note("the_playlist_name_is_scheduled", "name", p.Name), i18n.Note("the_playlists_in_rotation_will_play"), "playlists", i18n.Note("open_the_playlists"))
		}
	}
	var mounts, visible int64
	db.Model(&model.Mount{}).Where("station_id = ?", st.ID).Count(&mounts)
	db.Model(&model.Mount{}).Where("station_id = ? AND is_visible", st.ID).Count(&visible)
	if mounts == 0 {
		add("error", i18n.Note("no_address_to_listen_on"), i18n.Note("at_least_one_quality"), "audio", i18n.Note("add_a_quality"))
	} else if visible == 0 {
		add("warning", i18n.Note("no_quality_is_visible"), i18n.Note("the_public_page_has_nothing"), "audio", i18n.Note("open_the_qualities"))
	}
	var badN, unassigned int64
	db.Model(&model.UnprocessableMedia{}).Where("storage_id = ?", st.MediaStorageID).Count(&badN)
	if badN > 0 {
		add("warning", i18n.Note("unreadable_files_n", "n", badN), i18n.Note("theyre_damaged_or_in_an_unsupported"), "music?filter=errors", i18n.Note("see_the_files"))
	}
	db.Raw(`SELECT count(*) FROM media m WHERE m.storage_id = ? AND NOT EXISTS (SELECT 1 FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id WHERE pm.media_id = m.id AND p.station_id = ?)`, st.MediaStorageID, st.ID).Scan(&unassigned)
	if unassigned > 0 && songs > 0 {
		add("info", i18n.Note("tracks_outside_any_playlist_n", "n", unassigned), i18n.Note("they_will_never_go_on_air"), "music?filter=no-playlist", i18n.Note("see_the_tracks"))
	}
	var hooks int64
	db.Model(&model.Webhook{}).Where("station_id = ? AND is_enabled AND last_error <> ''", st.ID).Count(&hooks)
	if hooks > 0 {
		add("warning", i18n.Note("integrations_that_arent_working_n", "n", hooks), i18n.Note("the_last_delivery_failed"), "integrations", i18n.Note("see_the_integrations"))
	}
	var ads []model.Campaign
	today := time.Now().In(e.Loc()).Format(time.DateOnly)
	db.Where("station_id = ? AND is_enabled AND (start_date = '' OR start_date <= ?) AND (end_date = '' OR end_date >= ?)", st.ID, today, today).Order("id").Find(&ads)
	for _, m := range ads {
		var there int64
		if db.Model(&model.Media{}).Where("storage_id = ? AND id IN ?", st.MediaStorageID, append(m.Spots, 0)).Count(&there); there == 0 {
			add("warning", i18n.Note("the_sponsor_name_has_nothing_to_play", "name", m.Name), i18n.Note("its_recordings_are_no_longer_in_music"), "sponsors", i18n.Note("open_the_sponsors"))
		}
	}
	var autos []model.Automation
	db.Where("station_id = ? AND is_enabled", st.ID).Order("id").Find(&autos)
	for i := range autos {
		if e.app.CheckAutomation(&autos[i]) != nil {
			add("warning", i18n.Note("the_automation_name_uses_something_deleted", "name", autos[i].Name), i18n.Note("open_it_and_choose_again"), "integrations/automations", i18n.Note("open_the_automations"))
		}
	}
	var l model.StorageLocation
	hasStore := db.First(&l, st.MediaStorageID).Error == nil
	if hasStore && l.Adapter != "local" {
		if d, err := e.app.Driver(l.ID); err == nil && storage.OnMirror(d) {
			add("warning", i18n.Note("music_comes_from_the_second_copy"), i18n.Note("name_isnt_responding_the_station_goes", "name", l.Name), "/system/storage", i18n.Note("see_the_storage"))
		} else if err != nil || storage.Down(d) {
			add("error", i18n.Note("the_music_storage_isnt_responding"), i18n.Note("meanwhile_the_tracks_already_downloaded_keep", "name", l.Name), "/system/storage", i18n.Note("see_the_storage"))
		}
	}
	if hasStore && l.QuotaBytes > 0 && l.UsedBytes > l.QuotaBytes*9/10 {
		add("warning", i18n.Note("space_for_music_is_almost_full"), i18n.Note("percent_percent_used", "percent", l.UsedBytes*100/l.QuotaBytes), "music", i18n.Note("free_up_space"))
	}
	if s, _ := e.recording.Load().(string); st.AirLog.On && s == AirFull {
		add("error", i18n.Note("the_recording_of_the_air_has_stopped"), i18n.Note("free_some_room_on_the_disk"), "on-air", i18n.Note("open_the_recording_of_the_air"))
	} else if st.AirLog.On && s == AirFailing {
		add("error", i18n.Note("the_recording_of_the_air_has_stopped"), i18n.Note("the_file_cannot_be_written"), "on-air", i18n.Note("open_the_recording_of_the_air"))
	}
	if l := e.Live(); l != nil && l.unheard.Load() {
		add("error", i18n.Note("nobody_hears_the_live_of_name", "name", l.Name), i18n.Note("the_audio_engine_cannot_read_their_sound"), "logs", i18n.Note("see_the_logs"))
	}
	e.mu.Lock()
	silent := e.silent
	e.mu.Unlock()
	if silent && ps.Running {
		add("error", i18n.Note("silence_on_air"), i18n.Note("no_audio_has_come_out"), "queue", i18n.Note("check_the_queue"))
	}
	if e.app.Settings().BaseURL == "" {
		add("info", i18n.Note("the_public_address_is_missing"), i18n.Note("its_needed_for_shared_links_podcasts"), "/system", i18n.Note("set_it"))
	}
	return out
}

var weekdays = i18n.Keys("sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday")

// scheduleGap looks for a moment with nothing planned in the coming week, with the special periods that begin and end in it.
func (e *Engine) scheduleGap(pls []model.Playlist, filled map[uint]bool) (time.Time, bool) {
	now := time.Now().In(e.Loc()).Truncate(time.Minute)
	end := now.AddDate(0, 0, 7)
	var slots []schedule.Slot
	for i := range pls {
		p := &pls[i]
		if p.Type != model.PlaylistDefault {
			continue
		}
		for _, s := range onTimes(p, now, end) {
			if _, times := lookOf(p, s.Start); len(times) > 0 || filled[p.ID] || p.Source != model.SourceSongs {
				slots = append(slots, s)
			}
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
