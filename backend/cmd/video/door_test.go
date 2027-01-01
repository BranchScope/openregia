package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openregia/internal/farpc"
)

// The films pass from here: the program that draws them asks this computer, and this computer asks the server with the key.
func TestDoor(t *testing.T) {
	far := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.URL.Path+" "+r.Header.Get(farpc.Header)+" "+r.Header.Get("Range"))
	}))
	defer far.Close()
	for _, under := range []string{"", "/", "/radio"} {
		at, _ := url.Parse(far.URL + under)
		d := &door{server: at, key: "a key" + under}
		if !d.open() {
			t.Fatal("somebody else is here")
		}
		ask := func(address string) (int, string) {
			r, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, address, nil)
			r.Header.Set("Range", "bytes=5-")
			a, err := http.DefaultClient.Do(r)
			if err != nil {
				t.Fatal(err)
			}
			defer a.Body.Close()
			b, _ := io.ReadAll(a.Body)
			return a.StatusCode, string(b)
		}
		want := at.JoinPath(farpc.Path, "clip", "film")
		if n, got := ask(d.address("film")); n != 200 || got != "/"+strings.TrimPrefix(want.Path, "/")+" a key"+under+" bytes=5-" {
			t.Errorf("%q: %d %q", under, n, got)
		}
		if _, got := ask("http://" + d.here.Addr().String() + "/film"); got != itself {
			t.Errorf("without the secret: %q", got)
		}
		d.here.Close()
	}
}

// A line that dies in the middle of a download, without a word: it gives up, and leaves nothing behind.
func TestFetchGivesUp(t *testing.T) {
	stuck = 200 * time.Millisecond
	defer func() { stuck = time.Minute }()
	far := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000000")
		for range 5 { // slow, but alive, for longer than it may be silent
			_, _ = w.Write(make([]byte, 1000))
			w.(http.Flusher).Flush()
			time.Sleep(80 * time.Millisecond)
		}
		<-r.Context().Done()
	}))
	defer far.Close()
	r, _ := http.NewRequest("GET", far.URL, nil)
	to := filepath.Join(t.TempDir(), "program")
	began := time.Now()
	if err := fetch(r, to, 0o644); err == nil {
		t.Fatal("half a file was taken for a whole one")
	}
	if took := time.Since(began); took < 400*time.Millisecond || took > 5*time.Second {
		t.Errorf("it gave up after %s", took)
	}
	if l, _ := filepath.Glob(to + "*"); len(l) > 0 {
		t.Errorf("left behind: %v", l)
	}
}
