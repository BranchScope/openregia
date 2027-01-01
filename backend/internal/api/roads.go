package api

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"log/slog"
	"net/netip"
	"sync"
	"time"

	"openregia/internal/core"
	"openregia/internal/rtc"
)

// Two networks at once: the pieces of a live show from the Studio leave by both, and the first to come is the one that counts. See
// core.Line for the pieces, and rtc.Road for how a page gets to use its second network.

type roads struct {
	mu sync.Mutex
	m  map[*core.Line]*pair
}

type pair struct {
	two  [2]*rtc.Road
	stop context.CancelFunc
}

type roadMsg struct {
	Type  string `json:"type"`
	N     int    `json:"n"`
	SDP   string `json:"sdp"`
	Total int64  `json:"total"`
}

// open answers to a browser that wants a road for a show. say: where the answer goes.
func (s *Server) openRoad(ctx context.Context, host string, l *core.Line, m roadMsg, say func(any)) {
	r := &s.roads
	if s.app.RTC == nil || m.N < 0 || m.N > 1 || m.SDP == "" || l.Done() {
		say(map[string]any{"type": "road", "n": m.N})
		return
	}
	where := s.app.Here(ctx, host)
	other := func() *rtc.Road {
		r.mu.Lock()
		defer r.mu.Unlock()
		if p := r.m[l]; p != nil {
			return p.two[1-m.N]
		}
		return nil
	}
	not := func(a netip.Addr) bool { o := other(); return o != nil && o.From() == a }
	road, sdp, err := s.app.RTC.Road(m.SDP, where, not, func(x *rtc.Road, text bool, b []byte) {
		if text {
			var m roadMsg
			if json.Unmarshal(b, &m) != nil {
				return
			}
			switch m.Type {
			case "road": // the connection of the page may be the one that is gone
				go s.openRoad(context.WithoutCancel(ctx), host, l, m, func(v any) { x.Say(must(v)) })
			case "stop":
				l.Over(m.Total)
			}
			return
		}
		if len(b) < 6 {
			return
		}
		if _, again, _ := l.Take(0, int64(binary.BigEndian.Uint32(b)), b[4]&1 != 0, b[5:]); again {
			x.Say([]byte(`{"type":"fresh"}`))
		}
	}, func(x *rtc.Road) { r.gone(l, x) })
	if err != nil {
		slog.Info("second network not opened", "err", err)
		say(map[string]any{"type": "road", "n": m.N})
		return
	}
	r.mu.Lock()
	if r.m == nil {
		r.m = map[*core.Line]*pair{}
	}
	p := r.m[l]
	if p == nil {
		ctx, stop := context.WithCancel(context.Background())
		p = &pair{stop: stop}
		r.m[l] = p
		go r.tell(ctx, l, p)
	}
	old := p.two[m.N]
	p.two[m.N] = road
	r.mu.Unlock()
	if old != nil {
		old.Leave()
	}
	say(map[string]any{"type": "road", "n": m.N, "sdp": sdp})
}

func (r *roads) gone(l *core.Line, x *rtc.Road) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.m[l]
	if p == nil {
		return
	}
	for i := range p.two {
		if p.two[i] == x {
			p.two[i] = nil
		}
	}
	if p.two[0] == nil && p.two[1] == nil {
		p.stop()
		delete(r.m, l)
	}
}

// tell says on each road what has arrived, so that the browser can forget it, and how many networks are bringing it.
func (r *roads) tell(ctx context.Context, l *core.Line, p *pair) {
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		r.mu.Lock()
		two := p.two
		r.mu.Unlock()
		n := 0
		var from [2]netip.Addr
		for i, x := range two {
			if x != nil {
				from[i] = x.From()
			}
			if from[i].IsValid() {
				n++
			}
		}
		if n == 2 && from[0] == from[1] { // the browser moved one of them over to the network of the other
			two[1].Leave()
			two[1], n = nil, 1
		}
		b := must(struct {
			Type string `json:"type"`
			N    int    `json:"networks"`
			core.LineState
		}{"state", n, l.State()})
		for _, x := range two {
			if x != nil {
				x.Say(b)
				if l.Done() {
					x.Leave()
				}
			}
		}
	}
}
