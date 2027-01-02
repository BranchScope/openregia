package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"time"

	"openregia/internal/audio"
	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

const maxBeds = 30

// bedView is a bed with what the desk needs to play it.
type bedView struct {
	*model.Bed
	Title  string         `json:"title"`
	Artist string         `json:"artist"`
	Length float64        `json:"length"` // of the track
	Sound  audio.BedSound `json:"sound"`
	Audio  string         `json:"audio"`
}

// bedViews gives the beds in their order. With signed addresses who goes live without an account can take them too, for a day.
func (c *Ctx) bedViews(signed bool) ([]bedView, error) {
	var l []model.Bed
	if err := c.DB.Preload("Media").Where("station_id = ?", c.Station.ID).Order("position, id").Find(&l).Error; err != nil {
		return nil, err
	}
	out := []bedView{}
	until := strconv.FormatInt(time.Now().Add(24*time.Hour).Unix(), 10)
	for i := range l {
		b, m := &l[i], l[i].Media
		if m == nil || m.StorageID != c.Station.MediaStorageID {
			continue
		}
		v := bedView{Bed: b, Title: m.Title, Artist: m.Artist, Length: m.Length, Sound: core.PointsOf(b).Where(m.Length)}
		if v.Title == "" {
			v.Title = songLine(m)
		}
		if signed {
			v.Audio = "/api/public/" + c.Station.ShortName + "/studio/beds/" + itoa(b.ID) + "/" + until + "/" + bedSign(c.Station, b.ID, until)
		} else { // the rest of the address changes with the points, and what the browser keeps is of no use any more
			h := sha256.Sum256(fmt.Appendf(nil, "%+v %d", core.PointsOf(b), m.Mtime))
			v.Audio = fmt.Sprintf("/api/stations/%d/studio/beds/%d/audio?v=%x", c.Station.ID, b.ID, h[:8])
		}
		out = append(out, v)
	}
	return out, nil
}

func bedSign(st *model.Station, id uint, until string) string {
	h := hmac.New(sha256.New, []byte(st.ApiSecret))
	h.Write([]byte("bed " + itoa(id) + " " + until))
	return hex.EncodeToString(h.Sum(nil))
}

