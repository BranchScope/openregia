package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"openregia/internal/core"
	"openregia/internal/model"
	"openregia/internal/rtc"
)

// The booth of a station: who follows a live show from another place, and talks with the host without being heard. A director speaks
// in the headphones: their voice has a seat of its own in the hall (rtc.Booth), which never leads to the show nor to what is recorded.
// What they write goes to the page of who is live, or to a page that only shows it, for who broadcasts with another program.
// Nothing here is written down: a show that is over leaves nothing behind.

const (
	maxDirectors = 4
	maxReaders   = 8
	cueText      = 80               // letters
	cueMost      = 6                // that wait for an answer
	cueSaid      = 40 * time.Second // how long an answer stays in front of who directs
	callLasts    = 20 * time.Second
	maxCues      = 24 // of a station, in its list
)

type booths struct {
	s  *Server
	mu sync.Mutex
	by map[uint]*booth
}

type booth struct {
	people []*aide
	cues   []*cue
	last   uint
	called time.Time  // the host wants the director
	ends   *time.Time // when the time of who is live is over
	show   *core.Live
	stop   context.CancelFunc
	known  *core.Live // whose account is this one: see account
	whose  uint
}

// aide is somebody connected. as: direct (a director), read (a page that shows the cues), next (who comes after the show on air, and
// hears it: see core/guard.go).
type aide struct {
	id, name, as string
	dj           uint // who they are live as
	user         uint // whose account they came in with, when it is not that of a DJ
	seat         *seat
	line         *rtc.Seat
	room         *room
	talks, wide  bool
}

type cue struct {
	ID      uint    `json:"id"`
	Kind    string  `json:"kind"` // one of the ready ones, which everybody reads in their own language. Empty: the text
	Text    string  `json:"text"`
	Seconds int     `json:"seconds"` // it counts down
	Ago     float64 `json:"ago"`
	From    string  `json:"from"`
	Answer  string  `json:"answer"` // yes, wait, or nothing yet
	at      time.Time
	said    time.Time
}

// readyCues are the ones that everybody has, with their seconds.
var readyCues = map[string]int{"wrap_up": 0, "thirty_seconds": 30, "guest_on_the_line": 0, "go_on_talking": 0, "play_a_track": 0, "closer_to_the_microphone": 0, "slow_down": 0, "read_the_messages": 0}

type boothView struct {
	Host      string      `json:"host"`   // who is live
	Studio    bool        `json:"studio"` // from the Studio: the cues arrive there
	Readers   int         `json:"readers"`
	Directors []boothAide `json:"directors"`
	Cues      []cue       `json:"cues"`
	Called    bool        `json:"called"`
	HostID    uint        `json:"host_id"`
	Ends      *time.Time  `json:"ends"` // the time of who is live
	Left      float64     `json:"left"` // the same, in seconds
	Next      *boothNext  `json:"next"` // who comes after them
}

type boothNext struct {
	Name   string `json:"name"`
	Ready  bool   `json:"ready"`
	Agreed bool   `json:"agreed"` // the line passes by itself when the time is over
}

type boothAide struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Talks bool   `json:"talks"`
	Wide  bool   `json:"wide"` // the guests hear them too
}

func (s *Server) boothRoutes() {
	s.booths.s, s.booths.by = s, map[uint]*booth{}
	s.handle("GET", station+"/studio/booth", "station:studio", "direct_a_live_show_websocket", func(c *Ctx) error {
		s.booth(c, func(roomMsg) (string, uint, bool, error) {
			d, err := c.studioDJ()
			if err != nil {
				return "", 0, false, err
			}
			return cmp.Or(c.User.Name, d.DisplayName), d.ID, true, nil
		})
		return nil
	})
	s.handle("GET", "/api/public/{station}/studio/booth", "public", "cues_of_the_director_websocket", func(c *Ctx) error {
		s.booth(c, func(m roomMsg) (string, uint, bool, error) {
			if m.User == "" && c.User != nil && core.CanStation(c.User, c.Station.ID, "studio") {
				return c.User.Name, 0, false, nil
			}
			d, err := s.dj(c, c.App.KnownStreamer, m.User, m.Password)
			if err != nil {
				return "", 0, false, err
			}
			return cmp.Or(d.DisplayName, d.Username), d.ID, false, nil
		})
		return nil
	})
	s.handle("GET", station+"/studio/cues", "station:studio", "cues_of_the_station", func(c *Ctx) error { return c.JSON(cuesOf(c.Station)) })
	s.handle("PUT", station+"/studio/cues", "station:studio", "change_the_cues_of_the_station", saveCues)
}

func cuesOf(st *model.Station) []model.Cue {
	if st.Cues == nil {
		return []model.Cue{}
	}
	return st.Cues
}

