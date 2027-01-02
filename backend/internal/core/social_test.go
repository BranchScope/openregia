package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"openregia/internal/model"
)

func TestLetters(t *testing.T) {
	masto := model.SocialLimits{Text: 500, Link: 23}
	for _, c := range []struct {
		kind, text string
		l          model.SocialLimits
		want       int
	}{
		{"youtube", "però", model.SocialLimits{}, 5},
		{"telegram", "ok 🎧", model.SocialLimits{}, 5},
		{"mastodon", "ok 🎧", masto, 4},
		{"mastodon", "https://radio.example.com/a/very/long/address/that/goes/on", masto, 23},
		{"mastodon", "a http://b.example c", masto, 27},
	} {
		if n := Letters(c.kind, c.l, c.text); n != c.want {
			t.Errorf("%s %q: %d, not %d", c.kind, c.text, n, c.want)
		}
	}
}

func TestChaptersOnYouTube(t *testing.T) {
	l := []model.Chapter{{At: 0, Title: "Hello"}, {At: 75, Title: "The guest"}, {At: 3700, Title: "Goodbye"}}
	if s := chapterList(l); s != "0:00 Hello\n1:15 The guest\n1:01:40 Goodbye" {
		t.Errorf("%q", s)
	}
	for name, l := range map[string][]model.Chapter{"two": l[:2], "not from the beginning": {{At: 5}, {At: 50}, {At: 90}}, "too close": {{At: 0}, {At: 5}, {At: 90}}} {
		if s := chapterList(l); s != "" {
			t.Errorf("%s: %q", name, s)
		}
	}
}

func TestNoTags(t *testing.T) {
	for in, want := range map[string]string{"5 < 6 and 7 > 2": "5 < 6 and 7 > 2", "<p>One</p><p>Two &amp; three</p>": "One\nTwo & three\n", "a<br/>b": "a\nb", `<a href="https://x.example">here</a>`: "here", "&lt;b&gt;<i>x</i>": "<b>x"} {
		if s := NoTags(in); s != want {
			t.Errorf("%q: %q", in, s)
		}
	}
}

func TestTelegramPlace(t *testing.T) {
	for in, want := range map[string]string{"@radio": "@radio", "radio": "@radio", "https://t.me/radio": "@radio", "t.me/radio/12": "@radio", " -1001234 ": "-1001234", "": "", "@": ""} {
		if s := telegramPlace(in); s != want {
			t.Errorf("%q: %q", in, s)
		}
	}
}

// The words always fit, and the address at the end is never what is cut.
func TestWords(t *testing.T) {
	s := &Subject{Title: "A <title>", URL: "https://radio.example.com/r/show/1", about: strings.Repeat("Many words about it. ", 400), marks: []model.Chapter{{At: 0, Title: "A"}, {At: 20, Title: "B"}, {At: 40, Title: "C"}}}
	for kind, most := range map[string]int{"youtube": 5000, "telegram": 1024, "mastodon": 500} {
		c := &model.SocialAccount{Kind: kind, Limits: model.SocialLimits{Text: most, Link: 23}}
		title, text := s.Words(c, "en")
		n := Letters(kind, c.Limits, text)
		if n > most || n < most*8/10 {
			t.Errorf("%s: %d of %d", kind, n, most)
		}
		if !strings.Contains(text, "…\n\nhttps://radio.example.com/r/show/1") {
			t.Errorf("%s: %q", kind, text[max(0, len(text)-120):])
		}
		if yt := kind == "youtube"; yt != (title == "A title") || yt != strings.HasSuffix(text, "0:40 C") || yt && strings.ContainsAny(text, "<>") {
			t.Errorf("%s: %q %q", kind, title, text[max(0, len(text)-60):])
		}
	}
}

func TestParcel(t *testing.T) {
	big := filepath.Join(t.TempDir(), "big")
	want := bytes.Repeat([]byte("sound"), 40_000)
	if err := os.WriteFile(big, want, 0o600); err != nil {
		t.Fatal(err)
	}
	last := 0.0
	p, kind, done, err := parcelOf(t.Context(), map[string]string{"caption": "Hello"}, []formFile{{field: "cover", name: "c.jpg", mime: "image/jpeg", data: []byte("jpg")}, {field: "audio", name: "a\"b\r\n.mp3", mime: "audio/mpeg", file: big}}, func(v float64) { last = v })
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	b, err := io.ReadAll(p)
	if err != nil || int64(len(b)) != p.total || !p.whole.Load() || last != 1 {
		t.Fatal(err, len(b), p.total, p.whole.Load(), last)
	}
	_, in, _ := mime.ParseMediaType(kind)
	f, err := multipart.NewReader(bytes.NewReader(b), in["boundary"]).ReadForm(1 << 20)
	if err != nil {
		t.Fatal(err)
	}
	r, err := f.File["audio"][0].Open()
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := io.ReadAll(r); f.Value["caption"][0] != "Hello" || f.File["audio"][0].Filename != "ab.mp3" || !bytes.Equal(got, want) {
		t.Error(f.Value, f.File["audio"][0].Filename, len(got))
	}
}

