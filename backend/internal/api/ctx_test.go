package api

import (
	"compress/gzip"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLongAnswersArePacked(t *testing.T) {
	long := strings.Repeat("a track ", 5000)
	code := 0
	ask := func(v, accept string) *httptest.ResponseRecorder {
		w, r := httptest.NewRecorder(), httptest.NewRequest("GET", "/api/x", nil)
		r.Header.Set("Accept-Encoding", accept)
		if err := (&Ctx{W: w, R: r, lang: "en", code: code}).JSON(v); err != nil {
			t.Fatal(err)
		}
		return w
	}
	w := ask(long, "gzip, deflate, br")
	if w.Header().Get("Content-Encoding") != "gzip" || w.Body.Len() > len(long)/10 {
		t.Fatalf("not packed: %q, %d bytes", w.Header().Get("Content-Encoding"), w.Body.Len())
	}
	z, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := io.ReadAll(z); err != nil || string(b) != `"`+long+`"`+"\n" {
		t.Fatalf("it does not say the same thing: %v, %d bytes", err, len(b))
	}
	for name, w := range map[string]*httptest.ResponseRecorder{"short": ask("hello", "gzip"), "a program that cannot open it": ask(long, ""), "one that refuses it": ask(long, "gzip;q=0")} {
		if w.Header().Get("Content-Encoding") != "" || !strings.HasPrefix(w.Body.String(), `"`) {
			t.Errorf("%s: packed", name)
		}
	}
	code = 201
	if w := ask(long, "gzip").Result(); w.StatusCode != 201 || w.Header.Get("Content-Encoding") != "gzip" || w.Header.Get("Content-Type") != "application/json; charset=utf-8" {
		t.Errorf("something new: %d %v", w.StatusCode, w.Header)
	}
}