func saveCues(c *Ctx) error {
	var in []model.Cue
	if err := c.Bind(&in); err != nil {
		return err
	}
	out := []model.Cue{}
	for _, x := range in {
		x.Text, x.Seconds = clip(core.OneLine(x.Text), cueText), int(clamp(float64(x.Seconds), 0, 3600))
		if x.Text != "" {
			out = append(out, x)
		}
	}
	if len(out) > maxCues {
		return bad("at_most_n_cues", "n", maxCues)
	}
	c.Station.Cues = out
	if err := c.DB.Model(c.Station).Select("cues").Updates(c.Station).Error; err != nil {
		return err
	}
	c.App.Engine(c.Station.ID).Reload()
	c.Audit("update", "station", c.Station.ID, c.Station.Name, nil)
	return c.JSON(out)
}

// booth is the line with one of them. who says their name, who they are live as, and whether they may direct.
func (s *Server) booth(c *Ctx, who func(roomMsg) (string, uint, bool, error)) {
	id, gone := c.Station.ID, make(chan struct{})
	var me *aide
	s.talk(c, 64<<10, func(m roomMsg, p *seat) error {
		name, dj, directs, err := who(m)
		if err != nil {
			return err
		}
		x := &aide{id: core.Token(seatID * 3 / 4), name: clip(name, 40), as: "read", dj: dj, seat: p}
		if dj == 0 && c.User != nil {
			x.user = c.User.ID
		}
		if directs && m.As == "direct" {
			x.as = "direct"
		} else if m.As == "next" && dj != 0 { // they hear everybody in the show of somebody else: only who can really take the line
			if err := s.app.StillDJ(id, dj, true); err != nil {
				return err
			}
			x.as = "next"
		}
		if err := s.booths.come(id, x); err != nil {
			return err
		}
		me = x
		p.send(roomMsg{Type: "in", ID: x.id, Name: x.name, N: int(dj)})
		go s.watch(c, me, gone, directs)
		go s.booths.look(id)
		return nil
	}, func(m roomMsg) { s.booths.hear(c, id, me, m) }, func([]byte) {})
	if me != nil {
		close(gone)
		s.booths.leave(id, me)
	}
}

// watch sends away who has lost the permission in the meantime: they would go on hearing what happens in there. Who came in with the
// name of a DJ needs that DJ to be still good.
func (s *Server) watch(c *Ctx, me *aide, gone <-chan struct{}, directs bool) {
	for t := time.NewTicker(30 * time.Second); ; {
		select {
		case <-gone:
			t.Stop()
			return
		case <-t.C:
		}
		if !directs && me.dj != 0 {
			if s.app.StillDJ(c.Station.ID, me.dj, false) != nil {
				me.seat.leave()
			}
			continue
		}
		var no *Error
		if errors.As(s.authorize(&Ctx{W: c.W, R: c.R, S: s, App: c.App, DB: c.DB}, "station:studio"), &no) {
			me.seat.leave()
		}
	}
}

func (b *booths) come(station uint, x *aide) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := b.by[station]
	if t == nil {
		ctx, stop := context.WithCancel(context.Background())
		t = &booth{stop: stop}
		b.by[station] = t
		go b.follow(ctx, station)
	}
	n := 0
	for _, y := range t.people {
		if y.as == x.as {
			n++
		}
	}
	if x.as != "read" && n >= maxDirectors || n >= maxReaders {
		return bad("there_are_already_n_people_here", "n", n)
	}
	t.people = append(t.people, x)
	return nil
}

func (b *booths) leave(station uint, x *aide) {
	b.mu.Lock()
	line := x.line
	x.line = nil
	if t := b.by[station]; t != nil {
		t.people = slices.DeleteFunc(t.people, func(y *aide) bool { return y == x })
		if len(t.people) == 0 {
			t.stop()
			b.tell(station, t)
			delete(b.by, station)
		}
	}
	b.mu.Unlock()
	if line != nil {
		line.Leave()
	}
	b.say(station)
}

// follow keeps everybody at the desk of who is live now, for as long as there is somebody.
func (b *booths) follow(ctx context.Context, station uint) {
	news, stop := b.s.app.Bus.Subscribe()
	defer stop()
	often := time.NewTicker(time.Minute) // the times may be changed during the show
	defer often.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-often.C:
			b.look(station)
		case e := <-news:
			if e.Station == station && e.Type == "live" {
				b.look(station)
			}
		}
	}
}

