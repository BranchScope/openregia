package core

import (
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/mqtt"
	"openregia/internal/vault"
)

// The "on air" light. A station tells a broker (MQTT) how things are, and Home Assistant finds it there by itself: lamps and
// displays follow it, and its buttons come back here. The keys of a Stream Deck do the same with an address each: see api/home.go.
// A station without a broker has nothing running, and asks nothing to the database.

// ---------------------------------------------------------------- the desk of who is live from the Studio

// desk is what the page of who is live says of itself, and how a key outside of it gets there.
type desk struct {
	mu    sync.Mutex
	open  *Live              // the show with the microphone open
	pages map[uint]*deskPage // by who is there: somebody else may be getting ready
}

type deskPage struct{ tell func(any) }

// AtDesk is called when the page of somebody live is connected. Two connections can overlap when a line drops: the last one counts.
func (e *Engine) AtDesk(dj uint, tell func(any)) (leave func()) {
	d := &e.desk
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.pages == nil {
		d.pages = map[uint]*deskPage{}
	}
	p := &deskPage{tell}
	d.pages[dj] = p
	return func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.pages[dj] == p {
			delete(d.pages, dj)
		}
	}
}

// Mic says that the microphone of a show was opened or closed.
func (e *Engine) Mic(l *Live, on bool) {
	d := &e.desk
	d.mu.Lock()
	was := d.open == l
	if d.open = nil; on {
		d.open = l
	}
	d.mu.Unlock()
	if was != on {
		e.app.Bus.Publish(e.id, "mic", map[string]bool{"on": on}, false)
	}
}

// MicOpen tells whether the microphone is open now. A show that is over, or made with another program, has none that we know of.
func (e *Engine) MicOpen() bool {
	e.desk.mu.Lock()
	l := e.desk.open
	e.desk.mu.Unlock()
	return l != nil && e.Live() == l
}

// deskPage is the page of who is live, if they are live from the Studio.
func (e *Engine) deskPage() *deskPage {
	l := e.Live()
	if l == nil {
		return nil
	}
	e.desk.mu.Lock()
	defer e.desk.mu.Unlock()
	return e.desk.pages[l.StreamerID]
}

// DeskOpen tells whether who is live is at the desk of the Studio.
func (e *Engine) DeskOpen() bool { return e.deskPage() != nil }

// TellDesk writes to that page.
func (e *Engine) TellDesk(v any) bool {
	p := e.deskPage()
	if p != nil {
		p.tell(v)
	}
	return p != nil
}

func (e *Engine) toDesk(do string, pad uint) bool {
	return e.TellDesk(map[string]any{"type": "press", "do": do, "pad": pad})
}

// Press does what a key outside of the control panel asks. now: a jingle cuts the track that is playing.
func (e *Engine) Press(do string, target uint, now bool) error {
	a := e.app
	if a.Passive() {
		return i18n.Err("this_is_the_standby_server_make")
	}
	switch do {
	case "skip":
		return e.Skip()
	case "mic":
		if !e.toDesk("mic", 0) {
			return i18n.Err("nobody_is_live_from_the_studio")
		}
		return nil
	case "pad":
		var p model.Pad
		var m model.Media
		if a.DB.Where("station_id = ?", e.id).Limit(1).Find(&p, target).RowsAffected == 0 || a.DB.Where("storage_id = ?", e.Station().MediaStorageID).Limit(1).Find(&m, p.MediaID).RowsAffected == 0 {
			return i18n.Err("what_it_should_act_on_is_gone")
		}
		if e.toDesk("pad", p.ID) {
			return nil
		}
		if e.isLive() { // with a program of their own: it would play when they leave
			return i18n.Err("nobody_is_live_from_the_studio")
		}
		q := e.itemFor(&m, nil)
		q.IsJingle, q.Log = true, []string{i18n.Note("chosen_by_hand_next_track")}
		if now {
			q.Log = []string{i18n.Note("chosen_by_hand_right_away")}
		}
		return e.PlayFirst([]*model.QueueItem{q}, now)
	case "automation":
		var x model.Automation
		if a.DB.Where("station_id = ?", e.id).Limit(1).Find(&x, target).RowsAffected == 0 {
			return i18n.Err("what_it_should_act_on_is_gone")
		}
		return a.RunAutomation(x)
	}
	return nil // a key that only shows something
}

// PadName is what is written on the button of a jingle.
func PadName(p *model.Pad) string {
	if p.Label == "" && p.Media != nil {
		return cmp.Or(p.Media.Title, "—")
	}
	return p.Label
}

// Pads are the jingles on the buttons of the Studio.
func (e *Engine) Pads() (out []model.Pad, err error) {
	return out, e.app.DB.Preload("Media").Where("station_id = ?", e.id).Order("position, id").Find(&out).Error
}

