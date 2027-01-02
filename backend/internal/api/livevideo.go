package api

import (
	"image/jpeg"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/vault"
	"openregia/internal/video"
)

func (s *Server) videoRoutes() {
	register(s, liveVideos)
	s.computerRoutes()
	s.handle("GET", station+"/video", "station:view", "live_video_settings_and_state", getVideo)
	s.handle("PUT", station+"/video", "station:webhooks", "change_the_live_video", editVideo)
	s.handle("GET", station+"/video/layouts", "station:view", "where_the_pieces_of_the_live_video_are", videoLayouts)
	s.handle("GET", station+"/video/preview", "station:view", "preview_of_the_live_video", videoPreview)
}

var liveVideos = resource[model.LiveVideo]{
	path: "lives", perm: "webhooks", class: "live_video", name: func(l *model.LiveVideo) string { return l.Name },
	defaults: func(_ *Ctx, l *model.LiveVideo) { l.IsEnabled = true },
	check: func(c *Ctx, old, l *model.LiveVideo) error {
		if old != nil && (l.Key == hidden && vault.Locked(old.Key) || l.AppSecret == hidden && vault.Locked(old.AppSecret)) {
			return bad("a_key_is_locked")
		}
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
			if vault.Locked(l.Address) {
				l.Address = ""
			}
			core.UsualQuality(l)
			l.Status = "off"
			if s, ok := states[itoa(l.ID)]; ok && l.IsEnabled {
				l.Status, l.Since, l.Instead = string(s.Status), &s.Since, s.Instead
				if err := core.ExplainVideo(s.Error); err != nil {
					l.Error = i18n.Error(c.Lang(), err)
				}
				n, err := c.App.Watching("live", l.ID)
				if l.Viewers = n; err != nil {
					l.Uncounted = i18n.Error(c.Lang(), err)
				}
			}
		}
	},
}

func getVideo(c *Ctx) error {
	states, late := c.App.Engine(c.Station.ID).VideoStates()
	var lives []model.LiveVideo
	c.DB.Where("station_id = ?", c.Station.ID).Order("id").Find(&lives)
	return c.JSON(map[string]any{"shared": core.SharedVideos(lives), "settings": c.Station.Video, "platforms": core.VideoPlatforms, "qualities": core.VideoQualities, "page": states["page"], "late": late, "card": c.App.Engine(c.Station.ID).ServerCard()})
}

// checkVideo keeps the settings of the live video within what it can do.
func checkVideo(v *model.VideoConfig) {
	v.Layouts = video.CleanLayouts(v.Layouts)
	if !core.PageQuality(v.PageQuality) {
		v.PageQuality = "720"
	}
	if !core.PageQuality(v.ShowQuality) {
		v.ShowQuality = "720"
	}
	v.PageFrames, v.ShowFrames = core.CleanFrames(v.PageFrames), core.CleanFrames(v.ShowFrames)
}

func editVideo(c *Ctx) error {
	b, err := readBody(c)
	if err != nil {
		return err
	}
	st := c.Station
	before := toMap(st)
	if err := patch(&st.Video, b); err != nil {
		return err
	}
	checkVideo(&st.Video)
	if err := c.DB.Model(st).Select("video").Updates(st).Error; err != nil {
		return err
	}
	c.Audit("update", "station", st.ID, st.Name, diff(before, toMap(st)))
	e := c.App.Engine(st.ID)
	e.Reload()
	e.SyncVideo()
	e.RefreshVideo()
	return c.JSON(st.Video)
}

func videoLayouts(c *Ctx) error {
	usual := map[string]any{}
	for _, n := range video.Arrangements {
		usual[n] = video.Usual(n)
	}
	return c.JSON(map[string]any{"usual": usual, "mine": c.Station.Video.Layouts})
}

func videoPreview(c *Ctx) error {
	size := video.Size{W: 1280, H: 720}
	if c.Q("shape") == "vertical" {
		size = video.Size{W: 720, H: 1280}
	}
	look, card, _ := c.App.Engine(c.Station.ID).VideoScene()
	c.W.Header().Set("Content-Type", "image/jpeg")
	c.W.Header().Set("Cache-Control", "no-store")
	return jpeg.Encode(c.W, video.Preview(size, look, card), &jpeg.Options{Quality: 88})
}
