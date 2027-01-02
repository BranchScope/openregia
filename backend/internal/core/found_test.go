package core

import (
	"slices"
	"testing"

	"openregia/internal/model"
)

func TestFoundJudge(t *testing.T) {
	us := foundUs{name: "Radio Example", short: "example", page: "https://radio.example.com/example", site: "https://www.example.org/", host: "radio.example.com",
		streams: []string{"https://radio.example.com/listen/example/radio.mp3", "https://cdn.example.net/live"}, hls: true}
	good := browserStation{Name: "Radio Example", URL: us.streams[0], Home: "http://example.org", Icon: "https://radio.example.com/api/public/example/logo/512x512.png", Works: 1}
	for name, c := range map[string]struct {
		change func(x *browserStation)
		ours   bool
		want   []string
	}{
		"all is right":                 {func(x *browserStation) {}, true, nil},
		"with something after it":      {func(x *browserStation) { x.URL += "?utm_source=x" }, true, nil},
		"the one of somebody else":     {func(x *browserStation) { x.URL = us.streams[1] }, true, nil},
		"the other kind of address":    {func(x *browserStation) { x.URL = "https://radio.example.com/hls/example/live.m3u8" }, true, nil},
		"an address that is gone":      {func(x *browserStation) { x.URL = "https://radio.example.com/listen/example/old.mp3" }, true, []string{"address"}},
		"only its website":             {func(x *browserStation) { x.URL = "http://198.51.100.7:8000/stream" }, true, []string{"address"}},
		"without the lock":             {func(x *browserStation) { x.URL = "http://radio.example.com/listen/example/radio.mp3" }, true, []string{"http"}},
		"it was off":                   {func(x *browserStation) { x.Works = 0 }, true, []string{"off"}},
		"another name":                 {func(x *browserStation) { x.Name = "Radio Exmple" }, true, []string{"name"}},
		"spaces and capitals are fine": {func(x *browserStation) { x.Name = " RADIO  example" }, true, nil},
		"no logo and no page":          {func(x *browserStation) { x.Icon, x.Home = "", "" }, true, []string{"no_logo", "no_page"}},
		"a logo from elsewhere":        {func(x *browserStation) { x.Icon = "https://pictures.example.net/1.png" }, true, []string{"logo"}},
		"the address it had before":    {func(x *browserStation) { x.Icon = "https://radio.example.com/api/public/was/branding/logo" }, true, []string{"old_logo"}},
		"another page":                 {func(x *browserStation) { x.Home = "https://old.example.org" }, true, []string{"page"}},
		"the same name and no more":    {func(x *browserStation) { x.URL, x.Home = "http://198.51.100.7/a", "http://another.example" }, false, nil},
		"a neighbor on this server": {func(x *browserStation) {
			x.Name, x.URL, x.Home = "Other", "https://radio.example.com/listen/other/radio.mp3", ""
		}, false, nil},
	} {
		x := good
		c.change(&x)
		ours, e := us.judge(x)
		var got []string
		for _, w := range e.Wrong {
			got = append(got, w.What)
		}
		if ours != c.ours || !slices.Equal(got, c.want) {
			t.Errorf("%s: %v %v, want %v %v", name, ours, got, c.ours, c.want)
		}
	}
}

// The examples are those of ETSI TS 103 270.
func TestWaveAddress(t *testing.T) {
	for _, c := range []struct {
		w            model.Wave
		name, bearer string
	}{
		{model.Wave{Kind: "fm", ECC: "e1", MHz: 95.8, PI: "c586"}, "09580.c586.ce1.fm.radiodns.org", "fm:ce1.c586.09580"},
		{model.Wave{Kind: "fm", ECC: "e0", MHz: 104.9, PI: "d318"}, "10490.d318.de0.fm.radiodns.org", "fm:de0.d318.10490"},
		{model.Wave{Kind: "dab", ECC: "e1", EID: "c185", SID: "c479", SC: "0"}, "0.c479.c185.ce1.dab.radiodns.org", "dab:ce1.c185.c479.0"},
		{model.Wave{Kind: "dab", ECC: "e1", EID: "c185", SID: "e1f59b37", SC: "0"}, "0.e1f59b37.c185.fe1.dab.radiodns.org", "dab:fe1.c185.e1f59b37.0"},
	} {
		if x := waveAddress(c.w); x.Name != c.name || x.Bearer != c.bearer {
			t.Errorf("%+v: %+v", c.w, x)
		}
	}
}

func TestClipWord(t *testing.T) {
	for _, c := range [][3]string{{"Radio Example", "8", "Radio"}, {"Kiss", "8", "Kiss"}, {"Supercalifragilistic", "8", "Supercal"}, {"Radio On", "8", "Radio On"}, {"Città è viva", "8", "Città è"}, {"Radio 24 now", "8", "Radio 24"}} {
		if x := clipWord(c[0], int(c[1][0]-'0')); x != c[2] {
			t.Errorf("%s: %q", c[0], x)
		}
	}
}
