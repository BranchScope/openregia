package core

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"openregia/internal/model"
)

type platforms struct {
	t     *testing.T
	calls []string
	say   func(r *http.Request, form string) (int, string)
}

func (p *platforms) RoundTrip(r *http.Request) (*http.Response, error) {
	form := ""
	if r.Body != nil {
		b, _ := io.ReadAll(r.Body)
		form = string(b)
	}
	if strings.Contains(r.URL.String(), "s3cret") {
		p.t.Error("a key in the address:", r.URL.Path)
	}
	p.calls = append(p.calls, r.URL.Host+r.URL.Path)
	code, body := p.say(r, form)
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
}

func counting(t *testing.T, say func(r *http.Request, form string) (int, string)) (*App, *platforms) {
	p := &platforms{t: t, say: say}
	return &App{appState: &appState{ctx: context.Background(), HTTP: &http.Client{Transport: p}}}, p
}

func TestTwitchViewers(t *testing.T) {
	token, streams := "old", `{"data":[{"type":"live","viewer_count":37}]}`
	a, p := counting(t, func(r *http.Request, form string) (int, string) {
		if r.URL.Host == "id.twitch.tv" {
			if !strings.Contains(form, "client_secret=s3cret") {
				return 400, `{}`
			}
			return 200, `{"access_token":"` + token + `","expires_in":5000000}`
		}
		if r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("Client-Id") != "app" {
			return 401, `{}`
		}
		if r.URL.Query().Get("user_login") != "radiolina" {
			t.Error("wrong channel", r.URL)
		}
		return 200, streams
	})
	l := &model.LiveVideo{ID: 1, Platform: "twitch", Key: "k", Channel: "https://www.twitch.tv/RadioLina?x=1", AppID: "app", AppSecret: "s3cret"}
	if err := CheckLiveVideo(l); err != nil || l.Channel != "radiolina" {
		t.Fatal(err, l.Channel)
	}
	for range 2 {
		if n, err := a.countLive(l); n != 37 || err != nil {
			t.Fatal(n, err)
		}
	}
	if len(p.calls) != 3 {
		t.Error("the token has to be kept:", p.calls)
	}
	token = "new" // the platform forgot the first one
	if n, err := a.countLive(l); n != 37 || err != nil {
		t.Fatal(n, err)
	}
	streams = `{"data":[]}`
	if _, err := a.countLive(l); !errors.Is(err, errNotLive) {
		t.Error(err)
	}
	l.AppSecret = "wrong"
	if _, err := a.countLive(l); !errors.Is(err, errKeys) {
		t.Error(err)
	}
	l.AppSecret = ""
	if _, err := a.countLive(l); !errors.Is(err, errNoKeys) {
		t.Error(err)
	}
}

func TestKickViewers(t *testing.T) {
	stream := `{"is_live":true,"viewer_count":12}`
	a, _ := counting(t, func(r *http.Request, _ string) (int, string) {
		if r.URL.Host == "id.kick.com" {
			return 200, `{"access_token":"x","expires_in":3600,"token_type":"Bearer"}`
		}
		return 200, `{"data":[{"slug":"` + r.URL.Query().Get("slug") + `","stream":` + stream + `}],"message":"OK"}`
	})
	l := &model.LiveVideo{ID: 1, Platform: "kick", Channel: "radiolina", AppID: "app", AppSecret: "s3cret"}
	if n, err := a.countLive(l); n != 12 || err != nil {
		t.Error(n, err)
	}
	stream = `{"is_live":false,"viewer_count":0}`
	if _, err := a.countLive(l); !errors.Is(err, errNotLive) {
		t.Error(err)
	}
}

