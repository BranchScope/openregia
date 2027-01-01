package liq

import (
	"os"
	"strings"
	"testing"

	"openregia/internal/model"
)

func sample() Params {
	st := &model.Station{ID: 1, Name: `Radio "Però" #{evil}`, ShortName: "pero", ApiSecret: "k", HarborPass: "h", EnableHLS: true, Broadcast: model.DefaultBroadcast()}
	return Params{Station: st, APIURL: "http://127.0.0.1:6010/internal/1", StreamPort: 8000, HarborPort: 10001, SocketPath: "/tmp/x.sock", Emergency: "/tmp/e.m3u",
		Mounts: []model.Mount{{ID: 1, Name: "radio.mp3", Format: "mp3", Bitrate: 128}, {ID: 2, Name: "aac", Format: "aac", Bitrate: 96}, {ID: 3, Name: "plus", Format: "aacplus", Bitrate: 48},
			{ID: 4, Name: "opus", Format: "opus", Bitrate: 64}, {ID: 5, Name: "ogg", Format: "ogg", Bitrate: 128}, {ID: 6, Name: "flac", Format: "flac"}, {ID: 7, Name: "relay", RelayURL: "http://x"}},
		Relays:  []model.Relay{{ID: 1, Type: "icecast", EnableAutodj: true, SourceHost: "h", SourcePort: 8000, SourceMount: "/x", Format: "mp3", Bitrate: 128}, {ID: 2, Type: "shoutcast2", EnableAutodj: true, SourceHost: "h", SourcePort: 8000, SourceMount: "2", Format: "mp3", Bitrate: 128}},
		Remotes: []model.Playlist{{ID: 9, Name: "Rete", RemoteURL: "http://example.org/stream"}}}
}

func TestQuoting(t *testing.T) {
	if s := Q(`a"b\c#{x}`); s != `"a\"b\\c# {x}"` {
		t.Fatal(s)
	}
	for _, s := range []string{"#\r{x}", "#\x00{x}", "#\xff{x}", "#\x1b\x7f{x}", "##{x}"} {
		if q := Q(s); strings.Contains(q, "#{") {
			t.Fatal(q)
		}
	}
	if s := Q("a\r\nb\tc"); s != `"a\nb\tc"` {
		t.Fatal(s)
	}
	if s := Annotate([][2]string{{"title", `Says "ciao"`}, {"empty", ""}}, "/m/100% a.mp3"); s != `annotate:title="Says \"ciao\"":/m/100% a.mp3` {
		t.Fatal(s)
	}
}

// With LIQ_OUT it writes every variant to disk, so that the CI has Liquidsoap validate them.
func TestGenerate(t *testing.T) {
	dir := os.Getenv("LIQ_OUT")
	for _, cf := range []string{"none", "normal", "smart"} {
		for _, pr := range []string{"none", "soft", "radio", "voice", "ear", "none bare", "soft bare", "radio bare", "voice bare", "ear bare"} {
			p := sample()
			name, bare := strings.CutSuffix(pr, " bare")
			p.Station.Broadcast.CrossfadeType, p.Station.Broadcast.Processing = cf, name
			if bare { // without what other parts of the script add on the way
				b := &p.Station.Broadcast
				b.SilenceSeconds, b.CrossfadeSeconds, b.AutoCue, b.LoudnessEnabled, p.Station.EnableHLS, p.Mounts, p.Relays, p.Remotes = 0, 0, false, false, false, p.Mounts[:1], nil, nil
			}
			s := Generate(p)
			if strings.Contains(s, "#{evil}") || strings.Contains(s, `"relay"`) {
				t.Fatal("unescaped text, or relay mount included")
			}
			if dir != "" {
				os.WriteFile(dir+"/"+cf+"_"+strings.ReplaceAll(pr, " ", "_")+".liq", []byte(s), 0o644)
			}
		}
	}
}