// ---------------------------------------------------------------- the brokers

const (
	homeSoon   = 300 * time.Millisecond // what changes together leaves together
	homePeople = 10 * time.Second       // between a number of listeners and the next
	homeAgain  = 30 * time.Second       // everything is looked at again: the jingles say nothing when they change
	homeRetry  = time.Minute            // at most, between a try and the next
	homeFinder = "homeassistant"        // where Home Assistant looks for new devices
)

type homes struct {
	turn sync.Mutex // one change at a time
	mu   sync.Mutex
	on   map[uint]*home // by station
}

type home struct {
	e     *Engine
	set   model.SmartHome
	stop  context.CancelFunc
	done  chan struct{}
	leave bool // for good: what was written in the broker goes away too

	mu    sync.Mutex
	since time.Time // zero: it is not connected
	err   string
}

// HomeState is how it goes.
type HomeState struct {
	Since *time.Time `json:"since"`
	Error string     `json:"error"`
}

// HomeState tells how the broker of this station is doing.
func (e *Engine) HomeState() (s HomeState) {
	e.app.homes.mu.Lock()
	h := e.app.homes.on[e.id]
	e.app.homes.mu.Unlock()
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if s.Error = h.err; !h.since.IsZero() {
		t := h.since
		s.Since = &t
	}
	return
}

// TendHomes connects the stations that have a broker, and lets the others go.
func (a *App) TendHomes() {
	x := &a.homes
	x.turn.Lock()
	defer x.turn.Unlock()
	want, off := map[uint]model.SmartHome{}, a.ctx.Err() != nil || a.Passive()
	if !off {
		var l []model.SmartHome
		if a.DB.Where("is_enabled").Find(&l).Error != nil {
			return // the database is away: they go on as they are
		}
		for _, h := range l {
			want[h.StationID] = h
		}
	}
	x.mu.Lock()
	now := maps.Clone(x.on)
	x.mu.Unlock()
	for id, h := range now {
		if s, ok := want[id]; ok && s == h.set {
			delete(want, id)
			continue
		} else {
			// Another password is still the same place: the lamps keep their name and their history.
			h.leave = !off && (!ok || s.Address != h.set.Address || s.Topic != h.set.Topic || h.set.Buttons && !s.Buttons)
		}
		h.stop()
		<-h.done
		x.mu.Lock()
		delete(x.on, id)
		x.mu.Unlock()
	}
	for id, s := range want {
		h := &home{e: a.Engine(id), set: s, done: make(chan struct{})}
		var ctx context.Context
		ctx, h.stop = context.WithCancel(context.Background())
		x.mu.Lock()
		if x.on == nil {
			x.on = map[uint]*home{}
		}
		x.on[id] = h
		x.mu.Unlock()
		go h.run(ctx)
	}
}

var homeTopic = regexp.MustCompile(`^[A-Za-z0-9_-]+(/[A-Za-z0-9_-]+){0,5}$`)

// CheckHome refuses what could never work.
func (a *App) CheckHome(s *model.SmartHome) error {
	s.Address, s.Topic, s.User = strings.TrimSpace(s.Address), strings.Trim(strings.TrimSpace(s.Topic), "/"), strings.TrimSpace(s.User)
	if s.Address == "" && !s.IsEnabled {
		return nil
	}
	host, port, err := homeAddress(s)
	if err != nil {
		return err
	}
	if err := a.CheckAddress("tcp://" + net.JoinHostPort(host, port)); err != nil {
		return err
	}
	if len(s.Topic) > 120 || !homeTopic.MatchString(s.Topic) || s.Topic == homeFinder || strings.HasPrefix(s.Topic, homeFinder+"/") {
		return i18n.Err("the_topic_can_have_letters_and_numbers")
	}
	return nil
}

func homeAddress(s *model.SmartHome) (host, port string, err error) {
	at := s.Address
	for _, p := range []string{"mqtt://", "mqtts://", "tcp://", "ssl://"} {
		at = strings.TrimPrefix(at, p)
	}
	at = strings.TrimSuffix(at, "/")
	if host, port, err = net.SplitHostPort(at); err != nil {
		host, port = strings.Trim(at, "[]"), "1883"
		if s.Secure {
			port = "8883"
		}
	}
	if n, e := strconv.Atoi(port); e != nil || n < 1 || n > 65535 || host == "" || strings.ContainsAny(host, "/@ ?#") {
		return "", "", i18n.Err("invalid_address")
	}
	return host, port, nil
}