func TestYouTubeViewers(t *testing.T) {
	const ch = "UCabcdefghijklmnopqrstuv"
	live := `{"id":"live0000001","liveStreamingDetails":{"actualStartTime":"2026-12-30T00:00:00Z","concurrentViewers":"254"}}`
	asked := []string{}
	a, p := counting(t, func(r *http.Request, _ string) (int, string) {
		if r.Header.Get("X-Goog-Api-Key") != "s3cret" {
			return 400, `{}`
		}
		q := r.URL.Query()
		switch {
		case strings.HasSuffix(r.URL.Path, "/channels") && q.Get("forHandle") == "@radiolina":
			return 200, `{"items":[{"id":"` + ch + `"}]}`
		case strings.HasSuffix(r.URL.Path, "/playlistItems") && q.Get("playlistId") == "UU"+ch[2:]:
			return 200, `{"items":[{"contentDetails":{"videoId":"old00000001"}},{"contentDetails":{"videoId":"live0000001"}}]}`
		case strings.HasSuffix(r.URL.Path, "/videos"):
			asked = append(asked, q.Get("id"))
			return 200, `{"items":[{"id":"old00000001"},` + live + `]}`
		}
		return 200, `{"items":[]}`
	})
	l := &model.LiveVideo{ID: 7, Platform: "youtube", Key: "k", Channel: "youtube.com/@radiolina/live", AppID: "gone", AppSecret: "s3cret"}
	if err := CheckLiveVideo(l); err != nil || l.Channel != "@radiolina" || l.AppID != "" {
		t.Fatal(err, l.Channel, l.AppID)
	}
	for range 3 {
		if n, err := a.countLive(l); n != 254 || err != nil {
			t.Fatal(n, err)
		}
	}
	if len(p.calls) != 5 { // handle, uploads, videos, then only the video
		t.Error("too many requests:", p.calls)
	}
	live = `{"id":"live0000001","liveStreamingDetails":{"actualStartTime":"2026-12-30T00:00:00Z"}}`
	if n, err := a.countLive(l); n != 0 || err != nil {
		t.Error("nobody watching is zero:", n, err)
	}
	live = `{"id":"live0000001","liveStreamingDetails":{"actualStartTime":"2026-12-30T00:00:00Z","actualEndTime":"2026-12-30T01:00:00Z"}}`
	if _, err := a.countLive(l); !errors.Is(err, errHidden) { // over, or unlisted: it says to paste the link
		t.Error(err)
	}
	live = `{"id":"live0000001","liveStreamingDetails":{"actualStartTime":"2026-12-30T00:00:00Z","concurrentViewers":"254"}}`
	if n, err := a.countLive(l); n != 254 || err != nil {
		t.Error(n, err)
	}
	l.Channel = "https://youtu.be/hidden00001" // the link of another live, pasted in place of the channel
	if err := CheckLiveVideo(l); err != nil {
		t.Fatal(err)
	}
	asked = nil
	if _, _ = a.countLive(l); len(asked) == 0 || asked[0] != "hidden00001" {
		t.Error("it still looks at the live of before:", asked)
	}
}

func TestCleanChannel(t *testing.T) {
	for _, x := range [][3]string{
		{"twitch", "RadioLina", "radiolina"}, {"twitch", "https://m.twitch.tv/radiolina/", "radiolina"}, {"kick", "@Lina", "lina"}, {"kick", "kick.com/lina", "lina"},
		{"youtube", "radiolinafm", "radiolinafm"}, {"youtube", "@radiolinafm", "@radiolinafm"}, {"youtube", "lina", "@lina"},
		{"youtube", "https://www.youtube.com/channel/UCabcdefghijklmnopqrstuv", "UCabcdefghijklmnopqrstuv"}, {"youtube", "https://www.youtube.com/watch?v=abcdefghijk&t=3", "abcdefghijk"},
		{"youtube", "https://youtu.be/abcdefghijk", "abcdefghijk"}, {"youtube", "https://www.youtube.com/live/abcdefghijk?si=1", "abcdefghijk"}, {"youtube", "https://studio.youtube.com/video/abcdefghijk/livestreaming", "abcdefghijk"}, {"twitch", "", ""}, {"youtube", "", ""},
	} {
		if got := cleanChannel(x[0], x[1]); got != x[2] {
			t.Errorf("%s %q: %q instead of %q", x[0], x[1], got, x[2])
		}
	}
}

func TestTelegramChat(t *testing.T) {
	for k, want := range map[string]string{"1234567890:AbC_d-1": "-1001234567890", "abc:1": "", "": "", "12:x": ""} {
		if got := telegramChat(&model.LiveVideo{Key: k}); got != want {
			t.Errorf("%q: %q", k, got)
		}
	}
}
