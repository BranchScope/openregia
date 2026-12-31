package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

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
