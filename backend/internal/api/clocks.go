package api

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"openregia/internal/model"
)

// The clock of the radio, and the dress rehearsal of what it will play.

func (s *Server) clockRoutes() {
	register(s, clocks)
	s.handle("GET", station+"/rehearsal", "station:view", "what_would_go_on_air_and_what_to_look_at", rehearse)
}

var clocks = resource[model.Clock]{
	path: "clocks", perm: "playlists", class: "clock", name: func(m *model.Clock) string { return m.Name },
	defaults: func(_ *Ctx, m *model.Clock) {
		m.IsEnabled, m.CreatedAt, m.Slots, m.Hours, m.Color = true, time.Now(), []model.ClockSlot{}, []int{}, "#2f6f73"
	},
	check: func(c *Ctx, _, m *model.Clock) error {
		if m.Name = strings.TrimSpace(m.Name); m.Name == "" || len([]rune(m.Name)) > 80 {
			return bad("give_the_clock_a_name")
		}
		if len(m.Slots) > 60 {
			return bad("too_many_items")
		}
		mine := func(table any, id uint) bool {
			var n int64
			c.DB.Model(table).Where("station_id = ? AND id = ?", c.Station.ID, id).Count(&n)
			return n > 0
		}
		for i := range m.Slots {
			x := &m.Slots[i]
			if x.At < 0 || x.At > 59 {
				return bad("choose_a_minute_from_0_to_59")
			}
			x.Count = max(0, min(x.Count, 20))
			switch x.Do {
			case model.ClockPlaylist:
				if x.AnnounceID = 0; !mine(&model.Playlist{}, x.PlaylistID) {
					return bad("choose_the_playlist")
				}
			case model.ClockAnnounce:
				if x.PlaylistID, x.Count = 0, 1; !mine(&model.Announcement{}, x.AnnounceID) {
					return bad("choose_the_announcement")
				}
			default:
				*x = model.ClockSlot{At: x.At, Do: model.ClockRotation}
			}
		}
		slices.SortStableFunc(m.Slots, func(a, b model.ClockSlot) int { return cmp.Compare(a.At, b.At) })
		m.Hours = slices.DeleteFunc(m.Hours, func(h int) bool { return h < 0 || h > 167 })
		slices.Sort(m.Hours)
		m.Hours = slices.Compact(m.Hours)
		if m.Hours == nil {
			m.Hours = []int{}
		}
		return nil
	},
	// An hour has one clock: the last one that asks for it takes it from the others.
	saved: func(c *Ctx, tx *gorm.DB, _, m *model.Clock) error {
		if m.IsEnabled {
			var others []model.Clock
			tx.Where("station_id = ? AND id <> ?", c.Station.ID, m.ID).Find(&others)
			for i := range others {
				o := &others[i]
				left := slices.DeleteFunc(slices.Clone(o.Hours), func(h int) bool { return slices.Contains(m.Hours, h) })
				if o.IsEnabled && len(left) < len(o.Hours) {
					o.Hours = left
					tx.Model(o).Select("Hours").Updates(o)
				}
			}
		}
		return nil
	},
	after: func(c *Ctx, _, _ *model.Clock) { c.App.Engine(c.Station.ID).MarkDirty() },
}

func rehearse(c *Ctx) error {
	from, err := time.Parse(time.RFC3339, c.Q("from"))
	if err != nil {
		from = time.Now()
	}
	season, err := tried(c)
	if err != nil {
		return err
	}
	r, err := c.App.Engine(c.Station.ID).RehearseSeason(c.R.Context(), from, from.Add(time.Duration(max(c.QInt("hours", 3, 24), 1))*time.Hour), season)
	if err != nil {
		return err
	}
	return c.JSON(r)
}
