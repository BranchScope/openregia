package api

import (
	"net/http"

	"openregia/internal/audio"
	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// boxView is a sound of the box, and whether the station has it on its buttons already.
type boxView struct {
	audio.Boxed
	Have bool `json:"have"`
}

// boxColors tell the kinds apart on the buttons.
var boxColors = map[string]string{"audience": palette[1], "bells": palette[3], "stings": palette[2], "noises": palette[4], "beds": palette[0]}

// boxRoutes: the effects made by OpenRegia, to listen to and to choose from.
func (s *Server) boxRoutes() {
	s.handle("GET", station+"/box", "station:view", "effects_to_choose_from", func(c *Ctx) error {
		var have []string
		if err := c.DB.Raw("SELECT path FROM media m WHERE storage_id = ? AND (EXISTS (SELECT 1 FROM pads p WHERE p.media_id = m.id AND p.station_id = ?) OR EXISTS (SELECT 1 FROM beds b WHERE b.media_id = m.id AND b.station_id = ?))",
			c.Station.MediaStorageID, c.Station.ID, c.Station.ID).Scan(&have).Error; err != nil {
			return err
		}
		on := map[string]bool{}
		for _, p := range have {
			on[p] = true
		}
		out := make([]boxView, len(audio.Box))
		for i, b := range audio.Box {
			out[i] = boxView{b, on[core.BoxPath(b.ID)]}
		}
		return c.JSON(out)
	})
	s.handle("GET", station+"/box/{sound}/audio", "station:view", "sound_of_an_effect", func(c *Ctx) error {
		p, err := c.App.BoxFile(c.R.Context(), c.R.PathValue("sound"))
		if err != nil {
			return &Error{404, err, ""}
		}
		c.W.Header().Set("Content-Type", "audio/flac")
		c.W.Header().Set("Cache-Control", "private, max-age=86400")
		http.ServeFile(c.W, c.R, p)
		return nil
	})
	s.handle("POST", station+"/box/{sound}", "station:studio", i18n.Note("create_item", "item", i18n.Note("jingle_button")), func(c *Ctx) error {
		b := core.Boxed(c.R.PathValue("sound"))
		if b == nil {
			return &Error{404, i18n.Err("this_sound_is_not_in_the_box"), ""}
		}
		m, err := c.App.TakeFromBox(c.R.Context(), c.Station, b.ID)
		if err != nil {
			return err
		}
		if b.Bed != nil {
			v := model.Bed{StationID: c.Station.ID}
			beds.defaults(c, &v)
			v.MediaID, v.Color = m.ID, boxColors[b.Group]
			v.Start, v.LoopFrom, v.LoopTo, v.Hit, v.Bar = b.Bed.Start, b.Bed.LoopFrom, b.Bed.LoopTo, b.Bed.Hit, b.Bed.Bar
			return take(c, beds, &v, m.ID)
		}
		p := model.Pad{StationID: c.Station.ID}
		pads.defaults(c, &p)
		p.MediaID, p.Color = m.ID, boxColors[b.Group]
		return take(c, pads, &p, m.ID)
	})
}

// take puts a sound on a button, unless it is on one already.
func take[T any](c *Ctx, r resource[T], v *T, media uint) error {
	var old T
	if c.DB.Where("station_id = ? AND media_id = ?", c.Station.ID, media).First(&old).Error == nil {
		return c.JSON(&old)
	}
	if err := r.check(c, nil, v); err != nil {
		return err
	}
	if err := c.DB.Create(v).Error; err != nil {
		return err
	}
	return c.JSON(v)
}
