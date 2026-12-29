package i18n

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTranslate(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "xx.json"), []byte(`{
		"_note": "ignored",
		"A": {"Hello": "Ahoy", "{a} before {b}": "{b} after {a}", "Empty": "", "Because {why}": "Coz {why}", "Off|state": "Nope"},
		"B": {"{n} track": {"one": "{n} trk", "other": "{n} trks"}}
	}`), 0o600)
	os.WriteFile(filepath.Join(dir, "yy.json"), []byte(`broken`), 0o600)
	Load(dir)
	for _, c := range [][2]string{
		{T("xx", "Hello"), "Ahoy"},
		{T("en", "Hello"), "Hello"},
		{T("xx", "Empty"), "Empty"},
		{T("xx", "Unknown {x}", 5), "Unknown 5"},
		{T("xx", "{a} before {b}", 1, "{a}"), "{a} after 1"},
		{T("en", "Off|state"), "Off"},
		{T("xx", "Off|state"), "Nope"},
		{Plural("xx", 1, "{n} track", "{n} tracks"), "1 trk"},
		{Plural("xx", 3, "{n} track", "{n} tracks"), "3 trks"},
		{Plural("en", 3, "{n} track", "{n} tracks"), "3 tracks"},
		{Show("xx", Note("Because {why}", Note("Hello"))), "Coz Ahoy"},
		{Show("en", Note("Because {why}", 7)), "Because 7"},
		{Show("xx", "written by someone"), "written by someone"},
	} {
		if c[0] != c[1] {
			t.Errorf("got %q, want %q", c[0], c[1])
		}
	}
	doc, _ := json.Marshal([]any{Note("Because {why}", `"5"`), map[string]any{"b": Note("Hello")}, "plain", 1})
	if got := string(JSON("xx", doc)); got != `["Coz \"5\"",{"b":"Ahoy"},"plain",1]` {
		t.Errorf("JSON: %s", got)
	}
	cause := errors.New("cause")
	err := Err("Because {why}", cause)
	if err.Error() != "Because cause" || Error("xx", err) != "Coz cause" || !errors.Is(err, cause) {
		t.Errorf("error: %v", err)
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
		r := httptest.NewRequest("GET", c.url, nil)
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
	if s := Err("Until {time}", Clock(at)).Error(); s != "Until 2:05 PM" {
		t.Errorf("clock inside a text: %q", s)
	}
}
