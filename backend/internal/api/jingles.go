package api

import (
	"context"
	"math"
	"net/http"
	"strings"
	"time"

	"openregia/internal/audio"
	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

const maxJingles = 200

func (s *Server) jingleRoutes() {
	register(s, jingles)
	s.handle("GET", station+"/jingles/state", "station:view", "the_tagline_and_the_jingles_being_made", jinglesState)
	s.handle("POST", station+"/jingles/listen", "station:media", "hear_a_jingle_before_saving_it", hearJingle)
	s.handle("POST", station+"/jingles/again", "station:media", "make_the_jingles_again", remakeJingles)
}

// jingles: to save one is to make it.
var jingles = resource[model.Jingle]{
	path: "jingles", perm: "media", class: "jingle", name: func(j *model.Jingle) string { return j.Name },
	defaults: func(c *Ctx, j *model.Jingle) { j.Speed = 1 },
	check: func(c *Ctx, old, j *model.Jingle) error {
		if j.Name = clip(strings.TrimSpace(j.Name), 80); j.Name == "" {
			return bad("give_the_jingle_a_name")
		}
		if err := checkJingle(j); err != nil {
			return err
		}
		if old != nil {
			j.MediaID = old.MediaID // the track is ours to choose
		} else {
			j.MediaID = nil
			var n int64
			if c.DB.Model(&model.Jingle{}).Where("station_id = ?", c.Station.ID).Count(&n); n >= maxJingles {
				return bad("there_are_already_n_jingles", "n", maxJingles)
			}
		}
		if core.MakingOf(c.Station.ID).Going {
			return bad("the_jingles_are_already_being_made")
		}
		ctx, cancel := voiceTime(c)
		defer cancel()
		return c.App.MakeJingle(ctx, j)
	},
	after: func(c *Ctx, old, j *model.Jingle) {
		if j != nil {
			core.ForgetFailed(j)
			return
		}
		core.ForgetFailed(old)
		var m model.Media // the sound goes with it, to the bin
		if old.MediaID != nil && c.DB.Where("storage_id = ?", c.Station.MediaStorageID).Limit(1).Find(&m, *old.MediaID).RowsAffected > 0 {
			_ = c.App.DeletePath(m.StorageID, m.Path)
		}
	},
	show: func(c *Ctx, l []*model.Jingle) {
		c.App.Engine(c.Station.ID).LookAt(l)
		ids := []uint{0}
		for _, j := range l {
			if j.MediaID != nil {
				ids = append(ids, *j.MediaID)
			}
		}
		tracks := map[uint]*model.JingleTrack{}
		var ms []model.Media
		c.DB.Select("id", "title", "path", "length", "mtime").Where("id IN ?", ids).Find(&ms)
		for _, m := range ms {
			tracks[m.ID] = &model.JingleTrack{Title: m.Title, Path: m.Path, Length: m.Length, Mtime: m.Mtime, Playlists: []model.PlaylistRef{}}
		}
		for id, l := range playlistsOf(c, ids) {
			if t := tracks[id]; t != nil {
				t.Playlists = l
			}
		}
		var pads []uint
		c.DB.Model(&model.Pad{}).Where("station_id = ? AND media_id IN ?", c.Station.ID, ids).Pluck("media_id", &pads)
		for _, id := range pads {
			if t := tracks[id]; t != nil {
				t.Pads++
			}
		}
		for _, j := range l {
			if j.MediaID != nil {
				j.Track = tracks[*j.MediaID]
			}
		}
	},
}

// voiceTime is how long a voice can take: the first time it has to be downloaded.
func voiceTime(c *Ctx) (context.Context, context.CancelFunc) {
	return context.WithTimeout(c.R.Context(), 3*time.Minute)
}

func checkJingle(j *model.Jingle) error {
	j.Text = strings.TrimSpace(j.Text)
	if j.Text == "" {
		return bad("write_what_the_voice_should_say")
	}
	if len([]rune(j.Text)) > 300 {
		return bad("the_text_is_too_long")
	}
	if _, ok := core.FindVoice(j.Voice); !ok {
		return bad("choose_a_voice")
	}
	if _, ok := audio.Tones[j.Tone]; !ok {
		return bad("invalid_data")
	}
	if _, ok := audio.Effects[j.Effect]; !ok && j.Effect != "" {
		return bad("invalid_data")
	}
	if math.IsNaN(j.BedFrom) || j.BedFrom < 0 || j.BedFrom > 3600 {
		return bad("invalid_data")
	}
	j.Speed = clamp(j.Speed, 0.5, 2)
	return nil
}

func jinglesState(c *Ctx) error {
	m := core.MakingOf(c.Station.ID)
	for id, why := range m.Failed {
		m.Failed[id] = i18n.Show(c.Lang(), why)
	}
	return c.JSON(map[string]any{"tagline": c.Station.Branding.Tagline, "making": m})
}

func hearJingle(c *Ctx) error {
	j := model.Jingle{Speed: 1}
	if err := c.Bind(&j); err != nil {
		return err
	}
	if err := checkJingle(&j); err != nil {
		return err
	}
	ctx, cancel := voiceTime(c)
	defer cancel()
	file, err := c.App.Engine(c.Station.ID).HearJingle(ctx, &j)
	if err != nil {
		return &Error{400, err, ""}
	}
	c.W.Header().Set("Content-Type", "audio/wav")
	c.W.Header().Set("Cache-Control", "no-store")
	http.ServeFile(c.W, c.R, file)
	return nil
}

func remakeJingles(c *Ctx) error {
	if err := c.App.RemakeJingles(c.Station.ID, c.User); err != nil {
		return err
	}
	return c.OK()
}

// playlistsOf names the playlists of this station that some tracks are in.
func playlistsOf(c *Ctx, ids []uint) map[uint][]model.PlaylistRef {
	var l []struct {
		MediaID uint
		model.PlaylistRef
	}
	c.DB.Raw(`SELECT DISTINCT pm.media_id, p.id, p.name FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id WHERE pm.media_id IN ? AND p.station_id = ? ORDER BY p.name`, ids, c.Station.ID).Scan(&l)
	out := map[uint][]model.PlaylistRef{}
	for _, id := range ids {
		out[id] = []model.PlaylistRef{}
	}
	for _, x := range l {
		out[x.MediaID] = append(out[x.MediaID], x.PlaylistRef)
	}
	return out
}