// pretend is a YouTube on this computer, as its public documentation describes it.
type pretend struct {
	*httptest.Server
	got      []byte
	total    int64
	begun    int
	trouble  func(w http.ResponseWriter, r *http.Request) bool // true: it has answered
	keys     int
	uploaded string
}

func pretendYouTube(t *testing.T) *pretend {
	t.Helper()
	p := &pretend{}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p.trouble != nil && p.trouble(w, r) {
			return
		}
		switch {
		case r.URL.Path == "/token":
			p.keys++
			fmt.Fprintf(w, `{"access_token":"key%d","expires_in":3600}`, p.keys)
		case r.Method == http.MethodPost && r.URL.Path == "/up/videos":
			b, _ := io.ReadAll(r.Body)
			p.uploaded, p.got = string(b), nil
			p.begun++
			p.total, _ = strconv.ParseInt(r.Header.Get("X-Upload-Content-Length"), 10, 64)
			w.Header().Set("Location", p.URL+"/up/session"+strconv.Itoa(p.begun))
		case r.Method == http.MethodPut:
			if !strings.HasSuffix(r.URL.Path, "session"+strconv.Itoa(p.begun)) {
				w.WriteHeader(404)
				return
			}
			b, _ := io.ReadAll(r.Body)
			var from, to, total int64
			if n, _ := fmt.Sscanf(r.Header.Get("Content-Range"), "bytes %d-%d/%d", &from, &to, &total); n == 3 {
				if from != int64(len(p.got)) || to-from+1 != int64(len(b)) || total != p.total {
					w.WriteHeader(400)
					return
				}
				p.got = append(p.got, b...)
			}
			if int64(len(p.got)) == p.total {
				fmt.Fprint(w, `{"id":"abc_123","status":{"privacyStatus":"unlisted"}}`)
				return
			}
			if len(p.got) > 0 {
				w.Header().Set("Range", fmt.Sprintf("bytes=0-%d", len(p.got)-1))
			}
			w.WriteHeader(308)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(p.Close)
	auth, up := googleAuth, youtubeUpload
	googleAuth, youtubeUpload = p.URL+"/", p.URL+"/up/"
	t.Cleanup(func() { googleAuth, youtubeUpload = auth, up })
	return p
}

func TestToYouTube(t *testing.T) {
	file := filepath.Join(t.TempDir(), "v.mp4")
	want := bytes.Repeat([]byte("0123456789abcdef"), (youtubePiece+youtubePiece/2)/16)
	if err := os.WriteFile(file, want, 0o600); err != nil {
		t.Fatal(err)
	}
	m := &material{file: file, mime: "video/mp4"}
	send := func(a *App, x *model.PostPart) (string, error) {
		ctx, stop := context.WithTimeout(t.Context(), 40*time.Second)
		defer stop()
		return a.toYouTube(ctx, &model.SocialAccount{ID: 1, Kind: "youtube"}, x, m, func(float64) {}, func(...any) {})
	}
	app := func() *App { a := Bare(Config{}); a.patient = &http.Client{}; return a }
	part := func() *model.PostPart { return &model.PostPart{Title: "Hello", Text: "Words", Visibility: "public"} }

	t.Run("in pieces", func(t *testing.T) {
		p, x := pretendYouTube(t), part()
		u, err := send(app(), x)
		if err != nil || u != "https://youtu.be/abc_123" || !bytes.Equal(p.got, want) || p.begun != 1 {
			t.Fatal(u, err, len(p.got), p.begun)
		}
		var in struct {
			Snippet struct{ Title, Description string }
			Status  map[string]any
		}
		if _ = json.Unmarshal([]byte(p.uploaded), &in); in.Snippet.Title != "Hello" || in.Snippet.Description != "Words" || in.Status["privacyStatus"] != "public" || in.Status["selfDeclaredMadeForKids"] != false {
			t.Error(p.uploaded)
		}
		if x.Visibility != "unlisted" {
			t.Error("the rule of the channel is not told:", x.Visibility)
		}
	})
	t.Run("goes on from where it had arrived", func(t *testing.T) {
		p, x, asked := pretendYouTube(t), part(), false
		p.trouble = func(w http.ResponseWriter, r *http.Request) bool {
			if r.Method == http.MethodPut && len(p.got) == youtubePiece && !asked {
				asked = true
				w.WriteHeader(503)
				return true
			}
			return false
		}
		if _, err := send(app(), x); err != nil || p.begun != 1 || !bytes.Equal(p.got, want) {
			t.Fatal(err, p.begun, len(p.got))
		}
	})
	t.Run("the server was started again", func(t *testing.T) {
		p, x := pretendYouTube(t), part()
		p.begun, p.total, p.got = 1, int64(len(want)), bytes.Clone(want[:youtubePiece])
		x.Session = p.URL + "/up/session1"
		if _, err := send(app(), x); err != nil || p.begun != 1 || !bytes.Equal(p.got, want) {
			t.Fatal(err, p.begun, len(p.got))
		}
	})
	t.Run("the place where it was arriving is over", func(t *testing.T) {
		p, x := pretendYouTube(t), part()
		x.Session = p.URL + "/up/session9"
		if _, err := send(app(), x); err != nil || p.begun != 1 || !bytes.Equal(p.got, want) {
			t.Fatal(err, p.begun, len(p.got))
		}
	})
	t.Run("no more for today", func(t *testing.T) {
		p, x := pretendYouTube(t), part()
		p.trouble = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path != "/up/videos" {
				return false
			}
			w.WriteHeader(403)
			fmt.Fprint(w, `{"error":{"code":403,"message":"The request cannot be completed","errors":[{"reason":"quotaExceeded"}]}}`)
			return true
		}
		_, err := send(app(), x)
		var wait notYet
		if !errors.As(err, &wait) || time.Until(wait.at) < 5*time.Hour {
			t.Fatal(err)
		}
	})
	t.Run("the key was taken back", func(t *testing.T) {
		p, x := pretendYouTube(t), part()
		p.trouble = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path != "/token" {
				return false
			}
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":"invalid_grant","error_description":"Token has been expired or revoked."}`)
			return true
		}
		if _, err := send(app(), x); !errors.As(err, new(shut)) {
			t.Fatal(err)
		}
	})
	t.Run("the key never goes elsewhere", func(t *testing.T) {
		p, x := pretendYouTube(t), part()
		p.trouble = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path != "/up/videos" {
				return false
			}
			w.Header().Set("Location", "http://elsewhere.example/up")
			return true
		}
		if _, err := send(app(), x); err == nil || x.Session != "" {
			t.Fatal(err, x.Session)
		}
	})
}

