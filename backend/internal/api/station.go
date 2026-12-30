package api

import (
	"cmp"
	"image/jpeg"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"gorm.io/gorm"

	"openregia/internal/audio"
	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/schedule"
	"openregia/internal/storage"
	"openregia/internal/stream"
	"openregia/internal/video"
)

func stationView(c *Ctx, st *model.Station) *model.Station {
	e := c.App.Engine(st.ID)
	st.IsRunning, st.NeedsRestart = e.Running(), e.NeedsRestart()
	return st
}

// brandFiles are the images of a station, with their largest size.
var brandFiles = map[string]int{"default_art": 1200, "background": 2400, "logo": 600}

func (c *Ctx) brandPath(kind string) string {
	return c.App.BrandPath(c.Station, kind)
}

func checkRecommend(st *model.Station) error {
	r := &st.Recommend
	if !oneOf(r.Place, "", "bottom", "top") || !oneOf(r.Style, "", "cards", "list", "banner") {
		return bad("invalid_layout_of_the_recommended_stations")
	}
	seen := map[uint]bool{st.ID: true}
	keep := []model.Recommended{}
	for _, x := range r.Stations {
		if x.StationID == 0 || seen[x.StationID] {
			continue
		}
		seen[x.StationID] = true
		if !oneOf(x.When, "", "always", "on_air", "live") {
			return bad("invalid_layout_of_the_recommended_stations")
		}
		if err := checkSchedule(x.Slots); err != nil {
			return err
		}
		keep = append(keep, x)
	}
	r.Stations = keep
	return nil
}

// checkStation keeps the settings of a station within what works. What runs as code, on the server or in the browser of
// whoever listens, is only for administrators: for everyone else it stays as it was.
func checkStation(c *Ctx, old, st *model.Station) error {
	if !core.IsSuper(c.User) {
		o, n := old.Broadcast, &st.Broadcast
		n.CustomTop, n.CustomBeforeFade, n.CustomBeforeLive, n.CustomBeforeOutput, n.CustomBottom = o.CustomTop, o.CustomBeforeFade, o.CustomBeforeLive, o.CustomBeforeOutput, o.CustomBottom
		n.StereoToolLibrary, n.StereoToolPreset, n.StereoToolKey = o.StereoToolLibrary, o.StereoToolPreset, o.StereoToolKey
		st.Branding.PublicJS = old.Branding.PublicJS
	}
	st.Name = core.OneLine(st.Name)
	st.Branding.DefaultArt, st.Branding.Background, st.Branding.Logo = old.Branding.DefaultArt, old.Branding.Background, old.Branding.Logo // these change with the files
	if st.Branding.Accent != "" && !hexColor.MatchString(st.Branding.Accent) {
		return bad("the_color_must")
	}
	if err := checkRecommend(st); err != nil {
		return err
	}
	if err := checkThemes(&st.Branding); err != nil {
		return err
	}
	br := &st.Broadcast
	if !oneOf(br.CrossfadeType, "none", "normal", "smart") || !oneOf(br.Processing, "none", "soft", "radio", "voice", "stereotool") {
		return bad("invalid_audio_setting")
	}
	br.CrossfadeSeconds, br.QueueLength = clamp(br.CrossfadeSeconds, 0, 15), int(clamp(float64(br.QueueLength), 1, 25))
	br.DJBuffer, br.ListenBuffer, br.LoudnessTarget = clamp(br.DJBuffer, 0.5, 30), clamp(br.ListenBuffer, 0.5, stream.MaxBurst), clamp(br.LoudnessTarget, -30, -8)
	br.HLSSegment, br.HLSSegments = clamp(br.HLSSegment, 2, 10), int(clamp(float64(br.HLSSegments), 3, 20))
	if br.AfterLive != "next" {
		br.AfterLive = ""
	}
	br.SilenceSeconds, br.DJTimeout = clamp(br.SilenceSeconds, 0, 600), int(clamp(float64(br.DJTimeout), 5, 300))
	st.HistoryItems = int(clamp(float64(st.HistoryItems), 0, 50))
	return nil
}

