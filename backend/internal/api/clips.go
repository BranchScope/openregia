package api

import (
	"cmp"
	"math"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode"

	"openregia/internal/audio"
	"openregia/internal/core"
	"openregia/internal/model"
)

// clipRoutes: short videos for social media, cut from the recordings.
func (s *Server) clipRoutes() {
	const rec = station + "/broadcasts/{id}"
	const base = station + "/clips"

	s.handle("GET", rec+"/transcript", "station:podcasts", "what_is_said_in_a_recording", getTranscript)
	s.handle("POST", rec+"/transcript", "station:podcasts", "write_down_what_is_said_in_a_recording", makeTranscript)
	s.handle("GET", rec+"/edit", "station:podcasts", "the_edited_copy_of_a_recording", getEdit)
	s.handle("PUT", rec+"/edit", "station:podcasts", "take_pieces_out_of_a_recording", editRecording)
	s.handle("DELETE", rec+"/edit", "station:podcasts", "delete_the_edited_copy_of_a_recording", forgetEdit)
	s.handle("POST", rec+"/edit/episode", "station:podcasts", "put_the_edited_copy_in_the_episode", editedEpisode)
	s.handle("POST", rec+"/episode", "station:podcasts", "publish_a_recording_as_an_episode", recordingEpisode)
	s.handle("POST", rec+"/clips", "station:podcasts", "make_a_short_video", createClip)
	s.handle("GET", base, "station:podcasts", "the_short_videos", listClips)

	s.handle("GET", base+"/{id}/video", "station:podcasts", "watch_or_download_a_short_video", clipVideo)
	s.handle("DELETE", base+"/{id}", "station:podcasts", "delete_a_short_video", deleteClip)
}

func getTranscript(c *Ctx) error {
	l, err := liveSession(c)
	if err != nil {
		return err
	}
	t, now := c.App.TranscriptOf(l.ID)
	able, fast, precise := c.App.Hears()
	return c.JSON(map[string]any{"state": now, "transcript": t, "able": able, "fast": fast, "precise": precise, "prefer_precise": core.Precise(),
		"recording": map[string]any{"id": l.ID, "start": l.StartedAt, "end": l.EndedAt, "host": l.Who(), "here": l.RecordingPath != "", "clean": l.Sound() != l.RecordingPath}})
}

func makeTranscript(c *Ctx) error {
	l, err := liveSession(c)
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
}

func getEdit(c *Ctx) error {
	l, err := liveSession(c)
	if err != nil {
		return err
	}
	cuts := l.Cuts
	if cuts == nil {
		cuts = []audio.Cut{}
	}
	return c.JSON(map[string]any{"state": c.App.EditOf(l.ID), "cuts": cuts, "ready": l.EditedPath != "", "size": l.EditedSize, "length": l.EditedLength, "episode": l.EpisodeID, "clean": l.Sound() != l.RecordingPath})
}

func editedEpisode(c *Ctx) error {
	l, err := liveSession(c)
	if err != nil {
		return err
	}
	if l.RecordingPath == "" || l.EpisodeID == nil {
		return errNotFound
	}
	if err := c.App.ReplaceEpisode(c.Station, l); err != nil {
		return err
	}
	c.Audit("edit", "episode", *l.EpisodeID, cmp.Or(l.EditedPath, l.Sound()), nil)
	return c.OK()
}

// recordingEpisode publishes a recording in a podcast that is there, or in a new one.
func recordingEpisode(c *Ctx) error {
	l, err := liveSession(c)
	if err != nil {
		return err
	}
	var in struct {
		Podcast uint   `json:"podcast"`
		Name    string `json:"name"` // of the new one
		Title   string `json:"title"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if l.EndedAt == nil {
		return bad("wait_for_the_end_of_the_show")
	}
	if l.EpisodeID != nil && c.DB.Select("id").First(&model.Episode{}, *l.EpisodeID).Error == nil {
		return bad("this_recording_is_already_an_episode")
	}
	if in.Title = strings.TrimSpace(in.Title); in.Title == "" {
		return bad("give_the_episode_a_title")
	}
	p := model.Podcast{Title: strings.TrimSpace(in.Name)}
	if in.Podcast != 0 {
		if err := c.DB.Where("station_id = ? AND source = 'manual'", c.Station.ID).First(&p, in.Podcast).Error; err != nil {
			return err
		}
	} else if p.Title == "" {
		return bad("give_the_podcast_a_title")
	}
	e, err := c.App.RecordingEpisode(c.Station, l, &p, in.Title)
	if err != nil {
		return err
	}
	c.Audit("create", "episode", e.ID, e.Title, nil)
	return c.JSON(map[string]any{"podcast": p.ID, "episode": e.ID})
}

func editRecording(c *Ctx) error {
	l, err := liveSession(c)
	if err != nil {
		return err
	}
	var in struct {
		Cuts []audio.Cut `json:"cuts"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if in.Cuts = audio.TidyCuts(in.Cuts, 24*3600); len(in.Cuts) == 0 || len(in.Cuts) > 20_000 {
		return bad("choose_what_to_take_out")
	}
	if l.EndedAt == nil {
		return bad("wait_for_the_end_of_the_show")
	}
	if err := c.App.Edit(l, in.Cuts); err != nil {
		return err
	}
	c.Audit("edit", "recording", l.ID, l.RecordingPath, nil)
	return c.OK()
}

func forgetEdit(c *Ctx) error {
	l, err := liveSession(c)
	if err != nil {
		return err
	}
	if s := c.App.EditOf(l.ID).Status; s == "waiting" || s == "working" {
		return bad("wait_until_the_file_is_ready")
	}
	if err := c.App.ForgetEdit(c.Station, l); err != nil {
		return err
	}
	c.Audit("delete", "recording", l.ID, l.RecordingPath, nil)
	return c.OK()
}

func createClip(c *Ctx) error {
	l, err := liveSession(c)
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
}

func listClips(c *Ctx) error {
	q := c.DB.Where("station_id = ?", c.Station.ID)
	if id := c.QInt("recording", 0, 1<<30); id > 0 {
		q = q.Where("session_id = ?", id)
	}
	out := []model.Clip{}
	q.Order("id DESC").Limit(200).Find(&out)
	return c.JSON(out)
}

func findClip(c *Ctx) (*model.Clip, error) {
	return own[model.Clip](c)
}

func clipVideo(c *Ctx) error {
	m, err := findClip(c)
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
}

func deleteClip(c *Ctx) error {
	m, err := findClip(c)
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
}