// What may have arrived is never sent again without somebody looking.
func TestToTelegram(t *testing.T) {
	file := filepath.Join(t.TempDir(), "v.mp4")
	_ = os.WriteFile(file, []byte("video"), 0o600)
	was := telegramAPI
	defer func() { telegramAPI = was }()
	a := Bare(Config{})
	a.patient = &http.Client{}
	for name, c := range map[string]struct {
		do   http.HandlerFunc
		url  string
		kind any
	}{
		"a public channel": {func(w http.ResponseWriter, r *http.Request) {
			if r.FormValue("chat_id") != "@radio" || r.FormValue("caption") != "Words" || !strings.HasSuffix(r.URL.Path, "/sendVideo") {
				w.WriteHeader(400)
				return
			}
			fmt.Fprint(w, `{"ok":true,"result":{"message_id":7,"chat":{"id":-100123,"username":"radio"}}}`)
		}, "https://t.me/radio/7", nil},
		"a private one": {func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			fmt.Fprint(w, `{"ok":true,"result":{"message_id":7,"chat":{"id":-100123}}}`)
		}, "https://t.me/c/123/7", nil},
		"no answer": {func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			panic(http.ErrAbortHandler)
		}, "", new(unsure)},
		"too many": {func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(429)
			fmt.Fprint(w, `{"ok":false,"error_code":429,"description":"Too Many Requests","parameters":{"retry_after":30}}`)
		}, "", new(notYet)},
		"thrown out": {func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(403)
			fmt.Fprint(w, `{"ok":false,"error_code":403,"description":"Forbidden: bot is not a member of the channel chat"}`)
		}, "", new(shut)},
	} {
		t.Run(name, func(t *testing.T) {
			s := httptest.NewServer(c.do)
			defer s.Close()
			telegramAPI = s.URL
			u, err := a.toTelegram(t.Context(), &model.SocialAccount{Place: "@radio", Token: "1:a"}, &model.PostPart{Text: "Words", With: "video"}, &Subject{}, &material{file: file, name: "v.mp4", mime: "video/mp4"}, nil)
			if u != c.url || (c.kind == nil) != (err == nil) || c.kind != nil && !errors.As(err, c.kind) {
				t.Errorf("%q %v", u, err)
			}
			if err != nil && strings.Contains(err.Error(), "1:a") {
				t.Error("the token is in the error")
			}
		})
	}
	telegramAPI = "http://127.0.0.1:1"
	if _, err := a.toTelegram(t.Context(), &model.SocialAccount{}, &model.PostPart{With: "video"}, &Subject{}, &material{file: file}, nil); !errors.As(err, new(later)) {
		t.Error("nobody there:", err)
	}
}
