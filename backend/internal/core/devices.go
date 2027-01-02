package core

import (
	"cmp"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// What the team is told on their phones and computers, without an app and without Telegram: the same alerts of the browsers that the
// listeners have. Each person chooses what, and whether they may know it is looked at when it happens, not when they choose.

// DeviceKind is a kind of news. Who may do one of the actions may be told.
type DeviceKind struct {
	ID      string
	actions []string
	every   time.Duration // at most one in this time: the last one wins
	place   string        // the page of the station where it leads, when the news do not say it
}

var DeviceKinds = []DeviceKind{
	{"air", []string{"broadcast"}, 0, ""},
	{"guests", []string{"studio"}, 15 * time.Second, "studio"},
	{"requests", []string{"broadcast"}, 30 * time.Second, "inbox"},
	{"messages", []string{"studio"}, 30 * time.Second, "inbox"},
	{"approve", []string{"media", "playlists"}, 0, ""},
	{"station", []string{"view", "profile"}, 0, ""},
	{"team", []string{"streamers", "view"}, 0, "djs"},
	{"numbers", []string{"reports"}, 0, "stats"},
	{"server", []string{"logs"}, 0, ""},
}

// kindFor is the kind of what is told on Telegram too: it is written once, for both.
func kindFor(station uint, action string) string {
	switch {
	case station == 0:
		return "server"
	case action == "studio":
		return "messages"
	}
	if i := slices.IndexFunc(DeviceKinds, func(k DeviceKind) bool { return slices.Contains(k.actions, action) }); i >= 0 {
		return DeviceKinds[i].ID
	}
	return "station"
}

func kindNamed(id string) (k DeviceKind) {
	if i := slices.IndexFunc(DeviceKinds, func(k DeviceKind) bool { return k.ID == id }); i >= 0 {
		k = DeviceKinds[i]
	}
	return k
}

const (
	DevicesMost = 10 // for each person
	deviceLife  = 4 * time.Hour
)

// TeamNews is something to tell to the devices of the team.
type TeamNews struct {
	Station uint // 0: the server
	Kind    string
	Action  string                   // who may know
	User    uint                     // only to them
	Tag     string                   // the next one with the same tag takes its place on the phone
	Place   string                   // a page of the station. Empty: the one of the kind
	Stays   bool                     // on the screen, until they touch it
	Text    func(lang string) string // asked when it leaves. Empty: there is nothing to tell any more

	more int // how many others came while it waited
}

type deviceDesk struct {
	some atomic.Int32 // whether there is a device at all: 0 not known, 1 no, 2 yes
	mu   sync.Mutex
	last map[string]time.Time
	next map[string]TeamNews
}

// anyDevice costs nothing to who does not use them: everything that is told passes from here.
func (a *App) anyDevice() bool {
	d := &a.devices
	if d.some.Load() == 0 {
		var n int64
		if a.DB.Model(&model.Device{}).Limit(1).Count(&n).Error != nil {
			return false
		}
		d.some.Store(int32(1 + min(n, 1)))
	}
	return d.some.Load() == 2
}

// DevicesChanged makes it look again.
func (a *App) DevicesChanged() { a.devices.some.Store(0) }

// TellDevices writes to the phones and computers of the team. It returns at once.
func (a *App) TellDevices(n TeamNews) {
	if !a.anyDevice() {
		return
	}
	a = a.With(a.ctx) // it goes on after the request that made the news, and is no part of its change
	every := kindNamed(n.Kind).every
	if n.Tag == "" {
		if n.Tag = n.Kind; every == 0 { // two things to decide are two messages, and a room full of listeners is one
			n.Tag += "-" + utoa(uint(time.Now().UnixMilli()))
		}
	}
	n.Tag = utoa(n.Station) + "-" + n.Tag
	d := &a.devices
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.last == nil {
		d.last, d.next = map[string]time.Time{}, map[string]TeamNews{}
	}
	if left := every - time.Since(d.last[n.Tag]); every > 0 && left > 0 {
		if was, waiting := d.next[n.Tag]; waiting {
			n.more = was.more + 1
		} else {
			time.AfterFunc(left, func() {
				d.mu.Lock()
				n := d.next[n.Tag]
				delete(d.next, n.Tag)
				d.last[n.Tag] = time.Now()
				d.mu.Unlock()
				a.ringDevices(n)
			})
		}
		d.next[n.Tag] = n
		return
	}
	if every > 0 {
		d.last[n.Tag] = time.Now()
	}
	go a.ringDevices(n)
}

// wants tells whether a person is told a piece of news.
func wants(u *model.User, c *model.DeviceChoice, n *TeamNews) bool {
	if n.User != 0 && u.ID != n.User || slices.Contains(c.Off, n.Kind) || n.Station != 0 && slices.Contains(c.Stations, n.Station) {
		return false
	}
	return n.User != 0 || n.Station == 0 && CanGlobal(u, n.Action) || n.Station != 0 && CanStation(u, n.Station, n.Action)
}

// deviceMessage is what the phone shows: the station on top, and what happened below.
func (a *App) deviceMessage(n *TeamNews, text, lang string) PushMessage {
	m := PushMessage{Title: a.Settings().InstanceName, URL: "/system/status", Icon: "/icons/openregia-192.png", Tag: "team-" + n.Tag, Alarm: n.Stays, Again: true, Life: deviceLife}
	if n.Station != 0 {
		st := a.Engine(n.Station).Station()
		m.Title, m.URL = st.Name, strings.TrimSuffix("/station/"+st.UUID+"/"+cmp.Or(n.Place, kindNamed(n.Kind).place), "/")
		if st.Branding.Logo != "" {
			m.Icon = "/api/public/" + st.ShortName + "/branding/logo?v=" + st.Branding.Logo
		}
		text = strings.Replace(text, st.Name+": ", "", 1) // it is the title already
	}
	if n.Kind == "access" { // see access.go: whoever is told may see nothing of the server
		m.URL = "/stations"
	}
	// What is written for Telegram ends with the address of the page: here it is where the touch leads.
	if i := strings.LastIndexAny(text, "\n "); i >= 0 {
		if at := strings.TrimPrefix(text[i+1:], strings.TrimRight(a.Settings().BaseURL, "/")); strings.HasPrefix(at, "/station/") || strings.HasPrefix(at, "/system/") {
			m.URL, text = at, text[:i]
		}
	}
	m.Body = Clip(strings.TrimSpace(text), 600) // a message of the browsers can be of 4 KB in all
	if n.more > 0 && n.Kind == "messages" {     // the others say how many they are by themselves
		m.Body += "\n" + i18n.Plural(lang, float64(n.more), "and_n_more_like_this", "n", n.more)
	}
	return m
}

func (a *App) ringDevices(n TeamNews) {
	defer caught("devices")
	if n.Text == nil {
		return
	}
	var all []model.Device
	q := a.DB.Order("id")
	if n.User != 0 {
		q = q.Where("user_id = ?", n.User)
	}
	if q.Find(&all).Error != nil || len(all) == 0 {
		return
	}
	lang := map[uint]string{} // of who is told
	say := map[string]PushMessage{}
	for i := range all {
		id := all[i].UserID
		if _, seen := lang[id]; seen {
			continue
		}
		lang[id] = ""
		var c model.DeviceChoice
		a.DB.Where("user_id = ?", id).Limit(1).Find(&c)
		if u, err := a.UserByID(id); err == nil && wants(u, &c, &n) {
			l := cmp.Or(u.Locale, all[i].Locale, a.Settings().Locale)
			if _, ready := say[l]; !ready {
				text := n.Text(l)
				if text == "" {
					return
				}
				say[l] = a.deviceMessage(&n, text, l)
			}
			lang[id] = l
		}
	}
	all = slices.DeleteFunc(all, func(d model.Device) bool { return lang[d.UserID] == "" })
	for _, wait := range append([]time.Duration{0}, tellAgain...) { // a notice is written once: when the line is down it must not get lost
		if len(all) == 0 {
			return
		}
		select {
		case <-a.ctx.Done():
			return
		case <-time.After(wait):
		}
		all = a.ringSome(all, func(d *model.Device) PushMessage { return say[lang[d.UserID]] })
	}
	if len(all) > 0 {
		slog.Warn("a notice did not reach some devices", "kind", n.Kind, "devices", len(all))
	}
}

// ringSome writes to some devices, a few at a time, and gives back those that have to be tried again.
func (a *App) ringSome(all []model.Device, message func(*model.Device) PushMessage) []model.Device {
	var wg sync.WaitGroup
	room := make(chan struct{}, 8)
	again := make([]bool, len(all))
	for i := range all {
		d := &all[i]
		room <- struct{}{}
		wg.Go(func() {
			defer func() { <-room }()
			switch gone, err := a.sendPush(&model.PushSub{Endpoint: d.Endpoint, Key: d.Key, Auth: d.Auth}, message(d)); {
			case gone: // they took the permission away, or the browser is not there any more
				a.DB.Delete(d)
				a.DevicesChanged()
			case err != nil:
				again[i] = true
			default:
				a.DB.Model(d).Update("rang_at", time.Now())
			}
		})
	}
	wg.Wait()
	out := []model.Device{}
	for i := range all {
		if again[i] {
			out = append(out, all[i])
		}
	}
	return out
}

// TryDevice writes to one device at once, and says how it went.
func (a *App) TryDevice(d *model.Device, lang string) error {
	m := a.deviceMessage(&TeamNews{Tag: "try"}, "🔔 "+i18n.T(lang, "this_is_how_it_looks"), lang)
	m.URL = "/account/notifications"
	gone, err := a.sendPush(&model.PushSub{Endpoint: d.Endpoint, Key: d.Key, Auth: d.Auth}, m)
	if gone {
		a.DB.Delete(d)
		a.DevicesChanged()
		return i18n.Err("this_device_does_not_want_them_any_more")
	}
	if err == nil {
		a.DB.Model(d).Update("rang_at", time.Now())
	}
	return err
}

// SaveDevice adds a device, or says again whose it is: one that changes hands belongs to who signed in last.
func (a *App) SaveDevice(d *model.Device) error {
	if !PushAllowed(d.Endpoint) || len(d.Key) > 200 || len(d.Auth) > 100 {
		return i18n.Err("this_browser_cannot_receive_alerts")
	}
	var old model.Device
	if a.DB.Where("endpoint = ?", d.Endpoint).Limit(1).Find(&old).RowsAffected > 0 {
		d.ID, d.CreatedAt, d.RangAt = old.ID, old.CreatedAt, old.RangAt
		if old.UserID != d.UserID {
			d.CreatedAt, d.RangAt = time.Now(), nil
		}
		return a.DB.Save(d).Error
	}
	var n int64
	if a.DB.Model(&model.Device{}).Where("user_id = ?", d.UserID).Count(&n); n >= DevicesMost {
		return i18n.Err("n_devices_at_most", "n", DevicesMost)
	}
	defer a.DevicesChanged()
	return a.DB.Create(d).Error
}

// ForgetDevices takes away the devices of a person: those of one session, those of every other one (but), or all of them.
func (a *App) ForgetDevices(user uint, session, but string) {
	q := a.DB.Where("user_id = ?", user)
	if session != "" {
		q = q.Where("session = ?", session)
	}
	if but != "" {
		q = q.Where("session <> ?", but)
	}
	if q.Delete(&model.Device{}).RowsAffected > 0 {
		a.DevicesChanged()
	}
}

// MayHear are the kinds of news that somebody may be told, with what they are allowed to do today.
func (a *App) MayHear(u *model.User) []string {
	out := []string{}
	for _, k := range DeviceKinds {
		if slices.ContainsFunc(k.actions, func(action string) bool {
			if k.ID == "server" {
				return CanGlobal(u, action)
			}
			return slices.ContainsFunc(a.Engines(), func(e *Engine) bool { return CanStation(u, e.id, action) })
		}) {
			out = append(out, k.ID)
		}
	}
	return out
}

const (
	airGone = 20 * time.Second // a station that starts again with new settings is not news
	airBack = time.Minute      // and one that falls again at once has not come back
)

// tellTeam tells when a station stops and does not come back by itself, and then when it is back for good.
func (e *Engine) tellTeam(trigger string) {
	if trigger != "station_offline" && trigger != "station_online" || !e.app.anyDevice() {
		return
	}
	on, now := trigger == "station_online", time.Now().UnixNano()
	wait := airGone
	if on {
		wait = airBack
	}
	if on && e.offAt.Load() != toldOff || !on && !e.offAt.CompareAndSwap(0, now) {
		return
	}
	select {
	case <-e.quit:
		return
	case <-e.app.ctx.Done(): // OpenRegia is being updated: see leave
		return
	case <-time.After(wait):
	}
	n := TeamNews{Station: e.id, Kind: "air", Tag: "air", Action: "broadcast"}
	switch up := e.Running(); {
	case on && up && e.offAt.CompareAndSwap(toldOff, 0):
		n.Text = func(l string) string { return "✅ " + i18n.T(l, "the_station_is_back_on_air") }
	case !on && up:
		e.offAt.CompareAndSwap(now, 0)
	case !on && e.offAt.CompareAndSwap(now, toldOff):
		n.Stays, n.Text = true, func(l string) string { return "📴 " + i18n.T(l, "the_station_is_off_air_now") }
	}
	if n.Text != nil {
		e.app.TellDevices(n)
	}
}

const toldOff = -1 // in offAt: they know

// TellRequests tells that somebody asked for a track, or wrote with it, and that it waits for a yes.
func (a *App) TellRequests(station uint) {
	a.TellDevices(TeamNews{Station: station, Kind: "requests", Action: "broadcast", Text: func(lang string) string {
		var l []model.SongRequest
		a.DB.Preload("Media").Where("station_id = ? AND played_at IS NULL AND NOT accepted AND created_at > ?", station, time.Now().Add(-24*time.Hour)).Order("id DESC").Limit(100).Find(&l)
		if len(l) == 0 {
			return "" // somebody has decided already
		}
		s := "🎵 "
		if r := l[0]; r.Media != nil {
			s += cmp.Or(r.Name, i18n.T(lang, "a_listener")) + ": " + strings.Trim(r.Media.Artist+" – "+r.Media.Title, " –")
			if r.Message != "" {
				s += "\n“" + r.Message + "”"
			}
			s += "\n"
		}
		return s + i18n.Plural(lang, float64(len(l)), "n_requests_wait_for_your_yes", "n", len(l))
	}})
}
