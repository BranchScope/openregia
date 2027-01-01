package api

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"openregia/internal/core"
	"openregia/internal/model"
)

// eventView is an event as the public sees it.
type eventView struct {
	ID       uint      `json:"id"`
	Title    string    `json:"title"`
	Text     string    `json:"text"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
	Place    string    `json:"place"`
	Address  string    `json:"address"`
	Tickets  string    `json:"tickets"`
	OnAir    bool      `json:"on_air"`
	Canceled bool      `json:"canceled"`
	Over     bool      `json:"over"`
	Art      string    `json:"art"`
	Picture  bool      `json:"picture"` // false: the art is the one of the station
	Counted  bool      `json:"counted"`
	Going    int64     `json:"going"`
	Remind   int       `json:"remind"` // minutes before the start, while there is time to ask. 0: no reminder
}

func eventArt(st *model.Station, v *model.Event) string {
	return fmt.Sprintf("/api/public/%s/agenda/%d/art.jpg?v=%d", st.ShortName, v.ID, v.ArtAt)
}

func viewEvents(c *Ctx, l []*model.Event) []eventView {
	c.App.CountGoing(l)
	now, out := time.Now(), []eventView{}
	for _, v := range l {
		x := eventView{v.ID, v.Title, v.Text, v.StartsAt, v.EndsAt, v.Place, v.Address, v.Tickets, v.OnAir, v.Canceled, !v.EndsAt.After(now), eventArt(c.Station, v), v.ArtAt > 0, v.Counted, 0, 0}
		if v.Counted {
			x.Going = v.Going
		}
		if v.CanRemind(now) {
			x.Remind = v.Remind
		}
		out = append(out, x)
	}
	return out
}

func (s *Server) eventRoutes() {
	register(s, events)
	s.handle("POST", station+"/agenda/{id}/art", "station:podcasts", "upload_the_picture_of_an_event", uploadEventArt)
}

var events = resource[model.Event]{
	path: "agenda", perm: "podcasts", class: "event", name: func(v *model.Event) string { return v.Title },
	defaults: func(_ *Ctx, v *model.Event) { v.IsEnabled, v.CreatedAt = true, time.Now() },
	check: func(c *Ctx, old, v *model.Event) error {
		if old != nil {
			v.ArtAt, v.RemindedAt, v.Went = old.ArtAt, old.RemindedAt, old.Went
		}
		if err := core.CheckEvent(v); err != nil {
			return err
		}
		if v.Tickets = strings.TrimSpace(v.Tickets); !safeLink(v.Tickets) {
			return bad("a_link_must_start_with_https")
		}
		if v.StreamerID == nil {
			return nil
		}
		if same := old != nil && old.StreamerID != nil && *old.StreamerID == *v.StreamerID && old.StartsAt.Equal(v.StartsAt) && old.EndsAt.Equal(v.EndsAt); !same && !core.CanStation(c.User, c.Station.ID, "streamers") {
			return bad("only_who_manages_the_djs_gives_them_a_time") // it lets them go live at that time
		}
		if c.DB.Where("station_id = ?", c.Station.ID).First(&model.Streamer{}, *v.StreamerID).Error != nil {
			return bad("the_dj_is_not_there_any_more")
		}
		return nil
	},
	saved: func(c *Ctx, tx *gorm.DB, _, v *model.Event) error { return core.EventSlot(tx, v, c.Loc()) },
	leaving: func(c *Ctx, v *model.Event) func() {
		c.DB.Where("event_id = ?", v.ID).Delete(&model.ScheduleItem{})
		return func() {}
	},
	after: func(c *Ctx, old, v *model.Event) {
		if v == nil {
			c.App.DeleteEvent(old)
		} else if old != nil && v.Canceled && !old.Canceled {
			c.App.EventCanceled(v)
		} else if old != nil && (old.Canceled || !old.StartsAt.Equal(v.StartsAt) || old.Place != v.Place) {
			c.App.EventMoved(v)
		}
		c.App.EventsChanged()
	},
	show: func(c *Ctx, l []*model.Event) {
		c.App.CountGoing(l)
		now := time.Now()
		for _, v := range l {
			v.Art = eventArt(c.Station, v)
			if v.Remind > 0 && v.EndsAt.After(now) {
				c.DB.Model(&model.PushSub{}).Where("station_id = ? AND events @> ?::jsonb", c.Station.ID, "["+itoa(v.ID)+"]").Count(&v.Followers)
			}
		}
	},
}

func uploadEventArt(c *Ctx) error {
	v, err := own[model.Event](c)
	if err != nil {
		return err
	}
	if err := c.App.SaveImage(c.R.Body, c.App.EventArt(v.ID), 1600); err != nil {
		return err
	}
	c.DB.Model(v).Update("art_at", time.Now().Unix())
	return c.OK()
}

// eventItems are the events on air, for the schedule.
func eventItems(c *Ctx, from, to time.Time, all bool) []calItem {
	q := c.DB.Where("station_id = ? AND on_air AND NOT canceled AND ends_at > ? AND starts_at < ?", c.Station.ID, from, to)
	if !all {
		q = q.Where("is_enabled")
	}
	var l []model.Event
	q.Order("starts_at").Find(&l)
	out := []calItem{}
	for _, v := range l {
		out = append(out, calItem{Kind: "event", ID: v.ID, Title: v.Title, Start: v.StartsAt.In(c.Loc()), End: v.EndsAt.In(c.Loc()), Enabled: v.IsEnabled})
	}
	return out
}

// ---------------------------------------------------------------- public page

func (s *Server) eventPages(pub func(method, sub, summary string, open bool, fn Handler)) {
	pub("GET", "/agenda", "the_events_that_are_coming", false, comingEvents)
	pub("GET", "/agenda/{id}", "an_event", false, eventPage)
	pub("GET", "/agenda/{id}/art.jpg", "picture_of_an_event", true, eventPicture)
	pub("GET", "/agenda/{id}/event.ics", "an_event_for_the_calendar", false, eventCalendar)
	pub("POST", "/agenda/{id}/going", "say_that_you_will_be_there_or_not", false, s.goToEvent)
}

func comingEvents(c *Ctx) error {
	var l []*model.Event
	if err := c.DB.Where("station_id = ? AND is_enabled AND ends_at > ?", c.Station.ID, time.Now()).Order("starts_at, id").Limit(100).Find(&l).Error; err != nil {
		return err
	}
	return c.JSON(viewEvents(c, l))
}

func publicEvent(c *Ctx) (*model.Event, error) {
	var v model.Event
	return &v, c.DB.Where("station_id = ? AND is_enabled", c.Station.ID).First(&v, c.ID("id")).Error
}

// An event that is over keeps its page, which says so: its address may have been shared.
func eventPage(c *Ctx) error {
	v, err := publicEvent(c)
	if err != nil {
		return err
	}
	return c.JSON(viewEvents(c, []*model.Event{v})[0])
}

func eventPicture(c *Ctx) error {
	if v, err := publicEvent(c); err == nil && v.ArtAt > 0 && serveImage(c, c.App.EventArt(v.ID)) {
		return nil
	}
	return defaultArt(c)
}

func eventCalendar(c *Ctx) error {
	v, err := publicEvent(c)
	if err != nil {
		return err
	}
	h := c.W.Header()
	h.Set("Content-Type", "text/calendar; charset=utf-8")
	h.Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s.ics"`, cmp.Or(core.Slug(v.Title), "event")))
	_, err = c.W.Write(core.EventICS(c.Station, v, c.App.URL(eventPath(c.Station, v))))
	return err
}

