package api

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The phones and computers where who manages a station is told what happens: see core/devices.go.

func (s *Server) deviceRoutes() {
	s.handle("GET", "/api/me/devices", "user", "my_notifications", myDevices)
	s.handle("POST", "/api/me/devices", "user", "receive_notifications_on_this_device", s.addDevice)
	s.handle("PUT", "/api/me/devices/choice", "user", "choose_my_notifications", chooseNews)
	s.handle("POST", "/api/me/devices/{id}/try", "user", "try_a_notification", s.tryDevice)
	s.handle("DELETE", "/api/me/devices/{id}", "user", "remove_a_device", removeDevice)
	s.handle("GET", "/api/manifest.webmanifest", "public", "manifest_to_install_the_panel", panelManifest)
}

func myDevices(c *Ctx) error {
	l := []model.Device{}
	c.DB.Where("user_id = ?", c.User.ID).Order("id").Find(&l)
	for i := range l {
		l[i].Here = c.Session != nil && l[i].Session == c.Session.ID
	}
	var x model.DeviceChoice
	c.DB.Where("user_id = ?", c.User.ID).Limit(1).Find(&x)
	key, err := c.App.PushKey()
	if err != nil {
		return err
	}
	type station struct {
		ID   uint   `json:"id"`
		Name string `json:"name"`
	}
	all := []station{}
	for _, e := range c.App.Engines() {
		if st := e.Station(); st.ID != 0 && core.CanStation(c.User, st.ID, "view") {
			all = append(all, station{st.ID, st.Name})
		}
	}
	slices.SortFunc(all, func(a, b station) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return c.JSON(map[string]any{"key": key, "devices": l, "kinds": c.App.MayHear(c.User), "off": none(x.Off), "silent": none(x.Stations), "stations": all})
}

func none[T any](l []T) []T {
	if l == nil {
		return []T{}
	}
	return l
}

func (s *Server) addDevice(c *Ctx) error {
	if err := signedIn(c); err != nil { // a key of the API has no browser, and no way to sign out
		return err
	}
	var in struct {
		Endpoint string
		Keys     struct{ P256dh, Auth string }
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !s.limit.Allow("device:"+itoa(c.User.ID), 60, time.Hour) {
		return errSlow
	}
	ua := core.ParseUA(c.R.UserAgent())
	d := &model.Device{CreatedAt: time.Now(), UserID: c.User.ID, Session: c.Session.ID, Endpoint: in.Endpoint, Key: in.Keys.P256dh, Auth: in.Keys.Auth, Name: clip(strings.Trim(ua.Client+" · "+ua.OS, " ·"), 80), Locale: c.Lang()}
	if err := c.App.SaveDevice(d); err != nil {
		return err
	}
	d.Here = true
	return c.JSON(d)
}

func (s *Server) tryDevice(c *Ctx) error {
	var d model.Device
	if c.DB.Where("user_id = ? AND id = ?", c.User.ID, c.ID("id")).Limit(1).Find(&d).RowsAffected == 0 {
		return errNotFound
	}
	if !s.limit.Allow("try-device:"+itoa(c.User.ID), 10, 10*time.Minute) {
		return errSlow
	}
	if err := c.App.TryDevice(&d, cmp.Or(c.User.Locale, d.Locale, c.Lang())); err != nil {
		return err
	}
	return c.OK()
}

func removeDevice(c *Ctx) error {
	c.DB.Where("user_id = ? AND id = ?", c.User.ID, c.ID("id")).Delete(&model.Device{})
	c.App.DevicesChanged()
	return c.OK()
}

func chooseNews(c *Ctx) error {
	var in struct {
		Off    []string
		Silent []uint
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	in.Off = slices.DeleteFunc(in.Off, func(k string) bool {
		return !slices.ContainsFunc(core.DeviceKinds, func(x core.DeviceKind) bool { return x.ID == k })
	})
	in.Silent = slices.DeleteFunc(in.Silent, func(id uint) bool { return !core.CanStation(c.User, id, "view") })
	slices.Sort(in.Off)
	slices.Sort(in.Silent)
	if err := c.DB.Save(&model.DeviceChoice{UserID: c.User.ID, Off: none(slices.Compact(in.Off)), Stations: none(slices.Compact(in.Silent))}).Error; err != nil {
		return err
	}
	return c.OK()
}

// panelManifest makes an app of the control panel: on iPhone only the pages on the Home Screen receive notifications.
func panelManifest(c *Ctx) error {
	c.W.Header().Set("Content-Type", "application/manifest+json")
	name := c.App.Settings().InstanceName
	icon := func(size string) map[string]string {
		return map[string]string{"src": "/icons/openregia-" + size + ".png", "sizes": size + "x" + size, "type": "image/png", "purpose": "any maskable"}
	}
	return c.JSON(map[string]any{"name": name, "short_name": name, "id": "/stations", "start_url": "/stations", "scope": "/", "display": "standalone", "background_color": "#10343a", "theme_color": "#10343a", "icons": []any{icon("192"), icon("512")}})
}

// tellWaiting tells who can host that somebody came with the link of a guest, and nobody is in the studio.
func (s *Server) tellWaiting(station uint) {
	s.app.TellDevices(core.TeamNews{Station: station, Kind: "guests", Action: "studio", Text: func(lang string) string {
		names := []string{}
		s.rooms.mu.Lock()
		for _, x := range s.rooms.link {
			if x.station == station && x.host == nil {
				for _, g := range x.guests {
					if g.seat.Load() != nil && !g.beside {
						names = append(names, g.name)
					}
				}
			}
		}
		s.rooms.mu.Unlock()
		if len(names) == 0 { // the host has arrived, or they have left
			return ""
		}
		slices.Sort(names)
		return "🎙️ " + i18n.T(lang, "waiting_in_the_studio_names", "names", strings.Join(names, ", "))
	}})
}
