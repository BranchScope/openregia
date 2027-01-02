package api

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/phone"
	"openregia/internal/rtc"
)

// Guests of a live show. Each one has a line with this server, which passes on what the others send without opening it:
// see rtc.Hall. Whoever hosts gives out a link, and the mixing happens on the host's desk. When that line does not work
// the sound goes straight from browser to browser, and here pass only the few messages that let the two sides find each
// other. When the two networks do not meet either, it comes here again, as binary messages.

const (
	maxGuests = 6
	roomLasts = 12 * time.Hour   // the same link works again when the host comes back
	awayLasts = 25 * time.Second // a connection that drops may come back: until then nobody loses their place
	seatID    = 16               // letters: sound to and from the host begins with those of the guest
	soundMax  = 120 << 10        // bytes a second in one direction: twice what plain samples take
)

type rooms struct {
	app  *core.App
	mu   sync.Mutex
	host map[string]*room // by who hosts
	link map[string]*room // by the secret of the link
}

type room struct {
	token   string
	station uint
	owner   string // who hosts
	name    string
	dj      uint // the DJ they are live as
	host    *seat
	hall    *rtc.Hall // nil when this server cannot do it
	desk    *rtc.Seat
	guests  map[string]*person
	entered time.Time
	left    time.Time // when the host went away
	chair   bool      // another host may sit beside this one
	deaf    bool      // it does not take phone calls
	linked  map[string]bool
	tape    *rtc.Tape       // while each one is recorded
	desc    json.RawMessage // how the desk is now, for who sits beside
}

// person is a guest, or who sits beside the host. They stay the same person when their connection drops for a moment.
type person struct {
	id, name string
	key      string // proves that it is them, when they come back
	beside   bool
	phone    bool
	number   string               // of who is on the phone
	said     *core.Said           // what may be done with their voice, if the station asks
	seat     atomic.Pointer[seat] // nil while they are away
	line     *rtc.Seat
	gone     *time.Timer
	hangUp   func()
}

func (g *person) send(m roomMsg) {
	if s := g.seat.Load(); s != nil {
		s.send(m)
	}
}

// seat is one of the connections.
type seat struct {
	out   chan packet
	leave context.CancelFunc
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
	Type     string            `json:"type"`
	ID       string            `json:"id,omitempty"`
	Name     string            `json:"name,omitempty"`
	Data     json.RawMessage   `json:"data,omitempty"`
	User     string            `json:"user,omitempty"`
	Password string            `json:"password,omitempty"`
	As       string            `json:"as,omitempty"` // in the booth: what they come to do
	Token    string            `json:"token,omitempty"`
	Station  string            `json:"station,omitempty"`
	Message  string            `json:"message,omitempty"`
	On       bool              `json:"on,omitempty"`
	Key      string            `json:"key,omitempty"`
	Beside   bool              `json:"beside,omitempty"`
	Phone    bool              `json:"phone,omitempty"`
	Hall     bool              `json:"hall,omitempty"`   // the line with the server can be tried
	Voices   bool              `json:"voices,omitempty"` // each one is recorded on its own
	N        int               `json:"n,omitempty"`
	ICE      []iceServer       `json:"ice,omitempty"`
	Consent  *core.GuestAnswer `json:"consent,omitempty"` // what a guest answered before coming in
	Code     string            `json:"code,omitempty"`    // what opens the page with that answer
	Said     *core.Said        `json:"said,omitempty"`    // the same, for the host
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

// pass hands on what a guest writes. However much they write, there is room for what the server has to say.
func (p *seat) pass(m roomMsg) {
	if len(p.out) < cap(p.out)/2 {
		p.send(m)
	}
}

// enter gives the room of a host, the same as before if it has not been too long.
func (r *rooms) enter(owner, name string, station, dj uint, host *seat, renew bool) (x *room, token string) {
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
		x = &room{token: core.Token(16), station: station, owner: owner, guests: map[string]*person{}, linked: map[string]bool{}}
		if r.app.RTC != nil {
			x.hall = r.app.RTC.NewHall()
		}
		r.host[owner], r.link[x.token] = x, x
	}
	x.name, x.dj = name, dj
	if x.host != nil && x.host != host {
		x.host.send(roomMsg{Type: "moved"}) // the studio has been opened somewhere else
		x.host.leave()
	}
	x.host, x.entered = host, time.Now()
	if x.hall != nil && x.desk == nil {
		x.desk = x.hall.Sit("host", name, rtc.Desk, r.told(x, func() *seat { return x.host }))
	}
	if renew { // the old link stops working, whoever is in stays out
		delete(r.link, x.token)
		x.token = core.Token(16)
		r.link[x.token] = x
		for _, g := range x.guests {
			if g.beside || g.phone {
				continue
			}
			g.send(roomMsg{Type: "out"})
			r.drop(x, g)
		}
	}
	return x, x.token
}

