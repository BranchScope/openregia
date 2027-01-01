package eye

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// story goes through some looks: a letter for each one, 15 seconds apart. It tells the news with the second it came at.
func story(s *State, looks string, wait time.Duration) string {
	what := map[rune]string{'.': "", 'g': Gone, 'q': Quiet, 'p': Page, 'l': Line, 's': Stream}
	at := time.Date(2027, 1, 2, 3, 0, 0, 0, time.UTC)
	var out []string
	for i, x := range looks {
		now := at.Add(time.Duration(i) * 15 * time.Second)
		if x == 'z' { // the computer sleeps for a night
			at = at.Add(8 * time.Hour)
			continue
		}
		for _, n := range s.Add(Seen{At: now, What: what[x]}, wait) {
			out = append(out, fmt.Sprintf("%s@%d", n.What, i*15))
		}
	}
	return strings.Join(out, " ")
}

func TestWhenItTells(t *testing.T) {
	for looks, want := range map[string]string{
		"....g...g..q...": "",                                  // one look that goes wrong
		"gggg":            "",                                  // not long enough
		"ggggg":           "gone@60",                           // a minute
		"ggsgggggggggg":   "gone@60",                           // whatever it answers in the meantime, once
		"ggg.ggg.ggg.ggg": "",                                  // it comes and goes
		"ggggg.g.ggg":     "gone@60",                           // back for a moment is not back
		"ggggg..ggggg..":  "gone@60 back@90 gone@165 back@195", //
		"qqqqq":           "quiet@60",                          //
		"llllllllll":      "",                                  // the line of this side
		"gglggg":          "",                                  // nobody knows what happened before
		"gggggll..":       "gone@60 back@120",                  // it was already told
		"ggzgg":           "",                                  // the night is not time without sound
		"ppppppgg":        "page@60 gone@90",                   // first the page, then the sound too: that is worse
		"ppppp..":         "page@60 back@90",                   //
	} {
		if got := story(&State{}, looks, time.Minute); got != want {
			t.Errorf("%s: %q, want %q", looks, got, want)
		}
	}
	now, s, day := time.Now(), &State{}, 24*time.Hour
	ends := func(left, life time.Duration) int {
		until := now.Add(left).Truncate(time.Second)
		return len(s.Add(Seen{At: now, Until: until, From: until.Add(-life)}, time.Minute))
	}
	if ends(20*day, 90*day) != 0 || ends(6*day, 90*day) != 1 || ends(6*day, 90*day) != 0 || ends(3*day, 6*day) != 0 || ends(20*time.Hour, 6*day) != 1 {
		t.Error("the certificate that ends")
	}
}

func TestLook(t *testing.T) {
	head := []byte{0xff, 0xfb, 0x90, 0xc0} // MPEG 1, 128 kbps, 44100 Hz, mono
	empty := append(head, make([]byte, 413)...)
	full := slices.Clone(empty)
	full[4+3] = 0xff // in the length of the first part
	serve := func(frame []byte, d time.Duration) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "audio/mpeg")
			for start := time.Now(); time.Since(start) < d && r.Context().Err() == nil; time.Sleep(20 * time.Millisecond) {
				_, _ = w.Write(bytes.Repeat(frame, 5))
				w.(http.Flusher).Flush()
			}
			<-r.Context().Done()
		}
	}
	m := http.NewServeMux()
	m.Handle("/empty", serve(empty, time.Minute))
	m.Handle("/full", serve(full, time.Minute))
	m.Handle("/stuck", serve(full, 100*time.Millisecond))
	m.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<html>") })
	web := httptest.NewServer(m)
	defer web.Close()
	safe := httptest.NewTLSServer(m)
	defer safe.Close()
	l := &Lookout{Client: &http.Client{}, Agent: Agent + "test", Listen: time.Second, Here: func(context.Context) bool { return true }}
	for _, x := range []struct {
		stream, page, want string
		code               int
	}{
		{web.URL + "/full", web.URL + "/page", "", 0}, {web.URL + "/empty", "", Quiet, 0}, {web.URL + "/stuck", "", Still, 0}, {web.URL + "/nothing", "", Stream, 404},
		{web.URL + "/page", "", Stream, 200}, {web.URL + "/full", web.URL + "/gone", Page, 404}, {safe.URL + "/full", "", Cert, 0}, {"http://127.0.0.1:1/", "", Gone, 0},
	} {
		if s := l.Look(context.Background(), Target{Page: x.page, Stream: x.stream}); s.What != x.want || s.Code != x.code || s.Deaf {
			t.Errorf("%s %s: %+v, want %q", x.stream, x.page, s, x.want)
		}
	}
	l.Here = func(context.Context) bool { return false }
	if got := l.Look(context.Background(), Target{Stream: "http://127.0.0.1:1/"}).What; got != Line {
		t.Errorf("without a line: %q", got)
	}
	l.Client = safe.Client()
	if s := l.Look(context.Background(), Target{Stream: safe.URL + "/full"}); s.What != "" || s.Until.IsZero() {
		t.Errorf("the certificate: %+v", s)
	}
}

// What did not leave is sent later, only to who did not get it, and the token stays out of the errors.
func TestTell(t *testing.T) {
	var got []string
	down := true
	tg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := new(bytes.Buffer)
		_, _ = b.ReadFrom(r.Body)
		switch {
		case down && strings.Contains(b.String(), ":2,"):
			w.WriteHeader(http.StatusBadGateway)
		case strings.Contains(b.String(), ":3,"):
			w.WriteHeader(http.StatusForbidden)
		default:
			got = append(got, b.String())
		}
	}))
	m := &Means{API: tg.URL, Token: "123:secret", Chats: []Chat{{1, "en"}, {2, "it"}, {3, "en"}}}
	s := &State{}
	s.Write(News{What: Gone, From: time.Now()})
	say := func(lang, id string) string {
		return map[string]string{"eye_lost": "{station}: {what}.", "eye_gone": "silence " + lang}[id]
	}
	send := func() error {
		_, err := s.Send(context.Background(), m, http.DefaultClient, func(n News, lang string) string { return n.Text(say, lang, "Radio", 3, time.UTC) })
		return err
	}
	if err := send(); err == nil || len(got) != 1 || len(s.Mail) != 1 {
		t.Fatal(err, got, s.Mail)
	}
	if err := send(); err != nil || len(got) != 1 {
		t.Fatal("it does not insist at once", err, got)
	}
	down, s.Mail[0].Next = false, time.Time{}
	if err := send(); err != nil || len(got) != 2 || !strings.Contains(got[1], "Radio: silence it.") || len(s.Mail) != 0 {
		t.Fatal(err, got, s.Mail)
	}
	if !m.Here(context.Background()) {
		t.Error("the line works")
	}
	tg.Close()
	s.Write(News{What: Try})
	if err := send(); err == nil || strings.Contains(err.Error(), "secret") || errors.As(err, new(never)) {
		t.Error(err)
	}
	if m.Here(context.Background()) {
		t.Error("the line does not work")
	}
}
