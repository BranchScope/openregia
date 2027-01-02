package api

import (
	"crypto/rand"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// preparedRoutes: the shows recorded in pieces. Who uses the Studio makes them; who looks after the schedule chooses when they go on air.
func (s *Server) preparedRoutes() {
	const base = station + "/prepared"
	s.handle("GET", base, "station:studio", "shows_recorded_in_pieces", func(c *Ctx) error {
		l := []model.PreparedShow{}
		if err := c.DB.Where("station_id = ?", c.Station.ID).Order("id DESC").Limit(300).Find(&l).Error; err != nil {
			return err
		}
		return c.JSON(l)
	})
	s.handle("POST", base, "station:studio", "begin_a_show_in_pieces", func(c *Ctx) error {
		p := model.PreparedShow{StationID: c.Station.ID, By: c.User.Name, Pieces: []model.ShowPiece{}, CreatedAt: time.Now()}
		if _, err := readPrepared(c, &p); err != nil {
			return err
		}
		if err := c.DB.Create(&p).Error; err != nil {
			return err
		}
		c.Audit("create", "prepared_show", p.ID, p.Title, nil)
		return c.JSON(p)
	})
	one := func(method, path, title string, f func(*Ctx, *model.PreparedShow) error) {
		s.handle(method, base+"/{id}"+path, "station:studio", title, func(c *Ctx) error {
			p, err := own[model.PreparedShow](c)
			if err != nil {
				return err
			}
			return f(c, p)
		})
	}
	one("GET", "", i18n.Note("a_show_in_pieces"), func(c *Ctx, p *model.PreparedShow) error {
		if p.State == "ready" { // somebody may have deleted the file from the music
			var n int64
			if c.DB.Model(&model.Media{}).Where("id = ?", p.MediaID).Count(&n); n == 0 {
				p.State, p.Length, p.MediaID, p.AirAt = "", 0, nil, nil
				c.DB.Model(p).Select("State", "Length", "MediaID", "AirAt").Updates(p)
			}
		}
		b := c.Station.Broadcast
		cross := 0.0
		if b.CrossfadeType != "none" {
			cross = b.CrossfadeSeconds
		}
		return c.JSON(struct {
			*model.PreparedShow
			Cross float64 `json:"cross"`
		}{p, cross})
	})
	one("PUT", "", i18n.Note("change_a_show_in_pieces"), func(c *Ctx, p *model.PreparedShow) error {
		on, err := readPrepared(c, p)
		if err != nil {
			return err
		}
		p.Changed = p.State != ""
		q, set := c.DB.Model(p), []string{"Title", "Changed"} // the rest may be changing now
		if on != p.Rev {
			q, set = q.Where("COALESCE(rev, '') = ?", on), append(set, "Pieces", "Rev")
		}
		if r := q.Select(set).Updates(p); r.Error != nil {
			return r.Error
		} else if r.RowsAffected == 0 {
			return &Error{409, i18n.Err("this_show_was_changed_on_another_page"), "changed"}
		}
		return c.JSON(p)
	})
	one("DELETE", "", i18n.Note("delete_a_show_in_pieces"), func(c *Ctx, p *model.PreparedShow) error {
		if err := c.App.DropShow(p); err != nil {
			return err
		}
		c.Audit("delete", "prepared_show", p.ID, p.Title, nil)
		return c.OK()
	})
	one("POST", "/voice/{key}", i18n.Note("a_voice_for_a_show_in_pieces"), func(c *Ctx, p *model.PreparedShow) error {
		key := c.R.PathValue("key")
		if !pieceKey.MatchString(key) {
			return bad("invalid_upload")
		}
		tmp, err := saveTemp(c, 200<<20)
		if err != nil {
			return err
		}
		defer os.Remove(tmp)
		x, err := c.App.AddTalk(p, key, tmp)
		if err != nil {
			return &Error{400, err, ""}
		}
		return c.JSON(x)
	})
	one("GET", "/voice/{key}", i18n.Note("hear_a_voice_of_a_show_in_pieces"), func(c *Ctx, p *model.PreparedShow) error {
		key := c.R.PathValue("key")
		if !pieceKey.MatchString(key) {
			return errNotFound
		}
		c.W.Header().Set("Content-Type", "audio/flac")
		c.W.Header().Set("Cache-Control", "private, max-age=3600")
		http.ServeFile(c.W, c.R, c.App.TalkFile(p.ID, key))
		return nil
	})
	one("POST", "/make", i18n.Note("put_a_show_together_and_on_air"), func(c *Ctx, p *model.PreparedShow) error {
		var in struct {
			AirAt *time.Time `json:"air_at"` // nil: it is only put together
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		if in.AirAt != nil || p.AirAt != nil {
			if !core.CanStation(c.User, c.Station.ID, "playlists") {
				return errDenied
			}
		}
		if in.AirAt != nil && in.AirAt.Before(time.Now().Add(time.Minute)) {
			return bad("choose_a_moment_that_is_still_to_come")
		}
		if len(p.Pieces) == 0 {
			return bad("put_something_in_the_show")
		}
		p.AirAt = in.AirAt
		if p.State == "ready" && !p.Changed {
			if err := c.DB.Model(p).Select("AirAt", "Error").Updates(map[string]any{"air_at": p.AirAt, "error": ""}).Error; err != nil {
				return err
			}
			if err := c.App.AirShow(p); err != nil {
				return err
			}
		} else if err := c.App.MakeShow(p); err != nil {
			return err
		}
		c.Audit("update", "prepared_show", p.ID, p.Title, map[string]any{"air_at": p.AirAt})
		return c.JSON(p)
	})
}

var pieceKey = regexp.MustCompile(`^[a-z0-9]{12,40}$`)

// readPrepared takes the title and the pieces. What is known of a track is read from the music. It returns the revision the new
// pieces were made from: without pieces, or without saying which, it is the one that is there.
func readPrepared(c *Ctx, p *model.PreparedShow) (on string, err error) {
	on = p.Rev
	var in struct {
		Title  *string
		Pieces []model.ShowPiece
		On     *string
	}
	if err := c.Bind(&in); err != nil {
		return on, err
	}
	if in.Title != nil {
		p.Title = clip(*in.Title, 120)
	}
	if strings.TrimSpace(p.Title) == "" {
		return on, bad("give_the_show_a_name")
	}
	if in.Pieces == nil {
		return on, nil
	}
	if len(in.Pieces) > core.PreparedMost {
		return on, bad("too_many_items")
	}
	var ids []uint
	for _, x := range in.Pieces {
		ids = append(ids, x.MediaID)
	}
	var l []model.Media
	c.DB.Where("storage_id = ? AND id IN ?", c.Station.MediaStorageID, ids).Find(&l)
	known := map[uint]*model.Media{}
	for i := range l {
		known[l[i].ID] = &l[i]
	}
	seen := map[string]bool{}
	for i := range in.Pieces {
		x := &in.Pieces[i]
		if !pieceKey.MatchString(x.Key) || seen[x.Key] {
			return on, bad("invalid_upload")
		}
		seen[x.Key] = true
		if x.Talk() {
			*x = model.ShowPiece{Key: x.Key, Length: clamp(x.Length, 0, core.TalkMost.Seconds()), From: clamp(x.From, 0, core.TalkMost.Seconds()), Gain: clamp(x.Gain, -40, 30), Over: clamp(x.Over, 0, 30), Under: clamp(x.Under, 0, 30)}
		} else if m := known[x.MediaID]; m != nil {
			*x = model.ShowPiece{Key: x.Key, MediaID: m.ID, Title: m.Title, Artist: m.Artist}
			x.From, x.Length, x.Gain = c.App.Engine(c.Station.ID).Heard(m)
		} else {
			*x = model.ShowPiece{Key: x.Key, MediaID: x.MediaID, Title: clip(x.Title, 200), Artist: clip(x.Artist, 200), Length: clamp(x.Length, 0, 36000)} // deleted from the music: the page says so when it is put together
		}
	}
	if in.On != nil {
		on = *in.On
	}
	p.Pieces, p.Rev = in.Pieces, rand.Text()
	return on, nil
}