// drop frees the place of a guest. With r.mu held.
func (r *rooms) drop(x *room, g *person) {
	if x.guests[g.id] != g {
		return
	}
	delete(x.guests, g.id)
	delete(x.linked, g.id)
	if g.gone != nil {
		g.gone.Stop()
	}
	if s := g.seat.Load(); s != nil {
		s.leave()
	}
	if g.line != nil {
		go g.line.Leave()
	}
	if g.hangUp != nil {
		go g.hangUp()
	}
	if x.host != nil {
		x.host.send(roomMsg{Type: "gone", ID: g.id})
	}
}

// told writes to somebody what changes in their line, and to the host who can be heard through the server.
func (r *rooms) told(x *room, who func() *seat) func(rtc.Event) {
	return func(e rtc.Event) {
		r.mu.Lock()
		defer r.mu.Unlock()
		if s := who(); s != nil && e.Slots != nil {
			b, _ := json.Marshal(e.Slots)
			s.send(roomMsg{Type: "slots", Data: b, On: e.Line})
		}
		r.link1(x, false)
	}
}

// link1 tells the host which guests are reached through the server. With r.mu held.
func (r *rooms) link1(x *room, again bool) {
	if x.desk == nil || x.host == nil {
		return
	}
	up := x.desk.Up()
	for id, g := range x.guests {
		now := up && g.line != nil && g.line.Up()
		if now != x.linked[id] || again && now {
			x.linked[id] = now
			x.host.send(roomMsg{Type: "linked", ID: id, On: now})
		}
	}
}

// openLine opens the line of somebody with this server.
func (s *Server) openLine(c *Ctx, line *rtc.Seat, to *seat, m roomMsg) {
	var in struct {
		SDP    string     `json:"sdp"`
		Layout rtc.Layout `json:"layout"`
	}
	if line == nil || json.Unmarshal(m.Data, &in) != nil || in.SDP == "" {
		return
	}
	sdp, err := line.Connect(in.SDP, in.Layout, s.app.Here(c.R.Context(), c.R.Host))
	if err != nil {
		slog.Info("line of a guest not opened", "station", c.Station.ID, "err", err)
		return
	}
	b, _ := json.Marshal(map[string]string{"sdp": sdp})
	to.send(roomMsg{Type: "line", Data: b})
}

func (r *rooms) list(x *room) (l []*person) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, g := range x.guests {
		l = append(l, g)
	}
	slices.SortFunc(l, func(a, b *person) int { return strings.Compare(a.id, b.id) })
	return l
}

