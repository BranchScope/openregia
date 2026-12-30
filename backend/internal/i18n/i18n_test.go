package i18n

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTranslate(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"en.json": `{"_name": "English", "a": {"hello": "Hello", "a_before_b": "{a} before {b}", "empty": "Empty", "because_why": "Because {why}", "until_time": "Until {time}"}, "b": {"n_tracks": {"one": "{n} track", "other": "{n} tracks"}}}`,
		"xx.json": `{"_name": "X", "a": {"hello": "Ahoy", "a_before_b": "{b} after {a}", "empty": "", "because_why": "Coz {why}"}}`,
		"zz.json": `{"_name": "Z", "_fallback": "xx", "a": {"a_before_b": "{a}, {b}"}}`,
		"yy.json": `broken`,
	} {
		os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600)
	}
	Load(dir)
	for _, c := range [][2]string{
		{T("xx", "hello"), "Ahoy"},
		{T("en", "hello"), "Hello"},
		{T("xx", "empty"), "Empty"},
		{T("zz", "hello"), "Ahoy"},
		{T("zz", "empty"), "Empty"},
		{T("??", "hello"), "Hello"},
		{T("xx", "unknown", "x", 5), "unknown"},
		{T("xx", "a_before_b", "a", 1, "b", "{a}"), "{a} after 1"},
		{Show("xx", Note("because_why", "why", Note("hello"))), "Coz Ahoy"},
		{Show("en", Note("because_why", "why", 7)), "Because 7"},
		{Show("xx", "written by someone"), "written by someone"},
		{Show("xx", `i18n:["Because {why}","rain"]`), "Coz rain"}, // stored by version 1.1
		{Show("xx", `i18n:["{a} before {b}","1","2"]`), "2 after 1"},
	} {
		if c[0] != c[1] {
			t.Errorf("got %q, want %q", c[0], c[1])
		}
	}
	doc, _ := json.Marshal([]any{Note("because_why", "why", `"5"`), map[string]any{"b": Note("hello")}, "plain", 1})
	if got := string(JSON("xx", doc)); got != `["Coz \"5\"",{"b":"Ahoy"},"plain",1]` {
		t.Errorf("JSON: %s", got)
	}
	cause := errors.New("cause")
	err := Err("because_why", "why", cause)
	if err.Error() != "Because cause" || Error("xx", err) != "Coz cause" || !errors.Is(err, cause) {
		t.Errorf("error: %v", err)
	}
	if s := Err("until_time", "time", Clock(time.Date(2026, 12, 29, 14, 5, 0, 0, time.UTC))).Error(); s != "Until 2:05 PM" {
		t.Errorf("clock inside a text: %q", s)
	}
}

func TestLang(t *testing.T) {
	codes = []string{"en", "it", "pt-BR"}
	for _, c := range []struct{ header, cookie, accept, url, want string }{
		{"", "", "", "/", "en"},
		{"", "", "de-DE,de;q=0.9,it;q=0.5", "/", "it"},
		{"", "en", "it", "/", "en"},
		{"it", "en", "en", "/", "it"},
		{"", "en", "en", "/?lang=it", "it"},
		{"", "", "pt-BR", "/", "pt-BR"},
		{"", "../../etc", "it-IT", "/", "it"},
	} {
		r := httptest.NewRequest(http.MethodGet, c.url, nil)
		r.Header.Set("X-Language", c.header)
		r.Header.Set("Accept-Language", c.accept)
		if c.cookie != "" {
			r.Header.Set("Cookie", CookieName+"="+c.cookie)
		}
		if got := Lang(r); got != c.want {
			t.Errorf("%+v: got %q", c, got)
		}
	}
}

func TestClock(t *testing.T) {
	at := time.Date(2026, 12, 29, 14, 5, 0, 0, time.UTC)
	if en, other := Show("en", Clock(at)), Show("it", Clock(at)); en != "2:05 PM" || other != "14:05" {
		t.Errorf("clock: %q, %q", en, other)
	}
}
