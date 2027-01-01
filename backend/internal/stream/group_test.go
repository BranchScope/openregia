package stream

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// Safari opens the address twice for one tap: it is one listener until the last connection closes.
func TestTwoConnectionsOneListener(t *testing.T) {
	h := NewHub()
	var in, out atomic.Int32
	h.OnConnect = func(c *Client) { in.Add(1); c.SetRecord(uint(c.ID)) }
	h.OnDisconnect = func(c *Client) { out.Add(1) }
	h.Sync(1, map[string]int{"a/radio.mp3": 128})
	m := h.Mount("a/radio.mp3")
	src := &source{close: func() {}, since: time.Now()}
	m.mu.Lock()
	m.src, m.ctype = src, "audio/mpeg"
	m.mu.Unlock()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	go func() {
		for ctx.Err() == nil {
			m.push(src, make([]byte, 1600), false)
			time.Sleep(10 * time.Millisecond)
		}
	}()
	time.Sleep(50 * time.Millisecond)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.Serve(w, r, m, "192.0.2.1", Meta{Burst: 1, Tag: r.URL.Query().Get("tag")})
	}))
	defer s.Close()
	open := func(tag string) func() {
		ctx, stop := context.WithCancel(ctx)
		q, _ := http.NewRequestWithContext(ctx, "GET", s.URL+"?tag="+tag, nil)
		res, err := s.Client().Do(q)
		if err != nil {
			t.Fatal(err)
		}
		return func() { stop(); res.Body.Close(); time.Sleep(60 * time.Millisecond) }
	}
	is := func(what string, people, came, went int) {
		t.Helper()
		if c, _ := h.Count(1); c.Total != people || int(in.Load()) != came || int(out.Load()) != went {
			t.Fatalf("%s: %d people, %d came, %d went; expected %d, %d, %d", what, c.Total, in.Load(), out.Load(), people, came, went)
		}
	}
	a, b := open("x"), open("x")
	is("two connections", 1, 1, 0)
	other, none := open("y"), open("")
	is("others", 3, 3, 0)
	a()
	is("the first closes", 3, 3, 0)
	b()
	is("the second too", 2, 3, 1)
	other()
	none()
	is("everybody", 0, 3, 3)
	a, b = open("x"), open("x")
	if !h.Drop(1, h.Clients(1)[0].ID) {
		t.Fatal("not found")
	}
	time.Sleep(80 * time.Millisecond)
	is("sent away", 0, 4, 4)
	a()
	b()
	if len(h.groups) != 0 {
		t.Fatal("groups left:", len(h.groups))
	}
}

func TestReserve(t *testing.T) {
	for _, x := range []struct {
		kbps       int
		chosen     float64
		ua         string
		least, max float64
	}{
		{320, 2, "Mozilla/5.0 (Windows NT 10.0) Chrome/143.0 Safari/537.36", 2, 2},
		{128, 2, "Mozilla/5.0 (Windows NT 10.0) Chrome/143.0 Safari/537.36", 2.5, 2.6},
		{64, 2, "VLC/3.0", 5, 5.2},
		{320, 2, "Mozilla/5.0 (iPhone; CPU iPhone OS 27_2 like Mac OS X) AppleWebKit/605.1.15 Safari/604.1", 5, 5},
		{320, 2, "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 Chrome/143.0 Safari/537.36", 2, 2},
		{320, 8, "AppleCoreMedia/1.0.0", 8, 8},
	} {
		m := &Mount{Bitrate: x.kbps, ctype: "audio/mpeg"}
		if n := m.Reserve(x.chosen, x.ua); n < x.least || n > x.max {
			t.Errorf("%d kbps, %s: %.2f s", x.kbps, x.ua, n)
		}
	}
}