func (r *rooms) guest(x *room, id string) *person {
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

// talk opens the line with one of the two sides. The first message says who it is. Of what arrives beyond so many bytes a second
// nothing is done.
func (s *Server) talk(c *Ctx, most int, hello func(roomMsg, *seat) error, each func(roomMsg), sound func([]byte)) {
	ws, err := websocket.Accept(c.W, c.R, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(256 << 10)
	ctx, cancel := context.WithCancel(context.WithoutCancel(c.R.Context()))
	defer cancel()
	if c.held != nil {
		defer context.AfterFunc(c.held, cancel)()
	}
	p := &seat{out: make(chan packet, 256), leave: cancel}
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
	go func() { // on its own: the answer to a ping takes a while, and the sound cannot wait for it
		beat := time.NewTicker(25 * time.Second) // proxies close the connections where nothing passes
		defer beat.Stop()
		for {
			select {
			case <-beat.C:
			case <-ctx.Done():
				return
			}
			w, done := context.WithTimeout(ctx, 20*time.Second)
			err := ws.Ping(w)
			done()
			if err != nil { // gone without saying so
				cancel()
				return
			}
		}
	}()
	go func() {
		defer ws.CloseNow()
		for {
			select {
			case b := <-p.out:
				if write(b) != nil {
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
		if now := time.Now().Unix(); now != second {
			second, heard = now, 0
		}
		if heard += len(b); heard > most {
			continue
		}
		if kind == websocket.MessageBinary {
			sound(b)
			continue
		}
		var m roomMsg
		if json.Unmarshal(b, &m) == nil {
			each(m)
		}
	}
}

// hosting is the side of the desk.
func (s *Server) hosting(c *Ctx, who func(roomMsg) (*model.Streamer, string, error)) {
	var x *room
	var me *seat
	var side *person // who sits beside another host
	s.talk(c, soundMax*maxGuests, func(m roomMsg, p *seat) error {
		d, owner, err := who(m)
		if err != nil {
			return err
		}
		me = p
		name := cmp.Or(d.DisplayName, d.Username)
		if m.Beside {
			x, side, err = s.sitBeside(c, m, owner, name, p)
			return err
		}
		var token string
		x, token = s.rooms.enter(owner, name, c.Station.ID, d.ID, p, m.On)
		me.send(roomMsg{Type: "room", Token: token, ICE: s.ice("host"), Hall: x.hall != nil, Voices: c.App.Engine(c.Station.ID).Station().Broadcast.RecordVoices})
		for _, g := range s.rooms.list(x) { // still here from before
			me.send(roomMsg{Type: "guest", ID: g.id, Name: g.name, Beside: g.beside, Phone: g.phone, On: g.number != "", Said: g.said})
			g.send(roomMsg{Type: "host", On: true})
		}
		if x.desk != nil {
			x.desk.Again()
		}
		s.rooms.onAir(d.ID)
		s.rooms.phone(c.Station.ID, x)
		s.rooms.mu.Lock()
		s.rooms.link1(x, true)
		s.rooms.present(x)
		s.rooms.mu.Unlock()
		go s.booths.look(c.Station.ID)
		return nil
	}, func(m roomMsg) {
		if side != nil {
			s.fromBeside(c, x, side, m)
			return
		}
		switch m.Type {
		case "line":
			s.openLine(c, x.desk, me, m)
			return
		case "desk": // how the desk is now: who sits beside sees the same
			s.rooms.mu.Lock()
			x.desc = m.Data
			for _, g := range x.guests {
				if g.beside {
					g.send(roomMsg{Type: "desk", Data: m.Data})
				}
			}
			s.rooms.mu.Unlock()
			return
		case "chair":
			s.rooms.mu.Lock()
			x.chair = m.On
			for _, g := range x.guests {
				if g.beside && !m.On {
					g.send(roomMsg{Type: "out"})
					s.rooms.drop(x, g)
				}
			}
			s.rooms.mu.Unlock()
			return
		case "calls":
			s.rooms.mu.Lock()
			x.deaf = !m.On
			s.rooms.mu.Unlock()
			s.rooms.phone(x.station, x)
			return
		case "dial":
			if x.desk != nil {
				x.desk.Dial(m.N, m.ID)
			}
			return
		}
		g := s.rooms.guest(x, m.ID)
		if g == nil {
			return
		}
		switch m.Type {
		case "signal":
			g.send(roomMsg{Type: "signal", Data: m.Data})
		case "air":
			g.send(roomMsg{Type: "air", On: m.On})
		case "block":
			if g.number != "" {
				if err := c.App.BlockNumber(x.station, g.number); err != nil {
					slog.Warn("a number was not blocked", "err", err)
				}
			}
			fallthrough
		case "out":
			g.send(roomMsg{Type: "out"})
			s.rooms.mu.Lock()
			s.rooms.drop(x, g)
			s.rooms.mu.Unlock()
		}
	}, func(b []byte) {
		if len(b) <= seatID || side != nil {
			return
		}
		if g := s.rooms.guest(x, string(b[:seatID])); g != nil {
			if to := g.seat.Load(); to != nil {
				to.sound(b[seatID:])
			}
		}
	})
	if x == nil {
		return
	}
	if side != nil {
		s.rooms.away(x, side, me)
		return
	}
	s.rooms.mu.Lock()
	gone := x.host == me
	if gone {
		x.host, x.left = nil, time.Now()
		time.AfterFunc(awayLasts, func() { // the voices go on for a while: they may be only a few seconds away
			defer s.booths.look(x.station)
			s.rooms.mu.Lock()
			defer s.rooms.mu.Unlock()
			if x.host != nil || time.Since(x.left) < awayLasts-time.Second {
				return
			}
			if x.desk != nil {
				go x.desk.Leave()
				x.desk = nil
			}
			for _, g := range x.guests {
				if g.phone {
					s.rooms.drop(x, g)
					continue
				}
				g.send(roomMsg{Type: "host"})
			}
		})
	}
	s.rooms.mu.Unlock()
}

// away keeps the place of somebody for a while.
func (r *rooms) away(x *room, g *person, was *seat) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if g.seat.Load() != was || x.guests[g.id] != g {
		return
	}
	g.seat.Store(nil)
	g.gone = time.AfterFunc(awayLasts, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if g.seat.Load() == nil {
			r.drop(x, g)
		}
	})
}

// onAir begins to write each voice on its own, if the station wants it and the room of this DJ is open.
func (r *rooms) onAir(dj uint) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.host {
		e := r.app.Engine(x.station)
		l := e.Live()
		if x.dj != dj || x.hall == nil || x.tape != nil || l == nil || l.StreamerID != dj || !e.Station().Broadcast.RecordVoices {
			continue
		}
		if dir, err := os.MkdirTemp(r.app.Path("tmp"), "voices-"+itoa(l.SessionID)+"-"); err == nil {
			x.tape = x.hall.Record(dir, l.Started, l.SessionID)
		}
	}
}

func (r *rooms) offAir(dj uint) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.host {
		if x.dj == dj && x.tape != nil {
			t, h, e := x.tape, x.hall, r.app.Engine(x.station)
			x.tape = nil
			go func() {
				h.Stop(t)
				e.KeepVoices(t.Session)
			}()
		}
	}
}

// same is who was here a moment ago, if they can prove it. With r.mu held.
func (x *room) same(m roomMsg) *person {
	if g := x.guests[m.ID]; g != nil && m.Key != "" && subtle.ConstantTimeCompare([]byte(m.Key), []byte(g.key)) == 1 {
		return g
	}
	return nil
}

// present writes down which guests are in the live show that is going on. With r.mu held.
func (r *rooms) present(x *room) {
	var ids []uint
	for _, g := range x.guests {
		if g.said != nil {
			ids = append(ids, g.said.ID)
		}
	}
	e := r.app.Engine(x.station)
	l := e.Live()
	if l == nil || l.StreamerID != x.dj || l.SessionID == 0 {
		return
	}
	if ids != nil {
		go r.app.WasThere(ids, l.SessionID)
	}
	for _, g := range x.guests {
		go e.ShiftMeets(g.id, g.phone)
	}
}

func (r *rooms) live(dj uint) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.host {
		if x.dj == dj {
			r.present(x)
		}
	}
}

