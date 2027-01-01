package core

import "testing"

// Titles in different alphabets must not count as duplicates (AzuraCast #6499).
func TestSongID(t *testing.T) {
	if SongID("Кино", "Группа крови") == SongID("Кино", "Пачка сигарет") || SongID("椎名林檎", "丸ノ内") == SongID("椎名林檎", "本能") {
		t.Fatal("non-Latin tracks mixed up with each other")
	}
	if SongID("Però", "Città!") != SongID("PERÒ ", "città") {
		t.Fatal("case and punctuation must not matter")
	}
	if SongID("A", "???") == SongID("A", "!!!") && SongID("", "???") == SongID("", "!!!") {
		t.Fatal("titles made only of symbols mixed up")
	}
}

func TestNames(t *testing.T) {
	if s := Slug("Radio Però, la città!"); s != "radio-pero-la-citta" {
		t.Fatal(s)
	}
	if s := SafeName("../a/b:c.mp3"); s != "_a_b_c.mp3" {
		t.Fatal(s)
	}
}

func TestPassword(t *testing.T) {
	h := HashPassword("sample-1234")
	if !CheckPassword(h, "sample-1234") || CheckPassword(h, "sample-1235") || CheckPassword("", "") {
		t.Fatal("password check")
	}
}

func TestIPRules(t *testing.T) {
	r := []string{"10.0.0.0/8", "1.2.3.4", " 2001:db8::/32 "}
	for ip, want := range map[string]bool{"10.9.9.9": true, "1.2.3.4": true, "1.2.3.5": false, "2001:db8::1": true, "nonsense": false} {
		if matchIP(r, ip) != want {
			t.Errorf("%s", ip)
		}
	}
}

func TestParseUA(t *testing.T) {
	for s, want := range map[string]UA{
		"Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36 CrKey/1.56.500000 DeviceType/AndroidTV": {"Chromecast", "Android", "tv"},
		"AppleCoreMedia/1.0.0.21L227 (Apple TV; U; CPU OS 17_2 like Mac OS X; en_us)":                                                                     {"Apple TV", "", "tv"},
		"AppleCoreMedia/1.0.0.21L227 (HomePod; U; CPU OS 17_2 like Mac OS X; it_it)":                                                                      {"HomePod", "", "speaker"},
		"Alexa Lavf/58.29":          {"Alexa", "", "speaker"},
		"Linux UPnP/1.0 Sonos/79.1": {"Sonos", "", "speaker"},
		"VLC/3.0.20 LibVLC/3.0.20":  {"VLC", "", "other"},
		"ia_archiver (+http://www.alexa.com/site/help/webmasters; crawler@alexa.com)":                                           {"", "", "bot"},
		"Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Mobile Safari/537.36": {"Chrome", "Android", "mobile"},
	} {
		got := ParseUA(s)
		if got.Device != want.Device || want.Client != "" && got.Client != want.Client {
			t.Errorf("%s: %+v", s, got)
		}
	}
}