func eventPath(st *model.Station, v *model.Event) string {
	return "/" + st.ShortName + "/event/" + itoa(v.ID)
}

// A browser that says yes gets a key, which is how it can take it back. Nothing else is known about who it is.
func (s *Server) goToEvent(c *Ctx) error {
	var in struct {
		Key string `json:"key"`
		On  bool   `json:"on"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !s.limit.Allow("going:"+c.Net(), 60, 10*time.Minute) || in.On && in.Key == "" && !s.limit.Allow("going-new:"+c.Net(), 30, time.Hour) {
		return errSlow
	}
	v, err := publicEvent(c)
	if err != nil || !v.Counted {
		return errNotFound
	}
	if in.On && (v.Canceled || !v.EndsAt.After(time.Now())) {
		return bad("this_event_is_over")
	}
	key, err := c.App.Goes(v, in.Key, in.On)
	if err != nil {
		return err
	}
	c.App.CountGoing([]*model.Event{v})
	return c.JSON(map[string]any{"key": key, "on": in.On, "going": v.Going})
}

// aboutEvent describes an event to the search engines, in the words of schema.org.
func aboutEvent(a *core.App, st *model.Station, v *model.Event) []byte {
	page, loc := a.URL(eventPath(st, v)), a.Engine(st.ID).Loc()
	here := map[string]any{"@type": "VirtualLocation", "url": a.URL("/" + st.ShortName)}
	there := map[string]any{"@type": "Place", "name": v.Place, "address": v.Address}
	m := map[string]any{"@context": "https://schema.org", "@type": "Event", "name": v.Title, "url": page,
		"startDate": v.StartsAt.In(loc).Format(time.RFC3339), "endDate": v.EndsAt.In(loc).Format(time.RFC3339),
		"eventStatus": "https://schema.org/EventScheduled", "image": []string{a.URL(eventArt(st, v))},
		"organizer": map[string]any{"@type": "Organization", "name": st.Name, "url": a.URL("/" + st.ShortName)}}
	if v.Canceled {
		m["eventStatus"] = "https://schema.org/EventCancelled"
	}
	if v.Text != "" {
		m["description"] = v.Text
	}
	if v.Address == "" {
		there["address"] = v.Place
	} else if v.Place == "" {
		there["name"] = v.Address
	}
	switch at := v.Place+v.Address != ""; {
	case at && v.OnAir:
		m["location"], m["eventAttendanceMode"] = []any{there, here}, "https://schema.org/MixedEventAttendanceMode"
	case at:
		m["location"], m["eventAttendanceMode"] = there, "https://schema.org/OfflineEventAttendanceMode"
	case v.OnAir:
		m["location"], m["eventAttendanceMode"] = here, "https://schema.org/OnlineEventAttendanceMode"
	}
	if strings.HasPrefix(v.Tickets, "http") {
		m["offers"] = map[string]any{"@type": "Offer", "url": v.Tickets}
	}
	b, _ := json.Marshal(m) // Go writes < as \u003c, so nothing in it can close the tag
	return b
}
