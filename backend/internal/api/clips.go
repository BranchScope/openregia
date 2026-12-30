package api

import (
	"cmp"
	"math"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode"

	"openregia/internal/core"
	"openregia/internal/model"
)

// clipRoutes: short videos for social media, cut from the recordings.
func (s *Server) clipRoutes() {
	const rec = "/api/stations/{station}/broadcasts/{id}"
	const base = "/api/stations/{station}/clips"
	session := func(c *Ctx) (*model.LiveSession, error) {
		var l model.LiveSession
		return &l, c.DB.Preload("Streamer").Where("station_id = ?", c.Station.ID).First(&l, c.ID("id")).Error
	}
	s.handle("GET", rec+"/transcript", "station:podcasts", "what_is_said_in_a_recording", func(c *Ctx) error {
		l, err := session(c)
		if err != nil {
			return err
		}
		t, now := c.App.TranscriptOf(l.ID)
		able, fast, precise := c.App.Hears()
		return c.JSON(map[string]any{"state": now, "transcript": t, "able": able, "fast": fast, "precise": precise, "prefer_precise": core.Precise(),
			"recording": map[string]any{"id": l.ID, "start": l.StartedAt, "end": l.EndedAt, "host": cmp.Or(l.Streamer.DisplayName, l.Streamer.Username), "here": l.RecordingPath != ""}})
	})
	s.handle("POST", rec+"/transcript", "station:podcasts", "write_down_what_is_said_in_a_recording", func(c *Ctx) error {
		l, err := session(c)
		if err != nil {
			return err
		}
		var in struct {
			Precise bool `json:"precise"`
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		if l.EndedAt == nil {
			return bad("wait_for_the_end_of_the_show")
		}
		if err := c.App.ListenTo(l, in.Precise); err != nil {
			return err
		}
		return c.OK()
	})
	s.handle("POST", rec+"/clips", "station:podcasts", "make_a_short_video", func(c *Ctx) error {
		l, err := session(c)
		if err != nil {
			return err
		}
		var in model.Clip
		if err := c.Bind(&in); err != nil {
			return err
		}
		if t, _ := c.App.TranscriptOf(l.ID); t == nil || l.RecordingPath == "" {
			return bad("the_recording_is_no_longer_there")
		}
		if math.IsNaN(in.From) || in.From < 0 || in.To-in.From < 2 || in.To-in.From > 180 {
			return bad("a_clip_lasts_between_2_seconds_and_3_minutes")
		}
		if in.Shape != "wide" {
			in.Shape = "tall"
		}
		m := model.Clip{StationID: c.Station.ID, SessionID: l.ID, Title: clip(strings.TrimSpace(in.Title), 120), From: in.From, To: in.To, Shape: in.Shape, Status: "waiting", CreatedAt: time.Now()}
		if err := c.DB.Create(&m).Error; err != nil {
			return err
		}
		c.App.MakeClip(&m)
		c.Audit("create", "clip", m.ID, m.Title, nil)
		return c.JSON(m)
	})
	s.handle("GET", base, "station:podcasts", "the_short_videos", func(c *Ctx) error {
		q := c.DB.Where("station_id = ?", c.Station.ID)
		if id := c.QInt("recording", 0, 1<<30); id > 0 {
			q = q.Where("session_id = ?", id)
		}
		out := []model.Clip{}
		q.Order("id DESC").Limit(200).Find(&out)
		return c.JSON(out)
	})
	find := func(c *Ctx) (*model.Clip, error) {
		var m model.Clip
		return &m, c.DB.Where("station_id = ?", c.Station.ID).First(&m, c.ID("id")).Error
	}
	s.handle("GET", base+"/{id}/video", "station:podcasts", "watch_or_download_a_short_video", func(c *Ctx) error {
		m, err := find(c)
		if err != nil {
			return err
		}
		f, err := os.Open(c.App.ClipPath(m.ID))
		if err != nil || m.Status != "ready" {
			return errNotFound
		}
		defer f.Close()
		c.W.Header().Set("Content-Type", "video/mp4")
		c.W.Header().Set("Cache-Control", "private, max-age=86400")
		if c.Q("download") == "1" {
			name := strings.TrimSpace(strings.Map(func(r rune) rune {
				if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || r == '-' {
					return r
				}
				return -1
			}, m.Title))
			c.W.Header().Set("Content-Disposition", contentDisposition(cmp.Or(name, "clip")+".mp4"))
		}
		http.ServeContent(c.W, c.R, "", m.CreatedAt, f)
		return nil
	})
	s.handle("DELETE", base+"/{id}", "station:podcasts", "delete_a_short_video", func(c *Ctx) error {
		m, err := find(c)
		if err != nil {
			return err
		}
		if m.Status == "waiting" || m.Status == "working" {
			return bad("wait_until_the_video_is_ready")
		}
		if err := c.App.DeleteClip(m); err != nil {
			return err
		}
		c.Audit("delete", "clip", m.ID, m.Title, nil)
		return c.OK()
	})
}
