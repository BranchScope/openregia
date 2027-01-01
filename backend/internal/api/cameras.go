package api

import (
	"crypto/subtle"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"openregia/internal/core"
	"openregia/internal/model"
	"openregia/internal/rtc"
)

// Phones used as the cameras of a show. Each one sends its picture once, and the browser of the host gets them all and decides which
// one is seen: nothing is encoded here. A phone also says how loud it is around it, as a number: its sound never leaves it.

const maxCameras = 6

type filmSets struct {
	app  *core.App
	mu   sync.Mutex
	host map[string]*filmSet // by who hosts
	link map[string]*filmSet // by the secret of the link
}

type filmSet struct {
	token   string
	station uint
	host    *seat
	hall    *rtc.Hall
	desk    *rtc.Seat
	cams    map[string]*person
	left    time.Time
}

func (s *Server) cameraRoutes() {
	s.films.app = s.app
	s.handle("GET", station+"/studio/cameras", "station:studio", "phones_used_as_cameras_websocket", func(c *Ctx) error {
		s.filming(c, func(roomMsg) (string, error) { return "user-" + itoa(c.Station.ID) + "-" + itoa(c.User.ID), nil })
		return nil
	})
	s.handle("GET", "/api/public/{station}/studio/cameras", "public", "phones_used_as_cameras_with_dj", func(c *Ctx) error {
		s.filming(c, func(m roomMsg) (string, error) {
			var d *model.Streamer
			d, err := s.dj(c, c.App.AuthStreamer, m.User, m.Password)
			if err != nil {
				return "", err
			}
			return "dj-" + itoa(c.Station.ID) + "-" + itoa(d.ID), nil
		})
		return nil
	})
	s.handle("GET", "/api/public/{station}/film", "public", "be_a_camera_of_a_live_show", s.phoneFilms)
}

// enter gives the set of a host, the same as before if it has not been too long. renew: with another link, and nobody in it.
func (r *filmSets) enter(owner string, station uint, host *seat, renew bool) *filmSet {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.host == nil {
		r.host, r.link = map[string]*filmSet{}, map[string]*filmSet{}
	}
	for k, x := range r.host {
		if x.host == nil && time.Since(x.left) > roomLasts {
			delete(r.host, k)
			delete(r.link, x.token)
		}
	}
	x := r.host[owner]
	if x == nil {
		x = &filmSet{token: core.Token(16), station: station, cams: map[string]*person{}, hall: r.app.RTC.NewHall()}
		r.host[owner], r.link[x.token] = x, x
	}
	if x.host != nil && x.host != host {
		x.host.send(roomMsg{Type: "moved"})
		x.host.leave()
	}
	x.host = host
	if x.desk == nil {
		x.desk = x.hall.Sit("host", "host", rtc.Desk, r.told(x, func() *seat { return x.host }))
	}
	if renew {
		delete(r.link, x.token)
		x.token = core.Token(16)
		r.link[x.token] = x
		for _, g := range x.cams {
			g.send(roomMsg{Type: "out"})
			r.drop(x, g)
		}
	}
	return x
}

// drop frees the place of a phone. With r.mu held.
func (r *filmSets) drop(x *filmSet, g *person) {
	if x.cams[g.id] != g {
		return
	}
	delete(x.cams, g.id)
	if g.gone != nil {
		g.gone.Stop()
	}
	if s := g.seat.Load(); s != nil {
		s.leave()
	}
	go g.line.Leave()
	if x.host != nil {
		x.host.send(roomMsg{Type: "gone", ID: g.id})
	}
}

// told writes to somebody what changes in their line.
func (r *filmSets) told(x *filmSet, who func() *seat) func(rtc.Event) {
	return func(e rtc.Event) {
		r.mu.Lock()
		defer r.mu.Unlock()
		if s := who(); s != nil && e.Slots != nil {
			s.send(roomMsg{Type: "slots", Data: must(e.Slots), On: e.Line})
		}
	}
}

func must(v any) json.RawMessage { b, _ := json.Marshal(v); return b }

