package stream

import (
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// stamped is a sound that says when it was made: every frame carries its moment.
func stamped(t *testing.T, w io.Writer, stop <-chan struct{}) {
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case at := <-tick.C:
			b := make([]byte, 1600) // 128 kbps
			b[0], b[1] = 0xFF, 0xFB
			binary.BigEndian.PutUint64(b[8:], uint64(at.UnixMilli()))
			if _, err := w.Write(b); err != nil {
				return
			}
		}
	}
}

// next reads the moment of the next frame.
func nextStamp(t *testing.T, r io.Reader) time.Time {
	b := make([]byte, 1600)
	if _, err := io.ReadFull(r, b); err != nil {
		t.Fatal(err)
	}
	if b[0] != 0xFF || b[1] != 0xFB {
		t.Fatalf("not the start of a frame: % x", b[:4])
	}
	return time.UnixMilli(int64(binary.BigEndian.Uint64(b[8:])))
}

func TestPast(t *testing.T) {
	h := NewHub()
	h.Sync(1, map[string]int{"a/x": 128})
	m := h.Mount("a/x")
	dir := filepath.Join(t.TempDir(), "past")
	p, err := m.KeepPast(dir, time.Minute, false)
	if err != nil {
		t.Fatal(err)
	}
	r, w := io.Pipe()
	stop := make(chan struct{})
	defer close(stop)
	go stamped(t, w, stop)
	go h.Publish(m, "audio/mpeg", r, func() { r.Close() })
	time.Sleep(7 * time.Second)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		meta := Meta{Tag: "me", Burst: 2}
		if r.URL.Query().Has("from") {
			var ms int64
			fmt.Sscan(r.URL.Query().Get("from"), &ms)
			meta.From = time.UnixMilli(ms)
		}
		h.Serve(w, r, m, "1.2.3.4", meta)
	}))
	defer srv.Close()
	want := time.Now().Add(-5 * time.Second)
	res, err := http.Get(fmt.Sprintf("%s/?from=%d", srv.URL, want.UnixMilli()))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	began, first := time.Now(), nextStamp(t, res.Body)
	if d := want.Sub(first); d < -200*time.Millisecond || d > 1300*time.Millisecond {
		t.Fatal("it starts from the wrong moment, off by", d)
	}
	if at, ok := h.Heard(1, "me"); !ok || at.Sub(first).Abs() > 200*time.Millisecond {
		t.Fatal("the player is told another moment", at.Sub(first), ok)
	}
	if c, _ := h.Count(1); c.Total != 1 {
		t.Fatal("not counted", c)
	}
	last := first
	for time.Since(began) < 6*time.Second { // beyond where it was live when it came in
		x := nextStamp(t, res.Body)
		if d := x.Sub(last); d <= 0 || d > 250*time.Millisecond {
			t.Fatal("a jump of", d)
		}
		last = x
		if behind := time.Since(x); behind < 2500*time.Millisecond {
			t.Fatal("it runs towards the live: now behind by", behind)
		}
	}
	if d := time.Since(last); d > 5500*time.Millisecond {
		t.Fatal("it falls behind:", d)
	}
	p.Close(m)
	if _, err := io.Copy(io.Discard, res.Body); err != nil {
		t.Log(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("the sound stays on the disk", err)
	}
}

func TestPastForgets(t *testing.T) {
	dir := t.TempDir()
	p := &Past{Keep: 2 * time.Minute, dir: dir, more: make(chan struct{})}
	at := time.Now().Add(-10 * time.Minute)
	for i := range 600 {
		f := filepath.Join(dir, fmt.Sprint(i/60))
		if i%60 == 0 {
			os.WriteFile(f, make([]byte, 60), 0o600)
		}
		p.add(part{from: at, till: at.Add(time.Second), file: f, at: int64(i % 60), size: 1})
		at = at.Add(time.Second)
	}
	since, _ := p.Since()
	if d := at.Sub(since); d < 2*time.Minute || d > 3*time.Minute {
		t.Fatal(d)
	}
	if l, _ := os.ReadDir(dir); len(l) > 4 {
		t.Fatal("files left", len(l))
	}
	if _, gone, _ := p.get(10); !gone {
		t.Fatal("the beginning should be gone")
	}
	if n := p.find(at.Add(-time.Minute)); n != 540 && n != 539 {
		t.Fatal(n)
	}
	if n := p.find(at.Add(-time.Hour)); n != p.first {
		t.Fatal(n, p.first)
	}
	if _, _, wait := p.get(p.find(at.Add(time.Hour))); wait == nil {
		t.Fatal("the future has not come yet")
	}
}
