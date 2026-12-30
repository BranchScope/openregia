package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"time"

	"openregia/internal/audio"
	"openregia/internal/model"
)

const maxPads = 64

// padView is a pad with what the desk needs to play it.
type padView struct {
	*model.Pad
	Title  string  `json:"title"`
	Artist string  `json:"artist"`
	Length float64 `json:"length"`
	Audio  string  `json:"audio"`
}

// padViews gives the pads in their order, each one with the address of its sound. With signed addresses people who go
// live without an account can take it too, for a day.
func (c *Ctx) padViews(signed bool) []padView {
	out := []padView{}
	var ps []model.Pad
	c.DB.Where("station_id = ?", c.Station.ID).Order("position, id").Find(&ps)
	ids := make([]uint, len(ps))
	for i := range ps {
		ids[i] = ps[i].MediaID
	}
	var ms []model.Media
	c.DB.Where("id IN ? AND storage_id = ?", ids, c.Station.MediaStorageID).Find(&ms)
	until := strconv.FormatInt(time.Now().Add(24*time.Hour).Unix(), 10)
	for i := range ps {
		at := slices.IndexFunc(ms, func(m model.Media) bool { return m.ID == ps[i].MediaID })
		if at < 0 {
			continue
		}
		m, v := &ms[at], padView{Pad: &ps[i]}
		v.Title, v.Artist, v.Length = m.Title, m.Artist, m.Length
		if v.Title == "" {
			v.Title = songLine(m)
		}
		if signed {
			v.Audio = "/api/public/" + c.Station.ShortName + "/studio/pads/" + itoa(ps[i].ID) + "/" + until + "/" + padSign(c.Station, ps[i].ID, until)
		} else {
			v.Audio = "/api/stations/" + itoa(c.Station.ID) + "/media/" + itoa(m.ID) + "/audio"
		}
		out = append(out, v)
	}
	return out
}

func padSign(st *model.Station, id uint, until string) string {
	h := hmac.New(sha256.New, []byte(st.ApiSecret))
	h.Write([]byte("pad " + itoa(id) + " " + until))
	return hex.EncodeToString(h.Sum(nil))
}

// padRoutes are the jingles and effects on the buttons of the studio.
func (s *Server) padRoutes() {
	register(s, resource[model.Pad]{path: "pads", perm: "studio", class: "jingle_button", name: func(p *model.Pad) string { return p.Label },
		defaults: func(c *Ctx, p *model.Pad) {
			p.Volume, p.Mode, p.Color = 1, "once", palette[0]
			c.DB.Model(&model.Pad{}).Where("station_id = ?", c.Station.ID).Select("coalesce(max(position),0)+1").Scan(&p.Position)
		},
		check: func(c *Ctx, old, p *model.Pad) error {
			var m model.Media
			if c.DB.Select("id").Where("storage_id = ?", c.Station.MediaStorageID).First(&m, p.MediaID).Error != nil {
				return bad("choose_a_track_from_your_music")
			}
			if old == nil {
				var n int64
				if c.DB.Model(&model.Pad{}).Where("station_id = ?", c.Station.ID).Count(&n); n >= maxPads {
					return bad("there_are_already_n_buttons", "n", maxPads)
				}
			}
			if !oneOf(p.Mode, "once", "loop", "hold") {
				p.Mode = "once"
			}
			if !hexColor.MatchString(p.Color) {
				return bad("the_color_must")
			}
			p.Label, p.Volume, p.Midi = clip(p.Label, 40), clamp(p.Volume, 0, 2), int(clamp(float64(p.Midi), 0, 256))
			if p.Midi > 0 { // a key of the controller moves to the last button that asked for it
				c.DB.Model(&model.Pad{}).Where("station_id = ? AND midi = ? AND id <> ?", c.Station.ID, p.Midi, p.ID).Update("midi", 0)
			}
			return nil
		},
	})
	s.handle("PUT", "/api/stations/{station}/pads/order", "station:studio", "reorder_the_buttons", func(c *Ctx) error {
		var ids []uint
		if err := c.Bind(&ids); err != nil {
			return err
		}
		for i, id := range ids[:min(len(ids), maxPads)] {
			c.DB.Model(&model.Pad{}).Where("station_id = ? AND id = ?", c.Station.ID, id).Update("position", i+1)
		}
		return c.OK()
	})
	s.handle("GET", "/api/stations/{station}/studio/pads", "station:studio", "jingles_ready_to_play", func(c *Ctx) error { return c.JSON(c.padViews(false)) })
	s.handle("POST", "/api/public/{station}/studio/pads", "public", "jingles_ready_to_play_with_dj", func(c *Ctx) error {
		st, err := s.station(c.R.PathValue("station"))
		if err != nil {
			return err
		}
		c.Station = st
		var in helloMsg
		if err := c.Bind(&in); err != nil {
			return err
		}
		if _, err := s.djCredentials(c)(in); err != nil {
			return &Error{403, err, ""}
		}
		return c.JSON(c.padViews(true))
	})
	s.handle("GET", "/api/public/{station}/studio/pads/{id}/{until}/{sign}", "public", "sound_of_a_jingle_button", func(c *Ctx) error {
		st, err := s.station(c.R.PathValue("station"))
		if err != nil {
			return err
		}
		id, until := c.ID("id"), c.R.PathValue("until")
		at, _ := strconv.ParseInt(until, 10, 64)
		if at < time.Now().Unix() || !hmac.Equal([]byte(padSign(st, id, until)), []byte(c.R.PathValue("sign"))) {
			return errNotFound
		}
		var p model.Pad
		var m model.Media
		if c.DB.Where("station_id = ?", st.ID).First(&p, id).Error != nil || c.DB.Where("storage_id = ?", st.MediaStorageID).First(&m, p.MediaID).Error != nil {
			return errNotFound
		}
		d, err := c.App.Driver(m.StorageID)
		if err != nil {
			return err
		}
		c.W.Header().Set("Content-Type", audio.Mime(m.Path))
		c.W.Header().Set("Cache-Control", "private, max-age=86400")
		return serveFile(c, d, m.Path, songLine(&m), false)
	})
}