// answered tells the host what somebody in the room says now.
func (r *rooms) answered(s core.Said) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.host {
		for _, g := range x.guests {
			if g.said != nil && g.said.ID == s.ID {
				g.said = &s
				if x.host != nil {
					x.host.send(roomMsg{Type: "said", ID: g.id, Said: &s})
				}
			}
		}
	}
}

// come gives a place in a room: the one they had, if they are back. With r.mu held.
func (r *rooms) come(x *room, m roomMsg, p *seat, name string, beside bool, said *core.Said) (*person, error) {
	if g := x.same(m); g != nil {
		if g.gone != nil {
			g.gone.Stop()
		}
		if was := g.seat.Swap(p); was != nil {
			was.leave()
		}
		return g, nil
	}
	n := 0
	for _, g := range x.guests {
		if g.beside == beside {
			n++
		}
	}
	if beside && n > 0 {
		return nil, bad("somebody_is_already_beside_them")
	}
	if n >= maxGuests {
		return nil, bad("the_studio_is_full")
	}
	g := &person{id: core.Token(seatID * 3 / 4), key: core.Token(18), name: name, beside: beside, said: said}
	g.seat.Store(p)
	role := rtc.Guest
	if beside {
		role = rtc.Desk
	}
	if x.hall != nil {
		g.line = x.hall.Sit(g.id, name, role, r.told(x, g.seat.Load))
	}
	x.guests[g.id] = g
	if x.host != nil {
		x.host.send(roomMsg{Type: "guest", ID: g.id, Name: g.name, Beside: beside, Said: said})
	}
	r.present(x)
	return g, nil
}