func (s *Server) stationRoutes() {
	s.handle("GET", "/api/stations", "user", "stations_you_can_access", func(c *Ctx) error {
		var sts []model.Station
		c.DB.Order("name").Find(&sts)
		out := []any{}
		for i := range sts {
			if !core.CanStation(c.User, sts[i].ID, "view") {
				continue
			}
			e := c.App.Engine(sts[i].ID)
			np := e.NowPlaying()
			m := toMap(stationView(c, &sts[i]))
			m["nowplaying"] = np
			out = append(out, m)
		}
		return c.JSON(out)
	})
	s.handle("POST", "/api/stations", "global:stations", "create_a_station", func(c *Ctx) error {
		st := &model.Station{IsEnabled: true, EnablePublicPage: true, EnableStreamers: true, EnableHLS: true, RequestDelay: 0, RequestThreshold: 15, HistoryItems: 5, DisconnectBan: 60, Broadcast: model.DefaultBroadcast(), Branding: model.Branding{Accent: "#e4572e"}}
		b, err := readBody(c)
		if err != nil {
			return err
		}
		if err := patch(st, b); err != nil {
			return err
		}
		if strings.TrimSpace(st.Name) == "" {
			return bad("give_the_station_a_name")
		}
		if err := checkStation(c, &model.Station{}, st); err != nil {
			return err
		}
		st.MediaStorageID, st.RecordingsStorageID, st.PodcastsStorageID = checkStore(c, st.MediaStorageID, model.StoreMedia), 0, 0
		if err := c.App.CreateStation(st); err != nil {
			return err
		}
		c.Audit("create", "station", st.ID, st.Name, nil)
		_ = c.App.Engine(st.ID).Start()
		return c.JSON(st)
	})
	s.handle("POST", "/api/stations/{station}/clone", "global:stations", "duplicate_a_station", func(c *Ctx) error {
		st, err := s.station(c.R.PathValue("station"))
		if err != nil {
			return err
		}
		var in struct {
			Name  string
			Short string          `json:"short_name"`
			Parts map[string]bool `json:"parts"`
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		if strings.TrimSpace(in.Name) == "" {
			return bad("give_the_new_station_a_name")
		}
		n, err := c.App.CloneStation(st.ID, in.Name, in.Short, in.Parts)
		if err != nil {
			return err
		}
		c.Audit("create", "station", n.ID, i18n.Note("name_copy_of_original", "name", n.Name, "original", st.Name), nil)
		return c.JSON(n)
	})
	s.handle("DELETE", "/api/stations/{station}", "global:stations", "delete_a_station", func(c *Ctx) error {
		st, err := s.station(c.R.PathValue("station"))
		if err != nil {
			return err
		}
		if c.Q("confirm") != st.ShortName {
			return bad("to_confirm_type_the_stations_short")
		}
		if err := c.App.DeleteStation(st.ID, c.Q("files") == "1"); err != nil {
			return err
		}
		c.Audit("delete", "station", st.ID, st.Name, nil)
		return c.OK()
	})
	s.handle("GET", "/api/stations/{station}", "station:view", "station_profile", func(c *Ctx) error { return c.JSON(stationView(c, c.Station)) })
	s.handle("PUT", "/api/stations/{station}", "station:profile", "edit_the_station", func(c *Ctx) error {
		b, err := readBody(c)
		if err != nil {
			return err
		}
		old := *c.Station
		before := toMap(c.Station)
		st := c.Station
		if err := patch(st, b); err != nil {
			return err
		}
		admin := core.CanGlobal(c.User, "stations")
		if !admin { // whoever manages only the profile cannot move the station
			st.IsEnabled, st.ShortName, st.MaxListeners = old.IsEnabled, old.ShortName, old.MaxListeners
			st.MediaStorageID, st.RecordingsStorageID, st.PodcastsStorageID = old.MediaStorageID, old.RecordingsStorageID, old.PodcastsStorageID
		}
		if strings.TrimSpace(st.Name) == "" {
			return bad("the_name_cant_be_empty")
		}
		if err := core.ValidShortName(st.ShortName); err != nil {
			return err
		}
		if _, err := time.LoadLocation(st.Timezone); err != nil {
			return bad("unknown_time_zone")
		}
		if err := checkStation(c, &old, st); err != nil {
			return err
		}
		if err := core.CheckHost(&st.Host); err != nil {
			return &Error{400, err, ""}
		}
		if core.CheckNextVote(&st.NextVote); st.NextVote.PlaylistID > 0 && c.DB.Where("station_id = ?", st.ID).First(&model.Playlist{}, st.NextVote.PlaylistID).Error != nil {
			st.NextVote.PlaylistID = 0
		}
		if admin && st.MediaStorageID != old.MediaStorageID && checkStore(c, st.MediaStorageID, model.StoreMedia) == 0 {
			return bad("invalid_music_storage")
		}
		if err := c.DB.Save(st).Error; err != nil {
			return err
		}
		if old.ShortName != st.ShortName {
			c.App.RenameBranding(&old, st)
		}
		c.Audit("update", "station", st.ID, st.Name, diff(before, toMap(st)))
		e := c.App.Engine(st.ID)
		e.Reload()
		if old.IsEnabled && !st.IsEnabled {
			go e.StopProc()
		} else if !old.IsEnabled && st.IsEnabled {
			_ = e.Start()
		}
		e.MarkDirty()
		if st.Host.Enabled && (!old.Host.Enabled || old.Host.Voice != st.Host.Voice) {
			go e.WakeHost()
		}
		return c.JSON(stationView(c, st))
	})
	s.handle("POST", "/api/stations/{station}/branding/{kind}", "station:profile", "upload_a_logo_background_or_default", func(c *Ctx) error {
		k := c.R.PathValue("kind")
		size, ok := brandFiles[k]
		if !ok {
			return errNotFound
		}
		if err := c.App.SaveImage(c.R.Body, c.brandPath(k), size); err != nil {
			return err
		}
		return c.setBrand(k, itoa(uint(time.Now().Unix())))
	})
	s.handle("DELETE", "/api/stations/{station}/branding/{kind}", "station:profile", "remove_an_image", func(c *Ctx) error {
		k := c.R.PathValue("kind")
		if _, ok := brandFiles[k]; !ok {
			return errNotFound
		}
		os.Remove(c.brandPath(k))
		return c.setBrand(k, "")
	})

	s.handle("POST", "/api/stations/{station}/pictures", "station:profile", "upload_a_picture_for_a_theme", func(c *Ctx) error {
		id := core.Token(8)
		if err := c.App.SaveImage(c.R.Body, c.App.PicturePath(c.Station.ID, id), 1600); err != nil {
			return err
		}
		c.App.CleanPictures(c.Station)
		return c.JSON(map[string]string{"id": id})
	})

	// ------------------------------------------------ broadcast
	ctl := func(action, summary string, fn func(*Ctx, *core.Engine) error) {
		s.handle("POST", "/api/stations/{station}/"+action, "station:broadcast", summary, func(c *Ctx) error {
			if err := fn(c, c.App.Engine(c.Station.ID)); err != nil {
				return &Error{400, err, ""}
			}
			c.Audit("action", "broadcast", "", i18n.Note(summary), nil)
			return c.OK()
		})
	}
	ctl("start", "go_on_air", func(_ *Ctx, e *core.Engine) error { return e.Start() })
	ctl("stop", "stop_broadcasting", func(_ *Ctx, e *core.Engine) error { e.StopProc(); return nil })
	ctl("restart", "apply_the_changes", func(_ *Ctx, e *core.Engine) error { return e.Restart() })
	ctl("skip", "skip_the_track", func(_ *Ctx, e *core.Engine) error { return e.Skip() })
	ctl("check", "check_the_audio_configuration", func(_ *Ctx, e *core.Engine) error { return e.CheckScript() })
	ctl("kick-dj", "disconnect_the_dj", func(c *Ctx, e *core.Engine) error {
		ban := time.Duration(0)
		if c.Q("ban") == "1" {
			ban = time.Duration(max(c.Station.DisconnectBan, 60)) * time.Second
		}
		if !e.KickLive(ban) {
			return bad("no_dj_is_live")
		}
		return nil
	})
	s.handle("GET", "/api/stations/{station}/overview", "station:view", "overview_on_air_listeners_live_show", func(c *Ctx) error {
		e := c.App.Engine(c.Station.ID)
		n, per := c.App.Hub.Count(c.Station.ID)
		return c.JSON(map[string]any{"station": stationView(c, c.Station), "status": e.Status(), "nowplaying": e.NowPlaying(), "on_air": e.OnAirNow(), "live": e.Live().View(), "listeners": n.Total, "unique": n.Unique, "mounts": per, "elsewhere": c.watchingNow()})
	})
	var checking sync.Map // one check-up at a time for each station
	s.handle("POST", "/api/stations/{station}/checkup", "station:broadcast", "try_everything", func(c *Ctx) error {
		if _, busy := checking.LoadOrStore(c.Station.ID, true); busy {
			return bad("a_check_up_is_already_running")
		}
		defer checking.Delete(c.Station.ID)
		return c.JSON(c.App.Engine(c.Station.ID).CheckUp(c.R.Context(), core.CanGlobal(c.User, "settings")))
	})
	s.handle("GET", "/api/stations/{station}/health", "station:view", "station_checks", func(c *Ctx) error { return c.JSON(c.App.Engine(c.Station.ID).Health()) })
	s.handle("GET", "/api/stations/{station}/transmission", "super", "live_transmission_data", s.transmission)
	s.handle("GET", "/api/stations/{station}/logs", "station:logs", "audio_engine_log", func(c *Ctx) error {
		return c.JSON(map[string]string{"text": core.Tail(c.App.Engine(c.Station.ID).LogPath(), 200_000)})
	})
	s.handle("GET", "/api/stations/{station}/config", "global:stations", "generated_audio_configuration", func(c *Ctx) error {
		st, err := s.station(c.R.PathValue("station"))
		if err != nil {
			return err
		}
		b, _ := os.ReadFile(c.App.Engine(st.ID).ConfigPath())
		return c.JSON(map[string]string{"text": strings.NewReplacer(st.ApiSecret, "••••••", st.HarborPass, "••••••").Replace(string(b))})
	})

	// ------------------------------------------------ queue
	s.handle("GET", "/api/stations/{station}/queue", "station:view", "next_tracks", func(c *Ctx) error { return c.JSON(c.App.Engine(c.Station.ID).Queue()) })
	s.handle("DELETE", "/api/stations/{station}/queue/{id}", "station:broadcast", "remove_from_the_queue", func(c *Ctx) error {
		if err := c.App.Engine(c.Station.ID).QueueRemove(c.ID("id")); err != nil {
			return err
		}
		return c.OK()
	})
	s.handle("DELETE", "/api/stations/{station}/queue", "station:broadcast", "rebuild_the_queue", func(c *Ctx) error { c.App.Engine(c.Station.ID).QueueClear(); return c.OK() })
	s.handle("PUT", "/api/stations/{station}/queue/order", "station:broadcast", "reorder_the_queue", func(c *Ctx) error {
		var ids []uint
		if err := c.Bind(&ids); err != nil {
			return err
		}
		c.App.Engine(c.Station.ID).QueueMove(ids)
		return c.OK()
	})

	// ------------------------------------------------ streams
	reload := func(c *Ctx) { c.App.Engine(c.Station.ID).Reload() }
	register(s, resource[model.Mount]{path: "mounts", perm: "mounts", class: "stream", name: func(m *model.Mount) string { return m.Name },
		defaults: func(_ *Ctx, m *model.Mount) { m.IsVisible, m.Format, m.Bitrate = true, "mp3", 128 },
		check: func(c *Ctx, _, m *model.Mount) error {
			m.Name = strings.Trim(strings.TrimSpace(m.Name), "/")
			if !core.MountName.MatchString(m.Name) {
				return bad("the_name_can_only_contain_letters")
			}
			if !oneOf(m.Format, "mp3", "aac", "aacplus", "ogg", "opus", "flac") {
				return bad("unsupported_audio_format")
			}
			m.Bitrate = int(clamp(float64(m.Bitrate), 16, 320))
			for _, u := range []string{m.RelayURL, m.CustomURL} {
				if u != "" {
					if err := validURL(u); err != nil {
						return err
					}
				}
			}
			if m.RelayURL != "" {
				if err := c.App.CheckAddress(m.RelayURL); err != nil {
					return err
				}
			}
			var n int64
			c.DB.Model(&model.Mount{}).Where("station_id = ? AND name = ? AND id <> ?", c.Station.ID, m.Name, m.ID).Count(&n)
			if n > 0 {
				return bad("a_stream_with_this_name_already")
			}
			return nil
		},
		saved: func(c *Ctx, tx *gorm.DB, _, m *model.Mount) error {
			if m.IsDefault {
				return tx.Model(&model.Mount{}).Where("station_id = ? AND id <> ?", c.Station.ID, m.ID).Update("is_default", false).Error
			}
			return nil
		},
		after: func(c *Ctx, old, m *model.Mount) {
			if m == nil && old.IntroPath != "" {
				os.Remove(old.IntroPath)
			}
			reload(c)
		}})
	s.handle("POST", "/api/stations/{station}/mounts/{id}/intro", "station:mounts", "upload_the_streams_intro", func(c *Ctx) error {
		var m model.Mount
		if err := c.DB.Where("station_id = ?", c.Station.ID).First(&m, c.ID("id")).Error; err != nil {
			return err
		}
		dst := c.App.Path("stations", itoa(c.Station.ID), "intro-"+itoa(m.ID))
		if err := receiveAudio(c, dst, m.Format, m.Bitrate); err != nil {
			return err
		}
		c.DB.Model(&m).Update("intro_path", dst)
		reload(c)
		return c.OK()
	})
	s.handle("DELETE", "/api/stations/{station}/mounts/{id}/intro", "station:mounts", "remove_the_intro", func(c *Ctx) error {
		var m model.Mount
		if err := c.DB.Where("station_id = ?", c.Station.ID).First(&m, c.ID("id")).Error; err != nil {
			return err
		}
		os.Remove(m.IntroPath)
		c.DB.Model(&m).Update("intro_path", "")
		reload(c)
		return c.OK()
	})
	s.handle("POST", "/api/stations/{station}/fallback", "station:profile", "upload_the_emergency_track", func(c *Ctx) error {
		dst := c.App.Path("stations", itoa(c.Station.ID), "courtesy-"+itoa(uint(time.Now().Unix()))+".mp3")
		if err := receiveAudio(c, dst, "mp3", 192); err != nil {
			return err
		}
		if c.Station.FallbackPath != "" {
			os.Remove(c.Station.FallbackPath)
		}
		c.DB.Model(c.Station).Update("fallback_path", dst)
		reload(c)
		return c.OK()
	})
	s.handle("DELETE", "/api/stations/{station}/fallback", "station:profile", "remove_the_emergency_track", func(c *Ctx) error {
		os.Remove(c.Station.FallbackPath)
		c.DB.Model(c.Station).Update("fallback_path", "")
		reload(c)
		return c.OK()
	})
	s.handle("POST", "/api/stations/{station}/quality", "station:mounts", "choose_a_ready_made_set", func(c *Ctx) error {
		var in struct {
			Set string `json:"set"`
			HLS *bool  `json:"hls"`
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		set, ok := core.QualitySets[in.Set]
		if in.Set != "" && !ok || in.Set == "" && in.HLS == nil {
			return bad("unknown_set_of_qualities")
		}
		on := in.HLS == nil || *in.HLS
		err := c.DB.Transaction(func(tx *gorm.DB) error {
			if ok {
				if err := core.ApplyQuality(tx, c.Station.ID, set); err != nil {
					return err
				}
			}
			return tx.Model(&model.Station{}).Where("id = ?", c.Station.ID).Update("enable_hls", on).Error
		})
		if err != nil {
			return err
		}
		c.Audit("update", "station", c.Station.ID, c.Station.Name, map[string]any{"enable_hls": []any{c.Station.EnableHLS, on}})
		reload(c)
		return c.OK()
	})
	register(s, resource[model.HlsStream]{path: "hls", perm: "mounts", class: "hls_quality", name: func(h *model.HlsStream) string { return h.Name },
		defaults: func(_ *Ctx, h *model.HlsStream) { h.Format, h.Bitrate = "aac", 128 },
		check: func(c *Ctx, _, h *model.HlsStream) error {
			h.Name = strings.ReplaceAll(core.Slug(h.Name), "-", "_")
			if h.Name == "" || h.Name == "live" {
				return bad("give_the_quality_a_name")
			}
			h.Format, h.Bitrate = "aac", int(clamp(float64(h.Bitrate), 24, 320))
			var n int64
			c.DB.Model(&model.HlsStream{}).Where("station_id = ? AND name = ? AND id <> ?", c.Station.ID, h.Name, h.ID).Count(&n)
			if n > 0 {
				return bad("a_quality_with_this_name_already")
			}
			return nil
		}})
	register(s, resource[model.Relay]{path: "relays", perm: "relays", class: "relay", name: func(r *model.Relay) string { return cmp.Or(r.DisplayName, r.URL) },
		defaults: func(_ *Ctx, r *model.Relay) {
			r.Type, r.IsVisible, r.Format, r.Bitrate, r.SourcePort, r.AdminUser, r.SourceUser = "icecast", true, "mp3", 128, 8000, "admin", "source"
		},
		check: func(c *Ctx, _, r *model.Relay) error {
			if !oneOf(r.Type, "icecast", "shoutcast1", "shoutcast2") {
				return bad("invalid_server_type")
			}
			if err := validURL(r.URL); err != nil {
				return err
			}
			if r.EnableAutodj && (r.SourceHost == "" || r.SourcePort <= 0 || r.SourcePort > 65535) {
				return bad("to_broadcast_to_the_server_you")
			}
			if err := c.App.CheckAddress(r.URL); err != nil {
				return err
			}
			if r.EnableAutodj {
				if err := c.App.CheckAddress("icecast://" + net.JoinHostPort(strings.Trim(r.SourceHost, "[]"), itoa(uint(r.SourcePort)))); err != nil {
					return err
				}
			}
			r.Bitrate = int(clamp(float64(r.Bitrate), 16, 320))
			return nil
		},
		show: func(c *Ctx, l []*model.Relay) {
			for _, r := range l {
				r.ListenersTotal, r.ListenersUnique, r.LastError = c.App.RelayStats(r.ID)
				if !core.CanStation(c.User, c.Station.ID, "relays") {
					r.AdminPassword, r.SourcePassword = "", ""
				}
			}
		}})

	// ------------------------------------------------ integrations
	s.handle("GET", "/api/webhook-types", "user", "types_of_integration", func(c *Ctx) error {
		return c.JSON(map[string]any{"types": core.WebhookTypes, "triggers": core.Triggers})
	})
	register(s, resource[model.Webhook]{path: "webhooks", perm: "webhooks", class: "integration", name: func(w *model.Webhook) string { return w.Name },
		defaults: func(_ *Ctx, w *model.Webhook) { w.IsEnabled = true },
		check: func(c *Ctx, old, w *model.Webhook) error {
			ok := false
			for _, t := range core.WebhookTypes {
				if t.Type != w.Type {
					continue
				}
				ok = true
				moved := old != nil && old.Type != w.Type
				for _, f := range t.Fields {
					moved = moved || f.Type == "url" && old != nil && !sameHost(old.Config[f.Key], w.Config[f.Key])
				}
				for _, f := range t.Fields {
					if f.Type == "password" && w.Config[f.Key] == hidden {
						if w.Config[f.Key] = ""; old != nil && old.Config[f.Key] != "" {
							if moved { // it would go to whoever is at the new address
								return bad("type_the_secret_again")
							}
							w.Config[f.Key] = old.Config[f.Key]
						}
					}
					if f.Required && strings.TrimSpace(w.Config[f.Key]) == "" {
						return bad("fill_in_the_field_name", "name", f.Label)
					}
					if f.Type == "url" && w.Config[f.Key] != "" {
						if err := validURL(w.Config[f.Key]); err != nil {
							return err
						}
						if err := c.App.CheckAddress(w.Config[f.Key]); err != nil {
							return err
						}
					}
				}
				w.Name = cmp.Or(strings.TrimSpace(w.Name), t.Name)
			}
			if !ok {
				return bad("unknown_type_of_integration")
			}
			w.LastError = ""
			return nil
		},
		show: func(_ *Ctx, l []*model.Webhook) { // secret keys never go back to the browser
			for _, w := range l {
				cfg := map[string]string{}
				for k, v := range w.Config {
					cfg[k] = v
				}
				for _, t := range core.WebhookTypes {
					if t.Type == w.Type {
						for _, f := range t.Fields {
							if f.Type == "password" && cfg[f.Key] != "" {
								cfg[f.Key] = hidden
							}
						}
					}
				}
				w.Config = cfg
			}
		}})
	s.handle("POST", "/api/stations/{station}/webhooks/{id}/test", "station:webhooks", "test_the_integration", func(c *Ctx) error {
		var w model.Webhook
		if err := c.DB.Where("station_id = ?", c.Station.ID).First(&w, c.ID("id")).Error; err != nil {
			return err
		}
		if err := c.App.TestWebhook(&w); err != nil {
			return bad("sending_failed_error", "error", core.Explain(err))
		}
		return c.OK()
	})

	// ------------------------------------------------ live video
	register(s, resource[model.LiveVideo]{path: "lives", perm: "webhooks", class: "live_video", name: func(l *model.LiveVideo) string { return l.Name },
		defaults: func(_ *Ctx, l *model.LiveVideo) { l.IsEnabled = true },
		check: func(c *Ctx, old, l *model.LiveVideo) error {
			if old != nil && l.Key == hidden {
				if l.Platform != old.Platform || !sameHost(l.Address, old.Address) { // it would go to whoever is at the new address
					return bad("type_the_secret_again")
				}
				l.Key = old.Key
			}
			if old != nil && l.AppSecret == hidden {
				l.AppSecret = old.AppSecret
			}
			if err := core.CheckLiveVideo(l); err != nil || l.Address == "" {
				return err
			}
			return c.App.CheckAddress(l.Address)
		},
		after: func(c *Ctx, _, _ *model.LiveVideo) { c.App.Engine(c.Station.ID).SyncVideo() },
		show: func(c *Ctx, list []*model.LiveVideo) { // secret keys never go back to the browser
			states, _ := c.App.Engine(c.Station.ID).VideoStates()
			for _, l := range list {
				if l.Key != "" {
					l.Key = hidden
				}
				if l.AppSecret != "" {
					l.AppSecret = hidden
				}
				core.UsualQuality(l)
				l.Status = "off"
				if s, ok := states[itoa(l.ID)]; ok && l.IsEnabled {
					l.Status, l.Since = string(s.Status), &s.Since
					if err := core.ExplainVideo(s.Error); err != nil {
						l.Error = i18n.Error(c.Lang(), err)
					}
					n, err := c.App.Watching("live", l.ID)
					if l.Viewers = n; err != nil {
						l.Uncounted = i18n.Error(c.Lang(), err)
					}
				}
			}
		}})
	s.botRoutes()
	s.clipRoutes()
	s.handle("GET", "/api/stations/{station}/video", "station:view", "live_video_settings_and_state", func(c *Ctx) error {
		states, late := c.App.Engine(c.Station.ID).VideoStates()
		return c.JSON(map[string]any{"settings": c.Station.Video, "platforms": core.VideoPlatforms, "qualities": core.VideoQualities, "page": states["page"], "late": late})
	})
	s.handle("PUT", "/api/stations/{station}/video", "station:webhooks", "change_the_live_video", func(c *Ctx) error {
		b, err := readBody(c)
		if err != nil {
			return err
		}
		st := c.Station
		before := toMap(st)
		if err := patch(&st.Video, b); err != nil {
			return err
		}
		st.Video.Layouts = video.CleanLayouts(st.Video.Layouts)
		if !core.PageQuality(st.Video.PageQuality) {
			st.Video.PageQuality = "720"
		}
		if !core.PageQuality(st.Video.ShowQuality) {
			st.Video.ShowQuality = "720"
		}
		if err := c.DB.Model(st).Select("video").Updates(st).Error; err != nil {
			return err
		}
		c.Audit("update", "station", st.ID, st.Name, diff(before, toMap(st)))
		e := c.App.Engine(st.ID)
		e.Reload()
		e.SyncVideo()
		e.RefreshVideo()
		return c.JSON(st.Video)
	})
	s.handle("GET", "/api/stations/{station}/video/layouts", "station:view", "where_the_pieces_of_the_live_video_are", func(c *Ctx) error {
		usual := map[string]any{}
		for _, n := range video.Arrangements {
			usual[n] = video.Usual(n)
		}
		return c.JSON(map[string]any{"usual": usual, "mine": c.Station.Video.Layouts})
	})
	s.handle("GET", "/api/stations/{station}/video/preview", "station:view", "preview_of_the_live_video", func(c *Ctx) error {
		size := video.Size{W: 1280, H: 720}
		if c.Q("shape") == "vertical" {
			size = video.Size{W: 720, H: 1280}
		}
		look, card, _ := c.App.Engine(c.Station.ID).VideoScene()
		c.W.Header().Set("Content-Type", "image/jpeg")
		c.W.Header().Set("Cache-Control", "no-store")
		return jpeg.Encode(c.W, video.Preview(size, look, card), &jpeg.Options{Quality: 88})
	})

	// ------------------------------------------------ DJs
	register(s, resource[model.Streamer]{path: "streamers", perm: "streamers", class: "dj", name: func(d *model.Streamer) string { return cmp.Or(d.DisplayName, d.Username) },
		query:    func(_ *Ctx, q *gorm.DB) *gorm.DB { return q.Preload("Schedule") },
		defaults: func(_ *Ctx, d *model.Streamer) { d.IsActive, d.RemindMinutes = true, 60 },
		leaving: func(c *Ctx, d *model.Streamer) func() {
			c.DB.Where("streamer_id = ? OR taken_by = ?", d.ID, d.ID).Delete(&model.Shift{})
			c.DB.Where("streamer_id = ?", d.ID).Delete(&model.DJChat{})
			return func() {}
		},
		check: func(c *Ctx, old, d *model.Streamer) error {
			d.Username = strings.TrimSpace(d.Username)
			if !userName.MatchString(d.Username) || strings.EqualFold(d.Username, "source") {
				return bad("the_username_can_contain_letters_numbers_dots")
			}
			if d.Password != "" {
				if strings.ContainsAny(d.Password, ":,") || len(d.Password) < 6 {
					return bad("the_password_needs_at_least_6")
				}
				d.PasswordHash = core.HashPassword(d.Password)
			} else if old == nil {
				return bad("choose_a_password_for_the_dj")
			}
			d.Password = ""
			d.RemindMinutes = int(clamp(float64(d.RemindMinutes), 0, 24*60))
			if d.IsActive && old != nil && !old.IsActive {
				d.BlockedUntil = nil
			}
			var n int64
			c.DB.Model(&model.Streamer{}).Where("station_id = ? AND lower(username) = lower(?) AND id <> ?", c.Station.ID, d.Username, d.ID).Count(&n)
			if n > 0 {
				return bad("a_dj_with_this_username_already")
			}
			return checkSchedule(d.Schedule)
		},
		saved: func(_ *Ctx, tx *gorm.DB, _, d *model.Streamer) error { return saveSchedule(tx, nil, &d.ID, d.Schedule) }})
	s.handle("POST", "/api/stations/{station}/streamers/{id}/art", "station:streamers", "upload_the_djs_photo", func(c *Ctx) error {
		var d model.Streamer
		if err := c.DB.Where("station_id = ?", c.Station.ID).First(&d, c.ID("id")).Error; err != nil {
			return err
		}
		if err := c.App.SaveImage(c.R.Body, c.App.Path("art", "streamer", itoa(d.ID)+".jpg"), 1000); err != nil {
			return err
		}
		c.DB.Model(&d).Update("art_at", time.Now().Unix())
		return c.OK()
	})
	s.handle("GET", "/api/stations/{station}/broadcasts", "station:reports", "past_live_shows", func(c *Ctx) error {
		q := c.DB.Model(&model.LiveSession{}).Where("station_id = ?", c.Station.ID)
		if id := c.QInt("streamer", 0, 1<<30); id > 0 {
			q = q.Where("streamer_id = ?", id)
		}
		var total int64
		q.Count(&total)
		out := []model.LiveSession{}
		q.Preload("Streamer").Order("started_at DESC").Limit(c.QInt("limit", 50, 200)).Offset(c.QInt("offset", 0, 1<<30)).Find(&out)
		return c.JSON(map[string]any{"total": total, "rows": out})
	})
	session := func(c *Ctx) (*model.LiveSession, error) {
		var l model.LiveSession
		err := c.DB.Where("station_id = ?", c.Station.ID).First(&l, c.ID("id")).Error
		return &l, err
	}
	s.handle("GET", "/api/stations/{station}/broadcasts/{id}/audio", "station:streamers", "listen_to_or_download_the_recording", func(c *Ctx) error {
		l, err := session(c)
		if err != nil || l.RecordingPath == "" {
			return errNotFound
		}
		d, err := c.App.Driver(c.Station.RecordingsStorageID)
		if err != nil {
			return err
		}
		c.W.Header().Set("Content-Type", audio.Mime(l.RecordingPath))
		return serveFile(c, d, l.RecordingPath, strings.ReplaceAll(l.RecordingPath, "/", "_"), c.Q("download") == "1")
	})
	s.handle("GET", "/api/stations/{station}/broadcasts/{id}/video", "station:streamers", "watch_or_download_the_video_of_a_live_show", func(c *Ctx) error {
		l, err := session(c)
		if err != nil || l.VideoPath == "" {
			return errNotFound
		}
		d, err := c.App.Driver(c.Station.RecordingsStorageID)
		if err != nil {
			return err
		}
		c.W.Header().Set("Content-Type", "video/mp4")
		return serveFile(c, d, l.VideoPath, strings.ReplaceAll(l.VideoPath, "/", "_"), c.Q("download") == "1")
	})
	s.handle("DELETE", "/api/stations/{station}/broadcasts/{id}/video", "station:streamers", "delete_the_video_of_a_live_show", func(c *Ctx) error {
		l, err := session(c)
		if err != nil {
			return err
		}
		if err := c.App.DeleteShowVideo(c.Station, l); err != nil {
			return err
		}
		return c.OK()
	})
	s.handle("DELETE", "/api/stations/{station}/broadcasts/{id}", "station:streamers", "delete_the_live_show", func(c *Ctx) error {
		l, err := session(c)
		if err != nil {
			return err
		}
		if err := c.App.DeleteRecording(c.Station, l); err != nil {
			return err
		}
		c.DB.Delete(l)
		return c.OK()
	})
	s.handle("GET", "/api/stations/{station}/connection", "station:view", "details_to_connect_a_dj_program", func(c *Ctx) error {
		return c.JSON(map[string]string{"stream_port": c.App.Cfg.PublicStream, "shoutcast_port": c.App.Cfg.PublicShout, "sftp_port": c.App.Cfg.PublicSFTP, "mount": "/" + c.Station.ShortName, "base_url": c.App.Settings().BaseURL})
	})

	// ------------------------------------------------ SFTP users
	register(s, resource[model.SftpUser]{path: "sftp-users", perm: "media", class: "sftp_user", name: func(u *model.SftpUser) string { return u.Username },
		check: func(_ *Ctx, old, u *model.SftpUser) error {
			if !userName.MatchString(u.Username) {
				return bad("the_username_can_contain_letters_numbers")
			}
			if u.Password != "" {
				if err := core.ValidPassword(u.Password); err != nil {
					return err
				}
				u.PasswordHash = core.HashPassword(u.Password)
			}
			for _, l := range strings.Split(strings.TrimSpace(u.PublicKeys), "\n") {
				if l = strings.TrimSpace(l); l != "" {
					if _, _, _, _, err := ssh.ParseAuthorizedKey([]byte(l)); err != nil {
						return bad("one_of_the_public_keys_isnt")
					}
				}
			}
			if old == nil && u.PasswordHash == "" && u.PublicKeys == "" {
				return bad("a_password_or_a_public_key")
			}
			u.Password = ""
			return nil
		}})

	// ------------------------------------------------ calendar
	s.handle("GET", "/api/stations/{station}/calendar", "station:view", "schedule_for_a_range_of_dates", func(c *Ctx) error {
		from, to := c.Range(7)
		if to.Sub(from) > 45*24*time.Hour {
			to = from.AddDate(0, 0, 45)
		}
		return c.JSON(calendar(c, from, to, true))
	})
}

type calItem struct {
	Kind     string    `json:"kind"` // playlist, streamer
	ID       uint      `json:"id"`
	ItemID   uint      `json:"item_id"`
	Title    string    `json:"title"`
	Color    string    `json:"color"`
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	Point    bool      `json:"point"`
	Enabled  bool      `json:"enabled"`
	LoopOnce bool      `json:"loop_once"`
	Show     uint      `json:"show,omitempty"` // the show with a page of its own
}

func calendar(c *Ctx, from, to time.Time, all bool) []calItem {
	out := []calItem{}
	var pls []model.Playlist
	q := c.DB.Preload("Schedule").Where("station_id = ?", c.Station.ID)
	if !all { // the public sees only real shows, not jingles and technical interruptions
		q = q.Where("is_enabled AND NOT is_jingle AND type = 'default'")
	}
	q.Find(&pls)
	for _, p := range pls {
		for _, s := range schedule.Between(p.Schedule, from, to) {
			out = append(out, calItem{"playlist", p.ID, s.Item.ID, p.Name, p.Color, s.Start, s.End, s.Point, p.IsEnabled, s.Item.LoopOnce, 0})
		}
	}
	var djs []model.Streamer
	c.DB.Preload("Schedule").Where("station_id = ? AND is_active", c.Station.ID).Find(&djs)
	turns := c.App.Turns(c.Station.ID, 0, from, to)
	for _, d := range djs {
		for _, s := range schedule.Between(d.Schedule, from, to) {
			who, id := cmp.Or(d.DisplayName, d.Username), d.ID
			for _, t := range turns { // somebody else may have taken it
				if t.For == who && t.Start.Equal(s.Start) && t.End.Equal(s.End) {
					who, id = t.Name, t.DJ
				}
			}
			out = append(out, calItem{"streamer", id, s.Item.ID, who, "", s.Start, s.End, s.Point, true, false, 0})
		}
	}
	return out
}

const hidden = "••••••••"

var (
	hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	userName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{1,40}$`)
)

func (c *Ctx) setBrand(kind, v string) error {
	st := c.Station
	switch kind {
	case "default_art":
		st.Branding.DefaultArt = v
	case "background":
		st.Branding.Background = v
	case "logo":
		st.Branding.Logo = v
	}
	if err := c.DB.Model(st).Select("Branding").Updates(st).Error; err != nil {
		return err
	}
	c.App.Engine(st.ID).Reload()
	return c.JSON(st.Branding)
}

func checkStore(c *Ctx, id uint, typ string) uint {
	var l model.StorageLocation
	if id != 0 && c.DB.Where("type = ?", typ).Where("NOT EXISTS (SELECT 1 FROM storage_locations o WHERE o.mirror_id = storage_locations.id OR o.move_to = storage_locations.id)").First(&l, id).Error == nil {
		return id
	}
	return 0
}

// receiveAudio receives an audio file and converts it to the requested format.
func receiveAudio(c *Ctx, dst, format string, bitrate int) error {
	tmp, err := saveTemp(c, 200<<20)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	_ = os.MkdirAll(filepath.Dir(dst), 0o755)
	if err := audio.Convert(tmp, dst+".tmp", format, bitrate); err != nil {
		os.Remove(dst + ".tmp")
		return bad("the_file_isnt_valid_audio")
	}
	return os.Rename(dst+".tmp", dst)
}

var _ = storage.Clean
var _ = http.StatusOK
