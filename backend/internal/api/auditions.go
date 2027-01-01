package api

import (
	"cmp"
	"math"
	"net/http"
	"slices"
	"time"

	"gorm.io/gorm"

	"openregia/internal/core"
	"openregia/internal/model"
)

func (s *Server) auditionRoutes() {
	register(s, auditions)
	s.handle("POST", station+"/auditions/{id}/decide", "station:playlists", "decide_about_a_track_of_the_listening_test", decideAudition)
	s.handle("GET", station+"/auditions/{id}/clip", "station:view", "the_passage_of_a_listening_test", func(c *Ctx) error {
		x, err := auditions.find(c)
		if err != nil {
			return err
		}
		return passage(c, x)
	})
}

// publicAuditions: what people can hear and do. The passages have names that nobody can guess, and there is nothing but them.
func (s *Server) publicAuditions(pub func(method, sub, summary string, open bool, fn Handler)) {
	pub("GET", "/auditions/{clip}", "ten_seconds_of_a_track_of_the_listening_test", false, func(c *Ctx) error {
		var x model.Audition
		if !c.Station.Audition.Enabled || c.DB.Where("station_id = ? AND open AND clip = ?", c.Station.ID, c.R.PathValue("clip")).Limit(1).Find(&x).RowsAffected == 0 {
			return errNotFound
		}
		if !s.limit.Allow("passage:"+c.Net(), 300, time.Hour) {
			return errSlow
		}
		return passage(c, &x)
	})
	pub("POST", "/auditions/{id}/vote", "say_whether_you_like_a_track_of_the_listening_test", false, func(c *Ctx) error {
		var in struct{ Likes *bool }
		if err := c.Bind(&in); err != nil {
			return err
		}
		if in.Likes == nil {
			return bad("invalid_data")
		}
		if !s.limit.Allow("audition:"+c.Net(), 60, time.Hour) {
			return errSlow
		}
		if err := c.App.Engine(c.Station.ID).VoteAudition(c.ID("id"), c.IPHash(), *in.Likes); err != nil {
			return &Error{400, err, ""}
		}
		return c.OK()
	})
}

func passage(c *Ctx, x *model.Audition) error {
	file, err := c.App.AuditionClip(c.R.Context(), x)
	if err != nil {
		return err
	}
	c.W.Header().Set("Content-Type", "audio/mpeg")
	c.W.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeFile(c.W, c.R, file)
	return nil
}

var auditions = resource[model.Audition]{
	path: "auditions", perm: "playlists", class: "listening_test", name: func(x *model.Audition) string {
		if x.Media != nil {
			return cmp.Or(x.Media.Title, x.Media.Path)
		}
		return ""
	},
	query:    func(_ *Ctx, q *gorm.DB) *gorm.DB { return q.Preload("Media") },
	defaults: func(c *Ctx, x *model.Audition) { x.Open, x.CreatedAt, x.Start = true, time.Now(), -1 },
	check: func(c *Ctx, old, x *model.Audition) error {
		if old != nil { // only the passage changes, and whether people can vote
			start, open := x.Start, x.Open
			*x = *old
			x.Start, x.Open = start, open
		} else {
			x.Open, x.Choice, x.Yes, x.No, x.ClosedAt = true, "", 0, 0, nil
		}
		var m model.Media
		if c.DB.Where("storage_id = ?", c.Station.MediaStorageID).First(&m, x.MediaID).Error != nil || core.IsVoice(m.Path) {
			return bad("choose_a_track_from_your_music")
		}
		if m.Length < core.AuditionSeconds+5 {
			return bad("this_track_is_too_short_for_the_test")
		}
		x.Media = &m
		if math.IsNaN(x.Start) || x.Start < 0 {
			x.Start = c.App.PassageOf(c.R.Context(), &m)
		}
		x.Sought = true
		x.Start = clamp(x.Start, 0, m.Length-core.AuditionSeconds)
		if x.Open && (old == nil || !old.Open) {
			var l []model.Audition
			if err := c.DB.Where("station_id = ? AND open AND id <> ?", c.Station.ID, x.ID).Find(&l).Error; err != nil {
				return err
			}
			if slices.ContainsFunc(l, func(o model.Audition) bool { return o.MediaID == x.MediaID }) {
				return bad("this_track_is_in_the_test_already")
			}
			if len(l) >= core.MaxAuditions {
				return bad("the_test_has_n_tracks_already", "n", core.MaxAuditions)
			}
			x.Choice, x.ClosedAt = "", nil
			x.Yes, x.No = 0, 0 // counted again from the single votes, if they are still there
		}
		if old != nil && old.Open && !x.Open {
			c.App.CountAuditions([]*model.Audition{x})
			now := time.Now()
			x.ClosedAt = &now
		}
		if old == nil || old.Start != x.Start {
			x.Clip = core.Token(12)
			if _, err := c.App.AuditionClip(c.R.Context(), x); err != nil {
				return &Error{400, err, ""}
			}
		}
		return nil
	},
	after: func(c *Ctx, old, x *model.Audition) { // as long as it is here it plays only where the station puts it: see dropJingles
		if x == nil {
			c.App.Relink([]uint{old.MediaID})
		} else if old == nil {
			c.App.DropJingles(c.Station.ID)
		}
		c.App.Engine(c.Station.ID).MarkDirty()
	},
	show: func(c *Ctx, l []*model.Audition) {
		c.App.CountAuditions(l)
		ids := []uint{0}
		for _, x := range l {
			ids = append(ids, x.MediaID)
		}
		var ms []model.Media
		c.DB.Select("id", "title", "path", "artist", "length", "unique_id", "art_at").Where("id IN ?", ids).Find(&ms)
		in := playlistsOf(c, ids)
		for _, x := range l {
			if i := slices.IndexFunc(ms, func(m model.Media) bool { return m.ID == x.MediaID }); i >= 0 {
				m := ms[i]
				x.Track = &model.AuditionTrack{Title: cmp.Or(m.Title, m.Path), Artist: m.Artist, Length: m.Length, UniqueID: m.UniqueID, ArtAt: m.ArtAt, Playlists: in[m.ID]}
			}
		}
	},
}

// decideAudition ends the test of a track: into a playlist, or out.
func decideAudition(c *Ctx) error {
	x, err := auditions.find(c)
	if err != nil {
		return err
	}
	var in struct {
		In         bool
		PlaylistID uint `json:"playlist_id"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	was, choice := toMap(x), "out"
	if in.In {
		p, err := c.playlist(in.PlaylistID)
		if err != nil {
			return bad("choose_a_playlist")
		}
		if p.Source != model.SourceSongs || p.Smart.Enabled {
			return bad("choose_a_playlist_with_songs")
		}
		c.App.AddToPlaylist(p.ID, []uint{x.MediaID}, false)
		c.App.Engine(c.Station.ID).MarkDirty()
		choice = "in"
	}
	if err := c.App.CloseAudition(x, choice); err != nil {
		return err
	}
	c.Audit("update", auditions.class, x.ID, auditions.name(x), diff(was, toMap(x)))
	return auditions.answer(c, x)
}
