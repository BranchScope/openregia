package api

import (
	"cmp"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gorm.io/gorm"

	"openregia/internal/audio"
	"openregia/internal/core"
	"openregia/internal/model"
	"openregia/internal/stream"
)

// outputRoutes: the streams, the qualities, the other servers, and what is heard when nothing else can play.
func (s *Server) outputRoutes() {

	register(s, mounts)
	s.handle("POST", station+"/mounts/{id}/intro", "station:mounts", "upload_the_streams_intro", uploadIntro)
	s.handle("DELETE", station+"/mounts/{id}/intro", "station:mounts", "remove_the_intro", removeIntro)
	s.handle("POST", station+"/fallback", "station:profile", "upload_the_emergency_track", uploadFallback)
	s.handle("DELETE", station+"/fallback", "station:profile", "remove_the_emergency_track", removeFallback)
	s.handle("POST", station+"/quality", "station:mounts", "choose_a_ready_made_set", chooseQuality)
	register(s, hlsQualities)
	s.handle("GET", station+"/sleep", "station:view", "whether_the_station_sleeps", func(c *Ctx) error { return c.JSON(c.App.Engine(c.Station.ID).Sleep()) })
	s.handle("GET", station+"/ear", "station:view", "ready_made_sounds", earStarts)
	s.handle("GET", station+"/ear/try", "station:view", "hear_a_sound_before_it_goes_on_air_websocket", tryEar)
	register(s, relays)
}

func reloadStation(c *Ctx) { c.App.Engine(c.Station.ID).Reload() }

var mounts = resource[model.Mount]{
	path: "mounts", perm: "mounts", class: "stream", name: func(m *model.Mount) string { return m.Name },
	defaults: func(_ *Ctx, m *model.Mount) { m.IsVisible, m.Format, m.Bitrate = true, "mp3", 128 },
	check: func(c *Ctx, _, m *model.Mount) error {
		m.Name = strings.Trim(strings.TrimSpace(m.Name), "/")
		if !core.MountName.MatchString(m.Name) {
			return bad("the_name_can_only_contain_letters")
		}
		if !oneOf(m.Format, "mp3", "aac", "aacplus", "ogg", "opus", "flac") {
			return bad("unsupported_audio_format")
		}
		if !oneOf(m.Sound, "", "plain", "ear") {
			return bad("invalid_audio_setting")
		}
		if err := checkOnlySupporters(c, m); err != nil {
			return err
		}
		m.Ear.Kept()
		m.Bitrate = model.Bitrate(m.Format, m.Bitrate)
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
			c.App.DropIntro(old, "")
		}
		reloadStation(c)
	},
	hide: func(m *model.Mount) { m.RelayURL = bare(m.RelayURL) },
}

func uploadIntro(c *Ctx) error {
	m, err := own[model.Mount](c)
	if err != nil {
		return err
	}
	if !core.HasIntro(m.Format) {
		return bad("only_mp3_and_aac_can_have_an_intro")
	}
	hz := stream.Hz(c.Station.Broadcast.Hz())
	dst := c.App.IntroPath(m, hz)
	if err := receiveAudio(c, dst, m.Format, m.Bitrate, "-ar", hz.String()); err != nil {
		return err
	}
	c.App.DropIntro(m, dst)
	c.DB.Model(m).Update("intro_path", dst)
	reloadStation(c)
	return c.OK()
}

func removeIntro(c *Ctx) error {
	m, err := own[model.Mount](c)
	if err != nil {
		return err
	}
	c.App.DropIntro(m, "")
	c.DB.Model(m).Update("intro_path", "")
	reloadStation(c)
	return c.OK()
}

func uploadFallback(c *Ctx) error {
	dst := c.App.Path("stations", itoa(c.Station.ID), "courtesy-"+core.Token(8)+".mp3")
	if err := receiveAudio(c, dst, "mp3", 192); err != nil {
		return err
	}
	c.App.DropFallback(c.Station)
	c.DB.Model(c.Station).Update("fallback_path", dst)
	reloadStation(c)
	return c.OK()
}

func removeFallback(c *Ctx) error {
	c.App.DropFallback(c.Station)
	c.DB.Model(c.Station).Update("fallback_path", "")
	reloadStation(c)
	return c.OK()
}

