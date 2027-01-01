package api

import (
	"net/http"
	"os"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/model"
)

// practiceRoutes: the studio where nobody hears you. None of these can reach what is on air.
func (s *Server) practiceRoutes() {
	const base = station + "/practice"

	s.handle("GET", base, "station:practice", "practices_in_the_studio", listPractices)
	s.handle("POST", base, "station:practice", "hand_in_a_practice", addPractice)
	s.handle("POST", base+"/upload", "station:practice", "upload_the_recording_of_a_practice", uploadPractice)
	s.handle("GET", base+"/{id}", "station:practice", "what_was_found_in_a_practice", showPractice)
	s.handle("GET", base+"/{id}/audio", "station:practice", "hear_a_practice_again", practiceAudio)
	s.handle("PUT", base+"/{id}", "station:streamers", "write_a_note_on_a_practice", notePractice)
	s.handle("DELETE", base+"/{id}", "station:practice", "delete_a_practice", deletePractice)
}

const practiceSize = 300 << 20

// teaches tells who hears the practices of the others: who manages the DJs.
func (c *Ctx) teaches() bool { return core.CanStation(c.User, c.Station.ID, "streamers") }

// practice finds one that this person may hear. For anybody else it does not exist.
func (c *Ctx) practice() (*model.Practice, error) {
	var p model.Practice
	if c.DB.Where("station_id = ?", c.Station.ID).First(&p, c.ID("id")).Error != nil || p.UserID != c.User.ID && !c.teaches() {
		return nil, errNotFound
	}
	return &p, nil
}

func listPractices(c *Ctx) error {
	q := c.DB.Where("station_id = ?", c.Station.ID)
	if !c.teaches() {
		q = q.Where("user_id = ?", c.User.ID)
	}
	rows := []model.Practice{}
	if err := q.Order("id DESC").Limit(300).Find(&rows).Error; err != nil {
		return err
	}
	for i := range rows { // the pictures and the tracks come with each one
		rows[i].Tracks = nil
		if r := rows[i].Report; r != nil {
			r.Voices, r.Music = nil, nil
		}
	}
	return c.JSON(map[string]any{"rows": rows, "teaches": c.teaches(), "days": core.PracticeDays})
}

func uploadPractice(c *Ctx) error {
	if c.QInt("total", 0, practiceSize+1) > practiceSize {
		return bad("upload_interrupted_or_file_too_large")
	}
	p, err := receiveChunk(c)
	if err != nil {
		return err
	}
	return c.JSON(map[string]any{"done": p != "", "file": c.Q("id")})
}

func addPractice(c *Ctx) error {
	var in struct {
		Sound, Voice string
		Tracks       []model.PracticeTrack
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !uploadID.MatchString(in.Sound) || !uploadID.MatchString(in.Voice) || in.Sound == in.Voice || len(in.Tracks) > 1000 {
		return bad("invalid_upload")
	}
	sound, voice := c.App.Path("uploads", itoa(c.User.ID)+"-"+in.Sound), c.App.Path("uploads", itoa(c.User.ID)+"-"+in.Voice)
	defer os.Remove(sound)
	defer os.Remove(voice)
	var n int64
	if c.DB.Model(&model.Practice{}).Where("station_id = ? AND user_id = ?", c.Station.ID, c.User.ID).Count(&n); n >= core.PracticeKept {
		return bad("you_have_n_practices_delete_some", "n", itoa(core.PracticeKept))
	}
	tracks := []model.PracticeTrack{}
	for _, t := range in.Tracks {
		if t.From >= 0 && t.To > t.From && t.At >= 0 {
			t.Title, t.Artist = clip(t.Title, 200), clip(t.Artist, 200)
			tracks = append(tracks, t)
		}
	}
	name := c.User.Name
	if name == "" {
		name = c.User.Email
	}
	p := &model.Practice{StationID: c.Station.ID, UserID: c.User.ID, Name: name, Tracks: tracks, CreatedAt: time.Now()}
	if err := c.App.AddPractice(p, sound, voice); err != nil {
		return err
	}
	return c.JSON(p)
}

func showPractice(c *Ctx) error {
	p, err := c.practice()
	if err != nil {
		return err
	}
	return c.JSON(p)
}

func practiceAudio(c *Ctx) error {
	p, err := c.practice()
	if err != nil {
		return err
	}
	c.W.Header().Set("Cache-Control", "private, no-store")
	c.W.Header().Set("Content-Type", "audio/mpeg")
	http.ServeFile(c.W, c.R, c.App.PracticePath(p.ID))
	return nil
}

func notePractice(c *Ctx) error {
	p, err := c.practice()
	if err != nil {
		return err
	}
	var in struct{ Note string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	p.Note, p.NoteBy = core.Clip(core.Clean(strings.TrimSpace(in.Note)), 2000), c.User.Name
	if p.Note == "" {
		p.NoteBy = ""
	}
	if err := c.DB.Model(p).Select("Note", "NoteBy").Updates(p).Error; err != nil {
		return err
	}
	c.App.Bus.Publish(c.Station.ID, "practice", map[string]uint{"id": p.ID}, false)
	return c.JSON(p)
}

func deletePractice(c *Ctx) error {
	p, err := c.practice()
	if err != nil {
		return err
	}
	c.App.DropPractice(p)
	c.Audit("delete", "practice", p.ID, p.Name, nil)
	return c.OK()
}
