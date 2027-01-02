//go:build unix

package carry

import (
	"cmp"
	"html"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"openregia/internal/visitor"
)

// What happens at the doors while OpenRegia is away: who knocks waits for a while, who opens a page is told why, and who wants to
// listen hears something. All of it was left here before.

const (
	waiting   = 30 * time.Second // how long somebody can wait at the door for OpenRegia to come back
	reading   = 8 * time.Second  // how long somebody looks at a page that does not come, before they are told why
	mostLine  = 1000             // who can wait together. What they are sending stays where it is, unread
	mostAlike = 100              // and from the same address
)

// inside is who comes from an address that says nothing: behind another proxy, or behind Docker, it can be everybody.
const inside = "inside"

// tell wakes up who waits at the door. With mu held.
func (p *Porter) tell() {
	if p.news != nil {
		close(p.news)
	}
	p.news = make(chan struct{})
}

// lose is for the moment OpenRegia goes away: the stations that were on air have to go on by themselves. With mu held.
func (p *Porter) lose() {
	for s, on := range p.on {
		if on && p.spares[s] != nil {
			if p.lost == nil {
				p.lost = map[string]bool{}
			}
			p.lost[s] = true
		}
	}
	p.tell()
}

func (p *Porter) sounds(c *net.UnixConn, o sounds) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.on == nil {
		p.on = map[string]bool{}
	}
	p.on[o.Station] = o.On
	if !p.lost[o.Station] {
		return
	}
	delete(p.lost, o.Station)
	if r := p.stocks[o.Station]; r != nil && r.Spare {
		r.set(-1, c)
		if len(r.guests) == 0 {
			p.over(r)
		}
	}
	p.tell()
}

// PutSpare keeps the music of a station for when it will be needed. False: there is no room for it.
func (p *Porter) PutSpare(s *Spare) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(s.Reels)+len(s.Lives)+len(s.Calls) == 0 { // it does not want any
		delete(p.spares, s.Station)
		return true
	}
	p.tidy() // it came in pieces, and the one before goes
	all := s.Size()
	for name, x := range p.spares {
		if name != s.Station {
			all += x.Size()
		}
	}
	if all > SpareRoom {
		return false
	}
	if p.spares == nil {
		p.spares = map[string]*Spare{}
	}
	p.spares[s.Station] = s
	return true
}

func (p *Porter) spare(station string) *Spare {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.spares[station]
}

func (p *Porter) stamps() map[string]string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := map[string]string{}
	for name, s := range p.spares {
		out[name] = s.Stamp
	}
	if p.notice != nil {
		out[""] = p.notice.Stamp
	}
	return out
}

// spareRoom is where the spare music of a station plays. nil: it has none, or is on air. With mu held.
func (p *Porter) spareRoom(station string) *room {
	s := p.spares[station]
	if r := p.stocks[station]; r != nil || s == nil || len(s.Reels) == 0 || !p.lost[station] {
		return r
	}
	// It began a moment ago, so that who comes first has something aside too.
	r := p.put(&Stock{Station: station, Main: s.Main, Began: time.Now().Add(-Reserve), Reels: s.Reels, Spare: true})
	r.long = s.Long
	return r
}

// voice is what a live video says while OpenRegia is away, from a moment of the broadcast on: each call gives the next piece. nil: nothing.
func (p *Porter) voice(o Order, at time.Time) func() []byte {
	if p == nil {
		return nil
	}
	rate := cmp.Or(o.Rate, 48000)
	p.mu.Lock()
	defer p.mu.Unlock()
	var ready, round [][]byte
	for _, r := range p.stocks {
		if ready = r.voice(o.ID, rate, at); ready != nil {
			break
		}
	}
	if s := p.spares[o.Station]; s != nil {
		round = s.Lives[rate]
	}
	if len(ready)+len(round) == 0 {
		return nil
	}
	n := 0
	return func() (b []byte) {
		switch {
		case len(ready) > 0:
			b, ready = ready[0], ready[1:]
		case len(round) > 0:
			b, n = round[n%len(round)], n+1
		}
		return
	}
}

// meet reads what somebody wants without taking it from the connection, and sees who can answer.
func (p *Porter) meet(door byte, c net.Conn) {
	raw := c.(syscall.Conn)
	r := peek(c)
	listens := r != nil && r.Method == http.MethodGet && (door == StreamDoor || strings.HasPrefix(r.URL.Path, "/listen/"))
	page := door == WebDoor && r.page()
	p.mu.Lock()
	who := r.from(door, c, p.notice != nil && p.notice.Proxy)
	p.mu.Unlock()
	began, held := time.Now(), false
	leave := func() {
		if held {
			held = false
			p.mu.Lock()
			defer p.mu.Unlock()
			if p.line[who]--; p.line[who] <= 0 {
				delete(p.line, who)
			}
			p.line[""]--
		}
	}
	defer leave()
	for {
		p.mu.Lock()
		app := p.app
		var stock *Stock
		if r != nil {
			for _, x := range p.stocks {
				if x.About(r.URL.Path) && (listens || !x.Spare) {
					stock = x.Stock
				}
			}
			if listens && stock == nil {
				for name := range p.lost {
					if s := p.spares[name]; s != nil && (&Stock{Station: name, Reels: s.Reels}).About(r.URL.Path) {
						stock = p.spareRoom(name).Stock
						break
					}
				}
			}
		}
		if app == nil && stock == nil && !held {
			if p.line == nil {
				p.line = map[string]int{}
			}
			if p.line[""] >= mostLine || who != inside && p.line[who] >= mostAlike {
				p.mu.Unlock()
				p.turnAway(c, r, page)
				return
			}
			held = true
			p.line[who]++
			p.line[""]++
		}
		if p.news == nil {
			p.news = make(chan struct{})
		}
		news := p.news
		p.mu.Unlock()
		if stock != nil {
			leave()
			p.answer(stock, c, r)
			return
		}
		if app != nil && pass(app, door, nil, raw) == nil {
			c.Close()
			return
		}
		most := cmp.Or(p.waits, waiting)
		if page {
			most = cmp.Or(p.reads, reading)
		}
		left := most - time.Since(began)
		if left <= 0 {
			leave()
			p.turnAway(c, r, page)
			return
		}
		if app != nil { // it is going away right now
			left = min(left, 100*time.Millisecond)
		}
		select {
		case <-news:
		case <-time.After(left):
		}
	}
}

