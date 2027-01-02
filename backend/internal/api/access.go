package api

import (
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// accessRoutes: who comes in for a time. See core/access.go.
func (s *Server) accessRoutes() {
	s.handle("GET", "/api/access", "global:users", "who_comes_in_now_and_until_when_api", whoComesIn)
	s.handle("PUT", "/api/me/keys/{id}", "user", "choose_until_when_a_key_works", editKey)
}

func sameTime(a, b *time.Time) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Equal(*b)
}

// checkSpan refuses a time that cannot be. What was there already is fine, also when it is over.
func checkSpan(was, now model.Stay) error {
	if now.From != nil && now.Until != nil && !now.Until.After(*now.From) {
		return bad("the_end_must_come_after_the_beginning")
	}
	if now.Over(time.Now()) && !sameTime(was.Until, now.Until) {
		return bad("the_end_is_already_past")
	}
	return nil
}

// lasting is for what opens a door by itself, without an end: who comes in for a time cannot leave one behind.
func (c *Ctx) lasting(action string) error {
	if !core.CanStation(c.User.Lasts(nil), c.Station.ID, action) {
		return bad("who_comes_in_for_a_time_cannot_make_this")
	}
	return nil
}

// whoComesIn lists the people, the DJs and the keys, and until when.
func whoComesIn(c *Ctx) error {
	type row struct {
		Kind    string     `json:"kind"` // user, dj, key
		ID      string     `json:"id"`
		Name    string     `json:"name"`
		What    string     `json:"what"` // the role, the station, or whose key it is
		Station string     `json:"station,omitempty"`
		From    *time.Time `json:"from"`
		Until   *time.Time `json:"until"`
		State   string     `json:"state"` // now, later, ended
		Live    bool       `json:"live"`
	}
	now := time.Now()
	out := []row{}
	add := func(r row, s model.Stay) {
		r.From, r.Until, r.State = s.From, s.Until, "now"
		if s.Early(now) {
			r.State = "later"
		} else if s.Over(now) {
			r.State = "ended"
		}
		out = append(out, r)
	}
	live := map[uint]bool{}
	for _, e := range c.App.Engines() {
		if l := e.Live(); l != nil {
			live[l.StreamerID] = true
		}
	}
	studio := map[string]uint{}
	var djs []model.Streamer
	c.DB.Order("station_id, display_name, username").Find(&djs)
	for _, d := range djs {
		if id, ok := strings.CutPrefix(d.Username, "studio-"); ok && live[d.ID] {
			studio[id] = d.StationID
		}
	}
	var us []model.User
	c.DB.Omit("Panel").Preload("Roles").Order("name, email").Find(&us)
	names := map[uint]string{}
	for i := range us {
		u := &us[i]
		names[u.ID] = u.Name
		if u.Name == "" {
			names[u.ID] = u.Email
		}
		for _, r := range u.Given {
			_, on := studio[itoa(u.ID)]
			add(row{Kind: "user", ID: itoa(u.ID), Name: names[u.ID], What: r.Name, Live: on}, u.Access[r.ID])
		}
	}
	for i := range djs {
		d := &djs[i]
		st := c.App.Engine(d.StationID).Station()
		if !d.IsActive || strings.HasPrefix(d.Username, "studio-") { // the last ones are the people above
			continue
		}
		add(row{Kind: "dj", ID: itoa(d.ID), Name: d.Name(), What: st.Name, Station: st.UUID, Live: live[d.ID]}, d.Span())
	}
	var ks []model.ApiKey
	c.DB.Order("created_at").Find(&ks)
	for _, k := range ks {
		add(row{Kind: "key", ID: k.ID, Name: k.Comment, What: names[k.UserID]}, model.Stay{From: k.StartsAt, Until: k.EndsAt})
	}
	return c.JSON(out)
}

// editKey changes when a key works. Only who signed in can: a key cannot make itself last longer.
func editKey(c *Ctx) error {
	if err := signedIn(c); err != nil {
		return err
	}
	var in struct {
		StartsAt *time.Time `json:"starts_at"`
		EndsAt   *time.Time `json:"ends_at"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	var k model.ApiKey
	if err := c.DB.Where("user_id = ? AND id = ?", c.User.ID, c.R.PathValue("id")).First(&k).Error; err != nil {
		return err
	}
	if err := checkSpan(model.Stay{From: k.StartsAt, Until: k.EndsAt}, model.Stay{From: in.StartsAt, Until: in.EndsAt}); err != nil {
		return err
	}
	k.StartsAt, k.EndsAt = in.StartsAt, in.EndsAt
	if err := c.DB.Model(&model.ApiKey{}).Where("id = ?", k.ID).Updates(map[string]any{"starts_at": k.StartsAt, "ends_at": k.EndsAt}).Error; err != nil {
		return err
	}
	c.App.DoorsChanged()
	c.Audit("update", "api_key", k.ID, k.Comment, map[string]any{"until": untilNote(k.EndsAt)})
	return c.JSON(k)
}

func untilNote(t *time.Time) string {
	if t == nil {
		return i18n.Note("goes_on_without_an_end")
	}
	return t.UTC().Format("2006-01-02 15:04 UTC")
}
