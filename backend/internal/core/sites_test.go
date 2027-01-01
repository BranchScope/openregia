package core

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"openregia/internal/model"
)

func TestSiteName(t *testing.T) {
	for in, want := range map[string]string{"example.com": "example.com", " https://www.Example.com/radio?x=1 ": "example.com", "*.example.com": "example.com", "http://example.com:8080": "example.com",
		"blog.example.com.": "blog.example.com", "perché.example": "xn--perch-fsa.example", "203.0.113.9": "203.0.113.9", "radio": "", "": "", "two words.com": "", "exa;mple.com": "", "javascript:alert(1)": ""} {
		if got, ok := SiteName(in); ok != (want != "") || ok && got != want {
			t.Errorf("%q: %q %v, not %q", in, got, ok, want)
		}
	}
}

func TestStranger(t *testing.T) {
	a := &App{appState: &appState{}}
	a.settings.Store(&Settings{BaseURL: "https://radio.example.com"})
	e := &Engine{app: a}
	st := &model.Station{URL: "https://www.station.example", Access: model.AccessRules{Sites: []string{"friend.example"}}}
	e.st.Store(st)
	sync := func() { // without a database
		e.syncSites(st)
		e.visitors.own, e.visitors.ownAt = []string{"radio.example.com", "station.example"}, time.Now()
	}
	from := func(head, v string) string {
		r := httptest.NewRequest("GET", "http://10.0.0.5:8080/listen/x", nil)
		if head != "" {
			r.Header.Set(head, v)
		}
		return e.Stranger(r)
	}
	sync()
	if s := from("Referer", "https://thief.example/"); s != "" || e.Ancestors() != "" {
		t.Error("turned off it does nothing", s)
	}
	st.Access.OnlySites = true
	sync()
	for _, ok := range []string{"", "https://friend.example/a", "https://blog.friend.example", "https://radio.example.com/x", "https://station.example/", "http://10.0.0.5:8080/x", "null", "app://com.example", "file:///x",
		"capacitor://localhost", "https://localhost", "http://192.168.1.4:8123/", "http://homeassistant.local:8123/", "https://tunein.com/radio/x", "https://www.gstatic.com/", "::::"} {
		if s := from("Referer", ok); s != "" {
			t.Errorf("%q was turned away", ok)
		}
	}
	for in, want := range map[string]string{"https://thief.example/page": "thief.example", "https://notfriend.example": "notfriend.example", "https://friend.example.thief.example": "friend.example.thief.example",
		"http://203.0.113.7/": "203.0.113.7", "https://THIEF.example.:444/": "thief.example"} {
		if s := from("Referer", in); s != want {
			t.Errorf("%q: %q", in, s)
		}
		if s := from("Origin", in); s != want {
			t.Errorf("origin %q: %q", in, s)
		}
	}
	if l := e.Ancestors(); !strings.Contains(l, "'self' http://friend.example:* http://*.friend.example:*") || strings.ContainsAny(l, ";,") {
		t.Error(l)
	}
	st.Access.NoDirectories = true
	sync()
	if from("Referer", "https://tunein.com/") == "" {
		t.Error("the directories were turned away too")
	}
	for range turnedKept + 5 {
		e.turnAway("a" + Token(4) + ".example")
	}
	e.turnAway("thief.example")
	e.turnAway("thief.example")
	e.turnAway("friend.example")
	l := e.TurnedAway()
	if len(l) != turnedKept-1 || l[0].Site != "thief.example" || l[0].Times != 2 {
		t.Error(len(l), l[0])
	}
}

func TestInviteList(t *testing.T) {
	l := inviteList(8*time.Second, "x.mp3")
	if n := strings.Count(l, "invite.mp3?x.mp3\n"); n != 75 || strings.Count(l, "#EXT-X-DISCONTINUITY\n") != 74 || !strings.HasSuffix(l, "#EXT-X-ENDLIST\n") {
		t.Error(n, l[:200])
	}
}