// page tells whether somebody is opening a page with a browser.
func (r *request) page() bool {
	if r == nil || r.Method != http.MethodGet || !strings.Contains(r.Header.Get("Accept"), "text/html") {
		return false
	}
	return !slices.ContainsFunc([]string{"/api/", "/listen/", "/hls/", "/assets/"}, func(s string) bool { return strings.HasPrefix(r.URL.Path, s) })
}

// from is the address of who asks, or inside when it is not known: people who cannot be told apart do not share a limit.
func (r *request) from(door byte, c net.Conn, proxy bool) string {
	s := ""
	if a := c.RemoteAddr(); a != nil {
		s, _, _ = net.SplitHostPort(a.String())
	}
	if ours := door == WebDoor && visitor.Inside(s); r != nil {
		r.RemoteAddr = net.JoinHostPort(s, "0")
		if s = visitor.IP(r.Request, ours, proxy); ours && !proxy && s == strings.TrimSpace(r.Header.Get("X-Real-IP")) && strings.Contains(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",") {
			return inside // a proxy that nobody told us about, or somebody who pretends to have one
		}
	}
	if _, err := netip.ParseAddr(s); err != nil || visitor.Near(s) {
		return inside
	}
	return s
}

// turnAway says that it takes longer than that.
func (p *Porter) turnAway(c net.Conn, r *request, page bool) {
	if r == nil { // who knows what it speaks
		c.Close()
		return
	}
	_ = c.SetReadDeadline(time.Now().Add(time.Second))
	_, _ = c.Read(make([]byte, len(r.head)))
	const busy, again, keep = "503 Service Unavailable", "Retry-After: 5", "Cache-Control: no-store"
	if page {
		if b := p.showNotice(r); b != nil {
			say(c, busy, b, "Content-Type: text/html; charset=utf-8", again, keep, "X-Robots-Tag: noindex")
			return
		}
	}
	say(c, busy, []byte(`{"error":"OpenRegia is being updated","code":"away"}`), "Content-Type: application/json", again, keep)
}

var inPanel = []string{"station", "stations", "system", "account", "login", "setup", "recover", "dj"}

var hole = regexp.MustCompile(`\{\{[a-z_]+\}\}`)

// showNotice writes the page for who asked for another one. nil: OpenRegia did not leave any.
func (p *Porter) showNotice(r *request) []byte {
	p.mu.Lock()
	n := p.notice
	p.mu.Unlock()
	if n == nil {
		return nil
	}
	first, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if first == "embed" || first == "podcast" {
		first, _, _ = strings.Cut(strings.TrimPrefix(r.URL.Path, "/"+first+"/"), "/")
	}
	f, ok := n.Faces[first]
	if !ok {
		f = n.Faces[""]
	}
	lang := n.speaks(r.Header.Get("Accept-Language"), f.Lang)
	named := func(id string) string {
		for l, k := lang, 0; l != "" && k < 4; l, k = n.Then[l], k+1 {
			if s := n.Words[l][id]; s != "" {
				return s
			}
		}
		return n.Words["en"][id]
	}
	panel := slices.Contains(inPanel, first)
	said := cmp.Or(f.Said, named("said"))
	if f.Listen == "" {
		said = cmp.Or(f.Said, named("quiet"), said)
	}
	values := map[string]string{"lang": lang, "name": f.Name, "accent": f.Accent, "logo": f.Logo, "listen": f.Listen, "said": said}
	if panel {
		values["said"], values["listen"] = named("panel_said"), ""
	}
	if f.Logo == "" {
		values["logo"] = "data:,"
	}
	return []byte(hole.ReplaceAllStringFunc(n.Page, func(s string) string {
		id := s[2 : len(s)-2]
		v, ok := values[id]
		if !ok {
			v = named(id)
		}
		return html.EscapeString(v)
	}))
}

// speaks chooses the language of a browser among those that are there.
func (n *Notice) speaks(asked, otherwise string) string {
	best, most := "", 0.0
	for x := range strings.SplitSeq(asked, ",") {
		tag, q, _ := strings.Cut(strings.TrimSpace(x), ";q=")
		like := 1.0
		if v, err := strconv.ParseFloat(q, 64); err == nil {
			like = v
		}
		tag = strings.ToLower(tag)
		short, _, _ := strings.Cut(tag, "-")
		for _, l := range slices.Sorted(maps.Keys(n.Words)) {
			if low := strings.ToLower(l); (low == tag || low == short) && like > most {
				best, most = l, like
				if low == tag {
					break
				}
			}
		}
	}
	return cmp.Or(best, otherwise, "en")
}
