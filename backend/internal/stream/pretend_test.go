package stream

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// The made-up listeners get the sound like everybody else, and nobody hears about them: not even where people are refused.
func TestPretend(t *testing.T) {
	h := NewHub()
	h.Sync(1, map[string]int{"s/a": 64})
	m := h.Mount("s/a")
	pr, pw := io.Pipe()
	go h.Publish(m, "audio/mpeg", pr, func() { pr.Close() })
	piece := append([]byte{0xFF, 0xFB}, bytes.Repeat([]byte{1}, m.piece()-2)...)
	pw.Write(piece)
	time.Sleep(20 * time.Millisecond)
	h.Allow = func(uint, string, string) error { return errors.New("full") }
	h.OnConnect = func(*Client) { t.Error("somebody was told that they came") }
	h.OnDisconnect = func(*Client) { t.Error("somebody was told that they left") }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.Serve(w, r, m, "1.1.1.1", Meta{Burst: 5, Pretend: r.Header.Get("X") != ""})
	}))
	defer srv.Close()
	if res, err := http.Get(srv.URL); err != nil || res.StatusCode != http.StatusForbidden {
		t.Fatal("people are still refused", err)
	}
	req, _ := http.NewRequest("GET", srv.URL, nil)
	req.Header.Set("X", "1")
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatal(err, res)
	}
	before := h.changes.Load()
	for range 2 {
		pw.Write(piece)
		if _, err := io.ReadFull(res.Body, make([]byte, len(piece))); err != nil {
			t.Fatal(err)
		}
	}
	if c, _ := h.Count(1); c.Total != 0 || len(h.Clients(0)) != 0 || h.changes.Load() != before {
		t.Errorf("counted: %+v", c)
	}
	m.mu.Lock()
	there, pretend := len(m.clients), m.pretend
	m.mu.Unlock()
	if out := m.out.Read().Total; there != 1 || pretend != 1 || out != 0 {
		t.Errorf("there are %d, %d of them pretend, and %d bytes are in the count", there, pretend, out)
	}
	res.Body.Close()
	for range 100 {
		pw.Write(piece)
		time.Sleep(5 * time.Millisecond)
		m.mu.Lock()
		there, pretend = len(m.clients), m.pretend
		m.mu.Unlock()
		if there == 0 {
			break
		}
	}
	if there != 0 || pretend != 0 {
		t.Errorf("%d are still there, and %d in the count", there, pretend)
	}
}
