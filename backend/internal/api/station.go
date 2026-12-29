package api

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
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
)

func stationView(c *Ctx, st *model.Station) *model.Station {
	e := c.App.Engine(st.ID)
	st.IsRunning, st.NeedsRestart = e.Running(), e.NeedsRestart()
	return st
}

var brandFiles = map[string]struct {
	max int
	png bool
}{"default_art": {1200, false}, "background": {2400, false}, "logo": {600, true}}

func (c *Ctx) brandPath(kind string) string {
	ext := ".jpg"
	if brandFiles[kind].png {
		ext = ".png"
	}
	return c.App.Path("branding", core.Slug(c.Station.ShortName)+"-"+itoa(c.Station.ID)+"-"+kind+ext)
}

func (s *Server) stationRoutes() {
	s.handle("GET", "/api/stations", "user", "Stations you can access", func(c *Ctx) error {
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
	s.handle("POST", "/api/stations", "global:stations", "Create a station", func(c *Ctx) error {
		st := &model.Station{IsEnabled: true, EnablePublicPage: true, EnableStreamers: true, EnableHLS: true, RequestDelay: 0, RequestThreshold: 15, HistoryItems: 5, DisconnectBan: 60, Broadcast: model.DefaultBroadcast(), Branding: model.Branding{Accent: "#e4572e"}}
		if err := c.Bind(st); err != nil {
			return err
		}
		if strings.TrimSpace(st.Name) == "" {
			return bad("Give the station a name")
		}
		st.MediaStorageID, st.RecordingsStorageID, st.PodcastsStorageID = checkStore(c, st.MediaStorageID, model.StoreMedia), 0, 0
		if err := c.App.CreateStation(st); err != nil {
			return err
		}
		c.Audit("create", "Station", st.ID, st.Name, nil)
		_ = c.App.Engine(st.ID).Start()
		return c.JSON(st)
	})
	s.handle("POST", "/api/stations/{station}/clone", "global:stations", "Duplicate a station", func(c *Ctx) error {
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
			return bad("Give the new station a name")
		}
		n, err := c.App.CloneStation(st.ID, in.Name, in.Short, in.Parts)
		if err != nil {
			return err
		}
		c.Audit("create", "Station", n.ID, i18n.Note("{name} (copy of {original})", n.Name, st.Name), nil)
		return c.JSON(n)
	})
	s.handle("DELETE", "/api/stations/{station}", "global:stations", "Delete a station", func(c *Ctx) error {
		st, err := s.station(c.R.PathValue("station"))
		if err != nil {
			return err
		}
		if c.Q("confirm") != st.ShortName {
			return bad("To confirm, type the station's short address")
		}
		if err := c.App.DeleteStation(st.ID, c.Q("files") == "1"); err != nil {
			return err
		}
		c.Audit("delete", "Station", st.ID, st.Name, nil)
		return c.OK()
	})
	s.handle("GET", "/api/stations/{station}", "station:view", "Station profile", func(c *Ctx) error { return c.JSON(stationView(c, c.Station)) })
	s.handle("PUT", "/api/stations/{station}", "station:profile", "Edit the station", func(c *Ctx) error {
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
		if !admin { // whoever manages only the profile cannot move the station or run code
			st.IsEnabled, st.ShortName, st.MaxListeners = old.IsEnabled, old.ShortName, old.MaxListeners
			st.MediaStorageID, st.RecordingsStorageID, st.PodcastsStorageID = old.MediaStorageID, old.RecordingsStorageID, old.PodcastsStorageID
			o, n := old.Broadcast, &st.Broadcast
			n.CustomTop, n.CustomBeforeFade, n.CustomBeforeLive, n.CustomBeforeOutput, n.CustomBottom = o.CustomTop, o.CustomBeforeFade, o.CustomBeforeLive, o.CustomBeforeOutput, o.CustomBottom
			n.StereoToolLibrary, n.StereoToolPreset, n.StereoToolKey = o.StereoToolLibrary, o.StereoToolPreset, o.StereoToolKey
			st.Branding.PublicJS = old.Branding.PublicJS
		}
		st.FallbackPath = old.FallbackPath
		st.Branding.DefaultArt, st.Branding.Background, st.Branding.Logo = old.Branding.DefaultArt, old.Branding.Background, old.Branding.Logo
		if strings.TrimSpace(st.Name) == "" {
			return bad("The name can't be empty")
		}
		if err := core.ValidShortName(st.ShortName); err != nil {
			return err
		}
		if _, err := time.LoadLocation(st.Timezone); err != nil {
			return bad("Unknown time zone")
		}
		if st.Branding.Accent != "" && !hexColor.MatchString(st.Branding.Accent) {
			return bad("The color must be in the form #rrggbb")
		}
		br := &st.Broadcast
		if !oneOf(br.CrossfadeType, "none", "normal", "smart") || !oneOf(br.Processing, "none", "soft", "radio", "voice", "stereotool") {
			return bad("Invalid audio setting")
		}
		br.CrossfadeSeconds, br.QueueLength = clamp(br.CrossfadeSeconds, 0, 15), int(clamp(float64(br.QueueLength), 1, 25))
		br.DJBuffer, br.ListenBuffer, br.LoudnessTarget = clamp(br.DJBuffer, 0.5, 30), clamp(br.ListenBuffer, 0.5, stream.MaxBurst), clamp(br.LoudnessTarget, -30, -8)
		br.HLSSegment, br.HLSSegments = clamp(br.HLSSegment, 2, 10), int(clamp(float64(br.HLSSegments), 3, 20))
		br.SilenceSeconds, br.DJTimeout = clamp(br.SilenceSeconds, 0, 600), int(clamp(float64(br.DJTimeout), 5, 300))
		st.HistoryItems = int(clamp(float64(st.HistoryItems), 0, 50))
		if admin && st.MediaStorageID != old.MediaStorageID && checkStore(c, st.MediaStorageID, model.StoreMedia) == 0 {
			return bad("Invalid music storage")
		}
		if err := c.DB.Save(st).Error; err != nil {
			return err
		}
		c.Audit("update", "Station", st.ID, st.Name, diff(before, toMap(st)))
		e := c.App.Engine(st.ID)
		e.Reload()
		if old.IsEnabled && !st.IsEnabled {
			go e.StopProc()
		} else if !old.IsEnabled && st.IsEnabled {
			_ = e.Start()
		}
		e.MarkDirty()
		return c.JSON(stationView(c, st))
	})
	s.handle("POST", "/api/stations/{station}/branding/{kind}", "station:profile", "Upload a logo, background or default cover", func(c *Ctx) error {
		k := c.R.PathValue("kind")
		o, ok := brandFiles[k]
		if !ok {
			return errNotFound
		}
		if err := c.App.SaveImage(c.R.Body, c.brandPath(k), o.max, o.png); err != nil {
			return err
		}
		return c.setBrand(k, itoa(uint(time.Now().Unix())))
	})
	s.handle("DELETE", "/api/stations/{station}/branding/{kind}", "station:profile", "Remove an image", func(c *Ctx) error {
		k := c.R.PathValue("kind")
		if _, ok := brandFiles[k]; !ok {
			return errNotFound
		}
		os.Remove(c.brandPath(k))
		return c.setBrand(k, "")
	})

	// ------------------------------------------------ broadcast
	ctl := func(action, summary string, fn func(*Ctx, *core.Engine) error) {
		s.handle("POST", "/api/stations/{station}/"+action, "station:broadcast", summary, func(c *Ctx) error {
			if err := fn(c, c.App.Engine(c.Station.ID)); err != nil {
				return &Error{400, err, ""}
			}
			c.Audit("action", "Broadcast", "", summary, nil)
			return c.OK()
		})
	}
	ctl("start", "Go on air", func(_ *Ctx, e *core.Engine) error { return e.Start() })
	ctl("stop", "Stop broadcasting", func(_ *Ctx, e *core.Engine) error { e.StopProc(); return nil })
	ctl("restart", "Apply the changes", func(_ *Ctx, e *core.Engine) error { return e.Restart() })
	ctl("skip", "Skip the track", func(_ *Ctx, e *core.Engine) error { return e.Skip() })
	ctl("check", "Check the audio configuration", func(_ *Ctx, e *core.Engine) error { return e.CheckScript() })
	ctl("kick-dj", "Disconnect the DJ", func(c *Ctx, e *core.Engine) error {
		ban := time.Duration(0)
		if c.Q("ban") == "1" {
			ban = time.Duration(max(c.Station.DisconnectBan, 60)) * time.Second
		}
		if !e.KickLive(ban) {
			return bad("No DJ is live")
		}
		return nil
	})
	s.handle("GET", "/api/stations/{station}/overview", "station:view", "Overview: on air, listeners, live show, status", func(c *Ctx) error {
		e := c.App.Engine(c.Station.ID)
		n, per := c.App.Hub.Count(c.Station.ID)
		return c.JSON(map[string]any{"station": stationView(c, c.Station), "status": e.Status(), "nowplaying": e.NowPlaying(), "on_air": e.OnAirNow(), "live": e.Live().View(), "listeners": n.Total, "unique": n.Unique, "mounts": per})
	})
	s.handle("GET", "/api/stations/{station}/health", "station:view", "Station checks", func(c *Ctx) error { return c.JSON(c.App.Engine(c.Station.ID).Health()) })
	s.handle("GET", "/api/stations/{station}/logs", "station:logs", "Audio engine log", func(c *Ctx) error {
		return c.JSON(map[string]string{"text": core.Tail(c.App.Engine(c.Station.ID).LogPath(), 200_000)})
	})
	s.handle("GET", "/api/stations/{station}/config", "global:stations", "Generated audio configuration", func(c *Ctx) error {
		st, err := s.station(c.R.PathValue("station"))
		if err != nil {
			return err
		}
		b, _ := os.ReadFile(c.App.Engine(st.ID).ConfigPath())
		return c.JSON(map[string]string{"text": strings.NewReplacer(st.ApiSecret, "••••••", st.HarborPass, "••••••").Replace(string(b))})
	})

	// ------------------------------------------------ queue
	s.handle("GET", "/api/stations/{station}/queue", "station:view", "Next tracks", func(c *Ctx) error { return c.JSON(c.App.Engine(c.Station.ID).Queue()) })
	s.handle("DELETE", "/api/stations/{station}/queue/{id}", "station:broadcast", "Remove from the queue", func(c *Ctx) error {
		if err := c.App.Engine(c.Station.ID).QueueRemove(c.ID("id")); err != nil {
			return err
		}
		return c.OK()
	})
	s.handle("DELETE", "/api/stations/{station}/queue", "station:broadcast", "Rebuild the queue", func(c *Ctx) error { c.App.Engine(c.Station.ID).QueueClear(); return c.OK() })
	s.handle("PUT", "/api/stations/{station}/queue/order", "station:broadcast", "Reorder the queue", func(c *Ctx) error {
		var ids []uint
		if err := c.Bind(&ids); err != nil {
			return err
		}
		c.App.Engine(c.Station.ID).QueueMove(ids)
		return c.OK()
	})

	// ------------------------------------------------ streams
	reload := func(c *Ctx) { c.App.Engine(c.Station.ID).Reload() }
	register(s, resource[model.Mount]{path: "mounts", perm: "mounts", class: "Stream", name: func(m *model.Mount) string { return m.Name },
		defaults: func(_ *Ctx, m *model.Mount) { m.IsVisible, m.Format, m.Bitrate = true, "mp3", 128 },
		check: func(c *Ctx, _, m *model.Mount) error {
			m.Name = strings.Trim(strings.TrimSpace(m.Name), "/")
			if !mountName.MatchString(m.Name) {
				return bad("The name can only contain letters, numbers, dots, dashes and underscores")
			}
			if !oneOf(m.Format, "mp3", "aac", "aacplus", "ogg", "opus", "flac") {
				return bad("Unsupported audio format")
			}
			m.Bitrate = int(clamp(float64(m.Bitrate), 16, 320))
			for _, u := range []string{m.RelayURL, m.CustomURL} {
				if u != "" {
					if err := validURL(u); err != nil {
						return err
					}
				}
			}
			var n int64
			c.DB.Model(&model.Mount{}).Where("station_id = ? AND name = ? AND id <> ?", c.Station.ID, m.Name, m.ID).Count(&n)
			if n > 0 {
				return bad("A stream with this name already exists")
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
	s.handle("POST", "/api/stations/{station}/mounts/{id}/intro", "station:mounts", "Upload the stream's intro", func(c *Ctx) error {
		var m model.Mount
		if err := c.DB.Where("station_id = ?", c.Station.ID).First(&m, c.ID("id")).Error; err != nil {
			return err
		}
		dst := c.App.Path("stations", itoa(c.Station.ID), "intro-"+itoa(m.ID))
		if err := receiveAudio(c, dst, m.Format, m.Bitrate); err != nil {
			return err
		}
		c.DB.Model(&m).Update("intro_path", dst)
		return c.OK()
	})
	s.handle("DELETE", "/api/stations/{station}/mounts/{id}/intro", "station:mounts", "Remove the intro", func(c *Ctx) error {
		var m model.Mount
		if err := c.DB.Where("station_id = ?", c.Station.ID).First(&m, c.ID("id")).Error; err != nil {
			return err
		}
		os.Remove(m.IntroPath)
		c.DB.Model(&m).Update("intro_path", "")
		return c.OK()
	})
	s.handle("POST", "/api/stations/{station}/fallback", "station:profile", "Upload the emergency track", func(c *Ctx) error {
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
	s.handle("DELETE", "/api/stations/{station}/fallback", "station:profile", "Remove the emergency track", func(c *Ctx) error {
		os.Remove(c.Station.FallbackPath)
		c.DB.Model(c.Station).Update("fallback_path", "")
		reload(c)
		return c.OK()
	})
	register(s, resource[model.HlsStream]{path: "hls", perm: "mounts", class: "HLS quality", name: func(h *model.HlsStream) string { return h.Name },
		defaults: func(_ *Ctx, h *model.HlsStream) { h.Format, h.Bitrate = "aac", 128 },
		check: func(c *Ctx, _, h *model.HlsStream) error {
			h.Name = strings.ReplaceAll(core.Slug(h.Name), "-", "_")
			if h.Name == "" || h.Name == "live" {
				return bad("Give the quality a name, for example aac_high")
			}
			h.Format, h.Bitrate = "aac", int(clamp(float64(h.Bitrate), 24, 320))
			var n int64
			c.DB.Model(&model.HlsStream{}).Where("station_id = ? AND name = ? AND id <> ?", c.Station.ID, h.Name, h.ID).Count(&n)
			if n > 0 {
				return bad("A quality with this name already exists")
			}
			return nil
		}})
	register(s, resource[model.Relay]{path: "relays", perm: "relays", class: "Relay", name: func(r *model.Relay) string { return first(r.DisplayName, r.URL) },
		defaults: func(_ *Ctx, r *model.Relay) {
			r.Type, r.IsVisible, r.Format, r.Bitrate, r.SourcePort, r.AdminUser, r.SourceUser = "icecast", true, "mp3", 128, 8000, "admin", "source"
		},
		check: func(_ *Ctx, _, r *model.Relay) error {
			if !oneOf(r.Type, "icecast", "shoutcast1", "shoutcast2") {
				return bad("Invalid server type")
			}
			if err := validURL(r.URL); err != nil {
				return err
			}
			if r.EnableAutodj && (r.SourceHost == "" || r.SourcePort <= 0 || r.SourcePort > 65535) {
				return bad("To broadcast to the server you need the source's address and port")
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
	s.handle("GET", "/api/webhook-types", "user", "Types of integration", func(c *Ctx) error {
		return c.JSON(map[string]any{"types": core.WebhookTypes, "triggers": core.Triggers})
	})
	register(s, resource[model.Webhook]{path: "webhooks", perm: "webhooks", class: "Integration", name: func(w *model.Webhook) string { return w.Name },
		defaults: func(_ *Ctx, w *model.Webhook) { w.IsEnabled = true },
		check: func(_ *Ctx, old, w *model.Webhook) error {
			ok := false
			for _, t := range core.WebhookTypes {
				if t.Type != w.Type {
					continue
				}
				ok = true
				for _, f := range t.Fields {
					if f.Type == "password" && old != nil && w.Config[f.Key] == hidden {
						w.Config[f.Key] = old.Config[f.Key]
					}
					if f.Required && strings.TrimSpace(w.Config[f.Key]) == "" {
						return bad("Fill in the field “{name}”", f.Label)
					}
					if f.Type == "url" && w.Config[f.Key] != "" {
						if err := validURL(w.Config[f.Key]); err != nil {
							return err
						}
					}
				}
				w.Name = first(strings.TrimSpace(w.Name), t.Name)
			}
			if !ok {
				return bad("Unknown type of integration")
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
	s.handle("POST", "/api/stations/{station}/webhooks/{id}/test", "station:webhooks", "Test the integration", func(c *Ctx) error {
		var w model.Webhook
		if err := c.DB.Where("station_id = ?", c.Station.ID).First(&w, c.ID("id")).Error; err != nil {
			return err
		}
		if err := c.App.TestWebhook(&w); err != nil {
			return bad("Sending failed. {error}", core.Explain(err))
		}
		return c.OK()
	})

	// ------------------------------------------------ DJs
	register(s, resource[model.Streamer]{path: "streamers", perm: "streamers", class: "DJ", name: func(d *model.Streamer) string { return first(d.DisplayName, d.Username) },
		query:    func(_ *Ctx, q *gorm.DB) *gorm.DB { return q.Preload("Schedule") },
		defaults: func(_ *Ctx, d *model.Streamer) { d.IsActive = true },
		check: func(c *Ctx, old, d *model.Streamer) error {
			d.Username = strings.TrimSpace(d.Username)
			if !userName.MatchString(d.Username) || strings.EqualFold(d.Username, "source") {
				return bad("The username can contain letters, numbers, dots and dashes, and can't be “source”")
			}
			if d.Password != "" {
				if strings.ContainsAny(d.Password, ":,") || len(d.Password) < 6 {
					return bad("The password needs at least 6 characters, with no commas or colons: some programs don't accept them")
				}
				d.PasswordHash = core.HashPassword(d.Password)
			} else if old == nil {
				return bad("Choose a password for the DJ")
			}
			d.Password = ""
			if d.IsActive && old != nil && !old.IsActive {
				d.BlockedUntil = nil
			}
			var n int64
			c.DB.Model(&model.Streamer{}).Where("station_id = ? AND lower(username) = lower(?) AND id <> ?", c.Station.ID, d.Username, d.ID).Count(&n)
			if n > 0 {
				return bad("A DJ with this username already exists")
			}
			return checkSchedule(d.Schedule)
		},
		saved: func(_ *Ctx, tx *gorm.DB, _, d *model.Streamer) error { return saveSchedule(tx, nil, &d.ID, d.Schedule) }})
	s.handle("POST", "/api/stations/{station}/streamers/{id}/art", "station:streamers", "Upload the DJ's photo", func(c *Ctx) error {
		var d model.Streamer
		if err := c.DB.Where("station_id = ?", c.Station.ID).First(&d, c.ID("id")).Error; err != nil {
			return err
		}
		if err := c.App.SaveImage(c.R.Body, c.App.Path("art", "streamer", itoa(d.ID)+".jpg"), 1000, false); err != nil {
			return err
		}
		c.DB.Model(&d).Update("art_at", time.Now().Unix())
		return c.OK()
	})
	s.handle("GET", "/api/stations/{station}/broadcasts", "station:reports", "Past live shows", func(c *Ctx) error {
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
	s.handle("GET", "/api/stations/{station}/broadcasts/{id}/audio", "station:streamers", "Listen to or download the recording", func(c *Ctx) error {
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
	s.handle("DELETE", "/api/stations/{station}/broadcasts/{id}", "station:streamers", "Delete the live show and its recording", func(c *Ctx) error {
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
	s.handle("GET", "/api/stations/{station}/connection", "station:view", "Details to connect a DJ program", func(c *Ctx) error {
		return c.JSON(map[string]string{"stream_port": c.App.Cfg.PublicStream, "shoutcast_port": c.App.Cfg.PublicShout, "sftp_port": c.App.Cfg.PublicSFTP, "mount": "/" + c.Station.ShortName, "base_url": c.App.Settings().BaseURL})
	})

	// ------------------------------------------------ SFTP users
	register(s, resource[model.SftpUser]{path: "sftp-users", perm: "media", class: "SFTP user", name: func(u *model.SftpUser) string { return u.Username },
		check: func(_ *Ctx, old, u *model.SftpUser) error {
			if !userName.MatchString(u.Username) {
				return bad("The username can contain letters, numbers, dots and dashes")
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
						return bad("One of the public keys isn't valid")
					}
				}
			}
			if old == nil && u.PasswordHash == "" && u.PublicKeys == "" {
				return bad("A password or a public key is needed")
			}
			u.Password = ""
			return nil
		}})

	// ------------------------------------------------ calendar
	s.handle("GET", "/api/stations/{station}/calendar", "station:view", "Schedule for a range of dates", func(c *Ctx) error {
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
			out = append(out, calItem{"playlist", p.ID, s.Item.ID, p.Name, p.Color, s.Start, s.End, s.Point, p.IsEnabled, s.Item.LoopOnce})
		}
	}
	var djs []model.Streamer
	c.DB.Preload("Schedule").Where("station_id = ? AND is_active", c.Station.ID).Find(&djs)
	for _, d := range djs {
		for _, s := range schedule.Between(d.Schedule, from, to) {
			out = append(out, calItem{"streamer", d.ID, s.Item.ID, first(d.DisplayName, d.Username), "", s.Start, s.End, s.Point, true, false})
		}
	}
	return out
}

const hidden = "••••••••"

var (
	hexColor  = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	mountName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,60}$`)
	userName  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{1,40}$`)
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
	if id != 0 && c.DB.Where("type = ?", typ).First(&l, id).Error == nil {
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
		return bad("The file isn't valid audio")
	}
	return os.Rename(dst+".tmp", dst)
}

var _ = storage.Clean
var _ = http.StatusOK
