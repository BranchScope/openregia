package api

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"openregia/internal/core"
	"openregia/internal/i18n"
)

// Guests of a live show. The sound goes straight from browser to browser: here pass only the few messages that let the
// two sides find each other. Whoever hosts gives out a link, and the mixing happens on the host's desk. When the two
// networks do not meet the sound passes here too, as binary messages that nobody opens on the way.

const (
	maxGuests = 6
	roomLasts = 12 * time.Hour // the same link works again when the host comes back
	seatID    = 16             // letters: sound to and from the host begins with those of the guest
	soundMax  = 120 << 10      // bytes a second in one direction: twice what plain samples take
)

type rooms struct {
	mu   sync.Mutex
	host map[string]*room // by who hosts
	link map[string]*room // by the secret of the link
}

type room struct {
	token   string
	station uint
	owner   string
	host    *seat
	guests  map[string]*seat
	left    time.Time // when the host went away
}

type seat struct {
	id, name string
	out      chan packet
	leave    context.CancelFunc
}

type packet struct {
	kind websocket.MessageType
	b    []byte
}

// sound passes a piece of audio on. Whoever falls behind loses some, instead of hearing everything late.
func (p *seat) sound(b []byte) {
	if len(p.out) > cap(p.out)/2 {
		return
	}
	select {
	case p.out <- packet{websocket.MessageBinary, b}:
	default:
	}
}

// roomMsg is what travels between a guest and the host. The server reads only who it is for.
type roomMsg struct {
	Type     string          `json:"type"`
	ID       string          `json:"id,omitempty"`
	Name     string          `json:"name,omitempty"`
	Data     json.RawMessage `json:"data,omitempty"`
	User     string          `json:"user,omitempty"`
	Password string          `json:"password,omitempty"`
	Token    string          `json:"token,omitempty"`
	Station  string          `json:"station,omitempty"`
	Message  string          `json:"message,omitempty"`
	On       bool            `json:"on,omitempty"`
	ICE      []iceServer     `json:"ice,omitempty"`
}

type iceServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

func (p *seat) send(m roomMsg) {
	b, _ := json.Marshal(m)
	select {
	case p.out <- packet{websocket.MessageText, b}:
	default:
		p.leave() // it does not read any more
	}
}

// enter gives the room of a host, the same as before if it has not been too long.
func (r *rooms) enter(owner string, station uint, host *seat, renew bool) (x *room, token string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.host == nil {
		r.host, r.link = map[string]*room{}, map[string]*room{}
	}
	for k, x := range r.host {
		if x.host == nil && time.Since(x.left) > roomLasts {
			delete(r.host, k)
			delete(r.link, x.token)
		}
	}
	if x = r.host[owner]; x == nil {
		x = &room{token: core.Token(16), station: station, owner: owner, guests: map[string]*seat{}}
		r.host[owner], r.link[x.token] = x, x
	}
	if x.host != nil && x.host != host {
		x.host.send(roomMsg{Type: "moved"}) // the studio has been opened somewhere else
		x.host.leave()
	}
	x.host = host
	if renew { // the old link stops working, whoever is in stays out
		delete(r.link, x.token)
		x.token = core.Token(16)
		r.link[x.token] = x
		for id, g := range x.guests {
			g.send(roomMsg{Type: "out"})
			g.leave()
			delete(x.guests, id)
		}
	}
	return x, x.token
}

func (r *rooms) list(x *room) (l []*seat) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, g := range x.guests {
		l = append(l, g)
	}
	return l
}

func (r *rooms) guest(x *room, id string) *seat {
	r.mu.Lock()
	defer r.mu.Unlock()
	return x.guests[id]
}

func (r *rooms) hostOf(x *room) *seat {
	r.mu.Lock()
	defer r.mu.Unlock()
	return x.host
}