// receiveAudio receives an audio file and converts it to the requested format.
func receiveAudio(c *Ctx, dst, format string, bitrate int, more ...string) error {
	tmp, err := saveTemp(c, 200<<20)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	_ = os.MkdirAll(filepath.Dir(dst), 0o755)
	if err := audio.Convert(tmp, dst+".tmp", format, bitrate, more...); err != nil {
		os.Remove(dst + ".tmp")
		return bad("the_file_isnt_valid_audio")
	}
	return os.Rename(dst+".tmp", dst)
}

func chooseQuality(c *Ctx) error {
	var in struct {
		Set      string `json:"set"`
		HLS      *bool  `json:"hls"`
		OnDemand *bool  `json:"on_demand"`
		Sleep    *int   `json:"sleep"` // minutes without listeners. 0: it never sleeps
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if in.OnDemand != nil || in.Sleep != nil {
		b := c.Station.Broadcast
		if in.OnDemand != nil {
			b.EncodeOnDemand = *in.OnDemand
		}
		if in.Sleep != nil {
			b.SleepMinutes = min(max(*in.Sleep, 0), 24*60)
		}
		if err := c.DB.Model(&model.Station{}).Where("id = ?", c.Station.ID).Select("Broadcast").Updates(&model.Station{Broadcast: b}).Error; err != nil {
			return err
		}
		c.Audit("update", "station", c.Station.ID, c.Station.Name, map[string]any{"encode_on_demand": []any{c.Station.Broadcast.EncodeOnDemand, b.EncodeOnDemand}, "sleep_minutes": []any{c.Station.Broadcast.SleepMinutes, b.SleepMinutes}})
		if in.Set == "" && in.HLS == nil {
			reloadStation(c)
			return c.OK()
		}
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
	reloadStation(c)
	return c.OK()
}

var hlsQualities = resource[model.HlsStream]{
	path: "hls", perm: "mounts", class: "hls_quality", name: func(h *model.HlsStream) string { return h.Name },
	defaults: func(_ *Ctx, h *model.HlsStream) { h.Format, h.Bitrate = "aac", 128 },
	check: func(c *Ctx, _, h *model.HlsStream) error {
		if s := core.Slug(h.Name); s != "" || strings.TrimSpace(h.Name) == "" {
			h.Name = strings.ReplaceAll(s, "-", "_")
		} else { // written in letters an address cannot have
			h.Name = "aac_" + strconv.Itoa(h.Bitrate)
		}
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
	},
}

var relays = resource[model.Relay]{
	path: "relays", perm: "relays", class: "relay", name: func(r *model.Relay) string { return cmp.Or(r.DisplayName, r.URL) },
	after: func(c *Ctx, _, _ *model.Relay) { reloadStation(c) }, // one that gets our sound does not let the station sleep
	defaults: func(_ *Ctx, r *model.Relay) {
		r.Type, r.IsVisible, r.Format, r.Bitrate, r.SourcePort, r.AdminUser, r.SourceUser = "icecast", true, "mp3", 128, 8000, "admin", "source"
	},
	check: func(c *Ctx, old, r *model.Relay) error {
		if old != nil && (r.AdminPassword == hidden || r.SourcePassword == hidden) {
			if r.AdminPassword == hidden && !sameHost(r.URL, old.URL) || r.SourcePassword == hidden && (r.SourceHost != old.SourceHost || r.SourcePort != old.SourcePort) {
				return bad("type_the_secret_again") // it would go to whoever is at the new address
			}
			if r.AdminPassword == hidden {
				r.AdminPassword = old.AdminPassword
			}
			if r.SourcePassword == hidden {
				r.SourcePassword = old.SourcePassword
			}
		}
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
		r.Bitrate = model.Bitrate(r.Format, r.Bitrate)
		return nil
	},
	show: func(c *Ctx, l []*model.Relay) { // passwords never go back to the browser
		for _, r := range l {
			r.ListenersTotal, r.ListenersUnique, r.LastError = c.App.RelayStats(r.ID)
			for _, p := range []*string{&r.AdminPassword, &r.SourcePassword} {
				if *p != "" {
					*p = hidden
				}
			}
		}
	},
}