// desk is the room whose host is live. With nobody live it is the one that is open: they are getting ready. With rooms.mu held.
func (r *rooms) desk(station uint, l *core.Live) (found *room) {
	for _, x := range r.host {
		if x.station == station && x.hall != nil && (x.host != nil || time.Since(x.left) < awayLasts) && (l == nil && x.host != nil || l != nil && x.dj == l.StreamerID) && (found == nil || x.entered.After(found.entered)) {
			found = x
		}
	}
	return found
}

// look gives each one a seat in the hall of the show that is on now.
func (b *booths) look(station uint) {
	e, r := b.s.app.Engine(station), &b.s.rooms
	l, ends := e.Live(), (*time.Time)(nil)
	if l != nil {
		ends = e.ShiftEnds(l)
	}
	r.mu.Lock()
	x := r.desk(station, l)
	r.mu.Unlock()
	b.mu.Lock()
	t := b.by[station]
	if t == nil {
		b.mu.Unlock()
		return
	}
	if l == nil || l != t.show {
		t.show, t.cues, t.called = l, nil, time.Time{} // they were about a show that is over
	}
	t.ends = ends
	var old []*rtc.Seat
	for _, a := range t.people {
		if a.as == "read" || a.room == x {
			continue
		}
		if a.line != nil {
			old = append(old, a.line)
		}
		a.room, a.line = x, nil
		if x != nil {
			p := a.seat
			a.line = x.hall.Sit(a.id, a.name, rtc.Booth, func(e rtc.Event) {
				if e.Slots != nil {
					d, _ := json.Marshal(e.Slots)
					p.send(roomMsg{Type: "slots", Data: d, On: e.Line})
				}
			})
			a.line.Talk(a.talks, a.wide)
		}
		a.seat.send(roomMsg{Type: "room", Hall: x != nil})
	}
	b.mu.Unlock()
	for _, o := range old {
		o.Leave()
	}
	b.say(station)
}

// hear does what one of them asks.
func (b *booths) hear(c *Ctx, station uint, me *aide, m roomMsg) {
	if me.as == "read" {
		e := b.s.app.Engine(station)
		l := e.Live()
		mine := l != nil && l.StreamerID == me.dj // who is live with another program gives the line from here
		switch {
		case m.Type == "answer" && speaks(me, l, b.account(station, l)):
			b.answer(station, m.ID, m.On)
		case m.Type == "call" && speaks(me, l, b.account(station, l)):
			b.call(station)
		case m.Type == "give" && mine:
			_ = e.Give(l)
		case m.Type == "agree" && mine:
			b.agree(station, l, m.On)
		}
		return
	}
	if me.as == "next" && m.Type != "line" {
		return
	}
	b.mu.Lock()
	t, line := b.by[station], me.line
	if t == nil {
		b.mu.Unlock()
		return
	}
	switch m.Type {
	case "line":
		b.mu.Unlock()
		b.s.openLine(c, line, me.seat, m)
		return
	case "talk":
		was := me.talks && me.wide
		me.talks, me.wide = m.On, m.Beside
		if line != nil {
			line.Talk(me.talks, me.wide)
		}
		if now := me.talks && me.wide; now != was && me.room != nil { // the guests see who it is: they may have never heard of them
			b.s.rooms.mu.Lock()
			for _, g := range me.room.guests {
				g.send(roomMsg{Type: "ear", On: now, Name: me.name})
			}
			b.s.rooms.mu.Unlock()
		}
	case "cue":
		n, ready := readyCues[m.Name]
		x := &cue{Kind: m.Name, Seconds: n, From: me.name, at: time.Now()}
		if !ready {
			x.Kind, x.Text, x.Seconds = "", clip(core.OneLine(m.Message), cueText), int(clamp(float64(m.N), 0, 3600))
		}
		if !ready && x.Text == "" {
			break
		}
		t.last++
		x.ID = t.last
		t.cues = append(t.cues, x)
		for n := b.waiting(t); n > cueMost; n-- { // the oldest one is of no use any more
			i := slices.IndexFunc(t.cues, func(y *cue) bool { return y.Answer == "" })
			t.cues = slices.Delete(t.cues, i, i+1)
		}
	case "undo":
		t.cues = slices.DeleteFunc(t.cues, func(y *cue) bool { return itoa(y.ID) == m.ID })
	case "seen":
		t.called = time.Time{}
	}
	b.mu.Unlock()
	b.say(station)
}

// speaks tells whether who reads the cues may be the one they are for: everybody else only looks. With nobody on air it is whoever
// gets ready. Who signed in to the control panel may be live with another program and the name of a DJ: only when who is on air has an
// account is it certain who it is.
func speaks(me *aide, l *core.Live, account uint) bool {
	return l == nil || me.dj == l.StreamerID || me.dj == 0 && (account == 0 || account == me.user)
}

