package api

import (
	"bytes"
	"cmp"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// reelRoutes: the editing desk. Who looks after the music or the podcasts works at it, and each one sends the finished piece where
// they already can put things.
func (s *Server) reelRoutes() {
	const base = station + "/reels"
	on := func(method, path, title string, f func(*Ctx) error) {
		s.handle(method, path, "station:view", title, func(c *Ctx) error {
			if !core.CanStation(c.User, c.Station.ID, "media") && !core.CanStation(c.User, c.Station.ID, "podcasts") {
				return errDenied
			}
			return f(c)
		})
	}
	on("GET", base, "pieces_of_the_editing_desk", func(c *Ctx) error {
		l := []model.Reel{}
		if err := c.DB.Where("station_id = ?", c.Station.ID).Order("updated_at DESC, id DESC").Limit(300).Find(&l).Error; err != nil {
			return err
		}
		type row struct {
			*model.Reel
			Tracks int     `json:"tracks"`
			Clips  int     `json:"clips"`
			Long   float64 `json:"long"` // as it is on the desk now
		}
		out := make([]row, len(l))
		for i := range l {
			out[i] = row{Reel: &l[i], Tracks: len(l[i].Tracks), Long: core.ReelLength(&l[i])}
			for _, t := range l[i].Tracks {
				out[i].Clips += len(t.Clips)
			}
		}
		return c.JSON(out)
	})
	on("POST", base, "begin_a_piece_at_the_editing_desk", func(c *Ctx) error {
		r := model.Reel{StationID: c.Station.ID, By: c.User.Name, Tracks: []model.ReelTrack{}, CreatedAt: time.Now(), UpdatedAt: time.Now()}
		if err := readReel(c, &r); err != nil {
			return err
		}
		if err := c.DB.Create(&r).Error; err != nil {
			return err
		}
		c.Audit("create", "reel", r.ID, r.Title, nil)
		return c.JSON(r)
	})
	on("GET", base+"/recordings", "recordings_to_put_on_the_desk", func(c *Ctx) error {
		if !hearsRecordings(c) {
			return errDenied
		}
		var l []model.LiveSession
		if err := c.DB.Preload("Streamer").Where("station_id = ? AND recording_path <> '' AND ended_at IS NOT NULL", c.Station.ID).Order("started_at DESC").Limit(200).Find(&l).Error; err != nil {
			return err
		}
		type row struct {
			ID   uint      `json:"id"`
			Host string    `json:"host"`
			At   time.Time `json:"at"`
			Long float64   `json:"long"`
		}
		out := make([]row, len(l))
		for i, x := range l {
			out[i] = row{x.ID, x.Host, x.StartedAt, x.EndedAt.Sub(x.StartedAt).Seconds()}
			if x.Streamer != nil {
				out[i].Host = x.Streamer.Name()
			}
		}
		return c.JSON(out)
	})
	one := func(method, path, title string, f func(*Ctx, *model.Reel) error) {
		on(method, base+"/{id}"+path, title, func(c *Ctx) error {
			r, err := own[model.Reel](c)
			if err != nil {
				return err
			}
			return f(c, r)
		})
	}
	one("GET", "", i18n.Note("a_piece_of_the_editing_desk"), func(c *Ctx, r *model.Reel) error { return c.JSON(seeReel(c, r)) })
	one("PUT", "", i18n.Note("change_a_piece_of_the_editing_desk"), func(c *Ctx, r *model.Reel) error {
		if err := readReel(c, r); err != nil {
			return err
		}
		was := r.Rev
		r.Rev, r.Changed, r.UpdatedAt = was+1, r.Changed || r.State != "", time.Now()
		q := c.DB.Model(&model.Reel{}).Where("id = ? AND rev = ?", r.ID, was).Select("Title", "Tracks", "Rev", "Changed", "UpdatedAt").Updates(r)
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected == 0 {
			return errOldReel
		}
		return c.JSON(seeReel(c, r))
	})
	one("DELETE", "", i18n.Note("delete_a_piece_of_the_editing_desk"), func(c *Ctx, r *model.Reel) error {
		if err := c.App.DropReel(r); err != nil {
			return err
		}
		c.Audit("delete", "reel", r.ID, r.Title, nil)
		return c.OK()
	})
	one("POST", "/copy", i18n.Note("copy_a_piece_of_the_editing_desk"), func(c *Ctx, r *model.Reel) error {
		var in struct{ Title string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		n, err := c.App.CopyReel(r, cmp.Or(clip(strings.TrimSpace(in.Title), 120), r.Title), c.User.Name)
		if err != nil {
			return err
		}
		c.Audit("create", "reel", n.ID, n.Title, nil)
		return c.JSON(n)
	})
	one("POST", "/sounds/{key}", i18n.Note("a_sound_for_the_editing_desk_in_parts"), func(c *Ctx, r *model.Reel) error {
		key := c.R.PathValue("key")
		if !pieceKey.MatchString(key) {
			return bad("invalid_upload")
		}
		tmp, err := receiveChunk(c)
		if err != nil {
			return err
		}
		if tmp == "" {
			return c.JSON(map[string]any{"done": false})
		}
		defer os.Remove(tmp)
		long, err := c.App.AddReelSound(r, key, tmp, c.Q("voice") == "1")
		if err != nil {
			return &Error{400, err, ""}
		}
		return c.JSON(map[string]any{"done": true, "length": long})
	})
	one("POST", "/effects/{sound}", i18n.Note("an_effect_of_the_box_for_the_editing_desk"), func(c *Ctx, r *model.Reel) error {
		key := c.Q("key")
		if !pieceKey.MatchString(key) {
			return bad("invalid_upload")
		}
		src, err := c.App.BoxFile(c.R.Context(), c.R.PathValue("sound"))
		if err != nil {
			return &Error{404, err, ""}
		}
		long, err := c.App.AddReelSound(r, key, src, false)
		if err != nil {
			return &Error{400, err, ""}
		}
		return c.JSON(map[string]any{"length": long})
	})
	one("GET", "/look", i18n.Note("the_wave_of_a_sound"), func(c *Ctx, r *model.Reel) error {
		x, err := reelSource(c)
		if err != nil {
			return err
		}
		l, err := c.App.LookAtReel(c.R.Context(), c.Station, r.ID, x)
		if err != nil {
			return &Error{404, i18n.Err("the_sound_cant_be_read"), ""}
		}
		c.W.Header().Set("Cache-Control", "private, max-age=600")
		return c.JSON(l)
	})
	one("GET", "/cut", i18n.Note("some_seconds_of_a_sound"), func(c *Ctx, r *model.Reel) error {
		x, err := reelSource(c)
		if err != nil {
			return err
		}
		from, _ := strconv.ParseFloat(c.Q("from"), 64)
		long, _ := strconv.ParseFloat(c.Q("long"), 64)
		if !(from >= 0 && from < 86400 && long > 0 && long <= 30) {
			return bad("invalid_upload")
		}
		opus := c.Q("as") == "opus"
		var b bytes.Buffer // some seconds: a mistake in the middle can still be told
		if err := c.App.CutReel(c.R.Context(), &b, c.Station, r.ID, x, from, long, opus); err != nil {
			return &Error{404, i18n.Err("the_sound_cant_be_read"), ""}
		}
		c.W.Header().Set("Content-Type", map[bool]string{true: "audio/ogg", false: "audio/flac"}[opus])
		c.W.Header().Set("Cache-Control", "private, max-age=3600")
		_, err = c.W.Write(b.Bytes())
		return err
	})
	one("POST", "/make", i18n.Note("finish_a_piece_of_the_editing_desk"), func(c *Ctx, r *model.Reel) error {
		var in struct {
			Goal    string
			Podcast uint
			Episode *uint // whose sound it takes the place of: nil for a new one
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		if !oneOf(in.Goal, "library", "episode") {
			return errNotFound
		}
		if !core.CanStation(c.User, c.Station.ID, map[string]string{"library": "media", "episode": "podcasts"}[in.Goal]) {
			return errDenied
		}
		if r.State == "waiting" || r.State == "making" {
			return &Error{409, i18n.Err("it_is_already_being_made"), ""}
		}
		r.Goal = in.Goal
		if in.Goal == "episode" {
			var n int64
			if c.DB.Model(&model.Podcast{}).Where("id = ? AND station_id = ? AND source = 'manual'", in.Podcast, c.Station.ID).Count(&n); n == 0 {
				return bad("choose_a_podcast")
			}
			if in.Episode != nil {
				if c.DB.Model(&model.Episode{}).Where("id = ? AND podcast_id = ?", *in.Episode, in.Podcast).Count(&n); n == 0 {
					return errNotFound
				}
			}
			r.PodcastID, r.EpisodeID = &in.Podcast, in.Episode
		}
		if err := c.App.MakeReel(r); err != nil {
			return &Error{400, err, ""}
		}
		c.Audit("update", "reel", r.ID, r.Title, map[string]any{"goal": r.Goal})
		return c.JSON(seeReel(c, r))
	})
}

var errOldReel = &Error{409, i18n.Err("somebody_else_changed_this_piece"), "old"}

// seeReel is a piece with what came out of it, if it is still there.
func seeReel(c *Ctx, r *model.Reel) any {
	out := struct {
		*model.Reel
		Path    string `json:"path"`    // in the library
		Episode string `json:"episode"` // its title
		Draft   bool   `json:"draft"`
		Music   bool   `json:"music"` // there may be rights on it
	}{Reel: r, Music: r.Music()}
	if r.MediaID != nil {
		var m model.Media
		if c.DB.Select("id", "path").Where("storage_id = ?", c.Station.MediaStorageID).Limit(1).Find(&m, *r.MediaID).RowsAffected == 0 {
			r.MediaID = nil
		}
		out.Path = m.Path
	}
	if r.EpisodeID != nil {
		var e model.Episode
		if c.DB.Select("id", "title", "publish_at").Where("podcast_id = ?", r.PodcastID).Limit(1).Find(&e, *r.EpisodeID).RowsAffected == 0 {
			r.EpisodeID = nil
		}
		out.Episode, out.Draft = e.Title, e.PublishAt != nil && e.PublishAt.Year() >= 9999
	}
	if r.State == "ready" && (r.Goal == "library" && r.MediaID == nil || r.Goal == "episode" && r.EpisodeID == nil) {
		r.State = "" // somebody deleted it
	}
	return out
}

// reelSource reads which sound a page asks for.
func reelSource(c *Ctx) (*model.ReelClip, error) {
	id := func(k string) uint { n, _ := strconv.ParseUint(c.Q(k), 10, 32); return uint(n) }
	x := &model.ReelClip{MediaID: id("media"), Recording: id("recording"), Sound: c.Q("sound")}
	if x.MediaID == 0 && x.Recording == 0 && !pieceKey.MatchString(x.Sound) {
		return nil, errNotFound
	}
	if x.Recording != 0 && !hearsRecordings(c) {
		return nil, errDenied
	}
	return x, nil
}

func hearsRecordings(c *Ctx) bool {
	return core.CanStation(c.User, c.Station.ID, "podcasts") || core.CanStation(c.User, c.Station.ID, "streamers")
}

// readReel takes the title and the tracks. What it says about the files is checked when they are read.
func readReel(c *Ctx, r *model.Reel) error {
	var in struct {
		Title  *string
		Rev    *int
		Tracks []model.ReelTrack
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if in.Rev != nil && *in.Rev != r.Rev {
		return errOldReel
	}
	if in.Title != nil {
		r.Title = clip(strings.TrimSpace(*in.Title), 120)
	}
	if r.Title == "" {
		return bad("give_the_piece_a_name")
	}
	if in.Tracks == nil {
		return nil
	}
	if len(in.Tracks) > core.ReelTracks {
		return bad("n_tracks_at_most", "n", core.ReelTracks)
	}
	had := map[uint]bool{} // the recordings that were already there: who cannot hear them can still work on the rest
	for _, t := range r.Tracks {
		for _, x := range t.Clips {
			had[x.Recording] = true
		}
	}
	seen, clips := map[string]bool{}, 0
	fresh := func(key string) bool { ok := pieceKey.MatchString(key) && !seen[key]; seen[key] = true; return ok }
	sec := func(v, most float64) float64 { return float64(int64(clamp(v, 0, most)*1000+0.5)) / 1000 }
	for i := range in.Tracks {
		t := &in.Tracks[i]
		if !fresh(t.Key) || !oneOf(t.Kind, "voice", "music", "effects") {
			return bad("invalid_upload")
		}
		t.Name, t.Gain = clip(t.Name, 60), clamp(t.Gain, -40, 20)
		if clips += len(t.Clips); clips > core.ReelClips {
			return bad("too_many_items")
		}
		for j := range t.Clips {
			x := &t.Clips[j]
			if !fresh(x.Key) {
				return bad("invalid_upload")
			}
			if x.Recording != 0 && !had[x.Recording] && !hearsRecordings(c) {
				return errDenied
			}
			if x.MediaID != 0 {
				x.Recording, x.Sound = 0, ""
			} else if x.Recording != 0 {
				x.Sound = ""
			} else if !pieceKey.MatchString(x.Sound) {
				return bad("invalid_upload")
			}
			x.Title = clip(x.Title, 200)
			x.At, x.From, x.Length = sec(x.At, core.ReelLong), sec(x.From, 86400), sec(x.Length, core.ReelLong)
			x.Level, x.Gain = clamp(x.Level, -40, 30), clamp(x.Gain, -40, 20)
			x.In, x.Out = sec(x.In, x.Length), sec(x.Out, x.Length)
			if len(x.Line) > 500 {
				return bad("too_many_items")
			}
			for k := range x.Line {
				x.Line[k].T, x.Line[k].V = sec(x.Line[k].T, 86400), clamp(x.Line[k].V, 0, 2)
			}
			slices.SortStableFunc(x.Line, func(a, b model.ReelPoint) int { return cmp.Compare(a.T, b.T) })
			x.Line = slices.CompactFunc(x.Line, func(a, b model.ReelPoint) bool { return a.T == b.T }) // two volumes at the same moment
		}
		if t.Clips == nil {
			t.Clips = []model.ReelClip{}
		}
	}
	r.Tracks = in.Tracks
	return nil
}