// ice are the servers that help two browsers to find each other: STUN says what address they have on the internet,
// TURN carries the sound where a direct connection is not possible.
func (s *Server) ice(name string) []iceServer {
	st := s.app.Settings()
	out := []iceServer{}
	if u := strings.Fields(cmp.Or(st.StunURL, core.DefaultStun)); len(u) > 0 && u[0] != "none" {
		out = append(out, iceServer{URLs: u})
	}
	if u := strings.Fields(st.TurnURL); len(u) > 0 {
		user, pass := st.TurnUser, st.TurnPassword
		if user == "" && pass != "" { // a shared secret, as in coturn with use-auth-secret: the password lasts one show
			user = strconv.FormatInt(time.Now().Add(roomLasts).Unix(), 10) + ":" + name
			h := hmac.New(sha1.New, []byte(pass))
			h.Write([]byte(user))
			pass = base64.StdEncoding.EncodeToString(h.Sum(nil))
		}
		out = append(out, iceServer{URLs: u, Username: user, Credential: pass})
	}
	return out
}

// talk opens the line with one of the two sides. The first message says who it is.
func (s *Server) talk(c *Ctx, hello func(roomMsg, *seat) error, each func(roomMsg), sound func([]byte)) {
	ws, err := websocket.Accept(c.W, c.R, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(256 << 10)
	ctx, cancel := context.WithCancel(context.WithoutCancel(c.R.Context()))
	defer cancel()
	p := &seat{id: core.Token(seatID * 3 / 4), out: make(chan packet, 256), leave: cancel}
	write := func(m packet) error {
		w, done := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer done()
		return ws.Write(w, m.kind, m.b)
	}
	rctx, done := context.WithTimeout(ctx, 15*time.Second)
	_, b, err := ws.Read(rctx)
	done()
	var hi roomMsg
	if err != nil || json.Unmarshal(b, &hi) != nil || hi.Type != "hello" {
		return
	}
	if err := hello(hi, p); err != nil {
		b, _ := json.Marshal(roomMsg{Type: "error", Message: i18n.Error(c.Lang(), err)})
		_ = write(packet{websocket.MessageText, b})
		ws.Close(websocket.StatusPolicyViolation, "")
		return
	}
	go func() {
		beat := time.NewTicker(25 * time.Second) // proxies close the connections where nothing passes
		defer beat.Stop()
		defer ws.CloseNow()
		for {
			select {
			case b := <-p.out:
				if write(b) != nil {
					cancel()
					return
				}
			case <-beat.C:
				if ws.Ping(ctx) != nil {
					cancel()
					return
				}
			case <-ctx.Done():
				for { // the last words
					select {
					case b := <-p.out:
						_ = write(b)
					default:
						ws.Close(websocket.StatusNormalClosure, "")
						return
					}
				}
			}
		}
	}()
	var second int64
	var heard int
	for {
		// Not with ctx: when it ends, the library would cut the line before the last words are out.
		kind, b, err := ws.Read(context.WithoutCancel(ctx))
		if err != nil {
			return
		}
		if kind == websocket.MessageBinary {
			if now := time.Now().Unix(); now != second {
				second, heard = now, 0
			}
			if heard += len(b); heard <= soundMax*maxGuests {
				sound(b)
			}
			continue
		}
		var m roomMsg
		if json.Unmarshal(b, &m) == nil {
			each(m)
		}
	}
}

// hosting is the side of the desk.
func (s *Server) hosting(c *Ctx, who func(roomMsg) (string, error)) {
	var x *room
	var me *seat
	s.talk(c, func(m roomMsg, p *seat) error {
		owner, err := who(m)
		if err != nil {
			return err
		}
		me = p
		var token string
		x, token = s.rooms.enter(owner, c.Station.ID, p, m.On)
		me.send(roomMsg{Type: "room", Token: token, ICE: s.ice("host")})
		for _, g := range s.rooms.list(x) { // still here from before
			me.send(roomMsg{Type: "guest", ID: g.id, Name: g.name})
			g.send(roomMsg{Type: "host", On: true})
		}
		return nil
	}, func(m roomMsg) {
		g := s.rooms.guest(x, m.ID)
		if g == nil {
			return
		}
		switch m.Type {
		case "signal":
			g.send(roomMsg{Type: "signal", Data: m.Data})
		case "air":
			g.send(roomMsg{Type: "air", On: m.On})
		case "out":
			g.send(roomMsg{Type: "out"})
			g.leave()
		}
	}, func(b []byte) {
		if len(b) <= seatID {
			return
		}
		if g := s.rooms.guest(x, string(b[:seatID])); g != nil {
			g.sound(b[seatID:])
		}
	})
	if x == nil {
		return
	}
	s.rooms.mu.Lock()
	gone := x.host == me
	if gone {
		x.host, x.left = nil, time.Now()
	}
	s.rooms.mu.Unlock()
	if gone {
		for _, g := range s.rooms.list(x) {
			g.send(roomMsg{Type: "host"})
		}
	}
}

func (s *Server) guestRoutes() {
	s.handle("GET", "/api/stations/{station}/studio/room", "station:studio", "guests_of_the_live_show_websocket", func(c *Ctx) error {
		s.hosting(c, func(roomMsg) (string, error) { return "user-" + itoa(c.Station.ID) + "-" + itoa(c.User.ID), nil })
		return nil
	})
	s.handle("GET", "/api/public/{station}/studio/room", "public", "guests_of_the_live_show_with_dj", func(c *Ctx) error {
		st, err := s.station(c.R.PathValue("station"))
		if err != nil {
			return err
		}
		c.Station = st
		s.hosting(c, func(m roomMsg) (string, error) {
			if !s.limit.Allow("dj:"+c.Net(), 10, 5*time.Minute) {
				return "", errSlow
			}
			d, err := c.App.AuthStreamer(st.ID, m.User, m.Password)
			if err != nil {
				return "", err
			}
			s.limit.Reset("dj:" + c.Net())
			return "dj-" + itoa(st.ID) + "-" + itoa(d.ID), nil
		})
		return nil
	})
	s.handle("GET", "/api/public/{station}/guest", "public", "join_a_live_show_as_a_guest", func(c *Ctx) error {
		st, err := s.station(c.R.PathValue("station"))
		if err != nil {
			return err
		}
		if !s.limit.Allow("guest:"+c.Net(), 60, 10*time.Minute) {
			return errSlow
		}
		var x *room
		var me *seat
		s.talk(c, func(m roomMsg, p *seat) error {
			p.name = strings.TrimSpace(m.Name)
			if r := []rune(p.name); len(r) > 40 {
				p.name = string(r[:40])
			}
			if p.name == "" {
				return bad("write_your_name")
			}
			s.rooms.mu.Lock()
			y := s.rooms.link[m.Token]
			full := y != nil && len(y.guests) >= maxGuests
			if y != nil && y.station == st.ID && !full {
				x, me = y, p
				x.guests[p.id] = p
			}
			s.rooms.mu.Unlock()
			if full {
				return bad("the_studio_is_full")
			}
			if x == nil {
				return bad("this_invitation_is_no_longer_valid")
			}
			host := s.rooms.hostOf(x)
			p.send(roomMsg{Type: "in", Station: st.Name, On: host != nil, ICE: s.ice("guest")})
			if host != nil {
				host.send(roomMsg{Type: "guest", ID: p.id, Name: p.name})
			}
			return nil
		}, func(m roomMsg) {
			if h := s.rooms.hostOf(x); h != nil && m.Type == "signal" {
				h.send(roomMsg{Type: "signal", ID: me.id, Data: m.Data})
			}
		}, func(b []byte) {
			if h := s.rooms.hostOf(x); h != nil && len(b) <= soundMax/10 {
				h.sound(append([]byte(me.id), b...))
			}
		})
		if x == nil {
			return nil
		}
		s.rooms.mu.Lock()
		delete(x.guests, me.id)
		h := x.host
		s.rooms.mu.Unlock()
		if h != nil {
			h.send(roomMsg{Type: "gone", ID: me.id})
		}
		return nil
	})
}
