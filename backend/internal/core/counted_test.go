package core

import (
	"reflect"
	"testing"

	"openregia/internal/model"
)

func TestTake(t *testing.T) {
	// An hour at 128 kbit/s with a cover of a megabyte before the sound: a minute is 960,000 bytes.
	const cover, hour = 1_000_000, 57_600_000
	size := int64(cover + hour)
	for _, x := range []struct {
		name   string
		device string
		length float64
		asks   []PodcastAsk
		want   bool
	}{
		{"the whole file", "mobile", 3600, []PodcastAsk{{Sent: size}}, true},
		{"two bytes, to see whether it can be taken in pieces", "mobile", 3600, []PodcastAsk{{Sent: 2}}, false},
		{"the cover and half a minute", "mobile", 3600, []PodcastAsk{{Sent: cover + 480_000}}, false},
		{"the cover and a minute", "mobile", 3600, []PodcastAsk{{Sent: cover + 960_000}}, true},
		{"two halves of a minute", "mobile", 3600, []PodcastAsk{{Sent: cover + 480_000}, {From: 30_000_000, Sent: 480_000}}, true},
		{"the same half twice", "mobile", 3600, []PodcastAsk{{Sent: cover + 480_000}, {Sent: cover + 480_000}}, false},
		{"only a look at the headers", "mobile", 3600, []PodcastAsk{{}}, false},
		{"a robot", "bot", 3600, []PodcastAsk{{Sent: size}}, false},
		{"half of a short one", "mobile", 40, []PodcastAsk{{Sent: size / 2}}, false},
		{"all of a short one", "mobile", 40, []PodcastAsk{{Sent: size}}, true},
	} {
		r := playRow{EpisodePlay: model.EpisodePlay{Device: x.device, Length: x.length}}
		for _, a := range x.asks {
			a.Size = size
			r.take(a, cover)
		}
		if r.Counted != x.want || r.Asks != len(x.asks) {
			t.Errorf("%s: counted %v, %v seconds, %d requests", x.name, r.Counted, r.Seconds, r.Asks)
		}
	}
}

func TestJoin(t *testing.T) {
	var p [][2]float64
	for _, x := range [][2]float64{{10, 20}, {30, 40}, {19, 31}, {50, 60}, {60, 70}, {5, 5}} {
		p = join(p, x[0], x[1])
	}
	if want := [][2]float64{{10, 40}, {50, 70}}; !reflect.DeepEqual(p, want) || lasting(p) != 50 {
		t.Errorf("pieces %v", p)
	}
	p = nil
	for i := range 1000 {
		p = join(p, float64(i*10), float64(i*10+1))
	}
	if len(p) != playPieces || p[len(p)-1][1] != 9991 {
		t.Errorf("%d pieces kept, up to %v", len(p), p[len(p)-1][1])
	}
}

func TestPodcastClient(t *testing.T) {
	for _, x := range []struct {
		ua           string
		page         bool
		client, kind string
	}{
		{"Podcasts/1410.53 CFNetwork/1111 Darwin/19.0.0", false, "Apple Podcasts", ""},
		{"Overcast/3.0 (+http://overcast.fm/; iOS podcast app)", false, "Overcast", ""},
		{"AntennaPod/3.4.0", false, "AntennaPod", ""},
		{"Spotify/8.9.18 Android/34 (SM-S911B)", false, "Spotify", ""},
		{"Spotify/1.0", false, "", "bot"},
		{"atc/1.0 watchOS/10.0 model/Watch6,1 hwp/t8310", false, "", "bot"},
		{"Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)", false, "", "bot"},
		{"curl/8.5.0", false, "", "bot"},
		{"", false, "", "bot"},
		{"Mozilla/5.0 (Linux; Android 9; CUBOT_X19) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Mobile Safari/537.36", true, pageClient, ""},
	} {
		c, d := podcastClient(x.ua, x.page)
		if (d == "bot") != (x.kind == "bot") || x.kind == "" && c != x.client {
			t.Errorf("%q: %s, %s", x.ua, c, d)
		}
	}
}
