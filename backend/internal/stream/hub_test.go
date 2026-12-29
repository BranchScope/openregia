package stream

import (
	"bufio"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestIcyMetadata(t *testing.T) {
	h := NewHub()
	h.Sync(1, map[string]int{"s/radio.mp3": 128})
	m := h.Mount("s/radio.mp3")
	m.SetTitle("Però - Città")
	pr, pw := io.Pipe()
	go h.Publish(m, "audio/mpeg", pr, func() {})
	frame := append([]byte{0xFF, 0xFB}, bytes.Repeat([]byte{1}, 998)...)
	go func() {
		for i := 0; i < 200; i++ {
			pw.Write(frame)
			time.Sleep(time.Millisecond)
		}
	}()
	time.Sleep(30 * time.Millisecond)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.Serve(w, r, m, "1.2.3.4", Meta{Name: "S"}) }))
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL, nil)
	req.Header.Set("Icy-MetaData", "1")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	br := bufio.NewReader(res.Body)
	audio := make([]byte, metaInt)
	if _, err := io.ReadFull(br, audio); err != nil {
		t.Fatal(err)
	}
	if audio[0] != 0xFF {
		t.Fatalf("the first byte is not the start of a frame: %x", audio[0])
	}
	n, _ := br.ReadByte()
	meta := make([]byte, int(n)*16)
	io.ReadFull(br, meta)
	if !strings.HasPrefix(string(meta), "StreamTitle='Però - Città';") {
		t.Fatalf("metadata: %q", meta)
	}
	if c, _ := h.Count(1); c.Total != 1 {
		t.Fatalf("listeners: %+v", c)
	}
}

// The initial reserve is the listener's delay: it must last as long as requested, no longer.
func TestBurst(t *testing.T) {
	m := &Mount{Bitrate: 128, clients: map[*Client]struct{}{}}
	s := &source{}
	m.src = s
	for range 200 { // 50 seconds of audio at 128 kbps
		m.push(s, make([]byte, 4000), false)
	}
	for _, sec := range []float64{0, 0.5, 2, MaxBurst, 60} {
		n := 0
		for _, c := range m.tail(sec) {
			n += len(c.data)
		}
		if got := float64(n) / 16000; got < min(sec, MaxBurst) || got > min(sec, MaxBurst)+0.5 {
			t.Errorf("asked for %v seconds, got %v", sec, got)
		}
	}
}

// A source that drops and comes back must not disconnect the listeners.
func TestListenerSurvivesRestart(t *testing.T) {
	h := NewHub()
	h.Sync(1, map[string]int{"s/a": 64})
	m := h.Mount("s/a")
	feed := func(b byte) *io.PipeWriter {
		pr, pw := io.Pipe()
		go h.Publish(m, "audio/mpeg", pr, func() { pr.Close() })
		pw.Write([]byte{0xFF, 0xFB, b, b})
		return pw
	}
	p1 := feed(1)
	time.Sleep(20 * time.Millisecond)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.Serve(w, r, m, "1.1.1.1", Meta{Burst: 5}) }))
	defer srv.Close()
	res, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	buf := make([]byte, 4)
	io.ReadFull(res.Body, buf)
	p1.Close()
	time.Sleep(50 * time.Millisecond)
	feed(2)
	if _, err := io.ReadFull(res.Body, buf); err != nil || buf[2] != 2 {
		t.Fatalf("after the restart: %v %v", buf, err)
	}
}

func page(bos bool, gran byte, body string) []byte {
	p := make([]byte, 27)
	copy(p, "OggS")
	if bos {
		p[5] = 2
	}
	p[6] = gran
	p[26] = 1
	p = append(p, byte(len(body)))
	return append(p, body...)
}

func TestOggHeadersForLateListeners(t *testing.T) {
	h := NewHub()
	h.Sync(1, map[string]int{"s/o": 64})
	m := h.Mount("s/o")
	pr, pw := io.Pipe()
	go h.Publish(m, "audio/ogg", pr, func() {})
	pw.Write(page(true, 0, "HEAD"))
	pw.Write(page(false, 0, "TAGS"))
	pw.Write(page(false, 9, "AUDIO"))
	time.Sleep(20 * time.Millisecond)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.Serve(w, r, m, "1.1.1.1", Meta{Burst: 5}) }))
	defer srv.Close()
	res, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	for _, want := range []string{"HEAD", "TAGS", "AUDIO"} {
		p, err := readPage(res.Body)
		if err != nil || !strings.HasSuffix(string(p), want) {
			t.Fatalf("expected page %s, got %q (%v)", want, p, err)
		}
	}
}
