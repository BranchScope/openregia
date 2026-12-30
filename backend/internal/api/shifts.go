package api

import (
	"cmp"
	"crypto/subtle"
	"io"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The shifts of the DJs. They have no account in the control panel: they show the username and the password they go live
// with, every time, and never in an address.
func (s *Server) shiftRoutes() {
	who := func(c *Ctx, m helloMsg) (*model.Streamer, error) {
		st, err := s.station(c.R.PathValue("station"))
		if err != nil {
			return nil, err
		}
		c.Station = st
		if !s.limit.Allow("dj:"+c.Net(), 10, 5*time.Minute) {
			return nil, errSlow
		}
		d, err := c.App.KnownStreamer(st.ID, m.User, m.Password)
		if err != nil {
			return nil, &Error{403, err, ""}
		}
		s.limit.Reset("dj:" + c.Net())
		return d, nil
	}
	view := func(c *Ctx, d *model.Streamer) error {
		now := time.Now()
		open := []core.Turn{}
		for _, t := range c.App.Turns(c.Station.ID, 0, now, now.AddDate(0, 0, 60)) {
			if t.Asking != 0 && t.DJ != d.ID {
				open = append(open, t)
			}
		}
		var chats int64
		c.DB.Model(&model.DJChat{}).Where("streamer_id = ?", d.ID).Count(&chats)
		return c.JSON(map[string]any{"name": cmp.Or(d.DisplayName, d.Username), "turns": c.App.Turns(c.Station.ID, d.ID, now, now.AddDate(0, 0, 28)), "open": open,
			"calendar": "/api/public/" + c.Station.ShortName + "/shifts/" + itoa(d.ID) + "/" + c.App.ShiftsKey(d) + ".ics", "bot": c.App.TelegramBot().Name, "connected": chats > 0, "remind_minutes": d.RemindMinutes, "timezone": c.Station.Timezone})
	}
	const base = "/api/public/{station}/studio/shifts"
	s.handle("POST", base, "public", "the_shifts_of_a_dj", func(c *Ctx) error {
		var in helloMsg
		if err := c.Bind(&in); err != nil {
			return err
		}
		d, err := who(c, in)
		if err != nil {
			return err
		}
		return view(c, d)
	})
	does := func(what, summary string, fn func(c *Ctx, d *model.Streamer, in shiftAsk) error) {
		s.handle("POST", base+"/"+what, "public", summary, func(c *Ctx) error {
			var in shiftAsk
			if err := c.Bind(&in); err != nil {
				return err
			}
			d, err := who(c, helloMsg{User: in.User, Password: in.Password})
			if err != nil {
				return err
			}
			if !s.limit.Allow("shift:"+itoa(d.ID), 30, 10*time.Minute) {
				return errSlow
			}
			if err := fn(c, d, in); err != nil {
				return err
			}
			if what == "telegram" {
				return nil
			}
			c.App.Bus.Publish(c.Station.ID, "shifts", nil, false)
			return view(c, d)
		})
	}
	does("ask", "look_for_somebody_who_takes_a_shift", func(c *Ctx, d *model.Streamer, in shiftAsk) error { return c.App.AskSwap(d, in.Start, in.Note) })
	does("take", "take_a_shift_or_keep_ones_own", func(c *Ctx, d *model.Streamer, in shiftAsk) error { return c.App.TakeShift(d, in.ID) })
	does("remind", "when_to_be_reminded_of_a_shift", func(c *Ctx, d *model.Streamer, in shiftAsk) error {
		if in.Minutes < 0 { // no more messages
			return c.DB.Where("streamer_id = ?", d.ID).Delete(&model.DJChat{}).Error
		}
		return c.DB.Model(d).Update("remind_minutes", int(clamp(float64(in.Minutes), 0, 24*60))).Error
	})
	does("telegram", "connect_telegram_for_the_reminders", func(c *Ctx, d *model.Streamer, _ shiftAsk) error {
		b := c.App.TelegramBot()
		if b.Token == "" {
			return bad("the_remote_control_is_off")
		}
		code := core.Token(18)
		s.remote.mu.Lock()
		defer s.remote.mu.Unlock()
		if s.remote.djs == nil {
			s.remote.djs = map[string]invite{}
		}
		for k, v := range s.remote.djs {
			if time.Now().After(v.until) || v.user == d.ID {
				delete(s.remote.djs, k)
			}
		}
		s.remote.djs[code] = invite{d.ID, time.Now().Add(15 * time.Minute)}
		return c.JSON(map[string]string{"url": "https://t.me/" + b.Name + "?start=dj-" + code})
	})
	s.handle("GET", "/api/public/{station}/shifts/{id}/{key}", "public", "the_shifts_of_a_dj_as_a_calendar", func(c *Ctx) error {
		st, err := s.station(c.R.PathValue("station"))
		if err != nil {
			return err
		}
		if !s.limit.Allow("ics:"+c.Net(), 60, 10*time.Minute) {
			return errSlow
		}
		var d model.Streamer
		key := strings.TrimSuffix(c.R.PathValue("key"), ".ics")
		if c.DB.Where("station_id = ? AND is_active", st.ID).First(&d, c.ID("id")).Error != nil || subtle.ConstantTimeCompare([]byte(key), []byte(c.App.ShiftsKey(&d))) != 1 {
			return errNotFound
		}
		c.W.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		c.W.Header().Set("Cache-Control", "private, max-age=600")
		_, err = io.WriteString(c.W, c.App.ShiftsCalendar(&d))
		return err
	})

	// ------------------------------------------------ for who runs the station
	s.handle("GET", "/api/stations/{station}/shifts", "station:view", "the_shifts_of_the_djs", func(c *Ctx) error {
		now := time.Now()
		return c.JSON(c.App.Turns(c.Station.ID, 0, now, now.AddDate(0, 0, int(clamp(float64(c.QInt("days", 14, 60)), 1, 60)))))
	})
	s.handle("POST", "/api/stations/{station}/shifts/{id}/give", "station:streamers", "choose_who_takes_a_shift", func(c *Ctx) error {
		var in struct {
			DJ uint `json:"dj"`
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		var d model.Streamer
		if c.DB.Where("station_id = ? AND is_active", c.Station.ID).First(&d, in.DJ).Error != nil {
			return errNotFound
		}
		if err := c.App.TakeShift(&d, c.ID("id")); err != nil {
			return &Error{400, err, ""}
		}
		c.App.Bus.Publish(c.Station.ID, "shifts", nil, false)
		return c.OK()
	})
}

type shiftAsk struct {
	User     string    `json:"user"`
	Password string    `json:"password"`
	ID       uint      `json:"id"`
	Start    time.Time `json:"start"`
	Note     string    `json:"note"`
	Minutes  int       `json:"minutes"`
}

func (c *chat) connectDJ(code string, from tgUser) {
	r := &c.s.remote
	r.mu.Lock()
	inv, ok := r.djs[code]
	delete(r.djs, code)
	r.mu.Unlock()
	var d model.Streamer
	db := c.s.app.DB
	if !ok || time.Now().After(inv.until) || db.First(&d, inv.user).Error != nil {
		c.send(from.ID, 0, i18n.T(c.lang, "this_link_is_no_longer_good"), nil)
		return
	}
	db.Where("chat_id = ? AND streamer_id = ?", from.ID, d.ID).Delete(&model.DJChat{})
	if db.Create(&model.DJChat{StationID: d.StationID, StreamerID: d.ID, ChatID: from.ID, Locale: c.lang, CreatedAt: time.Now()}).Error != nil {
		return
	}
	c.send(from.ID, 0, "👋 "+i18n.T(c.lang, "you_will_be_reminded_of_your_shows", "name", cmp.Or(d.DisplayName, d.Username), "station", c.s.app.Engine(d.StationID).Station().Name), nil)
}