// sitBeside gives somebody who can host the same desk as another host.
func (s *Server) sitBeside(c *Ctx, m roomMsg, owner, name string, p *seat) (*room, *person, error) {
	s.rooms.mu.Lock()
	defer s.rooms.mu.Unlock()
	var x *room
	for _, y := range s.rooms.host {
		if y.station == c.Station.ID && y.owner != owner && y.host != nil && y.chair && (x == nil || y.dj > x.dj) {
			x = y
		}
	}
	if x == nil {
		return nil, nil, bad("no_host_keeps_a_chair_free")
	}
	g, err := s.rooms.come(x, m, p, name, true, nil)
	if err != nil {
		return nil, nil, err
	}
	p.send(roomMsg{Type: "beside", ID: g.id, Key: g.key, Name: x.name, Hall: x.hall != nil})
	if x.desc != nil {
		p.send(roomMsg{Type: "desk", Data: x.desc})
	}
	x.host.send(roomMsg{Type: "tell"}) // how the desk is right now
	if g.line != nil {
		go g.line.Again()
	}
	return x, g, nil
}

func (s *Server) fromBeside(c *Ctx, x *room, g *person, m roomMsg) {
	switch m.Type {
	case "line":
		if to := g.seat.Load(); to != nil {
			s.openLine(c, g.line, to, m)
		}
	case "do", "signal":
		if h := s.rooms.hostOf(x); h != nil {
			h.pass(roomMsg{Type: m.Type, ID: g.id, Data: m.Data})
		}
	}
}

// ring gives a place to who calls the number of the station, with the host who is on air or with the last one who came. Without
// a host the phone is busy.
func (r *rooms) ring(station uint, c *phone.Call) bool {
	r.mu.Lock()
	var x *room
	live := r.app.Engine(station).Live()
	for _, y := range r.host {
		if y.station == station && y.host != nil && !y.deaf && y.desk != nil && y.desk.Up() && (x == nil || live != nil && y.dj == live.StreamerID) {
			x = y
		}
	}
	n := 0
	if x != nil {
		for _, g := range x.guests {
			if g.phone {
				n++
			}
		}
	}
	if x == nil || n >= rtc.Phones {
		r.mu.Unlock()
		return false
	}
	g := &person{id: core.Token(seatID * 3 / 4), name: strings.TrimSpace(c.Name + " " + c.Number), phone: true, number: c.Number, hangUp: c.Hangup}
	x.guests[g.id] = g
	r.mu.Unlock()

	var said *core.Said
	if st := r.app.Engine(station).Station(); st.Consent.On { // they have no page to read: the host asks them
		if y, err := r.app.Unasked(&st, c.Name); err == nil {
			said = new(core.SaidBy(y))
		}
	}
	line, say := x.hall.Call(g.id, cmp.Or(c.Name, "phone"), c.Say) // the number stays out of the names of the recordings
	c.Hear(say)
	r.mu.Lock()
	defer r.mu.Unlock()
	if x.guests[g.id] != g || x.host == nil {
		delete(x.guests, g.id)
		go line.Leave()
		if said != nil {
			go r.app.DB.Delete(&model.GuestConsent{}, said.ID)
		}
		return false
	}
	g.line, g.said = line, said
	x.host.send(roomMsg{Type: "guest", ID: g.id, Name: g.name, Phone: true, On: g.number != "", Said: said})
	r.present(x)
	r.link1(x, false)
	go func() {
		<-c.Done()
		r.mu.Lock()
		r.drop(x, g)
		r.mu.Unlock()
		if said != nil { // who only talked with the host leaves nothing to ask about
			r.app.DB.Where("answered_at IS NULL AND sessions = '[]'").Delete(&model.GuestConsent{}, said.ID)
		}
	}()
	return true
}

