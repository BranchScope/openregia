package liq

import (
	"os"
	"strings"
	"testing"

	"openregia/internal/model"
)

func sample() Params {
	st := &model.Station{ID: 1, Name: `Radio "Però" #{evil}`, ShortName: "pero", ApiSecret: "k", HarborPass: "h", EnableHLS: true, Broadcast: model.DefaultBroadcast()}
	return Params{Station: st, APIURL: "http://127.0.0.1:6010/internal/1", StreamPort: 8000, HarborPort: 10001, SocketPath: "/tmp/x.sock", HLSDir: "/tmp/hls", Emergency: "/tmp/e.m3u",
		Mounts: []model.Mount{{ID: 1, Name: "radio.mp3", Format: "mp3", Bitrate: 128}, {ID: 2, Name: "aac", Format: "aac", Bitrate: 96}, {ID: 3, Name: "plus", Format: "aacplus", Bitrate: 48},
			{ID: 4, Name: "opus", Format: "opus", Bitrate: 64}, {ID: 5, Name: "ogg", Format: "ogg", Bitrate: 128}, {ID: 6, Name: "flac", Format: "flac"}, {ID: 7, Name: "relay", RelayURL: "http://x"}},
		HLS:     []model.HlsStream{{ID: 1, Name: "aac_alta", Format: "aac", Bitrate: 128}, {ID: 2, Name: "aac_bassa", Format: "aac", Bitrate: 48}},
		Relays:  []model.Relay{{ID: 1, Type: "icecast", EnableAutodj: true, SourceHost: "h", SourcePort: 8000, SourceMount: "/x", Format: "mp3", Bitrate: 128}, {ID: 2, Type: "shoutcast2", EnableAutodj: true, SourceHost: "h", SourcePort: 8000, SourceMount: "2", Format: "mp3", Bitrate: 128}},
		Remotes: []model.Playlist{{ID: 9, Name: "Rete", RemoteURL: "http://example.org/stream"}}}
}

func TestQuoting(t *testing.T) {
	if s := Q(`a"b\c#{x}`); s != `"a\"b\\c# {x}"` {
		t.Fatal(s)
	}
	if s := Annotate([][2]string{{"title", `Dice "ciao"`}, {"vuoto", ""}}, "/m/100% a.mp3"); s != `annotate:title="Dice \"ciao\"":/m/100% a.mp3` {
		t.Fatal(s)
	}
}

// Con LIQ_OUT scrive tutte le varianti su disco, così la CI le fa validare a Liquidsoap.
func TestGenerate(t *testing.T) {
	dir := os.Getenv("LIQ_OUT")
	for _, cf := range []string{"none", "normal", "smart"} {
		for _, pr := range []string{"none", "soft", "radio", "voice"} {
			p := sample()
			p.Station.Broadcast.CrossfadeType, p.Station.Broadcast.Processing = cf, pr
			s := Generate(p)
			if strings.Contains(s, "#{evil}") || strings.Contains(s, `"relay"`) {
				t.Fatal("testo non protetto o mount relay incluso")
			}
			if dir != "" {
				os.WriteFile(dir+"/"+cf+"_"+pr+".liq", []byte(s), 0o644)
			}
		}
	}
}