// account is the one that somebody is live with, from the Studio. Zero: they are live with the name of a DJ.
func (b *booths) account(station uint, l *core.Live) uint {
	if l == nil {
		return 0
	}
	b.mu.Lock()
	if t := b.by[station]; t != nil && t.known == l {
		defer b.mu.Unlock()
		return t.whose
	}
	b.mu.Unlock()
	var d model.Streamer
	if b.s.app.DB.Select("username").Limit(1).Find(&d, l.StreamerID).RowsAffected == 0 {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if t := b.by[station]; t != nil {
		t.known, t.whose = l, core.OfAccount(&d)
	}
	return core.OfAccount(&d)
}

func (b *booths) waiting(t *booth) (n int) {
	for _, x := range t.cues {
		if x.Answer == "" {
			n++
		}
	}
	return n
}

// answer is what the host says to a cue.
func (b *booths) answer(station uint, id string, yes bool) {
	b.mu.Lock()
	if t := b.by[station]; t != nil {
		for _, x := range t.cues {
			if itoa(x.ID) == id {
				x.said, x.Answer = time.Now(), "wait"
				if yes {
					x.Answer = "yes"
				}
			}
		}
	}
	b.mu.Unlock()
	b.say(station)
}

// agree is the yes of who is live: the line passes by itself when their time is over.
func (b *booths) agree(station uint, l *core.Live, yes bool) {
	b.mu.Lock()
	var at *time.Time
	if t := b.by[station]; t != nil && yes && t.ends != nil && t.ends.After(time.Now()) {
		at = t.ends
	}
	b.mu.Unlock()
	b.s.app.Engine(station).Agree(l, at)
}

// call says to who directs that the host wants them.
func (b *booths) call(station uint) {
	b.mu.Lock()
	if t := b.by[station]; t != nil {
		t.called = time.Now()
	}
	b.mu.Unlock()
	b.say(station)
}

// view is what everybody sees. With b.mu held.
func (b *booths) view(station uint, t *booth) boothView {
	v := boothView{Directors: []boothAide{}, Cues: []cue{}}
	e := b.s.app.Engine(station)
	if l := e.Live(); l != nil {
		if v.Host, v.Studio, v.HostID = l.Name, e.DeskOpen(), l.StreamerID; t.ends != nil {
			v.Ends, v.Left = t.ends, time.Until(*t.ends).Seconds()
		}
	}
	if x := e.Next(); x != nil {
		v.Next = &boothNext{x.Name, true, x.Passes() != nil}
	}
	for _, a := range t.people {
		switch {
		case a.as == "read":
			v.Readers++
		case a.as == "next":
			if v.Next == nil && a.dj != v.HostID {
				v.Next = &boothNext{Name: a.name}
			}
		default:
			v.Directors = append(v.Directors, boothAide{a.id, a.name, a.talks, a.wide})
		}
	}
	t.cues = slices.DeleteFunc(t.cues, func(x *cue) bool { return x.Answer != "" && time.Since(x.said) > cueSaid })
	for _, x := range t.cues {
		y := *x
		y.Ago = time.Since(x.at).Seconds()
		v.Cues = append(v.Cues, y)
	}
	v.Called = time.Since(t.called) < callLasts
	return v
}

// say tells everybody how things are. Who has just come needs all of it, so it is always all of it.
func (b *booths) say(station uint) {
	l := b.s.app.Engine(station).Live()
	account := b.account(station, l)
	b.mu.Lock()
	defer b.mu.Unlock()
	if t := b.by[station]; t != nil {
		for _, a := range t.people {
			if a.as == "read" { // before the cues: the page shows at once whether they can be answered from there
				d, _ := json.Marshal(boothVoice{speaks(a, l, account), account != 0})
				a.seat.send(roomMsg{Type: "voice", Data: d})
			}
		}
		b.tell(station, t)
	}
}

// boothVoice tells a page of the cues whether who opened it can answer.
type boothVoice struct {
	Can    bool `json:"can"`
	Studio bool `json:"studio"` // who is on air is there with their own account, and can only answer with that
}

func (b *booths) tell(station uint, t *booth) { // with b.mu held
	v := b.view(station, t)
	d, _ := json.Marshal(v)
	for _, a := range t.people {
		a.seat.send(roomMsg{Type: "booth", Data: d})
	}
	b.s.app.Engine(station).TellDesk(map[string]any{"type": "booth", "data": json.RawMessage(d)})
}

// fromDesk is what the host does with it from the Studio.
func (b *booths) fromDesk(station uint, m helloMsg) {
	if m.Type == "answer" {
		b.answer(station, strings.TrimSpace(m.Cue), m.On)
	} else {
		b.call(station)
	}
}