// filming is the side of the desk.
func (s *Server) filming(c *Ctx, who func(roomMsg) (string, error)) {
	r := &s.films
	var x *filmSet
	var me *seat
	s.talk(c, soundMax, func(m roomMsg, p *seat) error {
		owner, err := who(m)
		if err != nil {
			return err
		}
		if r.app.RTC == nil {
			return bad("this_server_cannot_take_phones_as_cameras")
		}
		me = p
		x = r.enter(owner, c.Station.ID, p, m.On)
		r.mu.Lock()
		defer r.mu.Unlock()
		p.send(roomMsg{Type: "room", Token: x.token})
		ids := []string{}
		for id := range x.cams {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids { // still here from before
			p.send(roomMsg{Type: "guest", ID: id, Name: x.cams[id].name})
			x.cams[id].send(roomMsg{Type: "host", On: true})
		}
		go x.desk.Again()
		return nil
	}, func(m roomMsg) {
		if m.Type == "line" {
			s.openLine(c, x.desk, me, m)
			return
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		g := x.cams[m.ID]
		if g == nil {
			return
		}
		switch m.Type {
		case "air":
			g.send(roomMsg{Type: "air", On: m.On})
		case "out":
			g.send(roomMsg{Type: "out"})
			r.drop(x, g)
		}
	}, func([]byte) {})
	if x == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if x.host != me {
		return
	}
	x.host, x.left = nil, time.Now()
	time.AfterFunc(awayLasts, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if x.host != nil || x.desk == nil || time.Since(x.left) < awayLasts-time.Second { // came back, or left more than once
			return
		}
		go x.desk.Leave()
		x.desk = nil
		for _, g := range x.cams {
			g.send(roomMsg{Type: "host"})
		}
	})
}

// phoneFilms is the side of a phone.
func (s *Server) phoneFilms(c *Ctx) error {
	if !s.limit.Allow("guest:"+c.Net(), 60, 10*time.Minute) {
		return errSlow
	}
	r := &s.films
	var x *filmSet
	var me *person
	var mine *seat
	s.talk(c, 20<<10, func(m roomMsg, p *seat) error {
		name := core.Clip(core.OneLine(strings.TrimSpace(m.Name)), 30)
		r.mu.Lock()
		defer r.mu.Unlock()
		y := r.link[m.Token]
		if y == nil || y.station != c.Station.ID {
			return bad("this_invitation_is_no_longer_valid")
		}
		g := y.cams[m.ID]
		if g != nil && m.Key != "" && subtle.ConstantTimeCompare([]byte(g.key), []byte(m.Key)) == 1 { // back after its line dropped
			if g.gone != nil {
				g.gone.Stop()
			}
			if was := g.seat.Swap(p); was != nil {
				was.leave()
			}
		} else {
			if len(y.cams) >= maxCameras {
				return bad("there_are_already_n_cameras", "n", maxCameras)
			}
			g = &person{id: core.Token(seatID * 3 / 4), key: core.Token(18), name: name}
			g.seat.Store(p)
			g.line = y.hall.Sit(g.id, name, rtc.Guest, r.told(y, g.seat.Load))
			y.cams[g.id] = g
			if y.host != nil {
				y.host.send(roomMsg{Type: "guest", ID: g.id, Name: name})
			}
		}
		x, me, mine = y, g, p
		p.send(roomMsg{Type: "in", ID: g.id, Key: g.key, Station: c.Station.Name, On: x.host != nil})
		return nil
	}, func(m roomMsg) {
		switch m.Type {
		case "line":
			s.openLine(c, me.line, mine, m)
		case "leave":
			r.mu.Lock()
			if x.cams[me.id] == me && me.seat.Load() == mine {
				r.drop(x, me)
			}
			r.mu.Unlock()
		case "level": // how loud it is there, and how late its picture leaves
			if len(m.Data) > 200 {
				return
			}
			r.mu.Lock()
			h := x.host
			r.mu.Unlock()
			if h != nil {
				h.pass(roomMsg{Type: "level", ID: me.id, N: min(max(m.N, 0), 1000), Data: m.Data})
			}
		}
	}, func([]byte) {})
	if x == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if me.seat.Load() != mine || x.cams[me.id] != me {
		return nil
	}
	me.seat.Store(nil)
	me.gone = time.AfterFunc(awayLasts, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if me.seat.Load() == nil {
			r.drop(x, me)
		}
	})
	return nil
}
