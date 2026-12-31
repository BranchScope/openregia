package stream

import (
	"bufio"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// Another radio receives a show and nothing else: what was before stays here, and what comes after too, even if the end is
// known a moment late.
func TestPart(t *testing.T) {
	h := NewHub()
	h.Sync(1, map[string]int{"a/x": 128})
	m := h.Mount("a/x")
	r, w := io.Pipe()
	stop := make(chan struct{})
	defer close(stop)
	go stamped(t, w, stop)
	go h.Publish(m, "audio/mpeg", r, func() { r.Close() })
	time.Sleep(4 * time.Second)
	from := time.Now().Add(-1500 * time.Millisecond)
	var end atomic.Pointer[time.Time]
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.Serve(w, r, m, "1.2.3.4", Meta{Tag: "other", Burst: 8, Part: func() (a, b time.Time) {
			if x := end.Load(); x != nil {
				b = *x
			}
			return from, b
		}})
	}))
	defer srv.Close()
	res, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	in := bufio.NewReaderSize(res.Body, 4096)
	first := nextStamp(t, in)
	if d := first.Sub(from); d < -300*time.Millisecond || d > 300*time.Millisecond {
		t.Fatal("it starts from the wrong moment, off by", d)
	}
	for _, c := range h.Clients(1) {
		if d := c.Starts().Sub(first).Abs(); d > 200*time.Millisecond {
			t.Fatal("the other radio is told another moment, off by", d)
		}
	}
	last := first
	over := time.Now().Add(time.Second)
	time.AfterFunc(time.Until(over)+time.Second, func() { end.Store(&over) }) // known a second late
	for {
		if _, err := in.Peek(1600); err != nil { // that was all
			break
		}
		last = nextStamp(t, in)
	}
	if d := last.Sub(over); d < -500*time.Millisecond || d > 100*time.Millisecond {
		t.Fatal("it ends at the wrong moment, off by", d)
	}
	if c, _ := h.Count(1); c.Total != 0 {
		t.Fatal("still counted", c)
	}
}