// bedRoutes: the music that lasts as long as who talks.
func (s *Server) bedRoutes() {
	register(s, beds)
	s.handle("PUT", station+"/beds/order", "station:studio", "put_the_beds_in_order", func(c *Ctx) error {
		var ids []uint
		if err := c.Bind(&ids); err != nil {
			return err
		}
		for i, id := range ids[:min(len(ids), maxBeds)] {
			c.DB.Model(&model.Bed{}).Where("station_id = ? AND id = ?", c.Station.ID, id).Update("position", i+1)
		}
		return c.OK()
	})
	s.handle("GET", station+"/studio/beds", "station:practice", "beds_ready_to_play", func(c *Ctx) error {
		l, err := c.bedViews(false)
		if err != nil {
			return err
		}
		return c.JSON(l)
	})
	s.handle("POST", "/api/public/{station}/studio/beds", "public", "beds_ready_to_play_with_dj", func(c *Ctx) error {
		var in helloMsg
		if err := c.Bind(&in); err != nil {
			return err
		}
		if _, err := s.liveDJ(c)(in); err != nil {
			return err
		}
		l, err := c.bedViews(true)
		if err != nil {
			return err
		}
		return c.JSON(l)
	})
	s.handle("GET", "/api/public/{station}/studio/beds/{id}/{until}/{sign}", "public", "sound_of_a_bed", func(c *Ctx) error {
		id, until := c.ID("id"), c.R.PathValue("until")
		at, _ := strconv.ParseInt(until, 10, 64)
		var b model.Bed
		if at < time.Now().Unix() || !hmac.Equal([]byte(bedSign(c.Station, id, until)), []byte(c.R.PathValue("sign"))) || c.DB.Where("station_id = ?", c.Station.ID).First(&b, id).Error != nil {
			return errNotFound
		}
		return sendBed(c, &b)
	})
	s.handle("GET", station+"/studio/beds/{id}/audio", "station:practice", "sound_of_a_bed", func(c *Ctx) error {
		b, err := own[model.Bed](c)
		if err != nil {
			return err
		}
		return sendBed(c, b)
	})
	s.handle("POST", station+"/beds/find", "station:studio", "find_the_points_of_a_bed", func(c *Ctx) error {
		var in struct {
			MediaID uint `json:"media_id"`
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		m, err := bedTrack(c, in.MediaID)
		if err != nil {
			return err
		}
		k, err := c.App.FindBed(m)
		if err != nil {
			return bad("this_track_cannot_be_a_bed")
		}
		return c.JSON(k)
	})
	s.handle("GET", station+"/beds/look", "station:studio", "the_wave_of_a_sound", func(c *Ctx) error {
		x, err := reelSource(c)
		if err != nil || x.MediaID == 0 {
			return errNotFound
		}
		l, err := c.App.LookAtReel(c.R.Context(), c.Station, 0, x)
		if err != nil {
			return &Error{404, i18n.Err("the_sound_cant_be_read"), ""}
		}
		c.W.Header().Set("Cache-Control", "private, max-age=600")
		return c.JSON(l)
	})
	// A bed that is still being marked can be heard as it would be.
	s.handle("POST", station+"/beds/hear", "station:studio", "hear_a_bed_before_keeping_it", func(c *Ctx) error {
		b := model.Bed{StationID: c.Station.ID}
		if err := c.Bind(&b); err != nil {
			return err
		}
		b.StationID = c.Station.ID
		if err := checkBed(c, &b); err != nil {
			return err
		}
		m, err := bedTrack(c, b.MediaID)
		if err != nil {
			return err
		}
		p, err := c.App.HearBed(c.R.Context(), &b, m)
		if err != nil {
			return &Error{404, i18n.Err("the_sound_cant_be_read"), ""}
		}
		defer os.Remove(p)
		where, _ := json.Marshal(core.PointsOf(&b).Where(m.Length))
		c.W.Header().Set("X-Bed", string(where))
		c.W.Header().Set("Content-Type", "audio/flac")
		http.ServeFile(c.W, c.R, p)
		return nil
	})
}

func sendBed(c *Ctx, b *model.Bed) error {
	m, err := bedTrack(c, b.MediaID)
	if err != nil {
		return err
	}
	p, err := c.App.BedFile(c.R.Context(), b, m)
	if err != nil {
		return &Error{404, i18n.Err("the_sound_cant_be_read"), ""}
	}
	c.W.Header().Set("Content-Type", "audio/flac")
	c.W.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeFile(c.W, c.R, p)
	return nil
}

func bedTrack(c *Ctx, id uint) (*model.Media, error) {
	var m model.Media
	if c.DB.Where("storage_id = ?", c.Station.MediaStorageID).First(&m, id).Error != nil {
		return nil, bad("choose_a_track_from_your_music")
	}
	return &m, nil
}

func checkBed(c *Ctx, b *model.Bed) error {
	m, err := bedTrack(c, b.MediaID)
	if err != nil {
		return err
	}
	b.Name, b.Volume, b.Under = clip(b.Name, 40), clamp(b.Volume, 0, 2), clamp(b.Under, 0, 1)
	b.Start = clamp(b.Start, 0, m.Length)
	b.LoopFrom, b.LoopTo = clamp(b.LoopFrom, b.Start, m.Length), clamp(b.LoopTo, 0, m.Length)
	if b.Bar = clamp(b.Bar, 0, 20); b.Hit < 0 || b.Hit >= m.Length-0.05 {
		b.Hit = -1
	}
	if b.LoopTo-b.LoopFrom < 0.5 {
		return bad("the_loop_is_too_short")
	}
	if b.LoopTo-b.Start > core.BedLoop {
		return bad("the_loop_ends_within_n_minutes", "n", int(core.BedLoop/60))
	}
	return nil
}

var beds = resource[model.Bed]{
	path: "beds", perm: "studio", class: "music_bed", name: func(b *model.Bed) string { return b.Name },
	defaults: func(c *Ctx, b *model.Bed) {
		b.Volume, b.Under, b.Hit, b.Color = 1, 0.25, -1, palette[0]
		c.DB.Model(&model.Bed{}).Where("station_id = ?", c.Station.ID).Select("coalesce(max(position),0)+1").Scan(&b.Position)
	},
	check: func(c *Ctx, old, b *model.Bed) error {
		if old == nil {
			var n int64
			if c.DB.Model(&model.Bed{}).Where("station_id = ?", c.Station.ID).Count(&n); n >= maxBeds {
				return bad("there_are_already_n_beds", "n", maxBeds)
			}
		}
		if !hexColor.MatchString(b.Color) {
			return bad("the_color_must")
		}
		return checkBed(c, b)
	},
}
