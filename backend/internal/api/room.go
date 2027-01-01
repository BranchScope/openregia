package api

import (
	"cmp"
	"errors"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

func (s *Server) roomRoutes() {
	s.handle("GET", station+"/room", "station:room", "the_listeners_room_for_who_keeps_order", roomDesk)
	s.handle("GET", station+"/room/events", "station:room", "real_time_updates_of_the_room", s.roomEvents)
	s.handle("POST", station+"/room/state", "station:room", "stop_or_slow_down_the_room", roomState)
	s.handle("POST", station+"/room/write", "station:room", "write_in_the_room_as_the_station", roomWrite)
	s.handle("POST", station+"/room/messages", "station:room", "let_messages_through_or_delete_them", roomPass)
	s.handle("POST", station+"/room/people/{id}", "station:room", "mute_or_ban_somebody", roomPerson)
	s.handle("POST", station+"/room/empty", "station:room", "empty_the_room", roomEmpty)
	s.handle("GET", station+"/room/settings", "station:profile", "settings_of_the_room", roomSettings)
	s.handle("PUT", station+"/room/settings", "station:profile", "change_the_settings_of_the_room", saveRoom)
}

func (s *Server) publicRoom(pub func(method, sub, summary string, open bool, fn Handler)) {
	pub("GET", "/room", "what_is_written_in_the_room", false, func(c *Ctx) error {
		rules, lines := c.App.Engine(c.Station.ID).Room()
		if rules == nil {
			return errNotFound
		}
		return c.JSON(map[string]any{"rules": rules, "lines": lines})
	})
	pub("POST", "/room/enter", "choose_a_nickname_for_the_room", false, s.roomEnter)
	pub("POST", "/room/messages", "write_in_the_room", false, s.roomSay)
	pub("POST", "/room/delete", "delete_what_one_wrote_in_the_room", false, s.roomLeave)
}

func (s *Server) roomEnter(c *Ctx) error {
	var in struct{ Key, Nick string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !c.Station.Room.Enabled {
		return errNotFound
	}
	// Behind one address there can be a whole school. The nicknames are not left to guess one by one either.
	if !s.limit.Allow("room-enter:"+c.Net(), 60, time.Hour) {
		return errSlow
	}
	key, err := c.App.Engine(c.Station.ID).EnterRoom(in.Key, in.Nick, c.IPHash())
	if err != nil {
		return err
	}
	return c.JSON(map[string]string{"key": key})
}

func (s *Server) roomSay(c *Ctx) error {
	var in struct{ Key, Text string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !c.Station.Room.Enabled {
		return errNotFound
	}
	if !s.limit.Allow("room:"+c.Net(), 120, 10*time.Minute) {
		return errSlow
	}
	m, err := c.App.Engine(c.Station.ID).SayInRoom(in.Key, in.Text, c.IPHash())
	if errors.Is(err, core.ErrRoomEnter) {
		return &Error{409, i18n.Err("choose_your_nickname_again"), "enter"}
	}
	if err != nil {
		return err
	}
	return c.JSON(map[string]any{"id": m.ID, "nick": m.Nick, "text": m.Text, "at": m.CreatedAt, "shown": m.ShownAt != nil})
}

// roomLeave works with the room off too: people can always have what they wrote deleted.
func (s *Server) roomLeave(c *Ctx) error {
	var in struct {
		Key string
		ID  uint
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !s.limit.Allow("room:"+c.Net(), 120, 10*time.Minute) {
		return errSlow
	}
	if err := c.App.Engine(c.Station.ID).LeaveRoom(in.Key, in.ID); err != nil {
		return err
	}
	return c.OK()
}

// ---------------------------------------------------------------- who keeps order

func roomDesk(c *Ctx) error {
	d, err := c.App.Engine(c.Station.ID).RoomDesk()
	if err != nil {
		return err
	}
	r := c.Station.Room
	return c.JSON(map[string]any{"enabled": r.Enabled, "free": r.Free, "paused": r.Paused, "slow": r.Slow, "keep": r.Keep, "waiting": d.Waiting, "count": d.Count, "lines": d.Lines, "people": d.People})
}

func (s *Server) roomEvents(c *Ctx) error {
	in, seen := true, time.Now()
	return s.sse(c, c.Station.ID, func(e *core.Event) bool {
		if e.Type != "room-desk" {
			return false
		}
		if time.Since(seen) > 20*time.Second { // see stationEvents
			x, no := &Ctx{W: c.W, R: c.R, S: s, App: c.App, DB: c.DB}, (*Error)(nil)
			in, seen = !errors.As(s.authorize(x, "station:room"), &no), time.Now()
		}
		return in
	}, func(func(string, any)) {})
}

func roomState(c *Ctx) error {
	var in struct {
		Paused *bool
		Slow   *int
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	r := c.Station.Room
	if in.Paused != nil {
		r.Paused = *in.Paused
	}
	if in.Slow != nil {
		r.Slow = *in.Slow
	}
	return putRoom(c, r)
}

func putRoom(c *Ctx, r model.RoomConfig) error {
	core.CheckRoom(&r)
	old := c.Station.Room
	c.Station.Room = r
	if err := c.DB.Model(c.Station).Select("Room").Updates(c.Station).Error; err != nil {
		return err
	}
	c.Audit("update", "listeners_room", c.Station.ID, "", diff(toMap(old), toMap(r)))
	e := c.App.Engine(c.Station.ID)
	e.Reload()
	e.RoomChanged()
	return c.JSON(r)
}

func roomWrite(c *Ctx) error {
	var in struct {
		Text string
		Me   bool // with their own name, and not as the station
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	name := c.Station.Name
	if in.Me {
		name = cmp.Or(core.OneLine(c.User.Name), name)
	}
	if err := c.App.Engine(c.Station.ID).StaffSays(name, in.Text); err != nil {
		return err
	}
	return c.OK()
}

func roomPass(c *Ctx) error {
	var in struct {
		IDs []uint `json:"ids"`
		Yes bool
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := c.App.Engine(c.Station.ID).PassRoom(in.IDs, in.Yes); err != nil {
		return err
	}
	return c.OK()
}

func roomPerson(c *Ctx) error {
	var in struct{ Mute, Ban int } // minutes, and days. Neither: they can write again
	if err := c.Bind(&in); err != nil {
		return err
	}
	mute, ban := time.Duration(max(0, min(in.Mute, 7*24*60)))*time.Minute, time.Duration(max(0, min(in.Ban, 365)))*24*time.Hour
	if err := c.App.Engine(c.Station.ID).RoomPerson(c.ID("id"), mute, ban); err != nil {
		return err
	}
	what := i18n.Note("somebody_can_write_again") // without the nickname: the log is kept much longer than the room
	if ban > 0 {
		what = i18n.Note("somebody_was_banned")
	} else if mute > 0 {
		what = i18n.Note("somebody_was_muted")
	}
	c.Audit("action", "listeners_room", c.Station.ID, what, nil)
	return c.OK()
}

func roomEmpty(c *Ctx) error {
	if err := c.App.Engine(c.Station.ID).EmptyRoom(); err != nil {
		return err
	}
	c.Audit("action", "listeners_room", c.Station.ID, i18n.Note("the_room_was_emptied"), nil)
	return c.OK()
}

// roomSettings also tells who keeps order, by name: the address of an account is nobody else's business.
func roomSettings(c *Ctx) error {
	r := c.Station.Room
	if r.Keep == 0 { // as it starts
		r.Keep, r.Slow = 24, 10
	}
	if r.Words == nil {
		r.Words = []string{}
	}
	var all []model.User
	if err := c.DB.Preload("Roles.Permissions").Order("name, id").Find(&all).Error; err != nil {
		return err
	}
	keepers := []string{}
	for _, u := range all {
		if core.CanStation(&u, c.Station.ID, "room") {
			at, _, _ := strings.Cut(u.Email, "@")
			keepers = append(keepers, cmp.Or(u.Name, at))
		}
	}
	return c.JSON(map[string]any{"settings": r, "keepers": keepers})
}

func saveRoom(c *Ctx) error {
	r := c.Station.Room
	if err := c.Bind(&r); err != nil {
		return err
	}
	return putRoom(c, r)
}