// phone tells the hosts of a station, or only one of them, which number brings people here, and whether it works. The database is
// asked before taking the lock: while it is slow, the others go on talking.
func (r *rooms) phone(station uint, only *room) {
	var p model.PhoneLine
	m := roomMsg{Type: "phone"}
	if r.app.DB.Where("station_id = ? AND is_enabled", station).Limit(1).Find(&p); p.ID != 0 && r.app.RTC != nil {
		m.Phone, m.Name = true, cmp.Or(p.Number, p.User)
		m.Hall = r.app.PhoneState(station).Up
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.host {
		if x.station == station && x.host != nil && (only == nil || x == only) {
			m.On = !x.deaf
			x.host.send(m)
		}
	}
}

func (r *rooms) phones(station uint) { r.phone(station, nil) }

func (s *Server) guestRoutes() {
	s.rooms.app = s.app
	s.app.Phones.Ring, s.app.Phones.Tell, s.app.Phones.Present = s.rooms.ring, s.rooms.phones, s.rooms.live
	s.handle("GET", station+"/phone", "station:streamers", "phone_number_of_the_station", showPhone)
	s.handle("PUT", station+"/phone", "station:streamers", "change_the_phone_number_of_the_station", s.savePhone)
	s.handle("GET", station+"/studio/room", "station:studio", "guests_of_the_live_show_websocket", s.studioRoom)
	s.handle("GET", "/api/public/{station}/studio/room", "public", "guests_of_the_live_show_with_dj", s.djRoom)
	s.handle("GET", "/api/public/{station}/guest", "public", "join_a_live_show_as_a_guest", s.guestRoom)
}

func (s *Server) studioRoom(c *Ctx) error {
	s.hosting(c, func(roomMsg) (*model.Streamer, string, error) {
		d, err := c.studioDJ()
		return d, "user-" + itoa(c.Station.ID) + "-" + itoa(c.User.ID), err
	})
	return nil
}

func (s *Server) djRoom(c *Ctx) error {
	s.hosting(c, func(m roomMsg) (*model.Streamer, string, error) {
		d, err := s.dj(c, c.App.AuthStreamer, m.User, m.Password)
		if err != nil {
			return nil, "", err
		}
		return d, "dj-" + itoa(c.Station.ID) + "-" + itoa(d.ID), nil
	})
	return nil
}

func (s *Server) guestRoom(c *Ctx) error {
	st := c.Station
	if !s.limit.Allow("guest:"+c.Net(), 60, 10*time.Minute) {
		return errSlow
	}
	var x *room
	var me *person
	var mine *seat
	s.talk(c, soundMax, func(m roomMsg, p *seat) error {
		name := strings.TrimSpace(m.Name)
		if r := []rune(name); len(r) > 40 {
			name = string(r[:40])
		}
		if name == "" {
			return bad("write_your_name")
		}
		s.rooms.mu.Lock()
		y := s.rooms.link[m.Token]
		back := y != nil && y.same(m) != nil
		s.rooms.mu.Unlock()
		if y == nil || y.station != st.ID {
			return bad("this_invitation_is_no_longer_valid")
		}
		var said *core.Said
		var wrote uint // what goes away again, if there is no place for them
		code := ""
		if st.Consent.On && !back {
			a, mark, fresh, err := c.App.Agree(st, name, m.Consent)
			if err != nil {
				return err
			}
			if said, code = new(core.SaidBy(a)), mark; fresh {
				wrote = a.ID
			}
		}
		s.rooms.mu.Lock()
		defer s.rooms.mu.Unlock()
		g, err := s.rooms.come(y, m, p, name, false, said)
		if err != nil {
			if wrote != 0 {
				go c.App.DB.Delete(&model.GuestConsent{}, wrote)
			}
			return err
		}
		x, me, mine = y, g, p
		if x.host == nil && !back {
			go s.tellWaiting(st.ID)
		}
		p.send(roomMsg{Type: "in", ID: g.id, Key: g.key, Code: code, Station: st.Name, On: x.host != nil, ICE: s.ice("guest"), Hall: x.hall != nil})
		if g.line != nil {
			go g.line.Again()
		}
		return nil
	}, func(m roomMsg) {
		switch h := s.rooms.hostOf(x); m.Type {
		case "line":
			s.openLine(c, me.line, mine, m)
		case "signal":
			if h != nil {
				h.pass(roomMsg{Type: "signal", ID: me.id, Data: m.Data})
			}
		}
	}, func(b []byte) {
		if h := s.rooms.hostOf(x); h != nil && len(b) <= soundMax/10 {
			h.sound(append([]byte(me.id), b...))
		}
	})
	if x != nil {
		s.rooms.away(x, me, mine)
	}
	return nil
}