func (h *home) run(ctx context.Context) {
	defer close(h.done)
	for wait := 2 * time.Second; ; wait = min(wait*2, homeRetry) {
		began := time.Now()
		err := h.talk(ctx)
		if ctx.Err() != nil {
			return
		}
		h.mu.Lock()
		fresh := h.err == "" || !h.since.IsZero()
		h.since, h.err = time.Time{}, homeTrouble(err)
		h.mu.Unlock()
		if fresh { // once, not at every try
			slog.Warn("the smart home does not answer", "station", h.e.id, "err", err)
			h.e.app.Bus.Publish(h.e.id, "home", nil, false)
		}
		if time.Since(began) > time.Minute {
			wait = 2 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func homeTrouble(err error) string {
	switch {
	case errors.Is(err, mqtt.ErrPassword):
		return i18n.Note("the_broker_wants_another_password")
	case errors.Is(err, mqtt.ErrNotMQTT):
		return i18n.Note("there_is_no_mqtt_broker_at_this_address")
	case err == nil:
		return i18n.Note("the_broker_closed_the_connection")
	}
	if s := Explain(err); s != err.Error() {
		return s
	}
	return i18n.Note("the_broker_closed_the_connection")
}

// talk is one connection, from its beginning to its end.
func (h *home) talk(ctx context.Context) error {
	e, a := h.e, h.e.app
	host, port, err := homeAddress(&h.set)
	if err != nil {
		return err
	}
	if vault.Locked(h.set.Password) {
		return i18n.Err("a_key_is_locked")
	}
	dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	c, err := a.outDialer().DialContext(dctx, "tcp", net.JoinHostPort(host, port))
	if err != nil {
		return err
	}
	defer c.Close()
	if h.set.Secure {
		t := tls.Client(c, &tls.Config{ServerName: host})
		if err := t.HandshakeContext(dctx); err != nil {
			return err
		}
		c = t
	}
	pressed := make(chan mqtt.Message, 4) // who leans on a button is not heard twenty times
	st := e.Station()
	x, err := mqtt.Dial(c, mqtt.Hello{ID: "openregia-" + homeID(&st), User: h.set.User, Password: h.set.Password, Topic: h.set.Topic + "/status", Last: "offline"}, func(m mqtt.Message) {
		if m.Retained { // somebody pressed it once, and left it written there
			return
		}
		select {
		case pressed <- m:
		default:
		}
	})
	if err != nil {
		return err
	}
	defer x.Close()
	presser, rest := context.WithCancel(ctx)
	defer rest()
	go func() {
		for {
			select {
			case <-presser.Done():
				return
			case m := <-pressed:
				h.press(m.Topic)
			}
		}
	}()
	told := map[string]string{} // what the broker knows, by topic
	tell := func(topic, s string) error {
		if was, ok := told[topic]; ok && was == s {
			return nil
		}
		told[topic] = s
		return x.Publish(topic, s, true)
	}
	news, unsubscribe := a.Bus.Subscribe()
	defer unsubscribe()
	all := func() error {
		pads, err := e.Pads()
		if err != nil {
			return nil // the database is away: the jingles stay as they were
		}
		now := h.things(pads)
		for t := range told {
			if _, ok := now[t]; !ok && strings.HasPrefix(t, homeFinder+"/") {
				if err := tell(t, ""); err != nil {
					return err
				}
				delete(told, t)
			}
		}
		for t, s := range now {
			if err := tell(t, s); err != nil {
				return err
			}
		}
		return nil
	}
	var people time.Time
	state := func() error {
		for k, s := range e.homeState() {
			if k == "listeners" {
				if time.Since(people) < homePeople && told[h.set.Topic+"/"+k] != "" {
					continue
				}
				people = time.Now()
			}
			if err := tell(h.set.Topic+"/"+k, s); err != nil {
				return err
			}
		}
		return nil
	}
	if err := all(); err != nil {
		return err
	}
	if h.set.Buttons {
		if err := x.Subscribe(h.set.Topic+"/skip/press", h.set.Topic+"/jingle/+/press"); err != nil {
			return err
		}
	}
	if err := state(); err != nil {
		return err
	}
	if err := tell(h.set.Topic+"/status", "online"); err != nil {
		return err
	}
	h.mu.Lock()
	h.since, h.err = time.Now(), ""
	h.mu.Unlock()
	a.Bus.Publish(e.id, "home", nil, false)
	slog.Info("the smart home is connected", "station", e.id)
	again := time.NewTicker(homeAgain)
	defer again.Stop()
	var soon <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			if h.leave {
				for t := range told {
					_ = x.Publish(t, "", true)
				}
			} else {
				_ = tell(h.set.Topic+"/status", "offline")
			}
			return ctx.Err()
		case <-x.Done():
			return x.Wait(ctx)
		case ev := <-news:
			if ev.Station != e.id {
				continue
			}
			switch ev.Type {
			case "mic": // a lamp that is late is of no use
				if err := state(); err != nil {
					return err
				}
			case "nowplaying", "status", "live", "silence", "listeners":
				if soon == nil {
					soon = time.After(homeSoon)
				}
			}
		case <-soon:
			soon = nil
			if err := state(); err != nil {
				return err
			}
		case <-again.C:
			if err := all(); err != nil {
				return err
			}
			if err := state(); err != nil {
				return err
			}
		}
	}
}

func (h *home) press(topic string) {
	rest, ok := strings.CutPrefix(topic, h.set.Topic+"/")
	if !ok || !h.set.Buttons {
		return
	}
	var err error
	if id, is := strings.CutPrefix(rest, "jingle/"); is {
		n, _ := strconv.ParseUint(strings.TrimSuffix(id, "/press"), 10, 32)
		err = h.e.Press("pad", uint(n), h.set.Now)
	} else if rest == "skip/press" {
		err = h.e.Press("skip", 0, false)
	}
	if err != nil {
		slog.Warn("a button of the smart home did nothing", "station", h.e.id, "err", i18n.Error("en", err))
	}
}

func onOff(on bool) string {
	if on {
		return "ON"
	}
	return "OFF"
}

// homeState is what the lamps and the displays show.
func (e *Engine) homeState() map[string]string {
	np := e.NowPlaying()
	e.mu.Lock()
	silent := e.silent
	e.mu.Unlock()
	title := ""
	if np.Now != nil {
		title = np.Now.Text
	}
	return map[string]string{"on_air": onOff(np.Online), "live": onOff(np.Live.Active), "microphone": onOff(e.MicOpen()), "silence": onOff(silent && e.Running()),
		"host": cmp.Or(Clip(np.Live.Streamer, 250), "—"), "title": cmp.Or(Clip(title, 250), "—"), "listeners": strconv.Itoa(np.Listeners.Total)} // Home Assistant takes up to 255 letters, and an empty text for "unknown"
}

// homeID tells the stations apart, in the same broker, whatever they are called.
func homeID(st *model.Station) string { return strings.ReplaceAll(st.UUID, "-", "")[:12] }

// things are what Home Assistant finds: a device for the station, with its lamps and its buttons.
// https://www.home-assistant.io/integrations/mqtt/#mqtt-discovery
func (h *home) things(pads []model.Pad) map[string]string {
	st, a, out := h.e.Station(), h.e.app, map[string]string{}
	node := "openregia_" + homeID(&st)
	device := map[string]any{"identifiers": []string{node}, "name": st.Name, "manufacturer": "OpenRegia", "model": a.T("radio_station"), "sw_version": Version}
	if u := a.URL("/" + st.ShortName); strings.HasPrefix(u, "http") {
		device["configuration_url"] = u
	}
	add := func(kind, id, name string, more map[string]any) {
		c := map[string]any{"name": name, "unique_id": node + "_" + id, "device": device, "availability_topic": h.set.Topic + "/status"}
		maps.Copy(c, more)
		b, _ := json.Marshal(c)
		out[homeFinder+"/"+kind+"/"+node+"/"+id+"/config"] = string(b)
	}
	lamp := func(id, name, icon string, more map[string]any) {
		c := map[string]any{"state_topic": h.set.Topic + "/" + id, "icon": icon}
		maps.Copy(c, more)
		add("binary_sensor", id, name, c)
	}
	lamp("on_air", a.T("home_on_air"), "mdi:radio-tower", nil)
	lamp("live", a.T("home_live"), "mdi:broadcast", nil)
	lamp("microphone", a.T("home_microphone"), "mdi:microphone", nil)
	lamp("silence", a.T("home_silence"), "mdi:volume-off", map[string]any{"device_class": "problem"})
	add("sensor", "host", a.T("home_host"), map[string]any{"state_topic": h.set.Topic + "/host", "icon": "mdi:account-voice"})
	add("sensor", "title", a.T("home_title"), map[string]any{"state_topic": h.set.Topic + "/title", "icon": "mdi:music"})
	add("sensor", "listeners", a.T("home_listeners"), map[string]any{"state_topic": h.set.Topic + "/listeners", "icon": "mdi:headphones", "state_class": "measurement"})
	if !h.set.Buttons {
		return out
	}
	add("button", "skip", a.T("home_skip"), map[string]any{"command_topic": h.set.Topic + "/skip/press", "icon": "mdi:skip-next"})
	for i := range pads {
		id := utoa(pads[i].ID)
		add("button", "jingle_"+id, PadName(&pads[i]), map[string]any{"command_topic": h.set.Topic + "/jingle/" + id + "/press", "icon": "mdi:bell-ring"})
	}
	return out
}
